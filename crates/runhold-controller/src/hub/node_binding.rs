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

//! The agent's own node binding (`node_binding.go`): which Swarm node, if any, it says it runs
//! on, derived from its hello or its heartbeat and applied fenced to its session.

use std::sync::Arc;
use std::time::Duration;

use jiff::{SignedDuration, Timestamp};
use runhold_protocol::wire::{HeartbeatPayload, HelloPayload};

use super::Hub;
use super::session::Session;
use crate::db::repo::agent_node_bindings::{
    self, ApplyBinding, STATE_NON_SWARM, STATE_SWARM_NODE, STATE_UNKNOWN,
};
use crate::db::stamp;

#[cfg(test)]
mod tests;

/// The conflict quarantine of `docs/features/data-model.md` "Inventory completeness"
/// (`nodeBindingOfflineHandoffThreshold`): a competing claim on a node another agent holds is
/// refused while that incumbent is online, and accepted only once it has been continuously
/// offline this long (measured from `agents.offline_since`, not `last_seen_at`). Revoking or
/// removing the old agent is the immediate path; this governs only the unattended case.
pub const OFFLINE_HANDOFF_THRESHOLD: Duration = Duration::from_mins(30);

/// The node-binding claim a session last saw applied exactly as made (`appliedBinding`). Set
/// only then: a refused claim leaves this agent's row at unknown and must be retried on every
/// heartbeat (the offline handoff depends on it), and a preserved one left the row at something
/// other than the claim, so neither may suppress the next write. Once set, nothing else can
/// change the row while the session lives: another agent may take the node only after this one
/// has been offline for [`OFFLINE_HANDOFF_THRESHOLD`], which ends the session first.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub(crate) struct Applied {
    state: &'static str,
    node_id: String,
    set: bool,
}

/// The state and node a hello asserts (`deriveHelloNodeBindingState`). The Swarm role
/// cross-checks a missing node ID: a pre-v0.6 agent never sends one, so a manager or worker role
/// without it is unknown, and only an empty or `none` role is a confirmed non-Swarm host.
/// Unknown is also the answer whenever Docker is unavailable.
pub(crate) fn hello_state(hello: &HelloPayload) -> (&'static str, &str) {
    if !hello.docker_available {
        (STATE_UNKNOWN, "")
    } else if !hello.self_node_id.is_empty() {
        (STATE_SWARM_NODE, &hello.self_node_id)
    } else if hello.swarm_role.is_empty() || hello.swarm_role == "none" {
        (STATE_NON_SWARM, "")
    } else {
        (STATE_UNKNOWN, "")
    }
}

/// The heartbeat's counterpart (`deriveHeartbeatNodeBindingState`), without the role
/// cross-check: it is called only once the report's version says the agent populates
/// `selfNodeId`, so its absence is a trustworthy "no Swarm node".
pub(crate) fn heartbeat_state(heartbeat: &HeartbeatPayload) -> (&'static str, &str) {
    if !heartbeat.docker_available {
        (STATE_UNKNOWN, "")
    } else if !heartbeat.report.self_node_id.is_empty() {
        (STATE_SWARM_NODE, &heartbeat.report.self_node_id)
    } else {
        (STATE_NON_SWARM, "")
    }
}

impl Hub {
    /// Applies the session's self-reported binding (`bindAgentNode`). The conflict lookup, the
    /// handoff check, the incumbent's release, the claimant's write and `nodes.agent_id` all
    /// happen in one transaction ([`agent_node_bindings::apply_agent_node_binding`]). Failures
    /// are logged: this runs on every hello and heartbeat and must never end the session.
    ///
    /// Asserted on every heartbeat, written only when it differs from the claim this session
    /// last saw applied verbatim, so a steady agent costs one transaction per session.
    pub(crate) async fn bind_agent_node(
        &self,
        session: &Arc<Session>,
        state: &'static str,
        node_id: &str,
    ) {
        let claim = Applied {
            state,
            node_id: node_id.to_owned(),
            set: true,
        };
        {
            let mut loop_state = session.state();
            if loop_state.last_binding == claim {
                return;
            }
            // Cleared before the attempt, so every path that does not reach the end (an error,
            // a preserved binding, a refused claim) leaves it unset.
            loop_state.last_binding = Applied::default();
        }
        let agent_id = session.agent_id();
        let now = self.clock().now();
        let observed_at = stamp::rfc3339(now);
        let result = agent_node_bindings::apply_agent_node_binding(
            self.db(),
            &ApplyBinding {
                agent_id,
                state,
                node_id,
                session_id: session.session_id(),
                observed_at: &observed_at,
                offline_handoff_cutoff: handoff_cutoff(now),
            },
        )
        .await;
        let applied = match result {
            Ok(applied) => applied,
            Err(error) => {
                tracing::warn!(agent_id, err = %error, "apply agent node binding failed");
                return;
            }
        };
        if let Some(incumbent) = applied.refused_by_agent_id {
            tracing::warn!(
                agent_id,
                node_id,
                incumbent_agent_id = incumbent,
                "agent node binding claim refused: node already bound to another online agent"
            );
            return;
        }
        if applied.preserved {
            return;
        }
        session.state().last_binding = claim;
    }
}

/// The instant an incumbent must have been offline since for its node to be handed off.
fn handoff_cutoff(now: Timestamp) -> Option<Timestamp> {
    let threshold = SignedDuration::try_from(OFFLINE_HANDOFF_THRESHOLD).ok()?;
    now.checked_sub(threshold).ok()
}
