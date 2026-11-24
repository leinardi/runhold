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
//! `GET /api/controller/status` (`internal/api/controllerstatus`): what the controller itself can
//! say about its own health, for the browser's connection model (D7).
//!
//! The endpoint answers 200 whenever the HTTP layer can run at all, and reports every dependency
//! failure inside the body. That is the whole contract: the client reads a failed request as
//! "controller unreachable" and a 200 carrying `db.ok=false` as "degraded", so turning a broken
//! database into a 5xx would tell an operator the controller is gone when it is answering.

use std::collections::BTreeMap;
use std::sync::Arc;
use std::time::Duration;

use clock::Clock;
use futures_util::future::BoxFuture;
use http::StatusCode;
use jiff::Timestamp;
use runhold_protocol::go_json::GoTime;
use serde::Serialize;
use sqlx::{Connection as _, SqlitePool};
use tokio::time::Instant;

use crate::api::common::{self, Response};
use crate::api::stream::HEARTBEAT_INTERVAL;
use crate::audit::Auditor;
use crate::db::repo::agents;
use crate::db::repo::ops_history::{self, OpsRun, OpsRunError};
use crate::http::meta::SinkJson;
use crate::maintenance::model::JobType;

#[cfg(test)]
mod tests;

/// Bounds each dependency lookup separately (`probeTimeout`).
///
/// Separately, because this endpoint is a diagnostic: one wedged query must still leave the others
/// able to answer, and the whole response has to arrive well inside the client's poll interval. A
/// section that misses its budget is reported as `timeout` rather than waited for.
pub const PROBE_TIMEOUT: Duration = Duration::from_secs(2);

/// Why a dependency lookup failed. Only its [`class`](ProbeError::class) leaves the controller.
#[derive(Debug, thiserror::Error)]
pub enum ProbeError {
    /// The lookup missed [`PROBE_TIMEOUT`].
    #[error("probe timed out")]
    TimedOut,
    /// What SQLite answered.
    #[error(transparent)]
    Db(#[from] sqlx::Error),
    /// A run that could not be read.
    #[error(transparent)]
    Run(#[from] OpsRunError),
}

impl ProbeError {
    /// The failure reduced to something safe to hand a browser (`errorClass`): a timeout means
    /// the database is slow or wedged, anything else that the query itself failed. A driver
    /// message can carry a file path, so it never leaves.
    #[must_use]
    pub const fn class(&self) -> &'static str {
        match self {
            Self::TimedOut
            | Self::Db(sqlx::Error::PoolTimedOut)
            | Self::Run(OpsRunError::Db(sqlx::Error::PoolTimedOut)) => "timeout",
            Self::Db(_) | Self::Run(_) => "query_failed",
        }
    }
}

/// What the status reads from the database (Go's `Pinger` and `Queries`): every method counts
/// rather than lists, so a status probe never pulls the whole agent inventory.
pub trait Source: Send + Sync {
    /// Whether a connection answers (`PingContext`).
    fn ping(&self) -> BoxFuture<'_, Result<(), ProbeError>>;
    /// The live agents per status, revoked ones excluded (`CountAgentsByStatus`).
    fn count_agents_by_status(&self) -> BoxFuture<'_, Result<BTreeMap<String, i64>, ProbeError>>;
    /// The revoked agents (`CountRevokedAgents`).
    fn count_revoked_agents(&self) -> BoxFuture<'_, Result<i64, ProbeError>>;
    /// The latest run of `job_type`, `None` when none has run (`LatestOpsRunByJobType`).
    fn latest_run<'call>(
        &'call self,
        job_type: &'call str,
    ) -> BoxFuture<'call, Result<Option<OpsRun>, ProbeError>>;
}

impl Source for SqlitePool {
    fn ping(&self) -> BoxFuture<'_, Result<(), ProbeError>> {
        Box::pin(async move {
            let mut connection = self.acquire().await?;
            connection.ping().await?;
            Ok(())
        })
    }

    fn count_agents_by_status(&self) -> BoxFuture<'_, Result<BTreeMap<String, i64>, ProbeError>> {
        Box::pin(async move { Ok(agents::count_agents_by_status(self).await?) })
    }

    fn count_revoked_agents(&self) -> BoxFuture<'_, Result<i64, ProbeError>> {
        Box::pin(async move { Ok(agents::count_revoked_agents(self).await?) })
    }

    fn latest_run<'call>(
        &'call self,
        job_type: &'call str,
    ) -> BoxFuture<'call, Result<Option<OpsRun>, ProbeError>> {
        Box::pin(async move { Ok(ops_history::latest_ops_run_by_job_type(self, job_type).await?) })
    }
}

/// Whether the database answered, and how quickly (`dbJSON`).
#[derive(Debug, Serialize)]
#[serde(rename_all = "camelCase")]
struct DbJson {
    ok: bool,
    #[serde(skip_serializing_if = "Option::is_none")]
    latency_ms: Option<f64>,
    /// A class, never a driver message.
    #[serde(skip_serializing_if = "str::is_empty")]
    error: &'static str,
}

/// The fleet in five numbers (`agentsJSON`). Revoked agents are counted on their own and in
/// nothing else, `total` included.
#[derive(Debug, Default, Serialize)]
struct AgentsJson {
    total: i64,
    online: i64,
    degraded: i64,
    offline: i64,
    revoked: i64,
}

/// The most recent image scan, whatever its outcome (`lastScanJSON`).
#[derive(Debug, Serialize)]
#[serde(rename_all = "camelCase")]
struct LastScanJson {
    run_id: String,
    status: String,
    #[serde(skip_serializing_if = "Option::is_none")]
    finished_at: Option<GoTime>,
}

/// How often the browser should expect a heartbeat (`streamJSON`).
#[derive(Debug, Serialize)]
#[serde(rename_all = "camelCase")]
struct StreamJson {
    heartbeat_interval_seconds: u64,
}

/// The answer (`statusJSON`).
#[derive(Debug, Serialize)]
#[serde(rename_all = "camelCase")]
struct StatusJson<'sinks> {
    version: &'static str,
    /// The agent build this controller expects: its own.
    target_agent_version: &'static str,
    started_at: GoTime,
    uptime_seconds: i64,
    db: DbJson,
    agents: Option<AgentsJson>,
    last_scan: Option<LastScanJson>,
    audit_sinks: Vec<SinkJson<'sinks>>,
    stream: StreamJson,
}

/// `GET /api/controller/status`.
#[derive(Clone)]
pub struct Handler {
    source: Arc<dyn Source>,
    auditor: Auditor,
    started_at: Timestamp,
    version: &'static str,
    clock: Arc<dyn Clock>,
}

impl std::fmt::Debug for Handler {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        formatter
            .debug_struct("Handler")
            .field("started_at", &self.started_at)
            .field("version", &self.version)
            .finish_non_exhaustive()
    }
}

impl Handler {
    /// The status over `source`, reporting `auditor`'s sinks (the same ones `/readyz` reads) and
    /// an uptime counted from `started_at`, the moment the controller became able to serve.
    #[must_use]
    pub fn new(
        source: Arc<dyn Source>,
        auditor: Auditor,
        started_at: Timestamp,
        clock: Arc<dyn Clock>,
    ) -> Self {
        Self {
            source,
            auditor,
            started_at,
            version: runhold_protocol::buildinfo::version(),
            clock,
        }
    }

    /// Serves `GET /api/controller/status` (`Status`). It never fails: every section is
    /// optional, and the answer says which ones could not be established.
    pub async fn status(&self) -> Response {
        let now = self.clock.now();
        let statuses = self.auditor.sink_status();
        let mut db = self.ping().await;
        let agents = self.agent_counts().await;
        let last_scan = self.last_scan().await;
        // A section that could not be read is a database that is not fully answering, whatever
        // the ping said: a ping proves a connection, not that queries complete.
        let failure = agents.as_ref().err().or_else(|| last_scan.as_ref().err());
        if let Some(failure) = failure {
            db.ok = false;
            if db.error.is_empty() {
                db.error = failure.class();
            }
        }
        let body = StatusJson {
            version: self.version,
            target_agent_version: self.version,
            started_at: GoTime::utc(self.started_at),
            uptime_seconds: uptime_seconds(now, self.started_at),
            db,
            agents: agents.ok(),
            last_scan: last_scan.ok().flatten(),
            audit_sinks: statuses.iter().map(SinkJson::utc).collect(),
            stream: StreamJson {
                heartbeat_interval_seconds: HEARTBEAT_INTERVAL.as_secs(),
            },
        };
        common::json_status(StatusCode::OK, "encode controller status", &body)
    }

    /// The round trip of a ping, not only whether it returned: a database that answers in two
    /// seconds is a different problem from one that does not answer.
    async fn ping(&self) -> DbJson {
        let start = Instant::now();
        match bounded(self.source.ping()).await {
            Ok(()) => {
                let micros = start.elapsed().as_micros();
                #[expect(
                    clippy::cast_precision_loss,
                    reason = "Go's float64(Microseconds()) / 1000: a round trip far below 2^52 µs"
                )]
                let latency = micros as f64 / 1000.0;
                DbJson {
                    ok: true,
                    latency_ms: Some(latency),
                    error: "",
                }
            }
            Err(error) => DbJson {
                ok: false,
                latency_ms: None,
                error: error.class(),
            },
        }
    }

    /// Both counts within one budget: a summary that reported a live fleet next to a stale
    /// revoked number would be worse than no summary at all.
    async fn agent_counts(&self) -> Result<AgentsJson, ProbeError> {
        bounded(async {
            let counts = self.source.count_agents_by_status().await?;
            let revoked = self.source.count_revoked_agents().await?;
            let count = |status: &str| counts.get(status).copied().unwrap_or_default();
            Ok(AgentsJson {
                // Summed over what the database reports rather than over the three named states,
                // so a status this build does not know about still counts as enrolled.
                total: counts.values().sum(),
                online: count("online"),
                degraded: count("degraded"),
                offline: count("offline"),
                revoked,
            })
        })
        .await
    }

    /// The most recent scan run. Never having scanned is an answer, not a failure.
    async fn last_scan(&self) -> Result<Option<LastScanJson>, ProbeError> {
        let run = bounded(self.source.latest_run(JobType::Scan.as_str())).await?;
        Ok(run.map(|run| LastScanJson {
            run_id: run.run_id,
            status: run.status,
            finished_at: run.ended_at.map(GoTime::utc),
        }))
    }
}

/// `lookup` within [`PROBE_TIMEOUT`].
async fn bounded<T>(lookup: impl Future<Output = Result<T, ProbeError>>) -> Result<T, ProbeError> {
    tokio::time::timeout(PROBE_TIMEOUT, lookup)
        .await
        .unwrap_or(Err(ProbeError::TimedOut))
}

/// Whole seconds from `started_at` to `now`, truncated toward zero as Go's
/// `int64(d.Seconds())`.
fn uptime_seconds(now: Timestamp, started_at: Timestamp) -> i64 {
    now.duration_since(started_at).as_secs()
}
