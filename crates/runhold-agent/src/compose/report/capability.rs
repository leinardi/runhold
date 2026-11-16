/*
 * This file is part of Runhold.
 *
 * Copyright (c) 2026 Roberto Leinardi
 *
 * Runhold is free software: you can redistribute it and/or modify
 * it under the terms of the GNU General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * Runhold is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
 * GNU General Public License for more details.
 *
 * You should have received a copy of the GNU General Public License
 * along with Runhold.  If not, see <http://www.gnu.org/licenses/>.
 */

//! The capability report (`Build`): per project whether a refresh can run here, per registry
//! whether the agent holds a credential, and the Compose CLI version behind both.

use jiff::{SignedDuration, Timestamp};
use runhold_docker::CallContext;
use runhold_protocol::wire::{
    COMPOSE_CAPABILITY_VERSION, ComposeCapability, ComposeProjectCapability,
    ComposeProjectInvocation,
};

use super::stamp::{FileStamp, stamp_of};
use super::{Builder, bounded_names, locked, scan_blocking, working_dir};
use crate::compose::auth::{Config, Refusal};
use crate::compose::probe::{
    Environment, ProbeError, detect_environment, probe_cli_at, probe_daemon_endpoint,
    probe_readable, prove_path_identity, require_plugin,
};
use crate::config::ComposeProject;

/// The controller's own bound on reported projects (`maxProjects`). Truncating here means the
/// agent is the one that knows the report is partial, and can say so.
const MAX_PROJECTS: usize = 64;

/// How long a probed version is reused even while the plugin's stamp holds (`cliVersionCeiling`).
/// A stamp is metadata, which whoever can write the file can in principle forge; an hourly fork
/// bounds how long such a forgery could keep a stale version reported.
const CLI_VERSION_CEILING: SignedDuration = SignedDuration::from_secs(3600);

/// Why the credential half is incomplete when the Docker config was refused.
const CONFIG_REFUSED_CREDENTIALS: &str = "the agent's Docker config was refused, so what it holds \
                                          credentials for could not be established";

/// A Compose CLI version and the exact plugin file it was probed from (`cliEntry`).
pub(super) struct CliEntry {
    plugin: String,
    stamp: FileStamp,
    version: String,
    probed_at: Timestamp,
}

/// Why one project got no eligible answer.
enum ProjectError {
    /// A decision about the project, which the next heartbeat would repeat: its reason is shown.
    Refused(String),
    /// This evaluation failing (a deadline, an agent shutting down), which says nothing about the
    /// project.
    Unevaluated,
}

impl ProjectError {
    /// A probe's answer under `context`, as Go's `fmt.Errorf("<context>: %w", err)`.
    fn probe(context: &str, error: &ProbeError) -> Self {
        if error.is_refused() {
            Self::Refused(format!("{context}: {error}"))
        } else {
            Self::Unevaluated
        }
    }
}

impl Builder {
    /// Evaluates capability now (`Build`).
    ///
    /// It always answers: an agent that supports capability reporting always has an answer, and
    /// reporting nothing would be indistinguishable from an agent that cannot report at all, the
    /// one conflation this whole mechanism exists to remove.
    pub async fn build(&self, cx: &CallContext) -> ComposeCapability {
        let mut report = ComposeCapability {
            version: COMPOSE_CAPABILITY_VERSION,
            capability_complete: true,
            credentials_complete: true,
            ..ComposeCapability::default()
        };

        // Resolved once per report and used for everything that names the plugin: the version
        // cache's key, the probe, and every project's invocation. Resolving again for any of them
        // could pick a plugin that appeared in between and report one binary's version under
        // another's path.
        let plugin = require_plugin(self.plugin_path());
        let cli = self.cli_version(cx, &plugin).await;
        let cli_error = match cli {
            Ok(version) => {
                report.cli_version = version;
                None
            }
            Err(error) => Some(error),
        };

        // Validated once per report. The refusal it can produce is project-scoped even though the
        // file is registry-scoped: a config Runhold will not hand to the CLI is a config no
        // invocation on this agent can use.
        let docker_config = Config::load(&self.options.docker_config_dir);
        let config_error = docker_config.as_ref().err();

        // Every reason a report is partial is collected and joined once, so a config with two
        // things wrong with it shows both.
        let mut incomplete: Vec<String> = Vec::new();

        // Three agent-scoped refusals, each of which makes every project unrefreshable on its own,
        // joined once (Go's errors.Join) so every project carries whichever of them holds.
        let endpoint_error = probe_daemon_endpoint(&self.options.docker_host).err();
        let permanent = [
            config_error.map(Refusal::to_string),
            endpoint_error.as_ref().map(ProbeError::to_string),
        ];

        let agent_error = match &cli_error {
            // A CLI probe that was interrupted rather than refused says nothing about Compose, so
            // it cannot answer a project on its own; a refused Docker config or endpoint still
            // can, and both are permanent, so they must not be swallowed by it.
            Some(error) if !error.is_refused() => {
                report.capability_complete = false;
                incomplete.push("the Compose CLI could not be probed in time".to_owned());
                if config_error.is_none() && endpoint_error.is_none() {
                    report.capability_incomplete_reason = incomplete.join("; ");
                    report_credentials(&mut report, &docker_config);
                    return report;
                }
                joined(permanent)
            }
            Some(error) => {
                report.cli_reason = error.to_string();
                let [config, endpoint] = permanent;
                joined([Some(error.to_string()), config, endpoint])
            }
            None => joined(permanent),
        };

        // Probed only when something is left to prove: an agent-scoped refusal answers every
        // project without inspecting a single path, and inspecting the agent's own container
        // costs a call to the daemon.
        let environment = if agent_error.is_none() {
            self.environment(cx).await
        } else {
            Environment::default()
        };

        // Named, not counted: an operator who is never told which project consistently exceeds
        // the budget has nothing to act on.
        let mut unevaluated = Vec::new();
        for project in self.options.projects.values() {
            if report.projects.len() >= MAX_PROJECTS {
                report.capability_complete = false;
                incomplete.push(format!(
                    "more than {MAX_PROJECTS} Compose projects are configured; the rest are not \
                     reported"
                ));
                break;
            }
            // Evaluated once, not once per field: a flag and a reason from two evaluations could
            // disagree with each other.
            let reason = match self
                .project_error(cx, project, &environment, agent_error.as_deref())
                .await
            {
                Ok(()) => String::new(),
                Err(ProjectError::Refused(reason)) => single_line(&reason),
                // Not an answer: omitted and flagged, which reads as capability-not-yet-reported
                // and resolves on the next heartbeat, rather than shown as a settled decision.
                Err(ProjectError::Unevaluated) => {
                    report.capability_complete = false;
                    unevaluated.push(project.project_name.clone());
                    continue;
                }
            };
            report.projects.push(ComposeProjectCapability {
                project_name: project.project_name.clone(),
                refresh_eligible: reason.is_empty(),
                reason,
                invocation: invocation(project, &plugin),
            });
        }
        if !unevaluated.is_empty() {
            incomplete.push(format!(
                "these projects could not be evaluated in time: {}",
                bounded_names(unevaluated).join(", ")
            ));
        }
        report.capability_incomplete_reason = incomplete.join("; ");
        report_credentials(&mut report, &docker_config);
        report
    }

    /// The three project-scoped checks, in the order that gives the most useful answer
    /// (`projectError`): the project's shape first, since a project Runhold cannot read makes the
    /// rest moot, then whether its files can be read, then whether they mean the same file to the
    /// daemon. An agent-scoped refusal short-circuits all three and is returned per project,
    /// because there is nowhere else an operator would see it.
    async fn project_error(
        &self,
        cx: &CallContext,
        project: &ComposeProject,
        environment: &Environment,
        agent_error: Option<&str>,
    ) -> Result<(), ProjectError> {
        if let Some(refusal) = agent_error {
            return Err(ProjectError::Refused(refusal.to_owned()));
        }
        let found = match scan_blocking(cx, project, self.options.limits).await {
            Ok(found) => found,
            Err(error) if error.is_refused() => {
                return Err(ProjectError::Refused(format!("scan project: {error}")));
            }
            Err(_) => return Err(ProjectError::Unevaluated),
        };
        probe_readable(&found.paths)
            .map_err(|error| ProjectError::probe("read project files", &error))?;
        prove_path_identity(environment, &found.paths)
            .map_err(|error| ProjectError::probe("prove path identity", &error))
    }

    /// The version of the plugin this report resolved (`cliVersion`).
    ///
    /// Forking the plugin every heartbeat is almost all the cost of a report, and the answer only
    /// changes when the binary does. So the version is reused while the resolved path and its
    /// stamp match the ones it was probed at, and for at most an hour. Resolution still runs on
    /// every report, so a higher-precedence plugin appearing resolves to a different path, which
    /// misses the cache.
    async fn cli_version(
        &self,
        cx: &CallContext,
        plugin: &Result<String, ProbeError>,
    ) -> Result<String, ProbeError> {
        let plugin = plugin.as_ref().map_err(Clone::clone)?;
        if let Some(stamp) = stamp_of(plugin)
            && let Some(version) = self.cached_cli(plugin, &stamp)
        {
            return Ok(version);
        }
        self.cli_flight
            .run(plugin, || self.probe_cli(cx, plugin))
            .await
    }

    /// The cached version when it was probed from this same file, unchanged, within the ceiling
    /// (`cachedCLI`).
    fn cached_cli(&self, plugin: &str, stamp: &FileStamp) -> Option<String> {
        let cached = locked(&self.cli);
        let entry = cached
            .as_ref()
            .filter(|entry| entry.plugin == plugin && entry.stamp == *stamp)?;
        if self.now().duration_since(entry.probed_at) >= CLI_VERSION_CEILING {
            return None;
        }
        Some(entry.version.clone())
    }

    /// Forks the plugin at exactly this path, and keeps the answer only when it can be trusted to
    /// describe the file as it still is (`probeCLI`): the probe succeeded, the file's stamps
    /// before and after the fork agree, and neither is racy. A failure is never kept.
    async fn probe_cli(&self, cx: &CallContext, plugin: &str) -> Result<String, ProbeError> {
        let before = stamp_of(plugin);
        let before_at = self.now();
        let probed = probe_cli_at(cx, &*self.options.runner, plugin).await;
        let after = stamp_of(plugin);
        let after_at = self.now();
        if let Ok(version) = &probed
            && let (Some(before), Some(after)) = (before, after)
            && before == after
            && !before.racy(before_at)
            && !after.racy(after_at)
        {
            *locked(&self.cli) = Some(CliEntry {
                plugin: plugin.to_owned(),
                stamp: after,
                version: version.clone(),
                probed_at: after_at,
            });
        }
        probed
    }

    /// Where this agent runs (`environment`); the refresh that acts on a capability judges path
    /// identity against the same detection.
    ///
    /// Kept for the life of the process only when detection succeeded completely. A value that
    /// came with a problem is used for this report, where the path proof refuses it by
    /// construction, and detection is retried on the next heartbeat: caching it would make a
    /// transient failure permanent.
    async fn environment(&self, cx: &CallContext) -> Environment {
        if let Some(cached) = locked(&self.environment).clone() {
            return cached;
        }
        self.environment_flight
            .run("environment", || async {
                let detection =
                    detect_environment(cx, &self.options.root, self.options.mounts.as_deref())
                        .await;
                if let Some(problem) = detection.problem {
                    tracing::debug!(
                        err = %problem,
                        "compose capability: agent environment not established; retrying next \
                         report"
                    );
                    return detection.environment;
                }
                *locked(&self.environment) = Some(detection.environment.clone());
                detection.environment
            })
            .await
    }
}

/// Go's `errors.Join` text of the errors that are set: one per line, `None` when none is.
fn joined<const N: usize>(errors: [Option<String>; N]) -> Option<String> {
    let set: Vec<String> = errors.into_iter().flatten().collect();
    (!set.is_empty()).then(|| set.join("\n"))
}

/// Keeps a reason to one line (`singleLine`). Two refusals can hold at once, and a multi-line
/// reason reads as a truncated sentence everywhere one is rendered: a log line, a table cell, an
/// API field.
fn single_line(reason: &str) -> String {
    reason.replace('\n', "; ")
}

/// What this agent would run the project with (`invocation`), so an operator is shown the real
/// command rather than a controller-side approximation of it.
///
/// Paths rather than a rendered command: the controller renders through the CLI's own argv
/// builder. The plugin is the one this report resolved; a project whose plugin cannot be resolved
/// reports none, the honest answer for a project no invocation could be built for.
fn invocation(
    project: &ComposeProject,
    plugin: &Result<String, ProbeError>,
) -> Option<ComposeProjectInvocation> {
    let plugin = plugin.as_ref().ok()?;
    Some(ComposeProjectInvocation {
        plugin: plugin.clone(),
        working_dir: working_dir(project),
        config_files: project.config_files.clone(),
        env_files: project.env_files.clone(),
        profiles: project.profiles.clone(),
    })
}

/// Advertises the registry hosts this agent holds an inline credential for
/// (`reportCredentials`).
///
/// A missing file is a complete answer (the agent holds no credentials), while a refused config
/// is not: the set would understate what the agent has, and an understated set read as
/// authoritative would deny a refresh for a registry the agent can reach. The refusal itself is
/// carried by every project, where an operator can act on it.
fn report_credentials(report: &mut ComposeCapability, docker_config: &Result<Config, Refusal>) {
    match docker_config {
        Err(_) => {
            report.credentials_complete = false;
            CONFIG_REFUSED_CREDENTIALS.clone_into(&mut report.credentials_incomplete_reason);
        }
        Ok(config) => {
            report.credential_hosts = config.hosts().to_vec();
            if let Some(reason) = config.incomplete_reason() {
                report.credentials_complete = false;
                reason.clone_into(&mut report.credentials_incomplete_reason);
            }
        }
    }
}
