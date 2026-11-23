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

//! The container restart, stop and removal (`actions_test.go`, `action_response_test.go`,
//! `remove_flow_test.go`).

use std::time::Duration;

use runhold_protocol::wire::{ActionResultPayload, ActionStatus, ErrorCode, MessageType};
use sqlx::SqlitePool;

use super::super::Handler;
use crate::api::common::{Mutation, Response};
use crate::api::testing::actions::{
    PROTECTED, admin, assert_accepted, assert_refused, audited, auditor, failing_auditor, honoring,
    overriding,
};
use crate::api::testing::{
    Asked, answer_once, dispatcher, fail_once, fail_once_without_detail, idle_hub, read, served,
};
use crate::db::repo::containers::{self, UpsertContainer};
use crate::db::testing::memory;
use crate::hub::testing::{self, SESSION_WAIT, test_clock};

/// A Swarm task container's labels.
const SWARM_TASK: &str = r#"{"com.docker.swarm.service.id":"svc-abc"}"#;

/// Seeds a running `container_id` named `name`, reported by `agent_id` (enrolled first) and
/// labelled `labels` (`setupContainerDB`).
async fn seed(
    db: &SqlitePool,
    agent_id: Option<&str>,
    container_id: &str,
    name: &str,
    labels: Option<&str>,
) {
    if let Some(agent_id) = agent_id {
        testing::enroll(db, agent_id, "test-host").await;
    }
    containers::upsert_container(
        db,
        &UpsertContainer {
            container_id: container_id.to_owned(),
            agent_id: agent_id.map(str::to_owned),
            name: name.to_owned(),
            image_ref: "nginx:latest".to_owned(),
            status: "running".to_owned(),
            labels: labels.map(str::to_owned),
            ..UpsertContainer::default()
        },
    )
    .await
    .expect("seed container");
}

/// The handlers over `db`, dispatching through `hub`.
fn handler(db: &SqlitePool, hub: crate::hub::Hub) -> Handler {
    Handler::new(db.clone(), dispatcher(db, hub), None, test_clock())
}

/// The handlers over `db` with no agent connected.
fn unreachable(db: &SqlitePool) -> Handler {
    handler(db, idle_hub(db))
}

/// Go: `TestContainerRestart_NotFound`
#[tokio::test]
async fn container_restart_not_found() {
    let db = memory().await;
    let answer = read(
        unreachable(&db)
            .restart(honoring(&admin()), "nonexistent")
            .await,
    )
    .await;
    assert_eq!(answer.status, 404);
}

/// Go: `TestContainerStop_SwarmManaged_Rejected`
#[tokio::test]
async fn container_stop_swarm_managed_rejected() {
    let db = memory().await;
    seed(
        &db,
        Some("agent1"),
        "c-swarm",
        "swarm-container",
        Some(SWARM_TASK),
    )
    .await;
    let answer = read(unreachable(&db).stop(honoring(&admin()), "c-swarm").await).await;
    assert_refused(
        &answer,
        409,
        "swarm_managed",
        "container \"swarm-container\" is Swarm-managed; use service.* action instead",
    );
}

/// Go: `TestContainerRemove_Protected_Rejected`
#[tokio::test]
async fn container_remove_protected_rejected() {
    let db = memory().await;
    seed(
        &db,
        Some("agent1"),
        "c-protected",
        "protected-c",
        Some(PROTECTED),
    )
    .await;
    let answer = read(
        unreachable(&db)
            .remove(honoring(&admin()), "c-protected")
            .await,
    )
    .await;
    assert_refused(
        &answer,
        409,
        "protected",
        "container \"protected-c\" has label runhold.prune.protect=true; pass \
         X-Runhold-Override: true to proceed",
    );
}

/// The override leaves a `prune.protect_override` event naming the admin, its outcome the
/// clearing the row renders from; the removal then fails to reach an agent, which is an answer.
/// Go: `TestContainerRemove_ProtectOverride_IsAudited`
#[tokio::test]
async fn container_remove_protect_override_is_audited() {
    let db = memory().await;
    seed(
        &db,
        Some("agent-override"),
        "c-override",
        "override-c",
        Some(PROTECTED),
    )
    .await;
    let handler = unreachable(&db).with_auditor(auditor(&db));
    let answer = read(handler.remove(overriding(&admin()), "c-override").await).await;
    assert_ne!(
        answer.status, 409,
        "the override did not get past the protect label: {}",
        answer.body
    );
    let overrides: Vec<(String, String, Option<String>)> = sqlx::query_as(
        "SELECT target_id, actor, outcome FROM audit_events \
         WHERE action = 'prune.protect_override'",
    )
    .fetch_all(&db)
    .await
    .expect("the audit log reads");
    assert_eq!(overrides.len(), 1, "{overrides:?}");
    let (target_id, actor, outcome) = &overrides[0];
    assert_eq!(
        (target_id.as_str(), actor.as_str()),
        ("c-override", "test-admin")
    );
    assert_eq!(
        outcome.as_deref(),
        Some(
            r#"{"kind":"reason","reason":{"phase":"cleared","reason":"protect-labels-overridden"}}"#
        )
    );
}

/// A removal the label refused made no decision, so it leaves no override behind.
/// Go: `TestContainerRemove_ProtectedWithoutOverride_RecordsNothing`
#[tokio::test]
async fn container_remove_protected_without_override_records_nothing() {
    let db = memory().await;
    seed(
        &db,
        Some("agent-refused"),
        "c-refused",
        "refused-c",
        Some(PROTECTED),
    )
    .await;
    let handler = unreachable(&db).with_auditor(auditor(&db));
    let answer = read(handler.remove(honoring(&admin()), "c-refused").await).await;
    assert_eq!(answer.status, 409);
    assert!(audited(&db, "prune.protect_override").await.is_empty());
}

/// Go: `TestContainerRemove_SwarmManaged_WithOverride_BypassesCheck`
#[tokio::test]
async fn container_remove_swarm_managed_with_override_bypasses_check() {
    let db = memory().await;
    seed(
        &db,
        Some("agent2"),
        "c-swarm-override",
        "swarm-c",
        Some(SWARM_TASK),
    )
    .await;
    let answer = read(
        unreachable(&db)
            .remove(overriding(&admin()), "c-swarm-override")
            .await,
    )
    .await;
    assert_ne!(answer.status, 409, "{}", answer.body);
}

/// Go: `TestContainerStop_NoAgent`
#[tokio::test]
async fn container_stop_no_agent() {
    let db = memory().await;
    seed(&db, None, "c-noagent", "orphan-c", None).await;
    let answer = read(unreachable(&db).stop(honoring(&admin()), "c-noagent").await).await;
    assert_refused(
        &answer,
        502,
        "no_agent",
        "container has no associated agent",
    );
}

/// The container actions that answer through the shared writers (`containerActions`).
#[derive(Debug, Clone, Copy)]
enum Action {
    Restart,
    Stop,
    Remove,
}

impl Action {
    const ALL: [(Self, &'static str); 3] = [
        (Self::Restart, "container restart accepted"),
        (Self::Stop, "container stop accepted"),
        (Self::Remove, "container remove accepted"),
    ];

    async fn run(self, handler: &Handler, mutation: Mutation<'_>) -> Response {
        match self {
            Self::Restart => handler.restart(mutation, "c-resp").await,
            Self::Stop => handler.stop(mutation, "c-resp").await,
            Self::Remove => handler.remove(mutation, "c-resp").await,
        }
    }
}

/// Drives `action` against an agent whose one answer `agent` gives (`serveContainerAction`).
async fn serve_action(
    action: Action,
    agent: impl FnOnce(testing::Client) -> tokio::task::JoinHandle<Asked>,
) -> Response {
    let db = memory().await;
    seed(&db, Some("agent-resp"), "c-resp", "resp-c", None).await;
    let (fixture, mut clients) = served(&db, &["agent-resp"]).await;
    let _asked = agent(clients.remove(0));
    let handler = handler(&db, fixture.hub.clone()).with_auditor(auditor(&db));
    action.run(&handler, honoring(&admin())).await
}

/// The 202 every container action answers with, field by field and header included.
/// Go: `TestContainerActions_AcceptedResponse`
#[tokio::test]
async fn container_actions_accepted_response() {
    for (action, message) in Action::ALL {
        let answer = serve_action(action, |client| answer_once(client, Vec::new())).await;
        assert_accepted(answer, message).await;
    }
}

/// An action the agent ran and refused is a 500 with the agent's own code and message.
/// Go: `TestContainerActions_AgentFailureResponse`
#[tokio::test]
async fn container_actions_agent_failure_response() {
    for (action, _) in Action::ALL {
        let answer = serve_action(action, |client| {
            fail_once(client, ErrorCode::NotFound, "no such container")
        })
        .await;
        assert_refused(&read(answer).await, 500, "not_found", "no such container");
    }
}

/// A failure the agent reported without saying why falls back to `action_failed`.
/// Go: `TestContainerActions_FailureWithoutDetailResponse`
#[tokio::test]
async fn container_actions_failure_without_detail_response() {
    for (action, _) in Action::ALL {
        let answer = serve_action(action, fail_once_without_detail).await;
        assert_refused(&read(answer).await, 500, "action_failed", "action failed");
    }
}

/// The client going away does not cancel the removal: the container is removed, its row
/// forgotten and its override recorded.
/// Go: `TestContainerRemove_ClientDisconnectStillRemoves`
#[tokio::test]
async fn container_remove_client_disconnect_still_removes() {
    let db = memory().await;
    seed(&db, Some("agent-disc"), "c-disc", "disc-c", Some(PROTECTED)).await;
    let (fixture, mut clients) = served(&db, &["agent-disc"]).await;
    let mut client = clients.remove(0);
    let handler = handler(&db, fixture.hub.clone()).with_auditor(auditor(&db));
    let request = tokio::spawn(async move {
        let admin = admin();
        handler.remove(overriding(&admin), "c-disc").await
    });
    let asked = loop {
        let envelope = testing::read(&mut client, SESSION_WAIT).await;
        if envelope.message_type == MessageType::ActionRequest {
            break envelope;
        }
    };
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
    while containers::get_container_by_id(&db, "c-disc")
        .await
        .expect("the row reads")
        .is_some()
    {
        assert!(
            tokio::time::Instant::now() < deadline,
            "the container is still listed: forgetting it runs on the operation too"
        );
        tokio::time::sleep(Duration::from_millis(20)).await;
    }
    assert_eq!(audited(&db, "prune.protect_override").await.len(), 1);
    assert_eq!(audited(&db, "container.remove").await.len(), 1);
}

/// An override nobody can record refuses the removal: nothing is dispatched, nothing forgotten.
/// Go: `TestContainerRemove_UnrecordableOverrideDispatchesNothing`
#[tokio::test]
async fn container_remove_unrecordable_override_dispatches_nothing() {
    let db = memory().await;
    seed(
        &db,
        Some("agent-noaudit"),
        "c-noaudit",
        "noaudit-c",
        Some(PROTECTED),
    )
    .await;
    let (fixture, _clients) = served(&db, &["agent-noaudit"]).await;
    let handler = handler(&db, fixture.hub.clone()).with_auditor(failing_auditor().await);
    let answer = read(handler.remove(overriding(&admin()), "c-noaudit").await).await;
    assert_eq!(answer.status, 500, "{}", answer.body);
    assert!(
        audited(&db, "container.remove").await.is_empty(),
        "the removal was dispatched"
    );
    assert!(
        containers::get_container_by_id(&db, "c-noaudit")
            .await
            .expect("the row reads")
            .is_some(),
        "nothing was removed, so nothing may be forgotten"
    );
}

/// A removal the agent refused is not a removal: the agent's code answers, and the row stays.
/// Go: `TestContainerRemove_AgentFailureKeepsTheRow`
#[tokio::test]
async fn container_remove_agent_failure_keeps_the_row() {
    let db = memory().await;
    seed(&db, Some("agent-fail"), "c-fail", "fail-c", None).await;
    let (fixture, mut clients) = served(&db, &["agent-fail"]).await;
    let _asked = fail_once(clients.remove(0), ErrorCode::NotFound, "no such container");
    let answer = handler(&db, fixture.hub.clone())
        .remove(honoring(&admin()), "c-fail")
        .await;
    assert_refused(&read(answer).await, 500, "not_found", "no such container");
    assert!(
        containers::get_container_by_id(&db, "c-fail")
            .await
            .expect("the row reads")
            .is_some(),
        "the agent removed nothing"
    );
}
