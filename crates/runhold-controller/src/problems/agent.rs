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

//! Agents that stopped reporting (`agent.go`): offline ones, whose session is gone, and degraded
//! ones, connected but unable to reach their local Docker daemon. The row carries the node so a
//! client can link straight to it: node-local actions stay disabled until the agent recovers.

use runhold_protocol::redact;

use super::{AGENT_STATUS_DEGRADED, AGENT_STATUS_OFFLINE, Kind, Problem, Severity, Snapshot};
use crate::audit::TargetType;
use crate::db::repo::agents::Agent;
use crate::db::stamp;

/// The evidence line of a degraded agent, extended with the Docker error it reported.
const DEGRADED_DETAIL_BASE: &str = "docker daemon unreachable";
/// A degraded row's detail cap, in characters: the detail renders as one ellipsised line, and
/// the stock Docker connection error alone is about 95 characters.
const MAX_DETAIL_CHARS: usize = 160;
/// What marks the cut.
const DETAIL_ELLIPSIS: char = '\u{2026}';

/// The agent rows (`agentProblems`).
pub(super) fn problems(snapshot: &Snapshot) -> Vec<Problem> {
    snapshot.agents.iter().filter_map(problem).collect()
}

/// One agent's row, when its status is a problem (`agentProblem`).
///
/// A revoked agent is offline by construction, but that is an operator's decision rather than a
/// fault: reporting it would leave a permanent warning for every credential ever withdrawn, with
/// no action to clear it.
fn problem(agent: &Agent) -> Option<Problem> {
    if agent.revoked_at.is_some() {
        return None;
    }
    let (kind, detail, since) = match agent.status.as_str() {
        AGENT_STATUS_OFFLINE => (
            Kind::AgentOffline,
            "agent offline".to_owned(),
            offline_since(agent),
        ),
        // Its own kind, so a move to or from offline reads as one row replacing another. Undated
        // on purpose: nothing records when it became degraded, and the last heartbeat keeps
        // moving, which would make the row look new on every poll.
        AGENT_STATUS_DEGRADED => (Kind::AgentDegraded, degraded_detail(agent), String::new()),
        _ => return None,
    };
    let title = if agent.display_name.is_empty() {
        &agent.hostname
    } else {
        &agent.display_name
    };
    Some(Problem {
        id: super::problem_id(kind, TargetType::Agent.as_str(), &agent.agent_id),
        kind,
        severity: Severity::Warn,
        title: title.clone(),
        detail,
        target_type: TargetType::Agent.as_str().to_owned(),
        target_id: agent.agent_id.clone(),
        node_id: agent.node_id.clone().unwrap_or_default(),
        since,
    })
}

/// The base, then the Docker error the agent reported when one was recorded (`degradedDetail`).
fn degraded_detail(agent: &Agent) -> String {
    let Some(error) = agent
        .last_error
        .as_deref()
        .filter(|error| !error.trim().is_empty())
    else {
        return DEGRADED_DETAIL_BASE.to_owned();
    };
    let prefix = format!("{DEGRADED_DETAIL_BASE}: ");
    let limit = MAX_DETAIL_CHARS - prefix.chars().count();
    prefix + &sanitise_docker_error(error, limit)
}

/// A recorded Docker error made fit for a one-line, exported detail (`sanitiseDockerError`): URL
/// userinfo redacted first (rows from older controllers may still carry `DOCKER_HOST`
/// credentials), each run of line breaks and tabs collapsed to one space, and the result cut to
/// `limit` characters with an ellipsis marking the cut.
fn sanitise_docker_error(raw: &str, limit: usize) -> String {
    let redacted = redact::credentials(raw);
    let mut collapsed = String::with_capacity(redacted.len());
    let mut in_run = false;
    for character in redacted.chars() {
        if matches!(character, '\r' | '\n' | '\t') {
            if !in_run {
                collapsed.push(' ');
            }
            in_run = true;
        } else {
            collapsed.push(character);
            in_run = false;
        }
    }
    let clean = collapsed.trim();
    if clean.chars().count() <= limit {
        return clean.to_owned();
    }
    let mut cut: String = clean.chars().take(limit).collect();
    cut.push(DETAIL_ELLIPSIS);
    cut
}

/// The disconnect instant, else the last heartbeat before it, which can be a whole interval
/// earlier (`offlineSince`).
fn offline_since(agent: &Agent) -> String {
    agent
        .offline_since
        .or(agent.last_seen_at)
        .map(stamp::rfc3339)
        .unwrap_or_default()
}
