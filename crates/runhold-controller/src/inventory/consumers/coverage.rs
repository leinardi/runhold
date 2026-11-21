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
 *
 */

//! Steps 1 and 2 of the coverage evaluation algorithm (`coverage.go`): per evidence source,
//! whether the projection may conclude that a resource is unused. docs/features/data-model.md is
//! normative; this does not redefine it.

use std::collections::{BTreeSet, HashMap, HashSet};

use jiff::Timestamp;
use runhold_protocol::wire::{InventoryKind, PROTOCOL_VERSION_COMPOSE_DECLARATIONS};

use super::snapshot::{Snapshot, is_current_member};
use super::{Projector, ReportedSet, quote};
use crate::db::repo::agent_node_bindings::{STATE_NON_SWARM, STATE_SWARM_NODE};

/// The three leader-supplied kinds, each decided on its own so one missing secret inventory does
/// not turn every network unknown.
const LEADER_KINDS: [InventoryKind; 3] = [
    InventoryKind::Service,
    InventoryKind::Config,
    InventoryKind::Secret,
];

/// One (agent, kind) coverage claim (`coverageKey`).
#[derive(Debug, Clone, PartialEq, Eq, Hash)]
struct CoverageKey {
    agent_id: String,
    kind: InventoryKind,
}

/// What the projection is entitled to conclude, per evidence source (`coverage`).
#[derive(Debug, Default)]
pub(super) struct Coverage {
    /// Step 1: whether an agent's report of a kind is currently trustworthy.
    usable: HashMap<CoverageKey, bool>,
    /// Whether an agent's protocol publishes Compose declarations at all, and whether its latest
    /// envelope may be relied on: "never had anything to say" against "had something to say and
    /// we do not have it".
    compose_publishes: HashMap<String, bool>,
    compose_current: HashMap<String, bool>,
    /// The leader-supplied kinds whose evidence is usable.
    leader_covered: HashSet<InventoryKind>,
    leader_reason: HashMap<InventoryKind, String>,
    /// The observed half: container attachments across every agent that could run containers.
    pub(super) live_attachments: bool,
    pub(super) live_reason: String,
}

/// Whether the deployment is a Swarm right now (`swarmKnowledge`), three-valued on purpose: "no
/// binding reported" and "an agent said it is not in a Swarm" are different facts.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum SwarmPresence {
    /// The evidence does not settle it: a leader may be required, the fail-closed reading.
    Unknown,
    /// Positive current evidence of a Swarm.
    Present,
    /// Every agent that could say has definitively said it is not in one.
    Absent,
}

impl Coverage {
    /// Whether the leader's evidence of `kind` is currently usable (`declaredCovered`).
    pub(super) fn declared_covered(&self, kind: &InventoryKind) -> bool {
        self.leader_covered.contains(kind)
    }

    /// Why the leader's evidence of `kind` is missing, empty when it is not.
    pub(super) fn leader_reason(&self, kind: &InventoryKind) -> String {
        self.leader_reason.get(kind).cloned().unwrap_or_default()
    }

    /// Step 1's answer for one (agent, kind) pair (`agentKindUsable`); an agent that never
    /// reported the kind is unusable, since absence of a row is absence of evidence.
    pub(super) fn agent_kind_usable(&self, agent_id: &str, kind: &InventoryKind) -> bool {
        self.usable
            .get(&CoverageKey {
                agent_id: agent_id.to_owned(),
                kind: kind.clone(),
            })
            .copied()
            .unwrap_or(false)
    }

    /// Whether one agent's Compose declarations may be relied on, and why not (`composeUsable`).
    /// An agent that predates declaration publishing never had anything to say, so nothing changes
    /// for it; one that publishes and has no current envelope cannot tell "declares nothing" from
    /// "we could not ask".
    pub(super) fn compose_usable(&self, agent_id: &str) -> (bool, String) {
        if !self
            .compose_publishes
            .get(agent_id)
            .copied()
            .unwrap_or(false)
        {
            return (true, String::new());
        }
        if self.compose_current.get(agent_id).copied().unwrap_or(false) {
            return (true, String::new());
        }
        (
            false,
            format!(
                "the agent {} has not reported a complete, current set of what its Compose \
                 projects declare",
                quote(agent_id)
            ),
        )
    }

    /// [`Self::compose_usable`] for an answer no single agent owns (`composeFleetUsable`): every
    /// agent that could run a project must have a current set, checked in agent order so the
    /// reason is deterministic.
    pub(super) fn compose_fleet_usable(&self, snapshot: &Snapshot) -> (bool, String) {
        let required = match required_agents(snapshot) {
            Ok(required) => required,
            Err(unbound) => return (false, unbound),
        };
        for agent_id in required {
            let (usable, reason) = self.compose_usable(&agent_id);
            if !usable {
                return (false, reason);
            }
        }
        (true, String::new())
    }
}

impl Projector {
    /// The coverage answer from persisted state and the hub's two live facts
    /// (`evaluateCoverage`).
    pub(super) fn evaluate_coverage(&self, snapshot: &Snapshot, now: Timestamp) -> Coverage {
        let status_by_agent: HashMap<&str, &str> = snapshot
            .agents
            .iter()
            .map(|agent| (agent.agent_id.as_str(), agent.status.as_str()))
            .collect();
        let status = |agent_id: &str| status_by_agent.get(agent_id).copied().unwrap_or_default();
        let mut coverage = Coverage::default();
        for row in &snapshot.coverage_rows {
            let report = ReportedSet {
                agent_id: &row.agent_id,
                session_id: &row.session_id,
                complete: row.complete,
                collected_at: &row.collected_at,
            };
            let key = CoverageKey {
                agent_id: row.agent_id.clone(),
                kind: InventoryKind::from_text(&row.kind),
            };
            let usable = self.report_usable(&report, status(&row.agent_id), now);
            coverage.usable.insert(key, usable);
        }
        // What the agent says about itself, not what it omits: the rule capability reporting
        // uses to tell "will never send one" from "has not sent one yet".
        for agent in &snapshot.agents {
            coverage.compose_publishes.insert(
                agent.agent_id.clone(),
                agent.protocol_version >= PROTOCOL_VERSION_COMPOSE_DECLARATIONS,
            );
        }
        for row in &snapshot.compose_coverage {
            let report = ReportedSet {
                agent_id: &row.agent_id,
                session_id: &row.session_id,
                complete: row.complete,
                collected_at: &row.collected_at,
            };
            let usable = self.report_usable(&report, status(&row.agent_id), now);
            coverage
                .compose_current
                .insert(row.agent_id.clone(), usable);
        }
        self.leader_coverage(snapshot, &mut coverage);
        match live_coverage(snapshot, &coverage) {
            Ok(()) => coverage.live_attachments = true,
            Err(reason) => coverage.live_reason = reason,
        }
        coverage
    }

    /// Step 2 for the leader's evidence (`leaderCoverage`): only the session holding confirmed
    /// cluster-wide authority can supply it. A deployment with no Swarm now is covered vacuously:
    /// configs and secrets are Swarm-only, and a plain Compose host runs no Swarm services.
    fn leader_coverage(&self, snapshot: &Snapshot, coverage: &mut Coverage) {
        let set_reason = |coverage: &mut Coverage, reason: &str| {
            for kind in &LEADER_KINDS {
                coverage
                    .leader_reason
                    .insert(kind.clone(), reason.to_owned());
            }
        };
        match self.swarm_presence(snapshot) {
            SwarmPresence::Absent => {
                coverage.leader_covered.extend(LEADER_KINDS.iter().cloned());
                return;
            }
            SwarmPresence::Unknown => {
                set_reason(
                    coverage,
                    "whether this deployment is a Swarm is not currently established: no \
                     confirmed member node, and not every agent has reported a current non-Swarm \
                     binding",
                );
                return;
            }
            SwarmPresence::Present => {}
        }
        let Some(holder) = self.sessions.cluster_authority_agent_id() else {
            set_reason(
                coverage,
                "no agent currently holds confirmed Swarm cluster authority",
            );
            return;
        };
        for kind in &LEADER_KINDS {
            if coverage.agent_kind_usable(&holder, kind) {
                coverage.leader_covered.insert(kind.clone());
            } else {
                coverage.leader_reason.insert(
                    kind.clone(),
                    format!(
                        "the cluster-authority agent {} has no fresh, complete {kind} inventory",
                        quote(&holder)
                    ),
                );
            }
        }
    }

    /// Whether leader evidence can be required at all, from current evidence only
    /// (`swarmPresence`).
    ///
    /// Present: a node a confirmed leader still vouches for, a config or secret (Swarm-only
    /// objects), or an agent whose binding says `swarm_node` on its current session; the session
    /// fence matters, since a binding outlives the connection that reported it. Absent only from
    /// a definitive report: every enrolled agent has a `non_swarm` binding on its current
    /// session. Silence leaves it unknown, the binding model's own rule.
    fn swarm_presence(&self, snapshot: &Snapshot) -> SwarmPresence {
        if snapshot.member_node_present
            || !snapshot.config_ids.is_empty()
            || !snapshot.secret_ids.is_empty()
        {
            return SwarmPresence::Present;
        }
        let mut definitively_out = !snapshot.agents.is_empty();
        for agent in &snapshot.agents {
            let Some(binding) = snapshot.binding_of(&agent.agent_id) else {
                definitively_out = false;
                continue;
            };
            if self.sessions.current_session_id(&agent.agent_id).as_deref()
                != Some(binding.session_id.as_str())
            {
                // A binding from a superseded or ended session is evidence of nothing.
                definitively_out = false;
                continue;
            }
            if binding.state == STATE_SWARM_NODE {
                return SwarmPresence::Present;
            }
            if binding.state != STATE_NON_SWARM {
                // `unknown`: the agent could not reach Docker when it last reported.
                definitively_out = false;
            }
        }
        if definitively_out {
            SwarmPresence::Absent
        } else {
            SwarmPresence::Unknown
        }
    }
}

/// Step 2 for the observed evidence (`liveCoverage`): a fresh container snapshot from every agent
/// that could be running containers, in agent order so the reason is deterministic.
fn live_coverage(snapshot: &Snapshot, coverage: &Coverage) -> Result<(), String> {
    for agent_id in required_agents(snapshot)? {
        if !coverage.agent_kind_usable(&agent_id, &InventoryKind::Container) {
            return Err(format!(
                "agent {} has no fresh, complete container inventory",
                quote(&agent_id)
            ));
        }
    }
    Ok(())
}

/// The agents that could be running containers now, sorted, or why the set cannot be built
/// (`requiredAgents`): the agent bound to every current member node (a member node no agent
/// claims is an uncovered hole, not an empty node), and every agent bound to no node (a plain
/// Compose host, or one whose Swarm identity is unknown). An agent bound to a departed node is
/// excluded, or one node removal would pin coverage to incomplete forever.
fn required_agents(snapshot: &Snapshot) -> Result<BTreeSet<String>, String> {
    let mut required = BTreeSet::new();
    for node in snapshot.nodes.iter().filter(|node| is_current_member(node)) {
        let Some(agent_id) = snapshot.agent_for_node.get(&node.node_id) else {
            return Err(format!(
                "node {} is a current Swarm member but no agent is bound to it",
                quote(&node.node_id)
            ));
        };
        required.insert(agent_id.clone());
    }
    for agent in &snapshot.agents {
        if !snapshot.node_for_agent.contains_key(&agent.agent_id) {
            required.insert(agent.agent_id.clone());
        }
    }
    Ok(required)
}
