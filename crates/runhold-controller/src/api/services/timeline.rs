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

//! `GET /api/services/{id}/timeline` (`timeline.go`): one feed merged from five lanes, newest
//! first (observability/services.md §7.3.2). The lane says where a fact came from: an audit entry
//! is Runhold's own record, a Docker event the daemon's.

use std::collections::HashMap;

use jiff::Timestamp;
use runhold_protocol::{go_text, redact};
use serde::Serialize;
use sqlx::SqlitePool;

use super::common::{self, Response};
use crate::audit::{self, Outcome};
use crate::db::repo::audit_events::{self, AuditEvent, AuditFilter, Order, Page};
use crate::db::repo::docker_events::{self, DockerEvent};
use crate::db::repo::notification_dispatches::{self, NotificationDispatch};
use crate::db::repo::service_update_transitions::{self, ServiceUpdateTransition};
use crate::db::repo::services::{self, Service};
use crate::db::repo::tasks::{self, Task};
use crate::db::repo::{agents, nodes};
use crate::db::stamp;

const SOURCE_AUDIT: &str = "audit";
const SOURCE_TASK: &str = "task";
const SOURCE_DOCKER: &str = "docker";
const SOURCE_SWARM: &str = "swarm";
const SOURCE_NOTIFY: &str = "notify";

const KIND_OK: &str = "ok";
const KIND_INFO: &str = "info";
const KIND_WARN: &str = "warn";
const KIND_DANGER: &str = "danger";

/// The success literal of audit results and dispatch outcomes alike.
const OUTCOME_SUCCESS: &str = "success";

/// The target type both the audit log and the notifier record a service under; an ID alone is
/// not unique across resource kinds.
const TARGET_TYPE_SERVICE: &str = "service";

/// Entries returned without `?limit` (`defaultTimelineLimit`).
const DEFAULT_LIMIT: i64 = 50;
/// The cap on `?limit` (`maxTimelineLimit`): each lane is read before the merge.
const MAX_LIMIT: i64 = 200;
/// Free-form detail is cut to this many characters (`maxTimelineSummary`).
const MAX_SUMMARY: usize = 200;

/// One row of the feed (`timelineEntryJSON`).
#[derive(Debug, Serialize)]
struct EntryJson {
    id: String,
    at: String,
    source: &'static str,
    kind: &'static str,
    action: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    summary: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    node: String,
    /// The audit result, which the outcome's phrase depends on; empty on the other lanes.
    #[serde(skip_serializing_if = "String::is_empty")]
    result: String,
    /// The audit outcome, read back through [`audit::parse_outcome`]: one this build cannot
    /// name is omitted and never fails the response.
    #[serde(skip_serializing_if = "Option::is_none")]
    outcome: Option<Outcome>,
}

/// An entry with its instant, so the lanes merge before they are written (`timelineEntry`).
#[derive(Debug)]
struct Entry {
    at: Timestamp,
    id: String,
    source: &'static str,
    kind: &'static str,
    action: String,
    summary: String,
    node: String,
    result: String,
    outcome: Option<Outcome>,
}

impl Entry {
    fn new(at: Timestamp, id: String, source: &'static str, kind: &'static str) -> Self {
        Self {
            at,
            id,
            source,
            kind,
            action: String::new(),
            summary: String::new(),
            node: String::new(),
            result: String::new(),
            outcome: None,
        }
    }

    fn into_json(self) -> EntryJson {
        EntryJson {
            id: self.id,
            at: stamp::rfc3339(self.at),
            source: self.source,
            kind: self.kind,
            action: self.action,
            summary: truncate_summary(self.summary),
            node: self.node,
            result: self.result,
            outcome: self.outcome,
        }
    }
}

/// Why a lane could not be read.
#[derive(Debug, thiserror::Error)]
enum LaneError {
    #[error("list nodes: {0}")]
    Nodes(sqlx::Error),
    #[error("list agents: {0}")]
    Agents(agents::AgentError),
    #[error("list audit events: {0}")]
    Audit(audit_events::AuditEventError),
    #[error("list tasks: {0}")]
    Tasks(sqlx::Error),
    #[error("list docker events: {0}")]
    Docker(docker_events::DockerEventError),
    #[error("list notification dispatches: {0}")]
    Dispatches(notification_dispatches::DispatchError),
    #[error("list service update transitions: {0}")]
    Transitions(service_update_transitions::TransitionError),
}

/// The handler (`Timeline`).
pub(super) async fn respond(db: &SqlitePool, service_id: &str, query: Option<&str>) -> Response {
    let limit = parse_limit(query);
    let service = match services::get_service_by_id(db, service_id).await {
        Ok(Some(service)) => service,
        Ok(None) => return common::not_found(),
        Err(error) => return common::internal("get service", &error),
    };
    let mut entries = match collect(db, &service, limit).await {
        Ok(entries) => entries,
        Err(error) => return common::internal("build service timeline", &error),
    };
    // Newest first, ties broken on the ID so the order is stable across requests.
    entries.sort_by(|lhs, rhs| rhs.at.cmp(&lhs.at).then_with(|| rhs.id.cmp(&lhs.id)));
    entries.truncate(usize::try_from(limit).unwrap_or(usize::MAX));
    let items: Vec<EntryJson> = entries.into_iter().map(Entry::into_json).collect();
    let total = items.len();
    common::list("encode service timeline", items, total)
}

/// Every lane of one service, each capped at `limit` in its query (`collectTimeline`), so a
/// chatty lane neither starves a quiet one nor reads a whole retention window.
async fn collect(db: &SqlitePool, service: &Service, limit: i64) -> Result<Vec<Entry>, LaneError> {
    let node_hostnames: HashMap<String, String> = nodes::list_nodes(db)
        .await
        .map_err(LaneError::Nodes)?
        .into_iter()
        .map(|node| (node.node_id, node.hostname))
        .collect();
    let agent_hostnames: HashMap<String, String> = agents::list_agents(db)
        .await
        .map_err(LaneError::Agents)?
        .into_iter()
        .map(|agent| (agent.agent_id, agent.hostname))
        .collect();
    let filter = AuditFilter {
        target_type: TARGET_TYPE_SERVICE.to_owned(),
        target_id: service.service_id.clone(),
        ..AuditFilter::default()
    };
    let page = Page {
        order: Order::NewestFirst,
        limit,
        offset: 0,
    };
    let audit_rows = audit_events::list_audit_events_filtered(db, &filter, page)
        .await
        .map_err(LaneError::Audit)?;
    let task_rows = tasks::list_recent_tasks_by_service(db, &service.service_id, limit)
        .await
        .map_err(LaneError::Tasks)?;
    let docker_rows = docker_events::list_docker_events_by_service(db, &service.service_id, limit)
        .await
        .map_err(LaneError::Docker)?;
    let dispatches = notification_dispatches::list_notification_dispatches_by_target(
        db,
        TARGET_TYPE_SERVICE,
        &service.service_id,
        limit,
    )
    .await
    .map_err(LaneError::Dispatches)?;
    let transitions = service_update_transitions::list_service_update_transitions_by_service(
        db,
        &service.service_id,
        limit,
    )
    .await
    .map_err(LaneError::Transitions)?;
    let mut entries = audit_lane(audit_rows, &node_hostnames);
    entries.extend(task_lane(service, &task_rows, &node_hostnames));
    entries.extend(docker_lane(docker_rows, &agent_hostnames));
    entries.extend(swarm_lane(service, transitions));
    entries.extend(notify_lane(dispatches));
    Ok(entries)
}

/// Runhold's own records (`auditTimelineEntries`): the summary is the actor. Rows from before the
/// insert site redacted still hold raw text, so the error is redacted again on the way out, and
/// added only when there is no outcome phrase saying the same thing.
fn audit_lane(rows: Vec<AuditEvent>, node_hostnames: &HashMap<String, String>) -> Vec<Entry> {
    rows.into_iter()
        .map(|row| {
            let outcome = row
                .outcome
                .as_deref()
                .filter(|outcome| !outcome.is_empty())
                .and_then(|outcome| audit::parse_outcome(outcome.as_bytes()));
            let mut summary = row.actor;
            if outcome.is_none()
                && let Some(details) = row.error_details.as_deref().filter(|text| !text.is_empty())
            {
                summary = join_summary(&summary, &redact::credentials(details));
            }
            let mut entry = Entry::new(
                row.started_at,
                format!("{SOURCE_AUDIT}:{}", row.operation_id),
                SOURCE_AUDIT,
                audit_kind(&row.result),
            );
            entry.action = row.action;
            entry.summary = summary;
            entry.node = row
                .node_id
                .as_deref()
                .map(|node_id| hostname_or(node_hostnames, node_id))
                .unwrap_or_default();
            entry.result = row.result;
            entry.outcome = outcome;
            entry
        })
        .collect()
}

/// Up to two rows per task, when it started and when it ended (`taskTimelineEntries`): which
/// task failed, on which node, when.
fn task_lane(
    service: &Service,
    tasks: &[Task],
    node_hostnames: &HashMap<String, String>,
) -> Vec<Entry> {
    let mut entries = Vec::new();
    for task in tasks {
        let node = task
            .node_id
            .as_deref()
            .map(|node_id| hostname_or(node_hostnames, node_id))
            .unwrap_or_default();
        let name = task_display_name(service, task);
        if let Some(started_at) = parse_time(task.started_at.as_deref()) {
            let mut entry = Entry::new(
                started_at,
                format!("{SOURCE_TASK}:{}:started", task.task_id),
                SOURCE_TASK,
                KIND_OK,
            );
            "started".clone_into(&mut entry.action);
            entry.summary.clone_from(&name);
            entry.node.clone_from(&node);
            entries.push(entry);
        }
        let Some(finished_at) = parse_time(task.finished_at.as_deref()) else {
            continue;
        };
        let summary = match task.error.as_deref().filter(|error| !error.is_empty()) {
            Some(error) => join_summary(&name, error),
            None => name,
        };
        let mut entry = Entry::new(
            finished_at,
            format!("{SOURCE_TASK}:{}:{}", task.task_id, task.current_state),
            SOURCE_TASK,
            task_state_kind(&task.current_state),
        );
        entry.action.clone_from(&task.current_state);
        entry.summary = summary;
        entry.node = node;
        entries.push(entry);
    }
    entries
}

/// The persisted daemon events (`dockerTimelineEntries`): only the forwarded attributes are
/// here, so the summary is the actor's name and an exit code when the daemon gave one.
fn docker_lane(events: Vec<DockerEvent>, agent_hostnames: &HashMap<String, String>) -> Vec<Entry> {
    events
        .into_iter()
        .map(|event| {
            let mut summary = event.actor_name;
            if let Some(code) = event
                .attributes
                .get("exitCode")
                .filter(|code| !code.is_empty())
            {
                summary = join_summary(&summary, &format!("exit {code}"));
            }
            let mut entry = Entry::new(
                event.occurred_at,
                format!("{SOURCE_DOCKER}:{}", event.id),
                SOURCE_DOCKER,
                docker_action_kind(&event.action),
            );
            entry.action = format!("{} {}", event.event_type, event.action);
            entry.summary = summary;
            entry.node = hostname_or(agent_hostnames, &event.agent_id);
            entry
        })
        .collect()
}

/// Every rollout state recorded (`swarmTimelineEntries`); a service with none recorded falls
/// back to its current-state columns.
fn swarm_lane(service: &Service, transitions: Vec<ServiceUpdateTransition>) -> Vec<Entry> {
    if transitions.is_empty() {
        return swarm_lane_from_current_state(service);
    }
    transitions
        .into_iter()
        .map(|transition| {
            let mut entry = Entry::new(
                transition.occurred_at,
                format!("{SOURCE_SWARM}:{}", transition.id),
                SOURCE_SWARM,
                update_state_kind(&transition.state),
            );
            rollout_summary(&transition.state, &transition.message).clone_into(&mut entry.summary);
            entry.action = transition.state;
            entry
        })
        .collect()
}

/// At most two rows from the service row's current state, for a service recorded before the
/// transitions were (`swarmTimelineEntriesFromCurrentState`).
fn swarm_lane_from_current_state(service: &Service) -> Vec<Entry> {
    let started_at = parse_time(service.update_started_at.as_deref());
    let completed_at = parse_time(service.update_completed_at.as_deref());
    let mut entries = Vec::new();
    // A started row only when a distinct terminal row follows it; otherwise the state row sits
    // on the start time and the two would collide.
    if let (Some(started_at), Some(_)) = (started_at, completed_at) {
        let mut entry = Entry::new(
            started_at,
            format!("{SOURCE_SWARM}:update_started"),
            SOURCE_SWARM,
            KIND_INFO,
        );
        "update_started".clone_into(&mut entry.action);
        entries.push(entry);
    }
    let state = service.update_state.as_deref().unwrap_or_default();
    let Some(state_at) = completed_at.or(started_at) else {
        return entries;
    };
    if state.is_empty() {
        return entries;
    }
    let message = service.update_msg.as_deref().unwrap_or_default();
    let mut entry = Entry::new(
        state_at,
        format!("{SOURCE_SWARM}:{state}"),
        SOURCE_SWARM,
        update_state_kind(state),
    );
    state.clone_into(&mut entry.action);
    rollout_summary(state, message).clone_into(&mut entry.summary);
    entries.push(entry);
    entries
}

/// The notification deliveries (`notifyTimelineEntries`): the action is the event, the summary
/// the delivery itself, which is what this lane adds over the others.
fn notify_lane(dispatches: Vec<NotificationDispatch>) -> Vec<Entry> {
    dispatches
        .into_iter()
        .map(|dispatch| {
            let detail = if dispatch.outcome == OUTCOME_SUCCESS {
                "sent".to_owned()
            } else if dispatch.error_class.is_empty() {
                "failed".to_owned()
            } else {
                format!("failed: {}", dispatch.error_class)
            };
            let mut entry = Entry::new(
                dispatch.dispatched_at,
                format!("{SOURCE_NOTIFY}:{}", dispatch.id),
                SOURCE_NOTIFY,
                notify_kind(&dispatch.outcome, &dispatch.severity),
            );
            entry.summary = join_summary(&dispatch.channel, &detail);
            entry.action = dispatch.event;
            entry
        })
        .collect()
}

/// A failed delivery warns whatever the event; a delivered one keeps the notification's own
/// severity (`notifyKind`).
fn notify_kind(outcome: &str, severity: &str) -> &'static str {
    if outcome != OUTCOME_SUCCESS {
        return KIND_WARN;
    }
    match severity {
        "critical" => KIND_DANGER,
        "warning" => KIND_WARN,
        _ => KIND_INFO,
    }
}

/// How much of a task ID names a task that has no slot: `docker service ps`'s short ID.
const TASK_ID_PREFIX_LEN: usize = 12;

/// A task as Swarm names it, `service.slot`, or, for a global service's or a job's task, which has
/// no slot, `service.<task ID prefix>`: a bare task ID did not say which service it belongs to,
/// and the console's Instances rows name the same task the same way.
fn task_display_name(service: &Service, task: &Task) -> String {
    let suffix = task.slot.filter(|slot| *slot > 0).map_or_else(
        || {
            task.task_id
                .get(..TASK_ID_PREFIX_LEN)
                .unwrap_or(&task.task_id)
                .to_owned()
        },
        |slot| slot.to_string(),
    );
    format!("{}.{suffix}", service.name)
}

/// An indeterminate result is neutral, not amber: it is an absence of knowledge (`auditKind`).
fn audit_kind(result: &str) -> &'static str {
    match result {
        OUTCOME_SUCCESS => KIND_OK,
        "failure" => KIND_DANGER,
        "indeterminate" => KIND_INFO,
        _ => KIND_WARN,
    }
}

fn task_state_kind(state: &str) -> &'static str {
    match state {
        "failed" | "rejected" | "orphaned" => KIND_DANGER,
        "running" => KIND_OK,
        _ => KIND_INFO,
    }
}

/// A daemon action's severity (`dockerActionKind`); a health action reads
/// `health_status: unhealthy`, so it matches by prefix.
fn docker_action_kind(action: &str) -> &'static str {
    if action.starts_with("health_status") {
        return if action.ends_with("unhealthy") {
            KIND_DANGER
        } else {
            KIND_OK
        };
    }
    match action {
        "die" | "oom" | "kill" => KIND_DANGER,
        "start" | "create" | "restart" => KIND_OK,
        _ => KIND_INFO,
    }
}

/// The messages Swarm writes beside a rollout state that only restate it (`rolloutRepeats`).
fn rollout_repeats(state: &str) -> &'static [&'static str] {
    match state {
        "updating" => &["updating", "update started", "update in progress"],
        "paused" => &["paused", "update paused"],
        "completed" => &["completed", "update completed"],
        "rollback_started" => &["rollback started", "rollback in progress"],
        "rollback_paused" => &["rollback paused"],
        "rollback_completed" => &["rollback completed", "update rolled back"],
        _ => &[],
    }
}

/// The message a rollout row shows after its label, or nothing when it only repeats the state
/// (`rolloutSummary`).
fn rollout_summary<'message>(state: &str, message: &'message str) -> &'message str {
    let lowered = go_text::to_lower(message.trim());
    let normalized = lowered.strip_suffix('.').unwrap_or(&lowered);
    if rollout_repeats(state).contains(&normalized) {
        return "";
    }
    message
}

fn update_state_kind(state: &str) -> &'static str {
    match state {
        "completed" | "rollback_completed" => KIND_OK,
        "paused" | "rollback_paused" => KIND_WARN,
        "rollback_started" => KIND_DANGER,
        _ => KIND_INFO,
    }
}

fn hostname_or(hostnames: &HashMap<String, String>, id: &str) -> String {
    hostnames
        .get(id)
        .filter(|hostname| !hostname.is_empty())
        .map_or(id, String::as_str)
        .to_owned()
}

fn join_summary(head: &str, tail: &str) -> String {
    if head.is_empty() {
        return tail.to_owned();
    }
    format!("{head} \u{b7} {tail}")
}

fn truncate_summary(summary: String) -> String {
    match summary.char_indices().nth(MAX_SUMMARY) {
        Some((cut, _)) => format!("{}\u{2026}", &summary[..cut]),
        None => summary,
    }
}

/// An RFC 3339 column; absent or unparsable is no instant, never year 1 (`parseTimelineTime`).
fn parse_time(value: Option<&str>) -> Option<Timestamp> {
    value
        .filter(|value| !value.is_empty())
        .and_then(|value| stamp::parse(value).ok())
}

/// `?limit`: 50 when absent, not a number or below 1, at most 200 (`parseTimelineLimit`).
fn parse_limit(query: Option<&str>) -> i64 {
    common::query_value(query, "limit")
        .and_then(|raw| raw.parse::<i64>().ok())
        .filter(|limit| *limit >= 1)
        .map_or(DEFAULT_LIMIT, |limit| limit.min(MAX_LIMIT))
}
