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
//! `internal/api/controllerstatus`'s handler tests, over a fake database: every section, and
//! each way a dependency failure is reported inside a 200.

use std::collections::BTreeMap;
use std::sync::{Arc, Mutex};
use std::time::Duration;

use futures_util::future::BoxFuture;
use jiff::{SignedDuration, Timestamp};
use serde_json::Value;

use super::*;
use crate::audit::sink::{Sink, WebhookSink};
use crate::audit::{Auditor, SinkAuditor};
use crate::db::repo::ops_history::OpsRun;
use crate::db::testing::memory;
use crate::hub::testing::test_clock;

/// What a fake lookup answers.
#[derive(Debug, Clone)]
enum Answer<T> {
    Value(T),
    /// A driver error carrying `text`.
    Failure(&'static str),
    /// Never answers, so the probe's budget runs out.
    Hang,
}

impl<T: Clone + Send + 'static> Answer<T> {
    fn future(&self) -> BoxFuture<'static, Result<T, ProbeError>> {
        let answer = self.clone();
        Box::pin(async move {
            match answer {
                Self::Value(value) => Ok(value),
                Self::Failure(text) => Err(ProbeError::Db(sqlx::Error::Protocol(text.to_owned()))),
                Self::Hang => std::future::pending().await,
            }
        })
    }
}

/// Go's `fakePinger` and `fakeQueries`, recording the job type the scan lookup asked for.
#[derive(Debug)]
struct FakeSource {
    ping: Answer<()>,
    counts: Answer<BTreeMap<String, i64>>,
    revoked: Answer<i64>,
    run: Answer<Option<OpsRun>>,
    asked: Mutex<Vec<String>>,
}

impl FakeSource {
    fn healthy() -> Self {
        Self {
            ping: Answer::Value(()),
            counts: Answer::Value(BTreeMap::new()),
            revoked: Answer::Value(0),
            run: Answer::Value(None),
            asked: Mutex::new(Vec::new()),
        }
    }
}

impl Source for FakeSource {
    fn ping(&self) -> BoxFuture<'_, Result<(), ProbeError>> {
        self.ping.future()
    }

    fn count_agents_by_status(&self) -> BoxFuture<'_, Result<BTreeMap<String, i64>, ProbeError>> {
        self.counts.future()
    }

    fn count_revoked_agents(&self) -> BoxFuture<'_, Result<i64, ProbeError>> {
        self.revoked.future()
    }

    fn latest_run<'call>(
        &'call self,
        job_type: &'call str,
    ) -> BoxFuture<'call, Result<Option<OpsRun>, ProbeError>> {
        self.asked
            .lock()
            .expect("lock poisoned")
            .push(job_type.to_owned());
        self.run.future()
    }
}

fn scan_run(ended_at: Timestamp) -> OpsRun {
    OpsRun {
        id: 1,
        run_id: "run-1".to_owned(),
        job_name: "image-scan".to_owned(),
        job_type: "scan".to_owned(),
        trigger: "schedule".to_owned(),
        actor: "scheduler".to_owned(),
        status: "ok".to_owned(),
        dry_run: false,
        started_at: ended_at - SignedDuration::from_mins(1),
        ended_at: Some(ended_at),
        summary_json: None,
        detail_json: None,
        resumed_from: None,
    }
}

/// An auditor without sinks over a pool never opened: the status reads only its sinks, and a
/// paused clock would time an opening pool out.
fn plain_auditor() -> Auditor {
    let lazy = sqlx::sqlite::SqlitePoolOptions::new()
        .connect_lazy("sqlite::memory:")
        .expect("a lazy pool");
    Auditor::new(lazy, None, None)
}

/// The handler over `source` and `auditor`, started `ago` before the test clock's now.
fn handler(source: FakeSource, auditor: Auditor, ago: SignedDuration) -> Handler {
    let clock = test_clock();
    let started = clock.now() - ago;
    Handler::new(Arc::new(source), auditor, started, clock)
}

/// What a client reads: the status and the decoded body.
async fn serve(handler: &Handler) -> (StatusCode, Value) {
    use http_body_util::BodyExt as _;
    let response = handler.status().await;
    let status = response.status();
    let bytes = response
        .into_body()
        .collect()
        .await
        .expect("a body")
        .to_bytes();
    assert_eq!(
        bytes.last(),
        Some(&b'\n'),
        "Go's encoder ends with a newline"
    );
    (status, serde_json::from_slice(&bytes).expect("a JSON body"))
}

/// Go: `TestStatus_ReportsEverySection`: the client reads one response and knows the build, the
/// uptime, the fleet, the last scan and how often to expect a heartbeat.
#[tokio::test]
async fn status_reports_every_section() {
    let finished = test_clock().now() - SignedDuration::from_mins(2);
    let source = FakeSource {
        counts: Answer::Value(BTreeMap::from([
            ("online".to_owned(), 2),
            ("degraded".to_owned(), 1),
            ("offline".to_owned(), 3),
        ])),
        revoked: Answer::Value(4),
        run: Answer::Value(Some(scan_run(finished))),
        ..FakeSource::healthy()
    };
    let sinks = SinkAuditor::new(
        vec![
            Arc::new(WebhookSink::new("http://127.0.0.1:9/idle", None).expect("a sink"))
                as Arc<dyn Sink>,
        ],
        &test_clock(),
    );
    let auditor = Auditor::new(memory().await, None, Some(sinks));
    let clock = test_clock();
    let started = clock.now() - SignedDuration::from_secs(90);
    let handler = Handler::new(Arc::new(source), auditor, started, clock);

    let (status, body) = serve(&handler).await;

    assert_eq!(status, StatusCode::OK);
    assert_eq!(body["version"], runhold_protocol::buildinfo::version());
    assert!(!body["version"].as_str().expect("a version").is_empty());
    // The agent build the controller expects is its own: the two are released together.
    assert_eq!(body["version"], body["targetAgentVersion"]);
    assert!(
        body["uptimeSeconds"].as_i64().expect("an uptime") >= 90,
        "{body}"
    );
    assert_eq!(body["startedAt"], GoTime::utc(started).rfc3339_nano());

    assert_eq!(body["db"]["ok"], true);
    assert!(body["db"]["latencyMs"].is_number(), "{body}");
    assert!(body["db"].get("error").is_none(), "{body}");

    assert_eq!(
        body["agents"],
        serde_json::json!({
            // Total counts every live agent, revoked excluded.
            "total": 6, "online": 2, "degraded": 1, "offline": 3,
            // Revoked agents are reported on their own, outside the fleet's total.
            "revoked": 4,
        })
    );

    assert_eq!(
        body["lastScan"],
        serde_json::json!({
            "runId": "run-1",
            "status": "ok",
            "finishedAt": GoTime::utc(finished).rfc3339_nano(),
        })
    );

    assert_eq!(
        body["auditSinks"],
        serde_json::json!([{
            "type": "webhook",
            "target": "http://127.0.0.1:9/idle",
            "healthy": true,
        }])
    );

    // The client decides "overdue" from the server's own interval.
    assert_eq!(body["stream"]["heartbeatIntervalSeconds"], 15);
}

/// Go: `TestStatus_BrokenDatabaseIsStillA200`: a client maps a failed request to "controller
/// unreachable", so a broken database is reported inside a 200.
#[tokio::test]
async fn status_broken_database_is_still_a_200() {
    let source = FakeSource {
        ping: Answer::Failure("database is down"),
        counts: Answer::Failure("database is down"),
        run: Answer::Failure("database is down"),
        ..FakeSource::healthy()
    };
    let handler = handler(source, plain_auditor(), SignedDuration::from_mins(1));

    let (status, body) = serve(&handler).await;

    assert_eq!(status, StatusCode::OK);
    assert_eq!(
        body["db"],
        serde_json::json!({ "ok": false, "error": "query_failed" })
    );
    assert!(
        body["agents"].is_null(),
        "zeros would claim an empty fleet nobody counted"
    );
    assert!(body["lastScan"].is_null(), "{body}");
    assert!(
        !body["version"].as_str().expect("a version").is_empty(),
        "the process still knows what it is"
    );
    assert_eq!(body["stream"]["heartbeatIntervalSeconds"], 15);
    assert_eq!(
        body["auditSinks"],
        serde_json::json!([]),
        "the array is always written"
    );
}

/// Go: `TestStatus_AQueryFailureAloneMarksTheDatabase`: a ping proves a connection, not that
/// queries complete, so lookups that miss their budget mark the database `timeout`.
#[tokio::test(start_paused = true)]
async fn status_a_query_failure_alone_marks_the_database() {
    let source = FakeSource {
        counts: Answer::Hang,
        run: Answer::Hang,
        ..FakeSource::healthy()
    };
    let handler = handler(source, plain_auditor(), SignedDuration::ZERO);

    let (status, body) = serve(&handler).await;

    assert_eq!(status, StatusCode::OK);
    assert_eq!(body["db"]["ok"], false);
    assert_eq!(body["db"]["error"], "timeout");
    assert!(body["agents"].is_null(), "{body}");
}

/// Go: `TestStatus_NeverHavingScannedIsNotAFailure`: a fresh controller has no scan to report,
/// which says nothing about the database; the scan lookup asks for the `scan` job type.
#[tokio::test]
async fn status_never_having_scanned_is_not_a_failure() {
    let source = Arc::new(FakeSource::healthy());
    let clock = test_clock();
    let handler = Handler::new(
        Arc::clone(&source) as Arc<dyn Source>,
        plain_auditor(),
        clock.now(),
        clock,
    );

    let (status, body) = serve(&handler).await;

    assert_eq!(status, StatusCode::OK);
    assert_eq!(body["db"]["ok"], true);
    assert!(body["db"].get("error").is_none(), "{body}");
    assert!(body["lastScan"].is_null(), "{body}");
    // An empty fleet is an answer: the count succeeded.
    assert_eq!(body["agents"]["total"], 0);
    assert_eq!(*source.asked.lock().expect("lock poisoned"), ["scan"]);
}

/// Go: `TestStatus_ErrorIsAClassNotADriverMessage`: any viewer can read this endpoint, and a
/// driver error can carry a database path.
#[tokio::test]
async fn status_error_is_a_class_not_a_driver_message() {
    let source = FakeSource {
        ping: Answer::Failure("unable to open database file: /var/lib/runhold/runhold.db"),
        ..FakeSource::healthy()
    };
    let handler = handler(source, plain_auditor(), SignedDuration::ZERO);

    let (status, body) = serve(&handler).await;

    assert_eq!(status, StatusCode::OK);
    assert_eq!(body["db"]["error"], "query_failed");
    assert!(!body.to_string().contains("runhold.db"), "{body}");
}

/// Go: `TestStatus_RevokedCountFailureIsNotHalfAnAnswer`: the two counts are one fact, so a
/// failure of either leaves the whole section null and marks the database.
#[tokio::test]
async fn status_revoked_count_failure_is_not_half_an_answer() {
    let source = FakeSource {
        counts: Answer::Value(BTreeMap::from([("online".to_owned(), 1)])),
        revoked: Answer::Failure("database is down"),
        ..FakeSource::healthy()
    };
    let handler = handler(source, plain_auditor(), SignedDuration::ZERO);

    let (status, body) = serve(&handler).await;

    assert_eq!(status, StatusCode::OK);
    assert!(body["agents"].is_null(), "{body}");
    assert_eq!(body["db"]["ok"], false);
    assert_eq!(body["db"]["error"], "query_failed");
}

/// A status this build does not know still counts in the total.
#[tokio::test]
async fn an_unknown_status_counts_in_the_total() {
    let source = FakeSource {
        counts: Answer::Value(BTreeMap::from([
            ("online".to_owned(), 1),
            ("draining".to_owned(), 2),
        ])),
        ..FakeSource::healthy()
    };
    let handler = handler(source, plain_auditor(), SignedDuration::ZERO);
    let (_, body) = serve(&handler).await;
    assert_eq!(body["agents"]["total"], 3);
    assert_eq!(body["agents"]["online"], 1);
    assert_eq!(body["agents"]["offline"], 0);
}

/// A ping that misses its budget is a `timeout` on its own, and the sections that did answer
/// are still reported.
#[tokio::test(start_paused = true)]
async fn a_wedged_ping_is_a_timeout() {
    let source = FakeSource {
        ping: Answer::Hang,
        ..FakeSource::healthy()
    };
    let handler = handler(source, plain_auditor(), SignedDuration::ZERO);
    let started = tokio::time::Instant::now();
    let (_, body) = serve(&handler).await;
    assert_eq!(
        body["db"],
        serde_json::json!({ "ok": false, "error": "timeout" })
    );
    assert_eq!(body["agents"]["total"], 0);
    assert_eq!(
        started.elapsed(),
        Duration::from_secs(2),
        "one probe budget"
    );
}

/// Uptime truncates toward zero, as Go's `int64(d.Seconds())`.
#[test]
fn uptime_truncates_to_whole_seconds() {
    let started: Timestamp = "2026-11-18T10:00:00Z".parse().expect("a timestamp");
    assert_eq!(
        uptime_seconds(started + SignedDuration::from_millis(1_999), started),
        1
    );
    assert_eq!(uptime_seconds(started, started), 0);
}

/// Over the real database: the seeded agents and scan, and the class of a closed pool.
#[tokio::test]
async fn the_database_source_reads_the_counts_and_the_scan() {
    let db = memory().await;
    crate::api::testing::seed(
        &db,
        &[
            r"INSERT INTO agents (agent_id, token_hash, hostname, os, arch, engine_version,
               swarm_role, status, enrolled_at, revoked_at) VALUES
             ('a1', 'h', 'one', 'linux', 'amd64', '27.0.0', 'none', 'online',
              '2026-11-18T09:00:00Z', NULL),
             ('a2', 'h', 'two', 'linux', 'amd64', '27.0.0', 'none', 'offline',
              '2026-11-18T09:00:00Z', '2026-11-18T09:30:00Z')",
            r"INSERT INTO ops_history (run_id, job_name, job_type, trigger, actor, status, dry_run,
               started_at, ended_at) VALUES
             ('scan-1', 'image-scan', 'scan', 'schedule', 'scheduler', 'completed', 0,
              '2026-11-18T09:00:00Z', '2026-11-18T09:01:00.5+02:00')",
        ],
    )
    .await;
    let clock = test_clock();
    let handler = Handler::new(Arc::new(db.clone()), plain_auditor(), clock.now(), clock);
    let (_, body) = serve(&handler).await;
    assert_eq!(body["db"]["ok"], true, "{body}");
    assert_eq!(
        body["agents"],
        serde_json::json!({ "total": 1, "online": 1, "degraded": 0, "offline": 0, "revoked": 1 })
    );
    assert_eq!(
        body["lastScan"],
        serde_json::json!({
            "runId": "scan-1",
            "status": "completed",
            "finishedAt": "2026-11-18T07:01:00.5Z",
        })
    );

    db.close().await;
    let (status, body) = serve(&handler).await;
    assert_eq!(status, StatusCode::OK);
    // Go's closed *sql.DB answers "sql: database is closed", which is no ErrConnDone.
    assert_eq!(
        body["db"],
        serde_json::json!({ "ok": false, "error": "query_failed" })
    );
}
