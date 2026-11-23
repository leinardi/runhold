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

//! The log stream handlers (`internal/api/logs`'s tests): the options bodies, the routing of a
//! service's stream to the leader claimant, and the gates and the lease of an agent's own.

use std::sync::Arc;

use axum::body::Body;
use clock::{Clock, FakeClock};
use jiff::{SignedDuration, Timestamp};
use runhold_protocol::wire::{
    AGENT_LOGS_START_PARAM, ActionRequestPayload, ActionType, AgentLogsStartPayload, Envelope,
    PROTOCOL_VERSION_AGENT_LOGS, PROTOCOL_VERSION_SERVICE_LOGS,
};
use serde::Deserialize;
use sqlx::SqlitePool;
use tokio::sync::mpsc;

use super::Handler;
use crate::api::testing::{FakePresence, Read, read};
use crate::db::testing::memory;
use crate::dispatcher::SharedRouter;
use crate::hub::session::Session;
use crate::hub::streams::{AGENT_STREAM_LEASE, MAX_AGENT_LOG_STREAMS_PER_AGENT};
use crate::hub::{Hub, PingConfig};

/// The enrolled agent of every fixture (`agentLogsAgentID`).
const AGENT_ID: &str = "agent-logs-test";
/// The service a service stream is asked for (`serviceLogsServiceID`).
const SERVICE_ID: &str = "svc-logs-1";

/// A logs handler over a hub on `clock`, with [`AGENT_ID`] enrolled and the router `router`
/// (`newLogsFixture`).
struct Fixture {
    handler: Handler,
    hub: Hub,
    db: SqlitePool,
}

impl Fixture {
    async fn new(router: Option<SharedRouter>, clock: Arc<dyn Clock>) -> Self {
        let db = memory().await;
        crate::hub::testing::enroll(&db, AGENT_ID, "castor").await;
        let hub = Hub::new(
            db.clone(),
            None,
            Arc::clone(&clock),
            Arc::new(crate::metrics::Noop),
            PingConfig::default(),
        );
        let router = router.unwrap_or_else(|| {
            crate::dispatcher::Router::new(
                Arc::new(hub.clone()) as Arc<dyn crate::dispatcher::Presence>
            )
        });
        let handler = Handler::new(
            db.clone(),
            hub.clone(),
            router,
            clock,
            crate::http::body::DEADLINE,
        );
        Self { handler, hub, db }
    }

    /// The fixture with the hub as the router (`newAgentLogsFixture`).
    async fn agent() -> Self {
        Self::new(None, crate::hub::testing::test_clock()).await
    }

    /// The fixture with [`AGENT_ID`] as the leader claimant, nobody confirmed, and the service
    /// seeded (`managerFixture`).
    async fn manager() -> Self {
        let fixture = Self::new(
            Some(FakePresence::claimant(AGENT_ID).router()),
            crate::hub::testing::test_clock(),
        )
        .await;
        seed_service(&fixture.db).await;
        fixture
    }

    /// The agent's live session, its hello at `protocol` (`connect`), and the queue its actions
    /// land in.
    fn connect(&self, protocol: i64) -> mpsc::Receiver<Envelope> {
        let (session, queue) = Session::with_capacity(
            AGENT_ID.to_owned(),
            uuid::Uuid::new_v4().to_string(),
            String::new(),
            64,
        );
        session.record_hello(protocol);
        self.hub.install_session_for_test(&session);
        queue
    }

    async fn start_agent(&self, body: &str) -> Read {
        read(
            self.handler
                .start_agent(AGENT_ID, Body::from(body.to_owned()))
                .await,
        )
        .await
    }

    async fn start_service(&self, service_id: &str, body: &str) -> Read {
        read(
            self.handler
                .start_service(service_id, Body::from(body.to_owned()))
                .await,
        )
        .await
    }
}

async fn seed_service(db: &SqlitePool) {
    sqlx::query(
        "INSERT INTO services (service_id, name, mode, image_ref, collected_at) \
         VALUES (?, 'svc', 'replicated', 'nginx:1.27', '2026-11-20T10:00:00Z')",
    )
    .bind(SERVICE_ID)
    .execute(db)
    .await
    .expect("the service is seeded");
}

/// A container stream's answer to `body` on a database with no container (`logs.New(queries,
/// nil, nil)`): 404 once the body passes.
async fn start_container(body: &str) -> Read {
    let fixture = Fixture::new(
        Some(FakePresence::no_sessions().router()),
        crate::hub::testing::test_clock(),
    )
    .await;
    read(
        fixture
            .handler
            .start_container("c1", Body::from(body.to_owned()))
            .await,
    )
    .await
}

/// The action the agent's queue holds next.
fn next_action(queue: &mut mpsc::Receiver<Envelope>) -> ActionRequestPayload {
    queue
        .try_recv()
        .expect("an action was queued")
        .payload::<ActionRequestPayload>()
        .expect("an action request")
}

fn stream_id(answer: &Read) -> String {
    answer.json()["streamId"]
        .as_str()
        .expect("a stream ID")
        .to_owned()
}

/// One row of the Go run: a route, a body, and Go's answer.
#[derive(Debug, Deserialize)]
struct GoRow {
    route: String,
    body: String,
    status: u16,
    response: String,
}

/// Every body of the Go run, on each route, answers Go's status and body: the decoder's refusals
/// (syntax, trailing data, `More()`'s closing-bracket pass, wrong types, unknown keys on the
/// agent route), the tail and window checks, and the bodies that pass to the lookup.
#[tokio::test]
async fn bodies_answer_as_gos_handlers() {
    let rows: Vec<GoRow> = include_str!("../testdata/logs_go_bodies.jsonl")
        .lines()
        .map(|line| serde_json::from_str(line).expect("a Go row"))
        .collect();
    assert_eq!(rows.len(), 158, "every row of the Go run");
    for row in rows {
        let answer = match row.route.as_str() {
            "container" => start_container(&row.body).await,
            "service" => {
                let fixture = Fixture::new(
                    Some(FakePresence::no_sessions().router()),
                    crate::hub::testing::test_clock(),
                )
                .await;
                fixture.start_service("x", &row.body).await
            }
            "agent" => Fixture::agent().await.start_agent(&row.body).await,
            other => panic!("route {other}"),
        };
        assert_eq!(
            (answer.status, answer.body.as_str()),
            (row.status, row.response.as_str()),
            "{} {:?}",
            row.route,
            row.body
        );
    }
}

/// Go: `TestStartContainerLogs_InvalidBody`
#[tokio::test]
async fn start_container_logs_invalid_body() {
    let answer = start_container("{not json").await;
    assert_eq!(
        (answer.status, answer.code()),
        (400, "invalid_body".to_owned())
    );
}

/// A single decode ignores what follows the value; the handler refuses it instead.
/// Go: `TestStartContainerLogs_TrailingGarbage`
#[tokio::test]
async fn start_container_logs_trailing_garbage() {
    for body in [r#"{"tail":"50"}{"tail":"60"}"#, r#"{"tail":"50"}garbage"#] {
        let answer = start_container(body).await;
        assert_eq!(
            (answer.status, answer.code()),
            (400, "invalid_body".to_owned()),
            "{body}"
        );
    }
}

/// Go: `TestStartContainerLogs_InvalidTail`
#[tokio::test]
async fn start_container_logs_invalid_tail() {
    for body in [
        r#"{"tail":"-1"}"#,
        r#"{"tail":"soon"}"#,
        r#"{"tail":"1.5"}"#,
    ] {
        let answer = start_container(body).await;
        assert_eq!(
            (answer.status, answer.code()),
            (400, "invalid_param".to_owned()),
            "{body}"
        );
    }
}

/// `all` is a valid tail: the missing container's 404, not a 400, proves the body passed.
/// Go: `TestStartContainerLogs_TailAll`
#[tokio::test]
async fn start_container_logs_tail_all() {
    let answer = start_container(r#"{"tail":"all"}"#).await;
    assert_eq!(answer.status, 404, "{}", answer.body);
}

/// Go: `TestStartContainerLogs_InvalidSinceUntil`
#[tokio::test]
async fn start_container_logs_invalid_since_until() {
    for body in [
        r#"{"since":"not-a-timestamp"}"#,
        r#"{"until":"not-a-timestamp"}"#,
        r#"{"since":"2026-01-02T00:00:00Z","until":"2026-01-01T00:00:00Z"}"#,
    ] {
        let answer = start_container(body).await;
        assert_eq!(
            (answer.status, answer.code()),
            (400, "invalid_param".to_owned()),
            "{body}"
        );
    }
}

/// An absent body is not an invalid one: it passes to the lookup.
/// Go: `TestStartContainerLogs_NoBody_DefaultsPreserved`
#[tokio::test]
async fn start_container_logs_no_body_defaults_preserved() {
    let answer = start_container("").await;
    assert_eq!(answer.status, 404, "{}", answer.body);
}

/// Go: `TestStartServiceLogs_InvalidBody`
#[tokio::test]
async fn start_service_logs_invalid_body() {
    let answer = Fixture::manager()
        .await
        .start_service(SERVICE_ID, "{not json")
        .await;
    assert_eq!(
        (answer.status, answer.code()),
        (400, "invalid_body".to_owned())
    );
}

/// With no connected agent claiming the Swarm leadership there is no manager to ask.
/// Go: `TestStartServiceLogs_NoManager`
#[tokio::test]
async fn start_service_logs_no_manager() {
    let fixture = Fixture::new(
        Some(FakePresence::no_sessions().router()),
        crate::hub::testing::test_clock(),
    )
    .await;
    seed_service(&fixture.db).await;
    let answer = fixture.start_service(SERVICE_ID, "").await;
    assert_eq!(
        (answer.status, answer.code()),
        (502, "no_manager".to_owned())
    );
}

/// Go: `TestStartServiceLogs_UnknownService`
#[tokio::test]
async fn start_service_logs_unknown_service() {
    let answer = Fixture::manager().await.start_service("nobody", "").await;
    assert_eq!(answer.status, 404);
}

/// Go: `TestStartServiceLogs_OldAgentIsRefused`
#[tokio::test]
async fn start_service_logs_old_agent_is_refused() {
    let fixture = Fixture::manager().await;
    let _queue = fixture.connect(PROTOCOL_VERSION_SERVICE_LOGS - 1);
    let answer = fixture.start_service(SERVICE_ID, "").await;
    assert_eq!(
        (answer.status, answer.code()),
        (409, "agent_unsupported".to_owned())
    );
}

/// Go: `TestStartServiceLogs_ManagerNotConnected`
#[tokio::test]
async fn start_service_logs_manager_not_connected() {
    let answer = Fixture::manager().await.start_service(SERVICE_ID, "").await;
    assert_eq!(
        (answer.status, answer.code()),
        (502, "agent_unavailable".to_owned())
    );
}

/// The start action reaches the leader claimant though its claim is not confirmed, with the
/// body's options and the default timestamps.
/// Go: `TestStartServiceLogs_AsksTheLeaderClaimant`
#[tokio::test]
async fn start_service_logs_asks_the_leader_claimant() {
    let fixture = Fixture::manager().await;
    let mut queue = fixture.connect(PROTOCOL_VERSION_SERVICE_LOGS);
    let answer = fixture
        .start_service(
            SERVICE_ID,
            r#"{"tail":"20","follow":false,"since":"2026-03-01T09:00:00Z","until":"2026-03-01T10:00:00Z"}"#,
        )
        .await;
    assert_eq!(answer.status, 200, "{}", answer.body);
    let action = next_action(&mut queue);
    let stream = stream_id(&answer);
    assert_eq!(action.action, ActionType::ServiceLogsStart);
    assert_eq!(action.target_id, SERVICE_ID);
    let want = [
        ("follow", "false"),
        ("since", "2026-03-01T09:00:00Z"),
        ("stream_id", stream.as_str()),
        ("tail", "20"),
        ("timestamps", "true"),
        ("until", "2026-03-01T10:00:00Z"),
    ];
    let got: Vec<(&str, &str)> = action
        .params
        .iter()
        .map(|(key, value)| (key.as_str(), value.as_str()))
        .collect();
    assert_eq!(got, want);
}

/// Go: `TestStartAgentLogs_RejectsAMalformedBody`
#[tokio::test]
async fn start_agent_logs_rejects_a_malformed_body() {
    for body in [
        "{not json",
        r#"{"tail":5}garbage"#,
        r#"{"since":"2026-01-01T00:00:00Z"}"#,
        r#"{"tail":"all"}"#,
    ] {
        let answer = Fixture::agent().await.start_agent(body).await;
        assert_eq!(
            (answer.status, answer.code()),
            (400, "invalid_body".to_owned()),
            "{body}"
        );
    }
}

/// Go: `TestStartAgentLogs_RejectsANegativeTail`
#[tokio::test]
async fn start_agent_logs_rejects_a_negative_tail() {
    let answer = Fixture::agent().await.start_agent(r#"{"tail":-1}"#).await;
    assert_eq!(
        (answer.status, answer.code()),
        (400, "invalid_param".to_owned())
    );
}

/// Go: `TestStartAgentLogs_UnknownAgent`
#[tokio::test]
async fn start_agent_logs_unknown_agent() {
    let fixture = Fixture::agent().await;
    let answer = read(fixture.handler.start_agent("nobody", Body::empty()).await).await;
    assert_eq!(answer.status, 404);
}

/// Go: `TestStartAgentLogs_AgentNotConnected`
#[tokio::test]
async fn start_agent_logs_agent_not_connected() {
    let answer = Fixture::agent().await.start_agent("").await;
    assert_eq!(
        (answer.status, answer.code()),
        (502, "agent_unavailable".to_owned())
    );
}

/// The stored row can name a newer protocol than the live session speaks, an agent downgraded
/// and reconnected; the session is what the agent answers with.
/// Go: `TestStartAgentLogs_TheLiveSessionDecidesSupport`
#[tokio::test]
async fn start_agent_logs_the_live_session_decides_support() {
    let fixture = Fixture::agent().await;
    let _queue = fixture.connect(PROTOCOL_VERSION_AGENT_LOGS - 1);
    sqlx::query("UPDATE agents SET protocol_version = ? WHERE agent_id = ?")
        .bind(PROTOCOL_VERSION_AGENT_LOGS)
        .bind(AGENT_ID)
        .execute(&fixture.db)
        .await
        .expect("the stored protocol version is set");
    let answer = fixture.start_agent("").await;
    assert_eq!(
        (answer.status, answer.code()),
        (409, "agent_unsupported".to_owned())
    );
}

/// Go: `TestStartAgentLogs_StartsAndAsksTheAgentWithDefaults`
#[tokio::test]
async fn start_agent_logs_starts_and_asks_the_agent_with_defaults() {
    let fixture = Fixture::agent().await;
    let mut queue = fixture.connect(PROTOCOL_VERSION_AGENT_LOGS);
    let answer = fixture.start_agent("").await;
    assert_eq!(answer.status, 200, "{}", answer.body);
    let action = next_action(&mut queue);
    let start: AgentLogsStartPayload = serde_json::from_str(
        action
            .params
            .get(AGENT_LOGS_START_PARAM)
            .expect("the start parameter"),
    )
    .expect("a start payload");
    assert_eq!(action.action, ActionType::AgentLogsStart);
    assert_eq!(action.target_id, AGENT_ID);
    assert_eq!(
        start,
        AgentLogsStartPayload {
            stream_id: stream_id(&answer),
            tail: 500,
            follow: true,
        }
    );
}

/// Go: `TestStartAgentLogs_FifthStreamIsRefused`
#[tokio::test]
async fn start_agent_logs_fifth_stream_is_refused() {
    let fixture = Fixture::agent().await;
    let _queue = fixture.connect(PROTOCOL_VERSION_AGENT_LOGS);
    for stream in 1..=MAX_AGENT_LOG_STREAMS_PER_AGENT {
        let answer = fixture.start_agent("").await;
        assert_eq!(answer.status, 200, "stream {stream}: {}", answer.body);
    }
    let answer = fixture.start_agent("").await;
    assert_eq!(
        (answer.status, answer.code()),
        (429, "too_many_streams".to_owned())
    );
}

/// A stream whose browser went away without stopping it is reclaimed once its lease runs out, so
/// it cannot keep the agent's four slots full; a renewed one keeps its slot.
/// Go: `TestStartAgentLogs_AbandonedStreamsDoNotHoldTheCap`
#[tokio::test]
async fn start_agent_logs_abandoned_streams_do_not_hold_the_cap() {
    let clock = Arc::new(FakeClock::new(
        "2026-06-03T14:00:00Z"
            .parse::<Timestamp>()
            .expect("a timestamp"),
    ));
    let fixture = Fixture::new(None, Arc::clone(&clock) as Arc<dyn Clock>).await;
    let _queue = fixture.connect(PROTOCOL_VERSION_AGENT_LOGS);
    let mut stream_ids = Vec::new();
    for _ in 0..MAX_AGENT_LOG_STREAMS_PER_AGENT {
        let answer = fixture.start_agent("").await;
        assert_eq!(answer.status, 200, "{}", answer.body);
        stream_ids.push(stream_id(&answer));
    }
    assert_eq!(fixture.start_agent("").await.status, 429);

    let renewed = read(fixture.handler.renew(&stream_ids[0])).await;
    assert_eq!(renewed.status, 204, "renew an open stream");
    let unknown = read(fixture.handler.renew("never-started")).await;
    assert_eq!(unknown.status, 404, "renew an unknown stream");

    clock.advance(AGENT_STREAM_LEASE + SignedDuration::from_secs(1));
    assert_eq!(fixture.start_agent("").await.status, 200);
}

/// The stop unregisters the stream and tells its agent; a second stop finds nothing.
#[tokio::test]
async fn stop_unregisters_and_tells_the_agent() {
    let fixture = Fixture::agent().await;
    let mut queue = fixture.connect(PROTOCOL_VERSION_AGENT_LOGS);
    let started = fixture.start_agent("").await;
    let stream = stream_id(&started);
    let _start = next_action(&mut queue);

    let stopped = read(fixture.handler.stop(&stream)).await;
    assert_eq!((stopped.status, stopped.body.as_str()), (204, ""));
    let stop = next_action(&mut queue);
    assert_eq!(stop.action, ActionType::LogsStop);
    assert_eq!(stop.params.get("stream_id"), Some(&stream));
    assert_eq!(read(fixture.handler.stop(&stream)).await.status, 404);
}
