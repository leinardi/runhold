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

//! The acknowledgement (`internal/api/quarantines/acknowledge_test.go`), and its audit coverage
//! row (`internal/server/audit_coverage_test.go`'s `verifyQuarantineAcknowledgeAudit`).

use std::sync::{Arc, Mutex};

use http::StatusCode;
use sqlx::SqlitePool;

use super::{ACTION_QUARANTINE_ACKNOWLEDGE, Handler};
use crate::api::testing::read;
use crate::audit::{AuditPublisher, Event};
use crate::db::testing::memory;
use crate::dispatcher::Tracker;
use crate::hub::testing::test_clock;

const TARGET_TYPE: &str = "service";
const TARGET_ID: &str = "svc-blocked";

/// A publisher that keeps every event announced after a commit (`recordingPublisher`).
#[derive(Debug, Default)]
struct Announced(Mutex<Vec<Event>>);

impl AuditPublisher for Announced {
    fn publish_audit(&self, event: &Event) {
        self.0.lock().expect("the lock").push(event.clone());
    }
}

impl Announced {
    fn count(&self) -> usize {
        self.0.lock().expect("the lock").len()
    }
}

/// The handler over `db`, announcing nowhere.
pub(crate) fn handler(db: &SqlitePool) -> Handler {
    Handler::new(
        db.clone(),
        Arc::new(Announced::default()),
        Tracker::new(),
        test_clock(),
    )
}

/// One acknowledgement test's world (`ackFixture`): a database carrying one quarantine, the
/// handler over it and what it announced.
struct Fixture {
    db: SqlitePool,
    handler: Handler,
    announced: Arc<Announced>,
}

impl Fixture {
    async fn new() -> Self {
        let db = memory().await;
        sqlx::query(
            "INSERT INTO action_quarantines (target_type, target_id, operation_id, reason, \
             created_at) VALUES (?, ?, 'op-1', 'indeterminate', '2026-11-18T09:00:00Z')",
        )
        .bind(TARGET_TYPE)
        .bind(TARGET_ID)
        .execute(&db)
        .await
        .expect("seed quarantine");
        let announced = Arc::new(Announced::default());
        let handler = Handler::new(
            db.clone(),
            Arc::clone(&announced) as Arc<dyn AuditPublisher>,
            Tracker::new(),
            test_clock(),
        );
        Self {
            db,
            handler,
            announced,
        }
    }

    async fn acknowledge(&self) -> u16 {
        read(self.handler.acknowledge(None, TARGET_TYPE, TARGET_ID).await)
            .await
            .status
    }

    /// Refuses every write of `kind` to `table` (`abortEveryWriteTo`): one half of the
    /// transaction fails while the other could succeed, which is what the rollback is tested on.
    async fn abort_every_write_to(&self, kind: &str, table: &str) {
        sqlx::query(sqlx::AssertSqlSafe(format!(
            "CREATE TRIGGER refuse_{kind}_{table} BEFORE {kind} ON {table} \
             BEGIN SELECT RAISE(ABORT, 'refused'); END"
        )))
        .execute(&self.db)
        .await
        .expect("install the trigger");
    }

    async fn rows(&self, table: &str) -> i64 {
        sqlx::query_scalar(sqlx::AssertSqlSafe(format!("SELECT COUNT(*) FROM {table}")))
            .fetch_one(&self.db)
            .await
            .expect("count rows")
    }
}

/// Go: `TestAcknowledge_ClearsTheBlockAndRecordsItOnce`
#[tokio::test]
async fn acknowledge_clears_the_block_and_records_it_once() {
    let fixture = Fixture::new().await;
    assert_eq!(fixture.acknowledge().await, 204);
    assert_eq!(
        fixture.rows("action_quarantines").await,
        0,
        "the block was not cleared"
    );
    assert_eq!(
        fixture.rows("audit_events").await,
        1,
        "exactly one audit row"
    );
    assert_eq!(fixture.announced.count(), 1, "announced exactly once");
}

/// Go: `TestAcknowledge_AuditFailureKeepsTheBlock`
#[tokio::test]
async fn acknowledge_audit_failure_keeps_the_block() {
    let fixture = Fixture::new().await;
    fixture.abort_every_write_to("INSERT", "audit_events").await;
    assert_eq!(fixture.acknowledge().await, 500);
    assert_eq!(
        fixture.rows("action_quarantines").await,
        1,
        "the delete was not rolled back with the audit row that failed"
    );
    assert_eq!(fixture.announced.count(), 0, "nothing was committed");
}

/// Go: `TestAcknowledge_DeleteFailureWritesNoAuditRow`
#[tokio::test]
async fn acknowledge_delete_failure_writes_no_audit_row() {
    let fixture = Fixture::new().await;
    fixture
        .abort_every_write_to("DELETE", "action_quarantines")
        .await;
    assert_eq!(fixture.acknowledge().await, 500);
    assert_eq!(fixture.rows("audit_events").await, 0, "nothing was cleared");
    assert_eq!(fixture.announced.count(), 0, "nothing was committed");
}

/// Go: `TestAcknowledge_ConcurrentAcknowledgementsYieldOneSuccessAndOne404`
#[tokio::test(flavor = "multi_thread", worker_threads = 2)]
async fn acknowledge_concurrent_acknowledgements_yield_one_success_and_one_404() {
    let fixture = Fixture::new().await;
    let (first, second) = tokio::join!(fixture.acknowledge(), fixture.acknowledge());
    let mut codes = [first, second];
    codes.sort_unstable();
    assert_eq!(
        codes,
        [204, 404],
        "exactly one clears and one finds it gone"
    );
    assert_eq!(
        fixture.rows("audit_events").await,
        1,
        "only one acknowledgement happened"
    );
    assert_eq!(fixture.announced.count(), 1, "announced exactly once");
}

/// Go: `TestMutatingRoutesProduceAuditEvents` (`quarantine acknowledge`): through the router,
/// a quarantine a settled indeterminate outcome left is cleared, and `GET /api/audit` lists the
/// acknowledgement with its cleared reason.
#[tokio::test]
pub(crate) async fn acknowledge_through_the_router_records_the_clearing() {
    use crate::db::repo::action_lifecycle::{self, ActionIntent, ActionQuarantine};
    use crate::db::repo::audit_events::NewAuditEvent;
    use crate::http::auth::Authenticator;
    use crate::http::router::tests::{call, checked};
    use crate::http::router::{App, TableOptions, route_table};

    const QUARANTINED: &str = "ctr-quarantine-fixture";
    let db = memory().await;
    let seeded_at = "2026-11-18T09:00:00Z".parse().expect("a timestamp");
    let intent = ActionIntent {
        operation_id: "op-quarantine-fixture".to_owned(),
        trigger: "manual".to_owned(),
        actor: "admin".to_owned(),
        target_type: "container".to_owned(),
        target_id: QUARANTINED.to_owned(),
        target_name: None,
        node_id: None,
        action: "container.restart".to_owned(),
        prev_state: None,
        run_id: None,
        started_at: seeded_at,
        params: None,
    };
    action_lifecycle::acquire_action_intent(&db, &intent)
        .await
        .expect("the intent");
    let claimed = action_lifecycle::settle_action(
        &db,
        &NewAuditEvent {
            operation_id: "op-quarantine-fixture",
            run_id: None,
            trigger: "manual",
            actor: "admin",
            target_type: "container",
            target_id: QUARANTINED,
            target_name: None,
            node_id: None,
            action: "container.restart",
            prev_state: None,
            result: "indeterminate",
            error_details: None,
            started_at: seeded_at,
            ended_at: None,
            outcome: None,
        },
        Some(&ActionQuarantine {
            target_type: "container".to_owned(),
            target_id: QUARANTINED.to_owned(),
            operation_id: "op-quarantine-fixture".to_owned(),
            reason: "indeterminate_outcome".to_owned(),
            created_at: seeded_at,
        }),
        crate::db::repo::ops_workset::RolloutSettled::None,
    )
    .await
    .expect("the settle");
    assert!(claimed, "the seeded settle claims its intent");
    let router = checked(App::new(
        route_table(&TableOptions::default()),
        Authenticator::None,
        crate::api::Services::for_tests(db.clone(), crate::http::body::DEADLINE),
    ));
    let answer = call(
        &router,
        "POST",
        &format!("/api/quarantines/container/{QUARANTINED}/acknowledge"),
    )
    .await;
    assert_eq!(answer.status, StatusCode::NO_CONTENT, "{answer:?}");
    let left = action_lifecycle::get_action_quarantine(&db, "container", QUARANTINED)
        .await
        .expect("a query");
    assert!(left.is_none(), "the acknowledgement must clear the block");
    let audit = call(
        &router,
        "GET",
        &format!("/api/audit?target_id={QUARANTINED}&action={ACTION_QUARANTINE_ACKNOWLEDGE}"),
    )
    .await;
    let body: serde_json::Value = serde_json::from_str(&audit.body).expect("a JSON body");
    let events = body["events"].as_array().expect("events");
    assert_eq!(events.len(), 1, "{body}");
    assert_eq!(events[0]["action"], ACTION_QUARANTINE_ACKNOWLEDGE);
    assert_eq!(events[0]["outcome"]["kind"], "reason");
    assert_eq!(events[0]["outcome"]["reason"]["phase"], "cleared");
    assert_eq!(events[0]["outcome"]["reason"]["reason"], "quarantined");
}

/// The acknowledgement's row is the one the Go run stored for the same quarantine
/// (`testdata/audit_go_bodies.jsonl`'s last line): its before-state byte for byte, its outcome,
/// its trigger and actor, no name or node, and an end equal to its start.
#[tokio::test]
async fn the_acknowledgement_stores_what_go_stored() {
    let db = memory().await;
    crate::api::testing::seed(&db, crate::api::audit::tests::GO_SEED).await;
    let answer = read(handler(&db).acknowledge(None, "container", "ctr-1").await).await;
    assert_eq!(answer.status, 204);
    let (_, stored) = crate::api::audit::tests::GO_BODIES
        .trim_end()
        .rsplit_once('\n')
        .expect("the stored row");
    let want: serde_json::Value = serde_json::from_str(stored).expect("the Go row");
    let row = sqlx::query_as::<
        _,
        (
            String,
            String,
            String,
            String,
            String,
            String,
            Option<String>,
            Option<String>,
            Option<String>,
            Option<String>,
            Option<String>,
            Option<String>,
            bool,
        ),
    >(
        "SELECT actor, trigger, target_type, target_id, action, result, prev_state, outcome, \
         target_name, node_id, run_id, error_details, started_at = ended_at \
         FROM audit_events WHERE action = 'quarantine.acknowledge'",
    )
    .fetch_one(&db)
    .await
    .expect("the acknowledgement's row");
    let got = serde_json::json!({
        "actor": row.0, "trigger": row.1, "targetType": row.2, "targetId": row.3,
        "action": row.4, "result": row.5, "prevState": row.6, "outcome": row.7,
        "targetName": row.8, "nodeId": row.9, "runId": row.10, "errorDetails": row.11,
        "endedIsStarted": row.12,
    });
    assert_eq!(got, want);
}
