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

//! Unhealthy and restarting containers (`container.go`).
//!
//! A container that is both is one row, unhealthy, with the restart in its detail: a container
//! failing its health check and being restarted for it is one incident.
//!
//! The containers of an offline or degraded agent are skipped. A container row is only written
//! by its own node's agent, so once that agent stops reporting the row is frozen at what it last
//! said; the agent is reported instead, which is the honest answer (ui/dashboard.md: problem rows
//! must be backed by current runtime data).

use std::collections::HashSet;

use jiff::Timestamp;

use super::{
    AGENT_STATUS_DEGRADED, AGENT_STATUS_OFFLINE, Kind, Options, Problem, Severity, Snapshot,
};
use crate::audit::TargetType;
use crate::db::repo::agents::Agent;
use crate::db::repo::containers::Container;
use crate::db::stamp;
use crate::inventory::container_state;

/// The engine's state for a container it is restarting now.
const STATUS_RESTARTING: &str = "restarting";

/// The container rows (`containerProblems`). A stopped container is no problem this surface
/// reports: its health verdict and restart counter are history.
pub(super) fn problems(snapshot: &Snapshot, options: &Options) -> Vec<Problem> {
    let unreporting = unreporting_agents(&snapshot.agents);
    let mut found = Vec::with_capacity(snapshot.containers.len());
    for container in &snapshot.containers {
        if unreporting.contains(container.agent_id.as_deref().unwrap_or_default())
            || !container_state::live(&container.status)
        {
            continue;
        }
        let restart = restart_state(container, options);
        if container_state::unhealthy(container) {
            found.push(unhealthy_problem(container, restart.is_some()));
        } else if let Some(changed_at) = restart {
            found.push(restarting_problem(container, changed_at));
        }
    }
    found
}

/// The agents whose inventory stopped moving (`unreportingAgents`): offline ones, whose session
/// is gone, and degraded ones, whose collector cannot reach Docker. A revoked agent is among them
/// by its offline status: no agent row is raised for it, but its last inventory is as stale.
pub(super) fn unreporting_agents(agents: &[Agent]) -> HashSet<&str> {
    agents
        .iter()
        .filter(|agent| {
            matches!(
                agent.status.as_str(),
                AGENT_STATUS_OFFLINE | AGENT_STATUS_DEGRADED
            )
        })
        .map(|agent| agent.agent_id.as_str())
        .collect()
}

/// Whether the container is restarting now, with when (`restartState`): the engine reports the
/// status, or the controller saw the restart counter grow inside the window. The counter alone
/// proves nothing, being a running total, so it is only read with when it last moved.
fn restart_state(container: &Container, options: &Options) -> Option<String> {
    let changed_at = container.restart_count_changed_at.as_deref();
    if container.status == STATUS_RESTARTING {
        return Some(super::null_string_time(changed_at));
    }
    let changed = super::parse_time(changed_at)?;
    let cutoff = options
        .now
        .checked_sub(options.restart_window)
        .unwrap_or(Timestamp::MIN);
    (changed >= cutoff).then(|| stamp::rfc3339(changed))
}

/// `unhealthyProblem`.
fn unhealthy_problem(container: &Container, also_restarting: bool) -> Problem {
    let mut detail = "container unhealthy".to_owned();
    if also_restarting {
        detail.push_str(" \u{b7} restarting");
    }
    row(
        container,
        Kind::ContainerUnhealthy,
        Severity::Danger,
        detail,
        String::new(),
    )
}

/// `restartingProblem`.
fn restarting_problem(container: &Container, changed_at: String) -> Problem {
    let detail = if container.status == STATUS_RESTARTING {
        "container restarting".to_owned()
    } else {
        format!(
            "restarted recently \u{b7} {} restarts total",
            container.restart_count
        )
    };
    row(
        container,
        Kind::ContainerRestarting,
        Severity::Warn,
        detail,
        changed_at,
    )
}

fn row(
    container: &Container,
    kind: Kind,
    severity: Severity,
    detail: String,
    since: String,
) -> Problem {
    let target_type = TargetType::Container.as_str();
    Problem {
        id: super::problem_id(kind, target_type, &container.container_id),
        kind,
        severity,
        title: container.name.clone(),
        detail,
        target_type: target_type.to_owned(),
        target_id: container.container_id.clone(),
        node_id: container.node_id.clone().unwrap_or_default(),
        since,
    }
}
