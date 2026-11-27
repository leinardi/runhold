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

//! The node inspect (`handler_test.go`'s inspect tests), on a served hub whose agent answers the
//! read, and every body of a Go run of the same documents.

use serde::Deserialize;
use serde_json::Value;
use sqlx::SqlitePool;

use super::{TEST_AGENT_ID, TEST_NODE_ID, TEST_STALE_AFTER, clock, seed_bound_node};
use crate::api::nodes::Handler;
use crate::api::testing::{Read, answer_once, audit_rows, dispatcher, read};
use crate::hub::testing::{self, Fixture, Options};

/// A served hub over a node bound to [`TEST_AGENT_ID`], that agent connected with `status` and
/// `last_seen_at` (`None`: never seen), answering the next action with `inline`; the inspect's
/// answer, and the action the agent was asked.
async fn inspect(
    status: &str,
    last_seen_at: Option<&str>,
    inline: &str,
) -> (Read, String, SqlitePool) {
    let db = crate::db::testing::memory().await;
    seed_bound_node(&db).await;
    let fixture: Fixture = testing::serve_on(db.clone(), Options::default()).await;
    let mut client = fixture.dial(TEST_AGENT_ID).await;
    // The agent claims its node again: the dial's own hello names none.
    let claim = runhold_protocol::wire::HelloPayload {
        docker_available: true,
        swarm_role: "worker".to_owned(),
        self_node_id: TEST_NODE_ID.to_owned(),
        protocol_version: runhold_protocol::wire::PROTOCOL_VERSION,
        ..runhold_protocol::wire::HelloPayload::default()
    };
    testing::write(
        &mut client,
        &testing::envelope(
            runhold_protocol::wire::MessageType::Hello,
            "hello-2",
            &claim,
        ),
    )
    .await;
    testing::sync_session(&fixture.hub, &mut client).await;
    // After the dial, which marks the agent online and seen.
    sqlx::query("UPDATE agents SET status = ?, last_seen_at = ? WHERE agent_id = ?")
        .bind(status)
        .bind(last_seen_at)
        .bind(TEST_AGENT_ID)
        .execute(&db)
        .await
        .expect("the agent's status is set");
    let asked = answer_once(client, inline.as_bytes().to_vec());
    let handler = Handler::new(
        db.clone(),
        dispatcher(&db, fixture.hub.clone()),
        TEST_STALE_AFTER,
        clock(),
    );
    let answer = read(handler.inspect(TEST_NODE_ID).await).await;
    let action = asked.await.expect("the agent answered").action;
    (answer, action, db)
}

/// The engine document passes through, read through the unaudited path, and the Runhold block
/// carries the agent's status, its own heartbeat and a note while it is not online.
/// Go: `TestNodeInspectIsDecoratedWithTheAgentsView`
#[tokio::test]
async fn node_inspect_is_decorated_with_the_agents_view() {
    let (answer, action, db) = inspect(
        "degraded",
        Some("2026-09-01T12:00:00Z"),
        r#"{"ID":"ENGINE","NCPU":8}"#,
    )
    .await;
    assert_eq!(answer.status, 200, "{}", answer.body);
    let doc: Value = answer.json();
    assert_eq!(
        (doc["ID"].as_str(), doc["NCPU"].as_i64()),
        (Some("ENGINE"), Some(8))
    );
    assert_eq!(action, "inspect.node");
    assert_eq!(audit_rows(&db).await, 0);
    let block = &doc["Runhold"];
    assert_eq!(block["agentStatus"], "degraded");
    assert!(block["note"].as_str().is_some_and(|note| !note.is_empty()));
    assert_eq!(block["lastSeenAt"], "2026-09-01T12:00:00Z");
}

/// Go: `TestNodeInspectRejectsANonObjectPayload`
#[tokio::test]
async fn node_inspect_rejects_a_non_object_payload() {
    for inline in ["[1,2]", r#""text""#, "not json", "null"] {
        let (answer, _, _) = inspect("online", None, inline).await;
        assert_eq!(
            (answer.status, answer.code()),
            (502, "bad_agent_output".to_owned()),
            "{inline}"
        );
    }
}

/// One row of the Go run.
#[derive(Debug, Deserialize)]
#[serde(rename_all = "camelCase")]
struct GoRow {
    agent_status: String,
    inline: String,
    status: u16,
    content_type: String,
    body: String,
}

/// Every document of the Go run answers Go's bytes: the keys sorted, the values compacted and
/// escaped as Go's encoder writes them, the Runhold block replacing a key of its name, and the
/// refusals of what is not an object.
#[tokio::test]
async fn node_inspect_bodies_are_gos() {
    let rows: Vec<GoRow> = include_str!("../../testdata/node_inspect_go_bodies.jsonl")
        .lines()
        .map(|line| serde_json::from_str(line).expect("a Go row"))
        .collect();
    assert_eq!(rows.len(), 24, "every row of the Go run");
    for row in rows {
        // The Go run stamped the heartbeat of the online agent only.
        let seen = (row.agent_status == "online").then_some("2026-09-01T12:00:00.0000005Z");
        let (answer, _, _) = inspect(&row.agent_status, seen, &row.inline).await;
        assert_eq!(
            (
                answer.status,
                answer.content_type.as_str(),
                answer.body.as_str()
            ),
            (row.status, row.content_type.as_str(), row.body.as_str()),
            "{} {:?}",
            row.agent_status,
            row.inline
        );
    }
}
