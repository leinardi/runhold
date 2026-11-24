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

//! `GET /api/problems` (`internal/api/problems`): the controller's answer to "what should I
//! look at now", read by the Dashboard's Current Problems and the sidebar's attention badge.
//!
//! The handler only gathers and encodes; every rule about what counts as a problem, and when one
//! stops being one, lives in [`crate::problems`].

#[cfg(test)]
mod tests;

use std::sync::Arc;

use clock::Clock;
use jiff::SignedDuration;
use runhold_protocol::labels::Defaults;
use serde::Serialize;
use sqlx::SqlitePool;

use super::common::{self, Response};
use crate::config::Telemetry;
use crate::db::repo::{
    agent_telemetry, agents, containers, image_checks, image_update_history, nodes, ops_history,
    services, tasks,
};
use crate::problems::{self, Options, Problem, Snapshot};

/// How far back the projection reads refresh runs (`refreshHistoryLimit`). Generous, because the
/// feed deduplicates by target and drops what is resolved: a limit tight enough to truncate
/// would silently drop whichever targets failed longest ago.
const REFRESH_HISTORY_LIMIT: i64 = 200;

/// The configured judgements applied to agent-reported host readings (`Thresholds`).
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct Thresholds {
    /// `telemetry.disk.warn_used_percent`.
    pub disk_warn_percent: i64,
    /// `telemetry.disk.critical_used_percent`.
    pub disk_critical_percent: i64,
    /// `telemetry.disk.stale_after`.
    pub disk_stale_after: SignedDuration,
    /// `telemetry.container.restart_recent_window`.
    pub restart_window: SignedDuration,
}

impl From<&Telemetry> for Thresholds {
    fn from(telemetry: &Telemetry) -> Self {
        Self {
            disk_warn_percent: telemetry.disk.warn_used_percent,
            disk_critical_percent: telemetry.disk.critical_used_percent,
            disk_stale_after: telemetry.disk.stale_after,
            restart_window: telemetry.container.restart_recent_window,
        }
    }
}

/// One problem (`problemJSON`).
#[derive(Debug, Serialize)]
#[serde(rename_all = "camelCase")]
struct ProblemJson<'row> {
    id: &'row str,
    kind: &'static str,
    severity: &'static str,
    title: &'row str,
    detail: &'row str,
    target_type: &'row str,
    target_id: &'row str,
    #[serde(skip_serializing_if = "str::is_empty")]
    node_id: &'row str,
    #[serde(skip_serializing_if = "str::is_empty")]
    since: &'row str,
}

/// The `/api/problems` handler (`problems.Handler`).
#[derive(Clone)]
pub struct Handler {
    db: SqlitePool,
    defaults: Defaults,
    thresholds: Thresholds,
    /// One request evaluates every window against one instant read from it.
    clock: Arc<dyn Clock>,
}

impl std::fmt::Debug for Handler {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        formatter
            .debug_struct("Handler")
            .field("thresholds", &self.thresholds)
            .finish_non_exhaustive()
    }
}

impl Handler {
    /// The handler over `db` (`New`).
    #[must_use]
    pub fn new(
        db: SqlitePool,
        defaults: Defaults,
        thresholds: Thresholds,
        clock: Arc<dyn Clock>,
    ) -> Self {
        Self {
            db,
            defaults,
            thresholds,
            clock,
        }
    }

    /// `GET /api/problems` (`List`): the list envelope, most severe first.
    pub async fn list(&self) -> Response {
        let snapshot = match self.read_snapshot().await {
            Ok(snapshot) => snapshot,
            Err(error) => return common::internal("read problems snapshot", &error),
        };
        let found = problems::project(
            &snapshot,
            &Options {
                now: self.clock.now(),
                defaults: self.defaults.clone(),
                disk_warn_percent: self.thresholds.disk_warn_percent,
                disk_critical_percent: self.thresholds.disk_critical_percent,
                disk_stale_after: self.thresholds.disk_stale_after,
                restart_window: self.thresholds.restart_window,
            },
        );
        let items: Vec<ProblemJson<'_>> = found.iter().map(problem_json).collect();
        let total = items.len();
        common::list("encode problems", items, total)
    }

    /// Everything the projection reads, in one read transaction (`readSnapshot`). The
    /// projection cross-references ten tables, and reading them apart would let an inventory
    /// cycle land between two reads, so it would reason about a state that never held. Each load
    /// is fatal: a feed that dropped the half it could not read would report fewer problems than
    /// there are, the one failure a needs-attention surface must not have.
    async fn read_snapshot(&self) -> Result<Snapshot, SnapshotError> {
        let mut tx = self
            .db
            .begin()
            .await
            .map_err(|error| SnapshotError::new("begin problems read transaction", error))?;
        let snapshot = Snapshot {
            services: services::list_services(&mut *tx)
                .await
                .map_err(|error| SnapshotError::new("list services", error))?,
            failed_tasks: tasks::list_failed_tasks(&mut *tx)
                .await
                .map_err(|error| SnapshotError::new("list failed tasks", error))?,
            containers: containers::list_containers(&mut *tx, containers::ListFilter::All)
                .await
                .map_err(|error| SnapshotError::new("list containers", error))?,
            agents: agents::list_agents(&mut *tx)
                .await
                .map_err(|error| SnapshotError::new("list agents", error))?,
            nodes: nodes::list_nodes(&mut *tx)
                .await
                .map_err(|error| SnapshotError::new("list nodes", error))?,
            image_checks: image_checks::list_image_checks(&mut *tx)
                .await
                .map_err(|error| SnapshotError::new("list image checks", error))?,
            refresh_failures: image_update_history::list_recent_failed_image_update_runs(
                &mut *tx,
                REFRESH_HISTORY_LIMIT,
            )
            .await
            .map_err(|error| SnapshotError::new("list recent failed refresh runs", error))?,
            last_applied: image_update_history::latest_applied_image_update_run_per_target(
                &mut *tx,
            )
            .await
            .map_err(|error| SnapshotError::new("list latest applied refresh runs", error))?,
            job_runs: ops_history::latest_ops_run_per_job(&mut *tx)
                .await
                .map_err(|error| SnapshotError::new("list latest job runs", error))?,
            telemetry: agent_telemetry::list_agent_telemetry(&mut *tx)
                .await
                .map_err(|error| SnapshotError::new("list agent telemetry", error))?,
        };
        Ok(snapshot)
    }
}

/// A snapshot read that failed, named after the read as Go's wrap names it.
#[derive(Debug, thiserror::Error)]
#[error("{step}: {source}")]
struct SnapshotError {
    step: &'static str,
    source: Box<dyn std::error::Error + Send + Sync>,
}

impl SnapshotError {
    fn new(step: &'static str, source: impl std::error::Error + Send + Sync + 'static) -> Self {
        Self {
            step,
            source: Box::new(source),
        }
    }
}

/// `toJSON`.
fn problem_json(problem: &Problem) -> ProblemJson<'_> {
    ProblemJson {
        id: &problem.id,
        kind: problem.kind.as_str(),
        severity: problem.severity.as_str(),
        title: &problem.title,
        detail: &problem.detail,
        target_type: &problem.target_type,
        target_id: &problem.target_id,
        node_id: &problem.node_id,
        since: &problem.since,
    }
}
