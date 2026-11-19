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

//! The revocation (`internal/api/agents/revoke_test.go`). The hub is the real one: Go's
//! `directFence` counted that the commit ran inside the fence, which the server's revocation
//! tests prove on a live session instead.

use std::sync::{Arc, Mutex};

use http::StatusCode;
use http_body_util::BodyExt as _;
use serde_json::Value;
use sqlx::SqlitePool;

use super::{ACTION_AGENT_REVOKE, Revoker};
use crate::api::agents::tests::{
    AllowAll, TEST_BOOTSTRAP, VALID_ENROLL_BODY, handler, post_enroll,
};
use crate::audit::{AuditPublisher, AuditResult, Event, TargetType};
use crate::db::repo::{agents, audit_events};
use crate::db::testing::memory;
use crate::dispatcher::Tracker;
use crate::hub::testing::{enroll, test_clock};
use crate::hub::{Hub, PingConfig};

/// A publisher that remembers every announcement (`audittest.Recorder`).
#[derive(Debug, Default)]
struct Announced(Mutex<Vec<Event>>);

impl AuditPublisher for Announced {
    fn publish_audit(&self, event: &Event) {
        self.0.lock().unwrap().push(event.clone());
    }
}

impl Announced {
    fn events(&self) -> Vec<Event> {
        self.0.lock().unwrap().clone()
    }
}

fn revoker(db: &SqlitePool, announced: &Arc<Announced>) -> Revoker {
    let clock = test_clock();
    let hub = Hub::new(
        db.clone(),
        None,
        Arc::clone(&clock),
        Arc::new(crate::metrics::Noop),
        PingConfig::default(),
    );
    Revoker::new(
        db.clone(),
        hub,
        Arc::clone(announced) as Arc<dyn AuditPublisher>,
        Tracker::new(),
        clock,
    )
}

/// `POST /api/agents/{agentId}/revoke` (`postRevoke`): the status and the error code.
async fn post_revoke(revoker: &Revoker, agent_id: &str) -> (StatusCode, String) {
    let response = revoker.revoke(None, agent_id).await;
    let status = response.status();
    let bytes = response
        .into_body()
        .collect()
        .await
        .expect("a body")
        .to_bytes();
    let code = serde_json::from_slice::<Value>(&bytes)
        .ok()
        .and_then(|body| body["code"].as_str().map(str::to_owned))
        .unwrap_or_default();
    (status, code)
}

/// The agent the tests revoke (`seedRevocableAgent`).
const AGENT_ID: &str = "agent-to-revoke";

async fn seed(db: &SqlitePool, agent_id: &str, hostname: &str) -> agents::Agent {
    enroll(db, agent_id, hostname).await;
    agents::get_agent_by_id(db, agent_id)
        .await
        .expect("a query")
        .expect("the agent")
}

async fn rows(db: &SqlitePool) -> Vec<audit_events::AuditEvent> {
    audit_events::list_audit_events(db, 10, 0)
        .await
        .expect("the log reads")
}

/// Go: `TestRevoke_WithdrawsTheCredentialAndRecordsIt`
#[tokio::test]
pub(crate) async fn revoke_withdraws_the_credential_and_records_it() {
    let db = memory().await;
    let before = seed(&db, AGENT_ID, "castor").await;
    let announced = Arc::new(Announced::default());
    let (status, _) = post_revoke(&revoker(&db, &announced), AGENT_ID).await;
    assert_eq!(status, StatusCode::NO_CONTENT);
    let after = agents::get_agent_by_id(&db, AGENT_ID)
        .await
        .expect("a query")
        .expect("the agent");
    assert!(after.revoked_at.is_some(), "revoked_at is not set");
    assert_ne!(
        before.token_hash, after.token_hash,
        "the old hash can still be verified"
    );
    assert_eq!(
        before.hostname, after.hostname,
        "the row keeps its identity"
    );
    let published = announced.events();
    assert_eq!(
        published.len(),
        1,
        "exactly one announcement per revocation"
    );
    assert_eq!(published[0].action, ACTION_AGENT_REVOKE);
    assert_eq!(published[0].target_type, TargetType::Agent);
    assert_eq!(published[0].target_id, AGENT_ID);
    assert_eq!(published[0].result, AuditResult::Success);
    assert!(
        published[0].prev_state.contains("castor"),
        "the before-state names what was revoked"
    );
    let stored = rows(&db).await;
    assert_eq!(
        stored.len(),
        1,
        "the audit row is written in the same transaction"
    );
    assert_eq!(stored[0].action, ACTION_AGENT_REVOKE);
    assert_eq!(stored[0].target_id, AGENT_ID);
    assert_eq!(stored[0].operation_id, published[0].operation_id);
    assert_eq!(
        stored[0].prev_state.as_deref(),
        Some(r#"{"hostname":"castor","status":"offline"}"#)
    );
    assert_eq!(stored[0].target_name.as_deref(), Some("castor"));
    assert_eq!(stored[0].ended_at, Some(stored[0].started_at));
}

/// Go: `TestRevoke_SecondRevocationIsAConflict`
#[tokio::test]
async fn revoke_second_revocation_is_a_conflict() {
    let db = memory().await;
    seed(&db, AGENT_ID, "castor").await;
    let revoker = revoker(&db, &Arc::new(Announced::default()));
    assert_eq!(
        post_revoke(&revoker, AGENT_ID).await.0,
        StatusCode::NO_CONTENT
    );
    let (status, code) = post_revoke(&revoker, AGENT_ID).await;
    assert_eq!(status, StatusCode::CONFLICT);
    assert_eq!(code, "agent_revoked");
    assert_eq!(
        rows(&db).await.len(),
        1,
        "a refused revocation must not add a row"
    );
}

/// Go: `TestRevoke_UnknownAgentIsNotFound`
#[tokio::test]
async fn revoke_unknown_agent_is_not_found() {
    let db = memory().await;
    let announced = Arc::new(Announced::default());
    let (status, code) = post_revoke(&revoker(&db, &announced), "no-such-agent").await;
    assert_eq!(status, StatusCode::NOT_FOUND);
    assert_eq!(code, "not_found");
    assert!(announced.events().is_empty());
}

/// Go: `TestRevoke_AuditFailureLeavesTheCredentialValid`
#[tokio::test]
async fn revoke_audit_failure_leaves_the_credential_valid() {
    let db = memory().await;
    let before = seed(&db, "agent-audit-fails", "pollux").await;
    sqlx::query("DROP TABLE audit_events")
        .execute(&db)
        .await
        .expect("the table is dropped");
    let announced = Arc::new(Announced::default());
    let (status, _) = post_revoke(&revoker(&db, &announced), "agent-audit-fails").await;
    assert_eq!(status, StatusCode::INTERNAL_SERVER_ERROR);
    let after = agents::get_agent_by_id(&db, "agent-audit-fails")
        .await
        .expect("a query")
        .expect("the agent");
    assert!(
        after.revoked_at.is_none(),
        "a failed audit insert left the agent revoked"
    );
    assert_eq!(
        before.token_hash, after.token_hash,
        "the credential was replaced anyway"
    );
    assert!(
        announced.events().is_empty(),
        "an uncommitted revocation must not be announced"
    );
}

/// Go: `TestRevoke_ReenrollmentReusesTheIdentity`
#[tokio::test]
async fn revoke_reenrollment_reuses_the_identity() {
    let db = memory().await;
    let enrolling = handler(&db, TEST_BOOTSTRAP, Arc::new(AllowAll));
    let revoker = revoker(&db, &Arc::new(Announced::default()));
    let first = post_enroll(&enrolling, TEST_BOOTSTRAP, VALID_ENROLL_BODY).await;
    assert_eq!(first.status, 201);
    let conflict = post_enroll(&enrolling, TEST_BOOTSTRAP, VALID_ENROLL_BODY).await;
    assert_eq!(conflict.status, 409);
    assert_eq!(
        post_revoke(&revoker, &first.agent_id).await.0,
        StatusCode::NO_CONTENT
    );
    let again = post_enroll(&enrolling, TEST_BOOTSTRAP, VALID_ENROLL_BODY).await;
    assert_eq!(again.status, 201);
    assert_eq!(
        again.agent_id, first.agent_id,
        "re-enrollment must keep the agent's identity"
    );
    assert_ne!(
        again.agent_token, first.agent_token,
        "a fresh credential is issued"
    );
    let after = agents::get_agent_by_id(&db, &first.agent_id)
        .await
        .expect("a query")
        .expect("the agent");
    assert!(
        after.revoked_at.is_none(),
        "re-enrollment clears the revocation"
    );
}

/// Go: `TestList_ReportsRevokedAt`
#[tokio::test]
async fn list_reports_revoked_at() {
    let db = memory().await;
    enroll(&db, "agent-live", "castor").await;
    enroll(&db, "agent-gone", "pollux").await;
    let revoked_at: jiff::Timestamp = "2026-11-18T10:00:00Z".parse().expect("a stamp");
    assert!(
        agents::revoke_agent(&db, "agent-gone", revoked_at)
            .await
            .expect("the revoke")
    );
    let response = handler(&db, "", Arc::new(AllowAll)).list().await;
    assert_eq!(response.status(), StatusCode::OK);
    let bytes = response
        .into_body()
        .collect()
        .await
        .expect("a body")
        .to_bytes();
    let listed: Vec<Value> = serde_json::from_slice(&bytes).expect("an array");
    let find = |agent_id: &str| {
        listed
            .iter()
            .find(|agent| agent["agentId"] == agent_id)
            .expect("listed")
            .clone()
    };
    assert!(
        find("agent-live")["revokedAt"].is_null(),
        "a live agent has no revocation to report"
    );
    let gone = find("agent-gone");
    assert_eq!(gone["revokedAt"], "2026-11-18T10:00:00Z");
    assert_eq!(
        gone["status"], "offline",
        "status keeps its connection meaning"
    );
}

/// A controller that stopped admitting operations refuses a revocation with 503 and changes
/// nothing (opctx's `Detach` refusal through `WriteDispatchError`).
#[tokio::test]
async fn revoke_after_admission_closed_is_refused() {
    let db = memory().await;
    seed(&db, AGENT_ID, "castor").await;
    let clock = test_clock();
    let tracker = Tracker::new();
    let revoker = Revoker::new(
        db.clone(),
        Hub::new(
            db.clone(),
            None,
            Arc::clone(&clock),
            Arc::new(crate::metrics::Noop),
            PingConfig::default(),
        ),
        Arc::new(Announced::default()),
        tracker.clone(),
        clock,
    );
    tracker.close_admission();
    let response = revoker.revoke(None, AGENT_ID).await;
    assert_eq!(response.status(), StatusCode::SERVICE_UNAVAILABLE);
    assert_eq!(response.headers()[http::header::RETRY_AFTER], "5");
    let after = agents::get_agent_by_id(&db, AGENT_ID)
        .await
        .expect("a query")
        .expect("the agent");
    assert!(after.revoked_at.is_none(), "nothing was revoked");
    assert!(rows(&db).await.is_empty(), "nothing was recorded");
}

/// A publisher that holds the revocation past its budget, after the commit: the announcement
/// runs once the transaction committed.
#[derive(Debug)]
struct Slow(std::time::Duration);

impl AuditPublisher for Slow {
    fn publish_audit(&self, _event: &Event) {
        // A blocking pause on purpose: the commit future must not yield to the budget's timer
        // between the commit and its return.
        std::thread::sleep(self.0);
    }
}

/// A budget that ends after the commit, while the session is torn down, cuts nothing: the
/// revocation took effect, so it reports success and the revoked agent's session is closed.
#[tokio::test(flavor = "multi_thread", worker_threads = 2)]
async fn a_budget_ending_after_the_commit_still_tears_the_session_down() {
    use std::time::Duration;

    use crate::dispatcher::Caller;
    use crate::hub::testing::{self, SESSION_WAIT};
    let fixture = testing::setup(testing::Options::default()).await;
    let mut client = fixture.dial(fixture.agent_id).await;
    let tracker = Tracker::new();
    let revoker = Revoker::new(
        fixture.db.clone(),
        fixture.hub.clone(),
        Arc::new(Slow(Duration::from_millis(200))),
        tracker.clone(),
        test_clock(),
    );
    let agent = agents::get_agent_by_id(&fixture.db, fixture.agent_id)
        .await
        .expect("a query")
        .expect("the agent");
    let op = tracker
        .detach(Caller::from_identity(None, ""), Duration::from_millis(50))
        .expect("admission is open");
    revoker
        .revoke_within(&op, &agent)
        .await
        .expect("a revocation that committed succeeded");
    assert!(
        tokio::time::Instant::now() > op.deadline(),
        "the budget ended during the revocation"
    );
    assert!(
        fixture.hub.current_session_id(fixture.agent_id).is_none(),
        "the revoked session is still registered"
    );
    assert!(
        testing::closed_within(&mut client, SESSION_WAIT).await,
        "the revoked session was left open"
    );
    let after = agents::get_agent_by_id(&fixture.db, fixture.agent_id)
        .await
        .expect("a query")
        .expect("the agent");
    assert!(after.revoked_at.is_some(), "the credential is withdrawn");
    assert_eq!(after.status, "offline", "the teardown's writes landed");
}
