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

//! The config inspect (`inspect_test.go`): a read through the unaudited path, on the leader
//! claimant.

use super::Handler;
use crate::api::testing::resources::sessionless_projector;
use crate::api::testing::{FakePresence, answer_once, audit_rows, read, reader, served};
use crate::db::testing::memory;

/// The manager that claims the leadership without confirmation (`resourceremovetest.AgentID`).
const CLAIMANT: &str = "agent-claimant";

/// The inspect of `con-1`, its claimant answering `inline`: the answer, the action and its
/// target.
async fn inspect(inline: &[u8]) -> (crate::api::testing::Read, String, String, sqlx::SqlitePool) {
    let db = memory().await;
    crate::hub::testing::enroll(&db, CLAIMANT, CLAIMANT).await;
    sqlx::query(
        "INSERT INTO configs (config_id, agent_id, name, collected_at) \
         VALUES ('con-1', ?, 'app.conf', '2026-11-20T10:00:00Z')",
    )
    .bind(CLAIMANT)
    .execute(&db)
    .await
    .expect("seed config");
    let (fixture, mut clients) = served(&db, &[CLAIMANT]).await;
    let asked = answer_once(clients.remove(0), inline.to_vec());
    let handler = Handler::new(
        db.clone(),
        sessionless_projector(&db),
        reader(&db, fixture.hub.clone(), FakePresence::claimant(CLAIMANT)),
    );
    let answer = read(handler.inspect("con-1").await).await;
    let asked = asked.await.expect("the claimant answered");
    (answer, asked.action, asked.target_id, db)
}

/// An inspect goes through the unaudited path, never the audited one, and to the leader claimant
/// without waiting for the claim to be confirmed.
/// Go: `TestConfigsInspect_GoesThroughCallUnaudited`
#[tokio::test]
async fn configs_inspect_goes_through_call_unaudited() {
    let (answer, action, target, db) = inspect(b"{}").await;
    assert_eq!(answer.status, 200, "{}", answer.body);
    assert_eq!(
        (action.as_str(), target.as_str()),
        ("inspect.config", "con-1")
    );
    assert_eq!(audit_rows(&db).await, 0);
}

/// An agent older than the one that redacts a config at the source still sends `Spec.Data`; the
/// controller redacts it again, so no agent version decides whether the payload leaves.
/// Go: `TestConfigsInspect_RedactsThePayloadAnOlderAgentSends`
#[tokio::test]
async fn configs_inspect_redacts_the_payload_an_older_agent_sends() {
    let (answer, _, _, _) =
        inspect(br#"{"ID":"con-1","Spec":{"Name":"app.conf","Data":"cGFzc3dvcmQ9aHVudGVyMg=="}}"#)
            .await;
    assert_eq!(answer.status, 200, "{}", answer.body);
    let doc = answer.json();
    assert_eq!(doc["Spec"]["Data"], "[redacted]");
    assert_eq!(doc["Spec"]["Name"], "app.conf");
}
