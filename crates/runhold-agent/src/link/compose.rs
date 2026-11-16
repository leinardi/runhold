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

//! The two Compose reports the link carries (`CapabilityFunc` and `DeclarationsFunc`): the
//! refresh capability on every heartbeat, and the declared project set on its own cadence.

use std::sync::Arc;

use clock::Clock;
use futures_util::future::BoxFuture;
use runhold_docker::CallContext;
use runhold_protocol::go_json::GoTime;
use runhold_protocol::wire::{
    COMPOSE_CAPABILITY_VERSION, COMPOSE_PROJECTS_SNAPSHOT_VERSION, ComposeCapability,
    ComposeProjectsSnapshot,
};

/// The agent's Compose reports, from one builder so the two describe the same configuration.
pub trait ComposeReporter: Send + Sync {
    /// The current refresh capability; `None` is "no answer right now", which the controller
    /// reads as not yet reported, never as eligible.
    fn capability<'call>(
        &'call self,
        cx: &'call CallContext,
    ) -> BoxFuture<'call, Option<ComposeCapability>>;

    /// The whole declared project set for one generation of this session; `None` is no set.
    fn declarations<'call>(
        &'call self,
        cx: &'call CallContext,
        generation: i64,
    ) -> BoxFuture<'call, Option<ComposeProjectsSnapshot>>;
}

/// Why no project can be refreshed on an agent without the Compose plugin: Go's composeprobe
/// refusal, from a portgen run.
const NO_PLUGIN_REASON: &str = "compose probe refused: no Compose binary was found at \
     /usr/local/lib/docker/cli-plugins/docker-compose, in /usr/local/lib/docker/cli-plugins, \
     /usr/local/libexec/docker/cli-plugins, /usr/lib/docker/cli-plugins, \
     /usr/libexec/docker/cli-plugins, or as an absolute path on the agent's own PATH";

/// What Go's builder answers for an empty `compose_projects` on a host without the plugin,
/// whatever the Docker endpoint: no project, the CLI reason, both reports complete. The real
/// reporter replaces it when the Compose refresh is ported.
#[derive(Clone)]
pub struct NoProjects {
    clock: Arc<dyn Clock>,
}

impl std::fmt::Debug for NoProjects {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        formatter.write_str("NoProjects")
    }
}

impl NoProjects {
    /// The reporter, stamping the declared set with `clock`.
    #[must_use]
    pub fn new(clock: Arc<dyn Clock>) -> Self {
        Self { clock }
    }
}

impl ComposeReporter for NoProjects {
    fn capability<'call>(
        &'call self,
        _cx: &'call CallContext,
    ) -> BoxFuture<'call, Option<ComposeCapability>> {
        Box::pin(async {
            Some(ComposeCapability {
                version: COMPOSE_CAPABILITY_VERSION,
                cli_reason: NO_PLUGIN_REASON.to_owned(),
                capability_complete: true,
                credentials_complete: true,
                ..ComposeCapability::default()
            })
        })
    }

    fn declarations<'call>(
        &'call self,
        _cx: &'call CallContext,
        generation: i64,
    ) -> BoxFuture<'call, Option<ComposeProjectsSnapshot>> {
        let collected_at = GoTime::utc(self.clock.now());
        Box::pin(async move {
            Some(ComposeProjectsSnapshot {
                version: COMPOSE_PROJECTS_SNAPSHOT_VERSION,
                generation,
                collected_at,
                complete: true,
                ..ComposeProjectsSnapshot::default()
            })
        })
    }
}
