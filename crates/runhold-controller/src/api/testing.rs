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

//! What the handler tests share: a response read whole, rows seeded with plain SQL, and the
//! bodies a Go run of the same handlers wrote over the same rows.

use http::header::CONTENT_TYPE;
use http_body_util::BodyExt as _;
use serde::Deserialize;
use serde_json::Value;
use sqlx::SqlitePool;

use super::common::Response;

pub(crate) mod actions;
pub(crate) mod resources;

/// A fixed view of the cluster (`apitest.Presence` and `apitest.NoSessions`): with
/// [`Self::all_connected`] every agent has a session, `session-<agentID>`; the confirmed
/// holder is also a claimant.
#[derive(Debug, Clone, Default)]
pub(crate) struct FakePresence {
    /// Whether every agent reports a session (`Presence`), or none does (`NoSessions`).
    pub(crate) all_connected: bool,
    /// The agent holding confirmed cluster-wide authority.
    pub(crate) authority: Option<String>,
    /// The agent claiming the Swarm leadership without confirmation.
    pub(crate) claimant: Option<String>,
}

impl FakePresence {
    /// `apitest.NoSessions`: nobody is connected and nobody holds or claims anything.
    pub(crate) fn no_sessions() -> Self {
        Self::default()
    }

    /// `apitest.Presence{Claimant: agent_id}`.
    pub(crate) fn claimant(agent_id: &str) -> Self {
        Self {
            all_connected: true,
            authority: None,
            claimant: Some(agent_id.to_owned()),
        }
    }

    /// `apitest.Presence{Authority: agent_id}`.
    pub(crate) fn authority(agent_id: &str) -> Self {
        Self {
            all_connected: true,
            authority: Some(agent_id.to_owned()),
            claimant: None,
        }
    }

    /// The router over this view.
    pub(crate) fn router(self) -> crate::dispatcher::SharedRouter {
        crate::dispatcher::Router::new(std::sync::Arc::new(self))
    }
}

impl crate::dispatcher::Presence for FakePresence {
    fn current_session_id(&self, agent_id: &str) -> Option<String> {
        self.all_connected.then(|| format!("session-{agent_id}"))
    }

    fn cluster_authority_agent_id(&self) -> Option<String> {
        self.authority.clone()
    }

    fn cluster_leader_claim_agent_id(&self) -> Option<String> {
        self.claimant
            .clone()
            .or_else(|| self.cluster_authority_agent_id())
    }
}

/// A dispatcher over `hub` and `db`, recording through a plain auditor.
pub(crate) fn dispatcher(db: &SqlitePool, hub: crate::hub::Hub) -> crate::dispatcher::Dispatcher {
    use std::sync::Arc;
    let publisher: Arc<dyn crate::audit::AuditPublisher> =
        Arc::new(crate::audit::Auditor::new(db.clone(), None, None));
    crate::dispatcher::Dispatcher::new(
        hub,
        db.clone(),
        publisher,
        crate::dispatcher::Tracker::new(),
        Arc::new(crate::metrics::Noop),
        crate::hub::testing::test_clock(),
    )
}

/// A hub on `db` no agent connects to, for a handler whose test reaches no agent.
pub(crate) fn idle_hub(db: &SqlitePool) -> crate::hub::Hub {
    crate::hub::Hub::new(
        db.clone(),
        None,
        crate::hub::testing::test_clock(),
        std::sync::Arc::new(crate::metrics::Noop),
        crate::hub::PingConfig::default(),
    )
}

/// A reader whose hub no agent connects to and whose router sees nobody, for a handler test that
/// reaches no agent.
pub(crate) fn idle_reader(db: &SqlitePool) -> super::common::inspect::Reader {
    super::common::inspect::Reader {
        dispatcher: dispatcher(db, idle_hub(db)),
        router: FakePresence::no_sessions().router(),
    }
}

/// What an agent answering one action saw: the action and its target, and its parameters; and
/// its socket, held so the session outlives the answer until the test drops it.
#[derive(Debug)]
pub(crate) struct Asked {
    pub(crate) action: String,
    pub(crate) target_id: String,
    pub(crate) params: Value,
    pub(crate) _client: crate::hub::testing::Client,
}

/// Answers the next action request `client` reads with `inline` as its output, and hands back
/// what it was asked (`apitest.AnswerOnce`).
pub(crate) fn answer_once(
    client: crate::hub::testing::Client,
    inline: Vec<u8>,
) -> tokio::task::JoinHandle<Asked> {
    use runhold_protocol::wire::{ActionResultPayload, ActionStatus, OutputRef};
    answer_with(
        client,
        ActionResultPayload {
            status: ActionStatus::Success,
            output_ref: Some(OutputRef {
                inline,
                ..OutputRef::default()
            }),
            ..ActionResultPayload::default()
        },
    )
}

/// Answers the next action request with a failure carrying `code` and `message`
/// (`apitest.FailOnce`).
pub(crate) fn fail_once(
    client: crate::hub::testing::Client,
    code: runhold_protocol::wire::ErrorCode,
    message: &str,
) -> tokio::task::JoinHandle<Asked> {
    use runhold_protocol::wire::{ActionResultPayload, ActionStatus, ErrorPayload};
    answer_with(
        client,
        ActionResultPayload {
            status: ActionStatus::Failure,
            error: Some(ErrorPayload {
                code,
                message: message.to_owned(),
            }),
            ..ActionResultPayload::default()
        },
    )
}

/// Answers the next action request with a failure that says nothing
/// (`apitest.FailOnceWithoutDetail`).
pub(crate) fn fail_once_without_detail(
    client: crate::hub::testing::Client,
) -> tokio::task::JoinHandle<Asked> {
    use runhold_protocol::wire::{ActionResultPayload, ActionStatus};
    answer_with(
        client,
        ActionResultPayload {
            status: ActionStatus::Failure,
            ..ActionResultPayload::default()
        },
    )
}

/// Answers the next action request `client` reads with `answer`, under the request's operation,
/// and hands back what it was asked.
pub(crate) fn answer_with(
    mut client: crate::hub::testing::Client,
    mut answer: runhold_protocol::wire::ActionResultPayload,
) -> tokio::task::JoinHandle<Asked> {
    use crate::hub::testing::{self, SESSION_WAIT};
    use runhold_protocol::wire::MessageType;
    tokio::spawn(async move {
        let request = loop {
            let envelope = testing::read(&mut client, SESSION_WAIT).await;
            if envelope.message_type == MessageType::ActionRequest {
                break envelope;
            }
        };
        let payload: Value = serde_json::from_str(
            request
                .payload
                .as_deref()
                .map_or("null", serde_json::value::RawValue::get),
        )
        .expect("a payload");
        answer.operation_id.clone_from(&request.id);
        testing::write(
            &mut client,
            &testing::envelope(MessageType::ActionResult, &request.id, &answer),
        )
        .await;
        Asked {
            action: payload["action"].as_str().unwrap_or_default().to_owned(),
            target_id: payload["targetId"].as_str().unwrap_or_default().to_owned(),
            params: payload["params"].clone(),
            _client: client,
        }
    })
}

/// A hub served on loopback over `db`, each of `agent_ids` enrolled and connected, in order.
pub(crate) async fn served(
    db: &SqlitePool,
    agent_ids: &[&str],
) -> (
    crate::hub::testing::Fixture,
    Vec<crate::hub::testing::Client>,
) {
    for agent_id in agent_ids {
        let enrolled: i64 = sqlx::query_scalar("SELECT COUNT(*) FROM agents WHERE agent_id = ?")
            .bind(agent_id)
            .fetch_one(db)
            .await
            .expect("the agents count");
        if enrolled == 0 {
            crate::hub::testing::enroll(db, agent_id, agent_id).await;
        }
    }
    let fixture =
        crate::hub::testing::serve_on(db.clone(), crate::hub::testing::Options::default()).await;
    let mut clients = Vec::with_capacity(agent_ids.len());
    for agent_id in agent_ids {
        clients.push(fixture.dial(agent_id).await);
    }
    (fixture, clients)
}

/// A reader through `hub`'s sessions, routed by `presence`.
pub(crate) fn reader(
    db: &SqlitePool,
    hub: crate::hub::Hub,
    presence: FakePresence,
) -> super::common::inspect::Reader {
    super::common::inspect::Reader {
        dispatcher: dispatcher(db, hub),
        router: presence.router(),
    }
}

/// How many audit rows `db` holds (`apitest.RequireNoAuditRows`'s count).
pub(crate) async fn audit_rows(db: &SqlitePool) -> i64 {
    sqlx::query_scalar("SELECT COUNT(*) FROM audit_events")
        .fetch_one(db)
        .await
        .expect("the audit rows count")
}

/// A response read whole.
#[derive(Debug)]
pub(crate) struct Read {
    pub(crate) status: u16,
    pub(crate) content_type: String,
    pub(crate) body: String,
}

impl Read {
    /// The body as JSON.
    pub(crate) fn json(&self) -> Value {
        serde_json::from_str(&self.body)
            .unwrap_or_else(|error| panic!("body {:?}: {error}", self.body))
    }

    /// The error envelope's code.
    pub(crate) fn code(&self) -> String {
        self.json()["code"].as_str().unwrap_or_default().to_owned()
    }
}

/// Reads `response` whole.
pub(crate) async fn read(response: Response) -> Read {
    let status = response.status().as_u16();
    let content_type = response
        .headers()
        .get(CONTENT_TYPE)
        .and_then(|value| value.to_str().ok())
        .unwrap_or_default()
        .to_owned();
    let bytes = response
        .into_body()
        .collect()
        .await
        .expect("the body reads")
        .to_bytes();
    Read {
        status,
        content_type,
        body: String::from_utf8(bytes.to_vec()).expect("a UTF-8 body"),
    }
}

/// Runs each statement of `seed` on `db`.
pub(crate) async fn seed(db: &SqlitePool, seed: &[&'static str]) {
    for statement in seed {
        sqlx::query(*statement)
            .execute(db)
            .await
            .unwrap_or_else(|error| panic!("seed: {error}\n{statement}"));
    }
}

/// One request of a Go run and what Go answered it: the path, the status, the content type and
/// the body, byte for byte.
#[derive(Debug, Deserialize)]
#[serde(rename_all = "camelCase")]
pub(crate) struct GoBody {
    pub(crate) path: String,
    pub(crate) status: u16,
    pub(crate) content_type: String,
    pub(crate) body: String,
}

/// The rows of a Go run's output, one JSON object per line.
pub(crate) fn go_bodies(lines: &str) -> Vec<GoBody> {
    lines
        .lines()
        .map(|line| serde_json::from_str(line).expect("a Go body row"))
        .collect()
}

/// The path and the query of `target` (`/api/containers?limit=2`).
pub(crate) fn split_target(target: &str) -> (&str, Option<&str>) {
    match target.split_once('?') {
        Some((path, query)) => (path, Some(query)),
        None => (target, None),
    }
}

/// Asserts that `got` is what Go answered for `want`'s request.
pub(crate) fn assert_go_body(got: &Read, want: &GoBody) {
    assert_eq!(got.status, want.status, "{}: status", want.path);
    assert_eq!(
        got.content_type, want.content_type,
        "{}: content type",
        want.path
    );
    assert_eq!(got.body, want.body, "{}: body", want.path);
}
