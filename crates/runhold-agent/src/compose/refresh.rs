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

//! The agent's entry point for a dispatched Compose digest refresh (`composerefresh`): it turns one
//! wire request into the checked, bounded operation [`cli`] runs, and that operation's terminal
//! state back into a wire result.
//!
//! It joins two ends that must not know about each other: [`cli`] knows nothing about the wire, and
//! the executor knows nothing about Compose projects, plugins or Docker configs.

use std::collections::BTreeMap;
use std::path::PathBuf;
use std::sync::Arc;

use futures_util::future::BoxFuture;
use runhold_docker::CallContext;
use runhold_protocol::wire::{ComposeRefreshRequest, ComposeRefreshResult};

use super::probe::{MountLookup, Runner};
use super::scan::Limits;
use super::{auth, cli, probe};
use crate::config::ComposeProject;
use crate::executor::ComposeRefresher;

/// Everything a refresh needs from the process around it. It mirrors the capability reporter's
/// options on purpose: an agent that advertised a project as refreshable and then refused it, or
/// the reverse, would be reporting on a configuration it does not run.
pub struct Options {
    /// The configured Compose projects, keyed as the configuration keys them. The configured
    /// entry is the authoritative gate: a project with none is not refreshable here, whatever
    /// labels a container carries.
    pub projects: BTreeMap<String, ComposeProject>,
    /// Runs a command and answers its stdout, bounded.
    pub runner: Arc<dyn Runner>,
    /// The pinned Compose plugin; empty means the agent image's own location.
    pub plugin_path: String,
    /// The filesystem root containerization is judged from: `/` in production, and empty means
    /// that too.
    pub root: PathBuf,
    /// Inspects the agent's own container, for the path-identity proof.
    pub mounts: Option<Arc<dyn MountLookup>>,
    /// The operator's `DOCKER_CONFIG` directory, handed to the child as it is. Its contents are
    /// never copied, logged or reported.
    pub docker_config_dir: String,
    /// The endpoint the agent's own client resolved; the child is pinned to it, so a refresh
    /// changes the engine Runhold inspected and no other.
    pub docker_host: String,
    /// Bounds the Compose file scan.
    pub limits: Limits,
    /// How the operation observes the engine before and after the command.
    pub node: Arc<dyn cli::Node>,
}

impl std::fmt::Debug for Options {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        formatter
            .debug_struct("Options")
            .field("projects", &self.projects)
            .field("plugin_path", &self.plugin_path)
            .field("root", &self.root)
            .field("docker_host", &self.docker_host)
            .field("limits", &self.limits)
            .finish_non_exhaustive()
    }
}

/// Runs dispatched Compose refreshes for this agent (`Refresher`).
#[derive(Debug)]
pub struct Refresher {
    options: Options,
    /// Refuses a second refresh of a target that already has one running rather than queueing
    /// it: waiting would start it right after the first was force-killed, while the daemon may
    /// still be finishing it. One per agent, for the life of the process.
    gate: cli::Gate,
}

impl Refresher {
    /// A refresher over `options`.
    #[must_use]
    pub fn new(mut options: Options) -> Self {
        if options.root.as_os_str().is_empty() {
            options.root = PathBuf::from("/");
        }
        Self {
            options,
            gate: cli::Gate::new(),
        }
    }

    /// Runs one dispatched refresh and reports its terminal state (`Handle`).
    ///
    /// A result is an answer, a refusal included: a verdict about the project the controller
    /// records and shows.
    ///
    /// # Errors
    ///
    /// The text of why the operation could not be carried out at all, which says nothing about
    /// the project.
    pub async fn handle(
        &self,
        cx: &CallContext,
        request: Option<&ComposeRefreshRequest>,
    ) -> Result<ComposeRefreshResult, String> {
        let (target, binding) = match cli::bind(request) {
            Ok(bound) => bound,
            Err(refusal) => return Ok(cli::Outcome::refused(&refusal).wire_result()),
        };
        let Some(project) = self.project(&target.project) else {
            // Not an error: an unconfigured project is a fact about this node the controller has
            // to be able to show, and the refusal the preflight would give.
            let refusal = cli::Refusal::new(
                cli::Reason::ProjectNotConfigured,
                "no configured Compose project by that name on this node",
            );
            return Ok(cli::Outcome::refused(&refusal).wire_result());
        };
        // A Docker config that cannot be handed to the CLI is a state, not a failure: only an
        // image the controller resolved anonymously can still be refreshed, and the preflight
        // decides that.
        let docker_config = auth::Config::load(&self.options.docker_config_dir).ok();
        // Detected per refresh, never taken from the capability report's cache: the refusal a
        // bad environment deserves comes from the path-identity proof inside the preflight, so
        // the problem here only says why, for the log.
        let detection =
            probe::detect_environment(cx, &self.options.root, self.options.mounts.as_deref()).await;
        if let Some(problem) = &detection.problem {
            tracing::debug!(err = %problem, "compose refresh: agent environment not established");
        }
        let outcome = cli::refresh(
            cx,
            cli::Request {
                options: cli::Options {
                    project: project.clone(),
                    runner: Arc::clone(&self.options.runner),
                    plugin_path: self.options.plugin_path.clone(),
                    environment: detection.environment,
                    docker_config,
                    limits: self.options.limits,
                },
                target,
                binding,
                node: Arc::clone(&self.options.node),
                gate: self.gate.clone(),
                docker_host: self.options.docker_host.clone(),
                quiescence: cli::Quiescence::default(),
                timings: cli::Timings::default(),
            },
        )
        .await
        .map_err(|error| format!("compose refresh: {error}"))?;
        Ok(outcome.wire_result())
    }

    /// The configured entry for a project name, matched on the entry's own project name rather
    /// than its key: the key is how an operator files the entry, the name is what Compose and the
    /// labels use, and acting on the wrong one would run against a project nobody named.
    fn project(&self, name: &str) -> Option<&ComposeProject> {
        if name.is_empty() {
            return None;
        }
        self.options
            .projects
            .values()
            .find(|project| project.project_name == name)
    }
}

impl ComposeRefresher for Refresher {
    fn refresh<'call>(
        &'call self,
        cx: &'call CallContext,
        request: Option<&'call ComposeRefreshRequest>,
    ) -> BoxFuture<'call, Result<ComposeRefreshResult, String>> {
        Box::pin(self.handle(cx, request))
    }
}

#[cfg(test)]
mod tests;
