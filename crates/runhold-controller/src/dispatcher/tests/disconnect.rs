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

//! An agent leaving mid-exchange (`disconnect_test.go`).

use std::sync::Arc;
use std::time::Duration;

use runhold_protocol::wire::{ActionStatus, ActionType};
use tokio::sync::{Notify, oneshot};

use super::{
    Published, anonymous, answer, answer_with, dispatcher_for, harness, quarantine_of,
    read_action_request,
};
use crate::audit::TargetType;
use crate::db::repo::audit_events;
use crate::dispatcher::{CallOptions, DispatchError, Options};
use crate::hub::testing::{self, SESSION_WAIT};

/// How many times the result-then-close race is run (`resultThenCloseIterations`): a wait that
/// raced the two ready signals would lose the result about half the time.
const RESULT_THEN_CLOSE_ITERATIONS: usize = 200;

/// The budget the disconnect tests must finish well inside.
const BUDGET: Duration = Duration::from_secs(30);

/// Go: `TestDispatcher_ResultThenCloseKeepsTheResult`
#[tokio::test(flavor = "multi_thread", worker_threads = 2)]
async fn result_then_close_keeps_the_result() {
    let first = harness().await;
    let db = first.db().clone();
    let agent_id = first.agent_id();
    for iteration in 0..RESULT_THEN_CLOSE_ITERATIONS {
        let fixture = testing::serve_on(db.clone(), testing::Options::default()).await;
        let mut client = fixture.dial(agent_id).await;
        let dispatcher = dispatcher_for(&fixture, Arc::new(Published::default()));
        // The hook holds the dispatcher until both the result and the teardown have happened,
        // so both are ready when it wakes; the result, accepted first, must win every time.
        let proceed = Arc::new(Notify::new());
        let parked = Arc::clone(&proceed);
        dispatcher.set_wait_hook_for_test(move |_| {
            let parked = Arc::clone(&parked);
            async move { parked.notified().await }
        });
        let hub = fixture.hub.clone();
        let agent = tokio::spawn(async move {
            let request = read_action_request(&mut client).await;
            answer(
                &mut client,
                &request.id,
                &answer_with(ActionStatus::Success),
            )
            .await;
            drop(client);
            testing::wait_session_gone(&hub, agent_id).await;
            hub.drain_sessions(tokio::time::Instant::now() + SESSION_WAIT)
                .await
                .expect("the session drains");
            proceed.notify_one();
        });
        let target_id = format!("c-result-then-close-{iteration}");
        let mut options = Options::new(
            agent_id,
            ActionType::ContainerRestart,
            TargetType::Container,
            &target_id,
        );
        options.timeout = Duration::from_secs(5);
        options.quarantine_on_indeterminate = true;
        let result = dispatcher
            .run(anonymous(), options)
            .await
            .unwrap_or_else(|error| panic!("iteration {iteration}: run: {error}"));
        agent.await.expect("the agent side ran");
        assert_eq!(
            result.status,
            ActionStatus::Success,
            "iteration {iteration}: status"
        );
        assert!(
            quarantine_of(&db, TargetType::Container, &target_id)
                .await
                .is_none(),
            "iteration {iteration}: quarantine, want none"
        );
    }
}

/// Go: `TestDispatcher_CloseThenLateResultStaysIndeterminate`
#[tokio::test]
async fn close_then_late_result_stays_indeterminate() {
    let harness = harness().await;
    let mut client = harness.dial().await;
    let (operation_ids, operation_id) = oneshot::channel();
    let (redialed, on_redialed) = oneshot::channel::<testing::Client>();
    let agent = tokio::spawn(async move {
        let request = read_action_request(&mut client).await;
        let _ = operation_ids.send(request.id.clone());
        drop(client);
        // The late answer, on the reconnected session once the test has dialled it.
        let mut second = on_redialed.await.expect("a second session");
        answer(
            &mut second,
            &request.id,
            &answer_with(ActionStatus::Success),
        )
        .await;
        second
    });
    let started = tokio::time::Instant::now();
    let mut options = harness.options(
        ActionType::ContainerRestart,
        TargetType::Container,
        "c-close-then-result",
        BUDGET,
    );
    options.quarantine_on_indeterminate = true;
    let error = harness
        .dispatcher
        .run(anonymous(), options)
        .await
        .expect_err("the agent left");
    let elapsed = started.elapsed();
    let operation_id = operation_id.await.expect("the request arrived");
    let DispatchError::AgentDisconnected {
        operation_id: Some(named),
    } = &error
    else {
        panic!("run error = {error:?}, want a mutation's disconnect");
    };
    assert_eq!(*named, operation_id, "the error names the operation");
    assert!(
        elapsed < BUDGET / 2,
        "run took {elapsed:?}: the disconnect did not end the wait"
    );
    let _ = redialed.send(harness.dial().await);
    let mut second = agent.await.expect("the late result was sent");
    // The late answer has been handled on the reconnected session; the record must not move.
    testing::sync_session(&harness.fixture.hub, &mut second).await;
    let row = audit_events::get_audit_event_by_operation_id(harness.db(), &operation_id)
        .await
        .expect("the row reads")
        .expect("a row");
    assert_eq!(row.result, "indeterminate");
    assert!(
        row.outcome
            .as_deref()
            .is_some_and(|outcome| outcome.contains("agent_disconnected")),
        "outcome {:?}, want agent_disconnected",
        row.outcome
    );
    // The action's own policy quarantines on an indeterminate outcome.
    assert!(
        quarantine_of(harness.db(), TargetType::Container, "c-close-then-result")
            .await
            .is_some(),
        "quarantine, want one"
    );
}

/// Go: `TestDispatcher_CallDisconnectedReturnsPromptly`
#[tokio::test]
async fn call_disconnected_returns_promptly() {
    let harness = harness().await;
    let mut client = harness.dial().await;
    let _agent = tokio::spawn(async move {
        let _ = read_action_request(&mut client).await;
        drop(client);
    });
    let started = tokio::time::Instant::now();
    let error = harness
        .dispatcher
        .call(&CallOptions {
            agent_id: harness.agent_id().to_owned(),
            action: ActionType::InspectContainer,
            target_id: "c-inspect".to_owned(),
            timeout: BUDGET,
            ..CallOptions::default()
        })
        .await
        .expect_err("the agent left");
    assert!(
        matches!(
            error,
            DispatchError::AgentDisconnected { operation_id: None }
        ),
        "call error = {error:?}, want a read's disconnect"
    );
    assert!(
        started.elapsed() < BUDGET / 2,
        "the disconnect did not end the read's wait"
    );
}

/// A Compose refresh goes only to a session whose hello said what the agent runs as: an agent
/// build that predates the field, which would not refuse replacing itself, is never sent one,
/// even when it connected after the caller judged the agent.
#[tokio::test]
async fn a_compose_refresh_never_reaches_a_session_that_did_not_name_itself() {
    let harness = harness().await;
    let _client = harness.dial().await;
    let mut options = harness.options(
        ActionType::ComposeDigestRefresh,
        TargetType::Container,
        "app/web",
        BUDGET,
    );
    options.compose_refresh = Some(runhold_protocol::wire::ComposeRefreshRequest {
        version: runhold_protocol::wire::COMPOSE_REFRESH_REQUEST_VERSION,
        project: "app".to_owned(),
        service: "web".to_owned(),
        binding: runhold_protocol::wire::ComposeRefreshBinding::default(),
    });
    let error = harness
        .dispatcher
        .run(anonymous(), options)
        .await
        .expect_err("an old agent build is refused");
    assert!(
        error.to_string().contains("has not said what it runs as"),
        "{error}"
    );
}
