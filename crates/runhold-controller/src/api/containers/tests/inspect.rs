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

//! The container inspect (`actions_test.go`'s inspect tests): a read through the unaudited
//! `Dispatcher::call`, redacted, on a live agent session.

use runhold_protocol::wire::{ActionResultPayload, ActionStatus, MessageType, OutputRef};
use serde_json::Value;
use tokio::task::JoinHandle;

use super::{dispatcher, seed_container};
use crate::api::containers::Handler;
use crate::api::testing::{Read, read};
use crate::db::repo::containers::UpsertContainer;
use crate::hub::testing::{self, Client, Fixture, SESSION_WAIT};

/// A served hub, its agent connected, and a container of that agent's.
async fn fixture(container_id: &str) -> (Fixture, Client) {
    let fixture = testing::setup(testing::Options::default()).await;
    seed_container(
        &fixture.db,
        UpsertContainer {
            container_id: container_id.to_owned(),
            agent_id: Some(fixture.agent_id.to_owned()),
            name: "inspected".to_owned(),
            image_ref: "nginx:latest".to_owned(),
            status: "running".to_owned(),
            ..UpsertContainer::default()
        },
    )
    .await;
    let client = fixture.dial(fixture.agent_id).await;
    (fixture, client)
}

/// Answers the next action request with `inline` as its output, and hands back the action it
/// asked for (`apitest.AnswerOnce`).
fn answer_once(mut client: Client, inline: &'static [u8]) -> JoinHandle<String> {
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
        let answer = ActionResultPayload {
            status: ActionStatus::Success,
            output_ref: Some(OutputRef {
                inline: inline.to_vec(),
                ..OutputRef::default()
            }),
            ..ActionResultPayload::default()
        };
        testing::write(
            &mut client,
            &testing::envelope(MessageType::ActionResult, &request.id, &answer),
        )
        .await;
        payload["action"].as_str().unwrap_or_default().to_owned()
    })
}

async fn inspect(fixture: &Fixture, container_id: &str) -> Read {
    let handler = Handler::new(
        fixture.db.clone(),
        dispatcher(&fixture.db, fixture.hub.clone()),
        None,
        super::clock(),
    );
    read(handler.inspect(container_id).await).await
}

async fn audit_rows(fixture: &Fixture) -> i64 {
    sqlx::query_scalar("SELECT COUNT(*) FROM audit_events")
        .fetch_one(&fixture.db)
        .await
        .expect("the audit rows count")
}

/// A document that cannot be read cannot be redacted, so none of it is sent.
/// Go: `TestContainerInspect_RefusesAPayloadItCannotRedact`
#[tokio::test]
async fn container_inspect_refuses_a_payload_it_cannot_redact() {
    let (fixture, client) = fixture("ctr-garbled").await;
    let answered = answer_once(client, br#"{"Config":{"Env":["API_KEY=secret"]"#);
    let answer = inspect(&fixture, "ctr-garbled").await;
    assert_eq!(answer.status, 502);
    assert!(!answer.body.contains("secret"), "{}", answer.body);
    answered.await.expect("the agent answered");
}

/// The document comes back redacted, and the audit log is left as it was.
/// Go: `TestContainerInspect_ReturnsTheDocumentUnaudited`
#[tokio::test]
async fn container_inspect_returns_the_document_unaudited() {
    let (fixture, client) = fixture("ctr-inspect").await;
    let answered = answer_once(
        client,
        br#"{"Id":"ctr-inspect","Config":{"Env":["API_KEY=secret","PATH=/usr/bin"]},"HostConfig":{"LogConfig":{"Type":"loki","Config":{"loki-url":"https://u:p@loki","max-file":"3"}}}}"#,
    );
    let answer = inspect(&fixture, "ctr-inspect").await;
    assert_eq!(answer.status, 200, "{}", answer.body);
    assert_eq!(
        answer.body,
        concat!(
            r#"{"Config":{"Env":["API_KEY=[redacted]","PATH=[redacted]"]},"#,
            r#""HostConfig":{"LogConfig":{"Config":{"loki-url":"[redacted]","max-file":"3"},"Type":"loki"}},"#,
            r#""Id":"ctr-inspect"}"#
        )
    );
    assert_eq!(answer.content_type, "application/json");
    let action = answered.await.expect("the agent answered");
    assert_eq!(action, "inspect.container");
    assert_eq!(audit_rows(&fixture).await, 0);
}

/// A container no agent reports cannot be inspected: 502 `no_agent`, and nothing dispatched.
#[tokio::test]
async fn container_inspect_without_an_agent_is_no_agent() {
    let fixture = testing::setup(testing::Options::default()).await;
    seed_container(
        &fixture.db,
        UpsertContainer {
            container_id: "ctr-orphan".to_owned(),
            name: "orphan".to_owned(),
            status: "running".to_owned(),
            ..UpsertContainer::default()
        },
    )
    .await;
    let answer = inspect(&fixture, "ctr-orphan").await;
    assert_eq!((answer.status, answer.code()), (502, "no_agent".to_owned()));
    let answer = inspect(&fixture, "missing").await;
    assert_eq!(
        (answer.status, answer.code()),
        (404, "not_found".to_owned())
    );
}
