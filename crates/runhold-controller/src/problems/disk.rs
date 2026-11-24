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

//! Hosts whose Docker data root crossed a configured threshold (`disk.go`).
//!
//! A reading counts only when the agent could take one: an agent in a container without the data
//! root mounted reports `disk_available = 0` and no bytes, and reading those as zero would draw a
//! disk entirely full or entirely empty, neither of which anybody measured. A reading from an
//! offline or degraded agent is frozen, as its containers are, and one older than
//! `telemetry.disk.stale_after` is no current fact whatever the agent's status.

use std::collections::HashMap;

use super::container::unreporting_agents;
use super::{Kind, Options, Problem, Severity, Snapshot};
use crate::audit::TargetType;
use crate::db::repo::agent_telemetry::AgentTelemetry;

/// A used/total ratio as the percentage the thresholds are expressed in.
const PERCENT_SCALE: f64 = 100.0;

/// The disk rows (`diskProblems`). Deliberately undated: only the latest reading is kept, and
/// its sample time would move `since` forward on every upsert, making a problem days old look
/// minutes old.
pub(super) fn problems(snapshot: &Snapshot, options: &Options) -> Vec<Problem> {
    let (nodes_by_agent, hostnames_by_agent) = agent_host_index(snapshot);
    let unreporting = unreporting_agents(&snapshot.agents);
    let mut found = Vec::with_capacity(snapshot.telemetry.len());
    for reading in &snapshot.telemetry {
        if unreporting.contains(reading.agent_id.as_str())
            || !reading.fresh_at(options.now, options.disk_stale_after)
        {
            continue;
        }
        let Some(percent) = used_percent(reading) else {
            continue;
        };
        let Some(severity) = severity(percent, options) else {
            continue;
        };
        let node_id = nodes_by_agent
            .get(reading.agent_id.as_str())
            .copied()
            .unwrap_or_default();
        // A host running no Swarm has no node record, so the row names the agent: an empty node
        // ID would link to nothing.
        let (target_type, target_id) = if node_id.is_empty() {
            (TargetType::Agent.as_str(), reading.agent_id.as_str())
        } else {
            (TargetType::Node.as_str(), node_id)
        };
        found.push(Problem {
            id: super::problem_id(Kind::NodeDiskPressure, target_type, target_id),
            kind: Kind::NodeDiskPressure,
            severity,
            title: hostnames_by_agent
                .get(reading.agent_id.as_str())
                .copied()
                .unwrap_or_default()
                .to_owned(),
            detail: detail(percent, &reading.docker_root_dir),
            target_type: target_type.to_owned(),
            target_id: target_id.to_owned(),
            node_id: node_id.to_owned(),
            since: String::new(),
        });
    }
    found
}

/// `diskDetail`: Go's `%.0f`, which rounds half to even as Rust's `{:.0}` does.
pub(super) fn detail(percent: f64, root: &str) -> String {
    let mut detail = format!("disk {percent:.0}% used");
    if !root.is_empty() {
        detail.push_str(" on ");
        detail.push_str(root);
    }
    detail
}

/// The reading's place on the ladder (`diskSeverity`). A non-positive threshold is none, since
/// 0% used is true of every disk that reports: an unconfigured ladder reports nothing rather than
/// a cluster-wide alarm.
#[expect(
    clippy::cast_precision_loss,
    reason = "Go's float64 conversion of the configured percentage"
)]
fn severity(percent: f64, options: &Options) -> Option<Severity> {
    if options.disk_critical_percent > 0 && percent >= options.disk_critical_percent as f64 {
        return Some(Severity::Danger);
    }
    if options.disk_warn_percent > 0 && percent >= options.disk_warn_percent as f64 {
        return Some(Severity::Warn);
    }
    None
}

/// `usedPercent`: only a reading the agent took, against a positive total.
#[expect(
    clippy::cast_precision_loss,
    reason = "Go's float64 conversion of the byte counts, rounded the same way"
)]
fn used_percent(reading: &AgentTelemetry) -> Option<f64> {
    if !reading.disk_available {
        return None;
    }
    let total = reading.disk_total_bytes.filter(|total| *total > 0)?;
    let used = reading.disk_used_bytes?;
    Some(used as f64 / total as f64 * PERCENT_SCALE)
}

/// Each agent's bound node, if any, and the name a person calls its host (`agentHostIndex`).
/// The agent's display name wins (it survives a rename of the machine), then its own hostname;
/// the node's hostname names only an agent the agents list does not carry.
fn agent_host_index(snapshot: &Snapshot) -> (HashMap<&str, &str>, HashMap<&str, &str>) {
    let mut nodes = HashMap::with_capacity(snapshot.nodes.len());
    let mut hostnames = HashMap::with_capacity(snapshot.agents.len());
    for agent in &snapshot.agents {
        let name = if agent.display_name.is_empty() {
            &agent.hostname
        } else {
            &agent.display_name
        };
        hostnames.insert(agent.agent_id.as_str(), name.as_str());
    }
    for node in &snapshot.nodes {
        let Some(agent_id) = node.agent_id.as_deref().filter(|id| !id.is_empty()) else {
            continue;
        };
        nodes.insert(agent_id, node.node_id.as_str());
        hostnames.entry(agent_id).or_insert(node.hostname.as_str());
    }
    (nodes, hostnames)
}
