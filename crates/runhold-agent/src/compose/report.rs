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

//! The Compose capability an agent reports about itself, and what its projects declare
//! (`internal/agent/composereport`).
//!
//! The capability answers two separate questions on every heartbeat, and keeps them separate. Per
//! project: can this agent run a refresh here at all (is the CLI there, does the project's shape
//! allow it, are its files readable, does every path it depends on mean the same file to the agent
//! and to the daemon). Per registry: which hosts does this agent hold a credential for. One
//! project routinely mixes public and private images, so a single per-project flag could not carry
//! the second answer without being wrong about half the project's services.
//!
//! It is re-evaluated on every heartbeat because capability decays: a CLI can go missing, a file's
//! permissions can change. The Compose plugin is resolved and stamped on every heartbeat but
//! executed for its version only when the resolved binary changes, and at least hourly. Two things
//! are fixed for the life of the process. The agent's configuration is loaded once at startup, so
//! a project added to it takes effect on restart. The agent's own container environment is
//! established once, the first time it is established completely: a container's mounts are set
//! when it is created, so changing them is a recreate, which is a new process.

mod capability;
mod declarations;
mod flight;
mod stamp;
#[cfg(test)]
mod tests;

use std::collections::{BTreeMap, HashMap};
use std::path::PathBuf;
use std::sync::{Arc, Mutex, MutexGuard};

use clock::Clock;
use futures_util::future::BoxFuture;
use jiff::Timestamp;
use runhold_docker::{CallContext, ContextError};
use runhold_protocol::wire::{ComposeCapability, ComposeProjectsSnapshot};

use self::capability::CliEntry;
use self::declarations::DeclEntry;
use self::flight::Flight;
use super::probe::{DEFAULT_PLUGIN_PATH, Environment, MountLookup, ProbeError, Runner};
use super::scan::{self, Findings, Limits};
use crate::config::ComposeProject;
use crate::link::ComposeReporter;

/// Everything the builder needs from the process around it (`Options`).
pub struct Options {
    /// The agent's configured Compose projects, keyed as the configuration keys them. The map is
    /// ordered, which is the order projects are evaluated and reported in (Go sorts the keys).
    pub projects: BTreeMap<String, ComposeProject>,
    /// Runs a command; the CLI probe and the declared-name lists use it.
    pub runner: Arc<dyn Runner>,
    /// Where the pinned Compose plugin is installed. Empty means the agent image's own location;
    /// the probe falls back to plugin resolution only when nothing is installed there.
    pub plugin_path: String,
    /// The filesystem root containerization is judged from: `/` in production, and empty means
    /// that too.
    pub root: PathBuf,
    /// Inspects the agent's own container. `None` means the agent cannot inspect itself, which is
    /// refused rather than assumed safe whenever it is also containerized.
    pub mounts: Option<Arc<dyn MountLookup>>,
    /// The operator's `DOCKER_CONFIG` directory, read only for the registry hosts its inline
    /// `auths` entries name. Its contents are never logged, reported or copied.
    pub docker_config_dir: String,
    /// The endpoint the agent's own Docker client resolved. A refresh pins its child process to
    /// it, so an endpoint no child can be pinned to makes every project on this agent ineligible,
    /// reported here rather than discovered after a dispatch that then fails.
    pub docker_host: String,
    /// Bounds the Compose file scan.
    pub limits: Limits,
    /// The clock cached answers are aged and stamps judged against.
    pub clock: Arc<dyn Clock>,
}

impl std::fmt::Debug for Options {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        formatter
            .debug_struct("Options")
            .field("projects", &self.projects)
            .field("plugin_path", &self.plugin_path)
            .field("root", &self.root)
            .field("mounts", &self.mounts.is_some())
            .field("docker_config_dir", &self.docker_config_dir)
            .field("docker_host", &self.docker_host)
            .field("limits", &self.limits)
            .finish_non_exhaustive()
    }
}

/// Produces one capability report, or one declared project set, per call (`Builder`).
///
/// Both reports come from one builder so the two describe the same configuration of the same
/// agent.
pub struct Builder {
    options: Options,
    /// The agent's environment once it has been established completely. Never held across
    /// detection, which inspects the agent's own container through the daemon.
    environment: Mutex<Option<Environment>>,
    /// Makes concurrent cold reports (an old and a new session's heartbeats overlapping) share
    /// one detection, so "once per process" holds without holding the lock across it.
    environment_flight: Flight<Environment>,
    /// The last Compose CLI version and the plugin file it was probed from. Never held across the
    /// probe, which forks the plugin.
    cli: Mutex<Option<CliEntry>>,
    /// Makes concurrent reports that miss the cache share one fork of the same plugin.
    cli_flight: Flight<Result<String, ProbeError>>,
    /// Each project's last successful enumeration, keyed by its configuration key. Never held
    /// across the enumeration, which forks the plugin.
    declarations: Mutex<HashMap<String, DeclEntry>>,
}

impl std::fmt::Debug for Builder {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        formatter
            .debug_struct("Builder")
            .field("options", &self.options)
            .finish_non_exhaustive()
    }
}

impl Builder {
    /// The builder (`New`). The projects may be empty: the agent then reports a capability with
    /// no projects, which is a real answer ("Compose refresh is not configured here"), not an
    /// absence.
    #[must_use]
    pub fn new(mut options: Options) -> Self {
        if options.root.as_os_str().is_empty() {
            options.root = PathBuf::from("/");
        }
        Self {
            options,
            environment: Mutex::new(None),
            environment_flight: Flight::default(),
            cli: Mutex::new(None),
            cli_flight: Flight::default(),
            declarations: Mutex::new(HashMap::new()),
        }
    }

    /// Where this agent expects the pinned Compose plugin. Empty in [`Options`] means the image's
    /// own location, so a caller has to opt out rather than remember to opt in.
    fn plugin_path(&self) -> &str {
        if self.options.plugin_path.is_empty() {
            DEFAULT_PLUGIN_PATH
        } else {
            &self.options.plugin_path
        }
    }

    fn now(&self) -> Timestamp {
        self.options.clock.now()
    }
}

/// The capability on every heartbeat and the declared set on its own cadence; the builder always
/// has an answer for both.
impl ComposeReporter for Builder {
    fn capability<'call>(
        &'call self,
        cx: &'call CallContext,
    ) -> BoxFuture<'call, Option<ComposeCapability>> {
        Box::pin(async move { Some(self.build(cx).await) })
    }

    fn declarations<'call>(
        &'call self,
        cx: &'call CallContext,
        generation: i64,
    ) -> BoxFuture<'call, Option<ComposeProjectsSnapshot>> {
        Box::pin(async move { Some(self.declared(cx, generation).await) })
    }
}

/// The scan's own view of a configured project.
fn scan_project(project: &ComposeProject) -> scan::Project {
    scan::Project {
        working_dir: working_dir(project),
        config_files: project.config_files.clone(),
        env_files: project.env_files.clone(),
    }
}

/// The project's directory as text. The configuration reads it from text, so it is UTF-8 and the
/// conversion is exact.
fn working_dir(project: &ComposeProject) -> String {
    project.working_dir.to_string_lossy().into_owned()
}

/// Runs the scan, which reads files and blocks, off the runtime's workers.
async fn scan_blocking(
    cx: &CallContext,
    project: &ComposeProject,
    limits: Limits,
) -> Result<Findings, scan::Error> {
    let (cx, project) = (cx.clone(), scan_project(project));
    match tokio::task::spawn_blocking(move || scan::scan(&cx, &project, &limits)).await {
        Ok(found) => found,
        Err(error) if error.is_panic() => std::panic::resume_unwind(error.into_panic()),
        // Only a runtime shutting down cancels a blocking task: the agent is going away, which
        // says nothing about the project.
        Err(_) => Err(scan::Error::Interrupted(ContextError::Canceled)),
    }
}

/// Keeps a reason readable when many projects are left out at once (`boundedNames`).
fn bounded_names(mut names: Vec<String>) -> Vec<String> {
    const MAX_NAMED: usize = 8;
    if names.len() > MAX_NAMED {
        let more = names.len() - MAX_NAMED;
        names.truncate(MAX_NAMED);
        names.push(format!("and {more} more"));
    }
    names
}

#[expect(clippy::expect_used, reason = "lock poisoning is fatal")]
fn locked<T>(mutex: &Mutex<T>) -> MutexGuard<'_, T> {
    mutex.lock().expect("compose report lock poisoned")
}
