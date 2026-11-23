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

//! The service restart and removal (`actions_test.go`, `action_response_test.go`,
//! `remove_flow_test.go`).

use std::time::Duration;

use runhold_protocol::labels::Defaults;
use runhold_protocol::wire::{ActionResultPayload, ActionStatus, ErrorCode, MessageType};
use sqlx::SqlitePool;

use super::super::Handler;
use crate::api::common::Mutation;
use crate::api::testing::actions::{
    PROTECTED, admin, assert_accepted, assert_refused, audited, auditor, failing_auditor, honoring,
    overriding, unreachable_reader,
};
use crate::api::testing::{
    FakePresence, answer_once, fail_once, fail_once_without_detail, read, reader, served,
};
use crate::db::repo::services;
use crate::db::testing::memory;
use crate::hub::testing::{self, SESSION_WAIT, test_clock};

/// The agent and service the response cases act on (`respAgentID`, `respServiceID`).
const AGENT: &str = "agent-resp";
const SERVICE: &str = "svc-resp";

/// Seeds `service_id`, reported by `agent_id` (enrolled first) and labelled `labels`
/// (`setupActionDB`).
async fn seed(db: &SqlitePool, agent_id: Option<&str>, service_id: &str, labels: Option<&str>) {
    if let Some(agent_id) = agent_id {
        testing::enroll(db, agent_id, "test-host").await;
    }
    sqlx::query(
        "INSERT INTO services (service_id, agent_id, name, mode, image_ref, labels, collected_at) \
         VALUES (?, ?, ?, 'replicated', 'nginx:latest', ?, '2026-11-20T10:00:00Z')",
    )
    .bind(service_id)
    .bind(agent_id)
    .bind(service_id)
    .bind(labels)
    .execute(db)
    .await
    .expect("seed service");
}

/// The handlers over `db` with nobody to dispatch to.
fn unreachable(db: &SqlitePool) -> Handler {
    Handler::new(
        db.clone(),
        Defaults::default(),
        unreachable_reader(db, FakePresence::no_sessions()),
        test_clock(),
    )
}

/// The handlers dispatching through `hub`, overrides recorded in `db`.
fn live(db: &SqlitePool, hub: crate::hub::Hub) -> Handler {
    Handler::new(
        db.clone(),
        Defaults::default(),
        reader(db, hub, FakePresence::no_sessions()),
        test_clock(),
    )
    .with_auditor(auditor(db))
}

/// Go: `TestServiceRestart_NotFound`
#[tokio::test]
async fn service_restart_not_found() {
    let db = memory().await;
    seed(&db, Some("agent1"), "svc1", None).await;
    let answer = read(
        unreachable(&db)
            .restart(honoring(&admin()), "nonexistent")
            .await,
    )
    .await;
    assert_eq!(answer.status, 404);
}

/// Go: `TestServiceRestart_NoAgent`
#[tokio::test]
async fn service_restart_no_agent() {
    let db = memory().await;
    seed(&db, None, "svc-noagent", None).await;
    let answer = read(
        unreachable(&db)
            .restart(honoring(&admin()), "svc-noagent")
            .await,
    )
    .await;
    assert_refused(&answer, 502, "no_agent", "service has no associated agent");
}

/// Go: `TestServiceRemove_Protected_Rejected`
#[tokio::test]
async fn service_remove_protected_rejected() {
    let db = memory().await;
    seed(&db, Some("agent1"), "svc-protected", Some(PROTECTED)).await;
    let answer = read(
        unreachable(&db)
            .remove(honoring(&admin()), "svc-protected")
            .await,
    )
    .await;
    assert_refused(
        &answer,
        409,
        "protected",
        "service \"svc-protected\" has label runhold.prune.protect=true; pass \
         X-Runhold-Override: true to proceed",
    );
}

/// The override header gets past the label: what answers next is not the 409.
/// Go: `TestServiceRemove_Protected_WithOverride_BypassesCheck`
#[tokio::test]
async fn service_remove_protected_with_override_bypasses_check() {
    let db = memory().await;
    seed(
        &db,
        Some("agent-override"),
        "svc-prot-override",
        Some(PROTECTED),
    )
    .await;
    let answer = read(
        unreachable(&db)
            .remove(overriding(&admin()), "svc-prot-override")
            .await,
    )
    .await;
    assert_ne!(answer.status, 409, "{}", answer.body);
}

/// Go: `TestServiceRestart_Success`
#[tokio::test]
async fn service_restart_success() {
    let db = memory().await;
    seed(&db, Some("agent-svc-success"), "svc-success", None).await;
    let (fixture, mut clients) = served(&db, &["agent-svc-success"]).await;
    let asked = answer_once(clients.remove(0), Vec::new());
    let answer = live(&db, fixture.hub.clone())
        .restart(honoring(&admin()), "svc-success")
        .await;
    assert_accepted(answer, "service restart accepted").await;
    let asked = asked.await.expect("the agent answered");
    assert_eq!(
        (asked.action.as_str(), asked.target_id.as_str()),
        ("service.restart", "svc-success")
    );
}

/// The service actions that answer through the shared writers (`serviceActions`); the digest
/// refresh joins them with its phase.
#[derive(Debug, Clone, Copy)]
enum Action {
    Restart,
    Remove,
}

impl Action {
    async fn run(self, handler: &Handler, mutation: Mutation<'_>) -> crate::api::common::Response {
        match self {
            Self::Restart => handler.restart(mutation, SERVICE).await,
            Self::Remove => handler.remove(mutation, SERVICE).await,
        }
    }
}

/// Drives `action` against an agent whose one answer `agent` gives (`serveServiceAction`).
async fn serve_action(
    action: Action,
    agent: impl FnOnce(testing::Client) -> tokio::task::JoinHandle<crate::api::testing::Asked>,
) -> crate::api::common::Response {
    let db = memory().await;
    seed(&db, Some(AGENT), SERVICE, None).await;
    let (fixture, mut clients) = served(&db, &[AGENT]).await;
    let _asked = agent(clients.remove(0));
    action
        .run(&live(&db, fixture.hub.clone()), honoring(&admin()))
        .await
}

/// The 202 every service action answers with, field by field and header included.
/// Go: `TestServiceActions_AcceptedResponse`
#[tokio::test]
async fn service_actions_accepted_response() {
    for (action, message) in [
        (Action::Restart, "service restart accepted"),
        (Action::Remove, "service remove accepted"),
    ] {
        let answer = serve_action(action, |client| answer_once(client, Vec::new())).await;
        assert_accepted(answer, message).await;
    }
}

/// An action the agent ran and refused is a 500 with the agent's own code and message.
/// Go: `TestServiceActions_AgentFailureResponse`
#[tokio::test]
async fn service_actions_agent_failure_response() {
    for action in [Action::Restart, Action::Remove] {
        let answer = serve_action(action, |client| {
            fail_once(client, ErrorCode::NotFound, "no such service")
        })
        .await;
        assert_refused(&read(answer).await, 500, "not_found", "no such service");
    }
}

/// A failure the agent reported without saying why falls back to `action_failed`.
/// Go: `TestServiceActions_FailureWithoutDetailResponse`
#[tokio::test]
async fn service_actions_failure_without_detail_response() {
    for action in [Action::Restart, Action::Remove] {
        let answer = serve_action(action, fail_once_without_detail).await;
        assert_refused(&read(answer).await, 500, "action_failed", "action failed");
    }
}

/// The one agent refusal that is not a 500: an update that would drop what the service declares
/// is a 409, the agent's code and message kept.
/// Go: `TestServiceActions_UpdateRefusalIsAConflict`
#[tokio::test]
async fn service_actions_update_refusal_is_a_conflict() {
    const MESSAGE: &str = "service update is not supported for this service: redeploy it";
    let answer = serve_action(Action::Restart, |client| {
        fail_once(client, ErrorCode::ServiceUpdateUnsupported, MESSAGE)
    })
    .await;
    assert_refused(
        &read(answer).await,
        409,
        "service_update_unsupported",
        MESSAGE,
    );
}

/// The browser going away is not a cancellation of the removal: the override record, the
/// dispatch and the inventory cleanup belong to the operation, so a request dropped mid-flight
/// leaves the service removed and its override recorded.
/// Go: `TestServiceRemove_ClientDisconnectStillRemoves`
#[tokio::test]
async fn service_remove_client_disconnect_still_removes() {
    let db = memory().await;
    seed(&db, Some("agent-disc"), "svc-disc", Some(PROTECTED)).await;
    let (fixture, mut clients) = served(&db, &["agent-disc"]).await;
    let mut client = clients.remove(0);
    let handler = live(&db, fixture.hub.clone());
    let request = tokio::spawn(async move {
        let admin = admin();
        handler.remove(overriding(&admin), "svc-disc").await
    });
    let asked = loop {
        let envelope = testing::read(&mut client, SESSION_WAIT).await;
        if envelope.message_type == MessageType::ActionRequest {
            break envelope;
        }
    };
    // The client goes away while the agent works.
    request.abort();
    assert!(request.await.is_err_and(|error| error.is_cancelled()));
    let result = ActionResultPayload {
        operation_id: asked.id.clone(),
        status: ActionStatus::Success,
        ..ActionResultPayload::default()
    };
    testing::write(
        &mut client,
        &testing::envelope(MessageType::ActionResult, &asked.id, &result),
    )
    .await;
    let deadline = tokio::time::Instant::now() + Duration::from_secs(5);
    while services::get_service_by_id(&db, "svc-disc")
        .await
        .expect("the row reads")
        .is_some()
    {
        assert!(
            tokio::time::Instant::now() < deadline,
            "the service is still listed: forgetting it runs on the operation too"
        );
        tokio::time::sleep(Duration::from_millis(20)).await;
    }
    assert_eq!(audited(&db, "prune.protect_override").await.len(), 1);
    assert_eq!(audited(&db, "service.remove").await.len(), 1);
}

/// An override nobody can record refuses the removal: nothing is dispatched, nothing forgotten.
/// Go: `TestServiceRemove_UnrecordableOverrideDispatchesNothing`
#[tokio::test]
async fn service_remove_unrecordable_override_dispatches_nothing() {
    let db = memory().await;
    seed(&db, Some("agent-noaudit"), "svc-noaudit", Some(PROTECTED)).await;
    let (fixture, _clients) = served(&db, &["agent-noaudit"]).await;
    let handler = Handler::new(
        db.clone(),
        Defaults::default(),
        reader(&db, fixture.hub.clone(), FakePresence::no_sessions()),
        test_clock(),
    )
    .with_auditor(failing_auditor().await);
    let answer = read(handler.remove(overriding(&admin()), "svc-noaudit").await).await;
    assert_eq!(answer.status, 500, "{}", answer.body);
    assert!(
        audited(&db, "service.remove").await.is_empty(),
        "the removal was dispatched"
    );
    assert!(
        services::get_service_by_id(&db, "svc-noaudit")
            .await
            .expect("the row reads")
            .is_some(),
        "nothing was removed, so nothing may be forgotten"
    );
}

/// A removal the agent refused is not a removal: the agent's code answers, and the row stays.
/// Go: `TestServiceRemove_AgentFailureKeepsTheRow`
#[tokio::test]
async fn service_remove_agent_failure_keeps_the_row() {
    let db = memory().await;
    seed(&db, Some("agent-fail"), "svc-fail", None).await;
    let (fixture, mut clients) = served(&db, &["agent-fail"]).await;
    let _asked = fail_once(clients.remove(0), ErrorCode::NotFound, "no such service");
    let answer = live(&db, fixture.hub.clone())
        .remove(honoring(&admin()), "svc-fail")
        .await;
    assert_refused(&read(answer).await, 500, "not_found", "no such service");
    assert!(
        services::get_service_by_id(&db, "svc-fail")
            .await
            .expect("the row reads")
            .is_some(),
        "the agent removed nothing"
    );
}
