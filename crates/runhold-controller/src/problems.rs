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

//! The current-problems projection (`internal/problems`): the controller's state as the list of
//! things an operator should be looking at now (ui/dashboard.md "Current Problems").
//!
//! It is a projection and nothing else: it reads a [`Snapshot`], decides nothing about what to do
//! with what it finds, and never touches the database or the clock on its own, so every
//! resolution rule is a pure function of the snapshot and the instant in [`Options`].
//!
//! It lives on the controller rather than in the browser because the two hardest rules cannot be
//! answered from the list endpoints a page reaches: whether a recorded refresh failure is still a
//! problem depends on refresh history the images list does not carry, and whether a container is
//! restarting now depends on when its restart counter last moved, which only the controller
//! observes across inventory cycles.

mod agent;
mod container;
mod disk;
mod prune;
mod refresh;
mod registry;
mod service;
mod target_index;

#[cfg(test)]
mod tests;

use jiff::{SignedDuration, Timestamp};
use runhold_protocol::labels::Defaults;

use crate::db::repo::agent_telemetry::AgentTelemetry;
use crate::db::repo::agents::Agent;
use crate::db::repo::containers::Container;
use crate::db::repo::image_checks::ImageCheck;
use crate::db::repo::image_update_history::{ImageUpdateHistory, LastAppliedRefresh};
use crate::db::repo::nodes::Node;
use crate::db::repo::ops_history::OpsRun;
use crate::db::repo::services::Service;
use crate::db::repo::tasks::Task;
use crate::db::stamp;

/// What is wrong (`Kind`): the projection's stable vocabulary, which a client routes and groups
/// on, so a kind is added rather than repurposed. The variants are in rank order
/// ([`Kind::ALL`]), which orders the rows within a severity band.
#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Hash)]
pub enum Kind {
    /// A service runs fewer replicas than it declares.
    ReplicaDeficit,
    /// A rollback is still in progress.
    RollbackActive,
    /// A service at strength keeps failing tasks.
    TaskFailed,
    /// A live container fails its health check.
    ContainerUnhealthy,
    /// A container is restarting, or restarted recently.
    ContainerRestarting,
    /// A host's Docker data root crossed a disk threshold.
    NodeDiskPressure,
    /// An agent has no session; it ranks above a degraded one, which still has its transport.
    AgentOffline,
    /// An agent is connected but cannot reach its Docker daemon.
    AgentDegraded,
    /// A recorded digest refresh is still unresolved.
    ImageRefreshFailed,
    /// A registry refused the check's credentials, or has none.
    RegistryAuthFailed,
    /// Any other registry check failure.
    RegistryCheckFailed,
    /// A prune job's latest run did not come out clean.
    PruneFailed,
}

impl Kind {
    /// Every kind the projection can emit, in rank order (`AllKinds`): the Rust side of the
    /// `Problem.kind` enum in `api/openapi.yaml`, which a test holds equal in both directions.
    pub const ALL: [Self; 12] = [
        Self::ReplicaDeficit,
        Self::RollbackActive,
        Self::TaskFailed,
        Self::ContainerUnhealthy,
        Self::ContainerRestarting,
        Self::NodeDiskPressure,
        Self::AgentOffline,
        Self::AgentDegraded,
        Self::ImageRefreshFailed,
        Self::RegistryAuthFailed,
        Self::RegistryCheckFailed,
        Self::PruneFailed,
    ];

    /// The wire text.
    #[must_use]
    pub const fn as_str(self) -> &'static str {
        match self {
            Self::ReplicaDeficit => "replica_deficit",
            Self::RollbackActive => "rollback_active",
            Self::TaskFailed => "task_failed",
            Self::ContainerUnhealthy => "container_unhealthy",
            Self::ContainerRestarting => "container_restarting",
            Self::NodeDiskPressure => "node_disk_pressure",
            Self::AgentOffline => "agent_offline",
            Self::AgentDegraded => "agent_degraded",
            Self::ImageRefreshFailed => "image_refresh_failed",
            Self::RegistryAuthFailed => "registry_auth_failed",
            Self::RegistryCheckFailed => "registry_check_failed",
            Self::PruneFailed => "prune_failed",
        }
    }
}

/// How loudly a problem is drawn (`Severity`). Two levels only: a row is either something to look
/// at now or something to know about, and a third level would be a judgement Runhold has no
/// evidence to make.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
pub enum Severity {
    /// Look at it now.
    Danger,
    /// Know about it.
    Warn,
}

impl Severity {
    /// The wire text.
    #[must_use]
    pub const fn as_str(self) -> &'static str {
        match self {
            Self::Danger => "danger",
            Self::Warn => "warn",
        }
    }
}

/// The target type of a problem about an image reference rather than a workload running it
/// (`TargetTypeImage`). It has no audit counterpart: an image reference is never the subject of
/// a mutation, the workloads using it are.
pub const TARGET_TYPE_IMAGE: &str = "image";

/// What the hub writes when a session is gone.
const AGENT_STATUS_OFFLINE: &str = "offline";
/// What the hub writes when a connected agent cannot reach its local Docker daemon.
const AGENT_STATUS_DEGRADED: &str = "degraded";

/// One row of the feed (`Problem`).
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Problem {
    /// Stable for as long as the problem is the same problem, so a client can diff two polls.
    pub id: String,
    /// What is wrong.
    pub kind: Kind,
    /// How loudly it is drawn.
    pub severity: Severity,
    /// The object's name: a service, container, node, image reference or job name.
    pub title: String,
    /// One line of evidence; never a formatted timestamp, which [`Problem::since`] carries.
    pub detail: String,
    /// What the problem is about, in the audit log's vocabulary plus [`TARGET_TYPE_IMAGE`].
    pub target_type: String,
    /// Its ID.
    pub target_id: String,
    /// The node the problem is on; empty when it is on none.
    pub node_id: String,
    /// When it began, RFC 3339 UTC; empty when nothing in the snapshot dates it, never
    /// approximated from the evaluation time.
    pub since: String,
}

/// The controller state the projection reads (`Snapshot`), each list in whatever order its query
/// returned: the projection indexes and sorts on its own, so no load order changes the answer.
#[derive(Debug, Clone, Default)]
pub struct Snapshot {
    /// Every service.
    pub services: Vec<Service>,
    /// The tasks in a failed or rejected state.
    pub failed_tasks: Vec<Task>,
    /// Every container.
    pub containers: Vec<Container>,
    /// Every agent.
    pub agents: Vec<Agent>,
    /// Every node.
    pub nodes: Vec<Node>,
    /// Every cached registry check, one per reference and platform.
    pub image_checks: Vec<ImageCheck>,
    /// The recent refresh runs that need looking at: failed, partial or timed out, newest first.
    pub refresh_failures: Vec<ImageUpdateHistory>,
    /// When each refresh target last had a refresh land.
    pub last_applied: Vec<LastAppliedRefresh>,
    /// The latest run of each maintenance job.
    pub job_runs: Vec<OpsRun>,
    /// Each agent's most recent host reading.
    pub telemetry: Vec<AgentTelemetry>,
}

/// The judgement applied to the snapshot (`Options`): the instant it is evaluated at and the
/// thresholds past which a measurement is a problem.
#[derive(Debug, Clone, Default)]
pub struct Options {
    /// The evaluation instant, supplied so the windows are testable without real time passing.
    pub now: Timestamp,
    /// The controller-wide image policy defaults, to derive a refresh target's state as the
    /// workload surfaces do.
    pub defaults: Defaults,
    /// `telemetry.disk.warn_used_percent`.
    pub disk_warn_percent: i64,
    /// `telemetry.disk.critical_used_percent`.
    pub disk_critical_percent: i64,
    /// `telemetry.disk.stale_after`: an older reading raises nothing.
    pub disk_stale_after: SignedDuration,
    /// `telemetry.container.restart_recent_window`.
    pub restart_window: SignedDuration,
}

/// The current problems, most severe first (`Project`).
#[must_use]
pub fn project(snapshot: &Snapshot, options: &Options) -> Vec<Problem> {
    let (refresh_failures, accounted) = refresh::problems(snapshot, options);
    let mut found = Vec::with_capacity(snapshot.services.len() + snapshot.agents.len());
    found.extend(service::problems(snapshot, options));
    found.extend(container::problems(snapshot, options));
    found.extend(agent::problems(snapshot));
    found.extend(refresh_failures);
    found.extend(registry::problems(snapshot, &accounted));
    found.extend(prune::problems(snapshot));
    found.extend(disk::problems(snapshot, options));
    sort(&mut found);
    found
}

/// Danger before warn, then the kind's rank, the title and the ID (`sortProblems`), so the
/// answer does not depend on which projection ran first.
fn sort(found: &mut [Problem]) {
    found.sort_by(|left, right| {
        (left.severity != Severity::Danger)
            .cmp(&(right.severity != Severity::Danger))
            .then(left.kind.cmp(&right.kind))
            .then_with(|| left.title.cmp(&right.title))
            .then_with(|| left.id.cmp(&right.id))
    });
}

/// `problemID`.
fn problem_id(kind: Kind, target_type: &str, target_id: &str) -> String {
    format!("{}:{target_type}:{target_id}", kind.as_str())
}

/// A stored RFC 3339 stamp (`parseTime`): absent, blank or unparseable is `None`, never the zero
/// time, which would compare older than every window and pass or fail a recency test by accident.
fn parse_time(value: Option<&str>) -> Option<Timestamp> {
    let value = value?;
    if value.trim().is_empty() {
        return None;
    }
    stamp::parse(value).ok()
}

/// A stored stamp re-written in UTC (`nullStringTime`); empty when it does not parse.
fn null_string_time(value: Option<&str>) -> String {
    parse_time(value).map(stamp::rfc3339).unwrap_or_default()
}

/// Unix seconds as Go's `time.Unix(s, 0).UTC().Format(time.RFC3339)`. A second outside jiff's
/// range is empty, where Go prints a year past 9999.
fn unix_rfc3339(seconds: i64) -> String {
    Timestamp::from_second(seconds)
        .map(stamp::rfc3339)
        .unwrap_or_default()
}
