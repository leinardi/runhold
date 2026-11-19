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

//! A dispatched action through a live server: a client that leaves, an agent that leaves, a
//! refused admission and the shutdown that settles a silent agent's action
//! (`internal/server/action_lifecycle_test.go`, `agent_disconnect_test.go`).
//!
//! No action route is ported before M5, so the tests mount their own in front of the table: a
//! container restart sent through the dispatcher (`Dispatcher::run`, as Go's handler) and a
//! container inspect (`Dispatcher::call`), each answering through `common::dispatch_error`. The
//! target's agent is named in the path, where Go's handler looks it up in the inventory.

use std::future::Future;
use std::sync::Mutex;
use std::time::Duration;

use axum::extract::{Path, State};
use futures_util::StreamExt as _;
use runhold_protocol::wire::{ActionResultPayload, ActionStatus, ActionType, MessageType};
use tokio::sync::{mpsc, oneshot};
use tokio::time::Instant;
use tokio_tungstenite::tungstenite::Message;

use super::agent_flow::{Live, live_with, wait_registered};
use super::*;
use crate::api::common;
use crate::audit::TargetType;
use crate::db::repo::{action_lifecycle, audit_events};
use crate::db::testing::memory;
use crate::dispatcher::{CallOptions, Caller, Dispatcher, Options, Origin, Tracker};
use crate::hub::testing::{Client, envelope, write};
use crate::shutdown::{self, Budgets, StepError, Target};

/// The container every test acts on (`auditTestContainerID`).
const CONTAINER: &str = "c-action-test";
/// How promptly an answer must come once its cause happened (`promptAnswer`).
const PROMPT: Duration = Duration::from_secs(1);
/// How long a test waits for an asynchronous effect (`waitTimeout`).
const WAIT: Duration = Duration::from_secs(5);

/// `POST /test/{agent}/containers/{id}/restart`: a mutation through the dispatcher.
async fn restart(
    State(dispatcher): State<Dispatcher>,
    Path((agent, container)): Path<(String, String)>,
) -> common::Response {
    let options = Options::new(
        &agent,
        ActionType::ContainerRestart,
        TargetType::Container,
        &container,
    );
    let caller = Origin::Caller(Caller::from_identity(None, ""));
    match dispatcher.run(caller, options).await {
        Ok(result) if result.status == ActionStatus::Success => {
            common::action_accepted(&result.operation_id, "restarted")
        }
        Ok(result) => common::action_failure(&result),
        Err(error) => common::dispatch_error("dispatch container.restart", &error),
    }
}

/// `GET /test/{agent}/containers/{id}/inspect`: a read through the dispatcher.
async fn inspect(
    State(dispatcher): State<Dispatcher>,
    Path((agent, container)): Path<(String, String)>,
) -> common::Response {
    let options = CallOptions {
        agent_id: agent,
        action: ActionType::InspectContainer,
        target_id: container,
        ..CallOptions::default()
    };
    match dispatcher.call(&options).await {
        Ok(_) => common::json("encode inspect", &serde_json::json!({})),
        Err(error) => common::dispatch_error("inspect container", &error),
    }
}

/// A live server with the test's action routes, its operations admitted by `tracker`.
async fn action_live(tracker: Tracker) -> Live {
    let db = memory().await;
    let services = Services::for_tests_with(db.clone(), crate::http::body::DEADLINE, tracker);
    let dispatcher = services.dispatcher.clone();
    live_with(db, services, move |router| {
        axum::Router::new()
            .route(
                "/test/{agent}/containers/{id}/restart",
                axum::routing::post(restart),
            )
            .route(
                "/test/{agent}/containers/{id}/inspect",
                axum::routing::get(inspect),
            )
            .with_state(dispatcher)
            .fallback_service(router)
    })
    .await
}

/// An enrolled agent whose socket reports each action request and answers none
/// (`silentAgent`); [`Silent::drop_socket`] closes it without a close frame.
struct Silent {
    agent_id: String,
    requests: mpsc::UnboundedReceiver<String>,
    drop_socket: Option<oneshot::Sender<()>>,
}

impl Silent {
    /// The next request's operation ID (`awaitRequest`).
    async fn request(&mut self) -> String {
        tokio::time::timeout(WAIT, self.requests.recv())
            .await
            .expect("the agent never received the action request")
            .expect("the agent's socket is open")
    }

    /// Drops the socket, as `CloseNow`.
    fn drop_socket(&mut self) {
        self.drop_socket.take();
    }
}

async fn silent_agent(live: &Live) -> Silent {
    let (agent_id, token) = live.enroll().await;
    let mut client = live.dial(&agent_id, &token).await;
    wait_registered(live, &agent_id).await;
    let (requests, received) = mpsc::unbounded_channel();
    let (drop_socket, dropped) = oneshot::channel::<()>();
    tokio::spawn(async move {
        let mut dropped = dropped;
        loop {
            tokio::select! {
                _ = &mut dropped => return,
                message = client.next() => {
                    let Some(Ok(Message::Text(text))) = message else {
                        if message.is_none() { return; }
                        continue;
                    };
                    let envelope: runhold_protocol::wire::Envelope =
                        serde_json::from_str(&text).expect("an envelope");
                    if envelope.message_type == MessageType::ActionRequest {
                        let _ = requests.send(envelope.id);
                    }
                }
            }
        }
    });
    Silent {
        agent_id,
        requests: received,
        drop_socket: Some(drop_socket),
    }
}

/// An answer read off the router.
struct Answer {
    status: StatusCode,
    retry_after: String,
    code: String,
    message: String,
}

/// Sends `method` `path` on its own task (`call`): the answer arrives on the receiver.
fn call_later(live: &Live, method: &str, path: String) -> oneshot::Receiver<Answer> {
    let (answered, answer) = oneshot::channel();
    let router = live.router.clone();
    let method = method.to_owned();
    tokio::spawn(async move {
        let reply = call(&router, &method, &path).await;
        let body: Value = serde_json::from_str(&reply.body).unwrap_or_default();
        let text = |key: &str| body[key].as_str().unwrap_or_default().to_owned();
        let _ = answered.send(Answer {
            status: reply.status,
            retry_after: reply.header("retry-after").to_owned(),
            code: text("code"),
            message: text("message"),
        });
    });
    answer
}

async fn await_answer(answer: oneshot::Receiver<Answer>, within: Duration) -> Answer {
    tokio::time::timeout(within, answer)
        .await
        .unwrap_or_else(|_| panic!("no answer within {within:?}"))
        .expect("an answer")
}

async fn assert_no_intent(live: &Live) {
    assert!(
        action_lifecycle::get_action_intent_by_target(&live.db, "container", CONTAINER)
            .await
            .expect("the intent reads")
            .is_none(),
        "the settled operation must have released its lease"
    );
}

/// The row a disconnected mutation leaves (`requireDisconnectedRow`).
async fn assert_disconnected_row(live: &Live, operation_id: &str) {
    let row = audit_events::get_audit_event_by_operation_id(&live.db, operation_id)
        .await
        .expect("the row reads")
        .expect("a row");
    assert_eq!(row.result, "indeterminate");
    assert!(
        row.outcome
            .as_deref()
            .is_some_and(|outcome| outcome.contains("agent_disconnected")),
        "{:?}",
        row.outcome
    );
    assert_eq!(
        row.error_details.as_deref(),
        Some("agent disconnected before replying")
    );
    assert!(
        action_lifecycle::get_action_quarantine(&live.db, "container", CONTAINER)
            .await
            .expect("the quarantine reads")
            .is_none(),
        "a container restart does not quarantine"
    );
    assert_no_intent(live).await;
}

fn restart_path(agent_id: &str) -> String {
    format!("/test/{agent_id}/containers/{CONTAINER}/restart")
}

/// A client that gives up before the agent answers does not lose the audit row: the
/// operation runs on its own task to its settlement.
///
/// Go: `TestClientDisconnectStillAudits`
#[tokio::test]
async fn a_client_that_leaves_still_audits() {
    let live = action_live(Tracker::new()).await;
    let (agent_id, token) = live.enroll().await;
    let mut client: Client = live.dial(&agent_id, &token).await;
    wait_registered(&live, &agent_id).await;
    // The slow responder (`startSlowAgentResponder`): answers each request after 700 ms.
    tokio::spawn(async move {
        while let Some(Ok(message)) = client.next().await {
            let Message::Text(text) = message else {
                continue;
            };
            let request: runhold_protocol::wire::Envelope =
                serde_json::from_str(&text).expect("an envelope");
            if request.message_type != MessageType::ActionRequest {
                continue;
            }
            tokio::time::sleep(Duration::from_millis(700)).await;
            let payload = ActionResultPayload {
                operation_id: request.id.clone(),
                status: ActionStatus::Success,
                ..ActionResultPayload::default()
            };
            write(
                &mut client,
                &envelope(MessageType::ActionResult, &request.id, &payload),
            )
            .await;
        }
    });
    let gave_up = tokio::time::timeout(
        Duration::from_millis(100),
        call(&live.router, "POST", &restart_path(&agent_id)),
    )
    .await;
    assert!(
        gave_up.is_err(),
        "the client must have given up before the agent replied"
    );
    let deadline = Instant::now() + WAIT;
    loop {
        let rows = audit_events::list_audit_events(&live.db, 10, 0)
            .await
            .expect("the log reads");
        if rows
            .iter()
            .any(|row| row.target_id == CONTAINER && row.action == "container.restart")
        {
            assert_eq!(rows[0].result, "success");
            break;
        }
        assert!(
            Instant::now() < deadline,
            "a disconnected client must not lose the audit event"
        );
        tokio::time::sleep(Duration::from_millis(20)).await;
    }
    assert_no_intent(&live).await;
}

/// Go: `TestAgentDrop_MutationAnswers502NamingTheOperation`
#[tokio::test]
async fn an_agent_drop_answers_a_mutation_502_naming_the_operation() {
    let live = action_live(Tracker::new()).await;
    let mut agent = silent_agent(&live).await;
    let answer = call_later(&live, "POST", restart_path(&agent.agent_id));
    let operation_id = agent.request().await;
    agent.drop_socket();
    let answer = await_answer(answer, PROMPT).await;
    assert_eq!(answer.status, StatusCode::BAD_GATEWAY);
    assert_eq!(answer.code, "agent_disconnected");
    assert!(answer.message.contains(&operation_id), "{}", answer.message);
    assert!(
        answer.message.contains("may have taken effect"),
        "{}",
        answer.message
    );
    assert_disconnected_row(&live, &operation_id).await;
}

/// Go: `TestAgentDrop_ReadAnswers502AndRecordsNothing`
#[tokio::test]
async fn an_agent_drop_answers_a_read_502_and_records_nothing() {
    let live = action_live(Tracker::new()).await;
    let mut agent = silent_agent(&live).await;
    let answer = call_later(
        &live,
        "GET",
        format!("/test/{}/containers/{CONTAINER}/inspect", agent.agent_id),
    );
    let operation_id = agent.request().await;
    agent.drop_socket();
    let answer = await_answer(answer, PROMPT).await;
    assert_eq!(answer.status, StatusCode::BAD_GATEWAY);
    assert_eq!(answer.code, "agent_disconnected");
    assert!(
        !answer.message.contains("may have taken effect"),
        "{}",
        answer.message
    );
    assert!(
        audit_events::get_audit_event_by_operation_id(&live.db, &operation_id)
            .await
            .expect("the row reads")
            .is_none(),
        "a read must not be audited"
    );
    assert!(
        action_lifecycle::get_action_quarantine(&live.db, "container", CONTAINER)
            .await
            .expect("the quarantine reads")
            .is_none()
    );
    assert_no_intent(&live).await;
}

/// A handler that reaches its registration after admission closed is refused with 503
/// `shutting_down`, and nothing reaches the agent.
///
/// Go: `TestAdmission_ClosedBeforeRegistrationAnswers503`
#[tokio::test(flavor = "multi_thread", worker_threads = 2)]
async fn admission_closed_before_registration_answers_503() {
    let (paused, on_paused) = std::sync::mpsc::channel::<()>();
    let (resume, on_resume) = std::sync::mpsc::channel::<()>();
    let gate = Mutex::new(Some((paused, on_resume)));
    let tracker = Tracker::with_admission_hook(move || {
        // Only the first registration pauses.
        if let Some((paused, resume)) = gate.lock().unwrap().take() {
            let _ = paused.send(());
            let _ = resume.recv();
        }
    });
    let live = action_live(tracker.clone()).await;
    let mut agent = silent_agent(&live).await;
    let answer = call_later(&live, "POST", restart_path(&agent.agent_id));
    tokio::task::spawn_blocking(move || on_paused.recv_timeout(WAIT))
        .await
        .expect("the wait ran")
        .expect("the handler never reached its registration");
    tracker.close_admission();
    resume.send(()).expect("the handler is paused");
    let answer = await_answer(answer, WAIT).await;
    assert_eq!(answer.status, StatusCode::SERVICE_UNAVAILABLE);
    assert_eq!(answer.code, "shutting_down");
    assert_eq!(answer.retry_after, "5");
    assert_no_intent(&live).await;
    assert!(
        agent.requests.try_recv().is_err(),
        "a refused operation reached the agent"
    );
}

/// The shutdown sequence over the live server's subsystems, recording the order of the steps
/// it runs and how long the wait took (`recordingTarget`).
struct Recording {
    tracker: Tracker,
    hub: crate::hub::Hub,
    steps: Mutex<Vec<&'static str>>,
    wait: Mutex<Option<Duration>>,
}

impl Recording {
    fn note(&self, step: &'static str) {
        self.steps.lock().unwrap().push(step);
    }
}

impl Target for Recording {
    fn stop_terminal(&self, _deadline: Instant) -> impl Future<Output = ()> + Send {
        std::future::ready(())
    }

    fn stop_maintenance(&self, _deadline: Instant) -> impl Future<Output = ()> + Send {
        std::future::ready(())
    }

    fn stop_notifications(&self, _deadline: Instant) -> impl Future<Output = ()> + Send {
        std::future::ready(())
    }

    fn shutdown_http(
        &self,
        _deadline: Instant,
    ) -> impl Future<Output = Result<(), StepError>> + Send {
        std::future::ready(Ok(()))
    }

    fn close_admission(&self) {
        self.note("close_admission");
        self.tracker.close_admission();
    }

    async fn drain_agent_sessions(&self, deadline: Instant) -> Result<(), StepError> {
        self.note("drain");
        self.hub
            .drain_sessions(deadline)
            .await
            .map_err(|error| StepError::Failed(error.to_string()))
    }

    async fn wait_operations(&self, deadline: Instant) -> Result<(), StepError> {
        self.note("wait");
        let started = Instant::now();
        let waited = self.tracker.wait(deadline).await;
        *self.wait.lock().unwrap() = Some(started.elapsed());
        waited.map_err(|error| StepError::Failed(error.to_string()))
    }

    fn close_auditor(
        &self,
        _deadline: Instant,
    ) -> impl Future<Output = Result<(), StepError>> + Send {
        std::future::ready(Ok(()))
    }
}

/// An action whose agent never answers is settled by the shutdown, before the database
/// closes: the drain closes the session, which wakes the dispatch, and the wait ends on that,
/// not on its deadline.
///
/// Go: `TestShutdown_SilentAgentSettlesBeforeTheDatabaseCloses`
#[tokio::test]
async fn shutdown_settles_a_silent_agent_s_action() {
    let tracker = Tracker::new();
    let live = action_live(tracker.clone()).await;
    let mut agent = silent_agent(&live).await;
    let _answer = call_later(&live, "POST", restart_path(&agent.agent_id));
    let operation_id = agent.request().await;
    let recording = Recording {
        tracker,
        hub: live.services.hub.clone(),
        steps: Mutex::default(),
        wait: Mutex::default(),
    };
    shutdown::run(
        &recording,
        Budgets {
            grace: Duration::from_secs(10),
            terminal: Duration::from_secs(1),
            reserve: Duration::from_secs(5),
        },
    )
    .await
    .expect("the shutdown is clean");
    assert_eq!(
        *recording.steps.lock().unwrap(),
        ["close_admission", "drain", "wait"]
    );
    let waited = recording.wait.lock().unwrap().expect("the wait ran");
    assert!(
        waited < PROMPT,
        "the wait ended on its deadline ({waited:?}), not because the drain woke the dispatch"
    );
    assert_disconnected_row(&live, &operation_id).await;
}
