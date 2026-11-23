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

//! The volume inspect (`inspect_test.go`): a read that needs the volume's node.

use super::Handler;
use crate::api::testing::resources::sessionless_projector;
use crate::api::testing::{
    FakePresence, answer_once, audit_rows, idle_reader, read, reader, served,
};
use crate::db::testing::memory;

/// The node the seeded volume lives on (`coveredAgent`).
const COVERED_AGENT: &str = "agent-1";

async fn seed_volume(db: &sqlx::SqlitePool) {
    crate::hub::testing::enroll(db, COVERED_AGENT, COVERED_AGENT).await;
    sqlx::query(
        "INSERT INTO volumes (volume_name, agent_id, driver, scope, collected_at, first_seen_at) \
         VALUES ('vol-1', ?, 'local', 'local', '2026-11-20T10:00:00Z', '2026-11-20T10:00:00Z')",
    )
    .bind(COVERED_AGENT)
    .execute(db)
    .await
    .expect("seed volume");
}

/// A volume name is not an identity, on a read as on a removal: the same name exists on many
/// nodes holding different data.
/// Go: `TestVolumesInspect_RequiresAgentID`
#[tokio::test]
async fn volumes_inspect_requires_agent_id() {
    let db = memory().await;
    seed_volume(&db).await;
    let handler = Handler::new(db.clone(), sessionless_projector(&db), idle_reader(&db));
    let answer = read(handler.inspect("vol-1", None).await).await;
    assert_eq!(
        (answer.status, answer.code()),
        (400, "agent_id_required".to_owned())
    );
}

/// The bare name reaches the volume's own node, through the unaudited path.
/// Go: `TestVolumesInspect_ReturnsTheDaemonDocumentUnaudited`
#[tokio::test]
async fn volumes_inspect_returns_the_daemon_document_unaudited() {
    let db = memory().await;
    seed_volume(&db).await;
    let (fixture, mut clients) = served(&db, &[COVERED_AGENT]).await;
    let asked = answer_once(clients.remove(0), br#"{"Name":"vol-1"}"#.to_vec());
    let handler = Handler::new(
        db.clone(),
        sessionless_projector(&db),
        reader(
            &db,
            fixture.hub.clone(),
            FakePresence::authority(COVERED_AGENT),
        ),
    );
    let answer = read(handler.inspect("vol-1", Some("agentId=agent-1")).await).await;
    assert_eq!(
        (answer.status, answer.body.as_str()),
        (200, r#"{"Name":"vol-1"}"#)
    );
    let asked = asked.await.expect("the volume's node answered");
    assert_eq!(
        (asked.action.as_str(), asked.target_id.as_str()),
        ("inspect.volume", "vol-1")
    );
    assert_eq!(audit_rows(&db).await, 0);
}

/// Go: `TestVolumesInspect_WrongAgentIsNotFound`
#[tokio::test]
async fn volumes_inspect_wrong_agent_is_not_found() {
    let db = memory().await;
    seed_volume(&db).await;
    let handler = Handler::new(db.clone(), sessionless_projector(&db), idle_reader(&db));
    let answer = read(handler.inspect("vol-1", Some("agentId=agent-2")).await).await;
    assert_eq!(answer.status, 404);
}
