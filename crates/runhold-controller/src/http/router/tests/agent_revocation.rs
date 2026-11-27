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

//! A revocation through the whole router: the credential, the live session and re-enrollment
//! (`internal/server/agent_revocation_test.go`).

use std::time::Duration;

use futures_util::StreamExt as _;

use super::agent_flow::{Live, live, live_on};
use super::*;
use crate::db::repo::agents;

/// How long a revoked session may take to close.
const WAIT: Duration = Duration::from_secs(5);

/// `POST /api/agents/{agentId}/revoke` (`postRevokeAgent`): the status.
async fn post_revoke(live: &Live, agent_id: &str) -> StatusCode {
    call(
        &live.router,
        "POST",
        &format!("/api/agents/{agent_id}/revoke"),
    )
    .await
    .status
}

/// Go: `TestAgentConnect_RevokedAgentIsRejected`
#[tokio::test]
async fn a_revoked_agent_is_rejected() {
    let live = live().await;
    let (agent_id, token) = live.enroll().await;
    let now: jiff::Timestamp = "2026-11-18T10:00:00Z".parse().expect("a stamp");
    assert!(
        agents::revoke_agent(&live.db, &agent_id, now)
            .await
            .expect("the revoke")
    );
    assert_eq!(
        live.dial_status(&agent_id, &token).await.err(),
        Some(401),
        "a revoked agent opened a session"
    );
}

/// Go: `TestRevokeAgent_EndToEnd`
#[tokio::test]
async fn revoke_agent_end_to_end() {
    let live = live().await;
    let (agent_id, token) = live.enroll().await;
    let mut client = live.connect(&agent_id, &token).await;
    super::agent_flow::wait_registered(&live, &agent_id).await;
    assert_eq!(post_revoke(&live, &agent_id).await, StatusCode::NO_CONTENT);
    let closed = tokio::time::timeout(WAIT, async {
        loop {
            match client.next().await {
                None | Some(Err(_) | Ok(tokio_tungstenite::tungstenite::Message::Close(_))) => {
                    break;
                }
                Some(Ok(_)) => {}
            }
        }
    })
    .await;
    assert!(
        closed.is_ok(),
        "the read timed out instead of failing closed: the revoked session must be closed"
    );
    assert_eq!(live.dial_status(&agent_id, &token).await.err(), Some(401));
    let (same_id, fresh_token) = live.enroll().await;
    assert_eq!(
        same_id, agent_id,
        "re-enrollment must keep the agent's identity"
    );
    assert_ne!(fresh_token, token);
    let _reconnected = live.dial(&same_id, &fresh_token).await;
    let stored = agents::get_agent_by_id(&live.db, &agent_id)
        .await
        .expect("a query")
        .expect("the agent");
    assert!(
        stored.revoked_at.is_none(),
        "re-enrollment clears the revocation"
    );
}

/// Go: `TestRevokeAgent_SurvivesControllerRestart`
#[tokio::test]
async fn revoke_agent_survives_controller_restart() {
    let live = live().await;
    let (agent_id, token) = live.enroll().await;
    assert_eq!(post_revoke(&live, &agent_id).await, StatusCode::NO_CONTENT);
    let restarted = live_on(live.db.clone()).await;
    assert_eq!(
        restarted.dial_status(&agent_id, &token).await.err(),
        Some(401)
    );
}

/// Go: `TestRevokeAgent_RequiresAnExistingLiveAgent`
#[tokio::test]
async fn revoke_agent_requires_an_existing_live_agent() {
    let live = live().await;
    let (agent_id, _) = live.enroll().await;
    assert_eq!(
        post_revoke(&live, "no-such-agent").await,
        StatusCode::NOT_FOUND
    );
    assert_eq!(post_revoke(&live, &agent_id).await, StatusCode::NO_CONTENT);
    assert_eq!(post_revoke(&live, &agent_id).await, StatusCode::CONFLICT);
}

/// The fleet summary's agent counts (`readAgentCounts`).
async fn agent_counts(live: &Live) -> serde_json::Value {
    let answer = call(&live.router, "GET", "/api/controller/status").await;
    assert_eq!(answer.status, StatusCode::OK, "{}", answer.body);
    let body: serde_json::Value = serde_json::from_str(&answer.body).expect("a JSON body");
    let agents = body["agents"].clone();
    assert!(
        agents.is_object(),
        "the summary must have been able to count: {body}"
    );
    agents
}

/// Whether the problems feed carries a row for `agent_id` (`hasAgentProblem`).
async fn has_agent_problem(live: &Live, agent_id: &str) -> bool {
    let answer = call(&live.router, "GET", "/api/problems").await;
    assert_eq!(answer.status, StatusCode::OK, "{}", answer.body);
    let body: serde_json::Value = serde_json::from_str(&answer.body).expect("a JSON body");
    body["items"]
        .as_array()
        .expect("the items")
        .iter()
        .any(|item| item["targetType"] == "agent" && item["targetId"] == agent_id)
}

/// Go: `TestRevokeAgent_IsNotAnOutage`
#[tokio::test]
async fn revoke_agent_is_not_an_outage() {
    let live = live().await;
    let (agent_id, _) = live.enroll().await;

    // An enrolled but never-connected agent is offline, so before the revocation it is a problem
    // and one of the offline count, which is what makes the assertions after it meaningful.
    assert!(has_agent_problem(&live, &agent_id).await);
    let before = agent_counts(&live).await;
    assert_eq!(before["offline"], 1);
    assert_eq!(before["revoked"], 0);

    assert_eq!(post_revoke(&live, &agent_id).await, StatusCode::NO_CONTENT);

    assert!(
        !has_agent_problem(&live, &agent_id).await,
        "a revoked agent must not be reported as a problem"
    );
    let after = agent_counts(&live).await;
    assert_eq!(after["offline"], 0, "a revoked agent is not an offline one");
    assert_eq!(after["total"], 0, "the fleet total excludes revoked agents");
    assert_eq!(after["revoked"], 1);

    // The revocation is still visible where it belongs: on the agent itself.
    let answer = call(&live.router, "GET", "/api/agents").await;
    assert_eq!(answer.status, StatusCode::OK);
    let rows: Vec<serde_json::Value> = serde_json::from_str(&answer.body).expect("the agents");
    assert_eq!(rows.len(), 1);
    assert_eq!(
        rows[0]["status"], "offline",
        "status keeps its connection meaning"
    );
    assert!(
        rows[0]["revokedAt"].is_string(),
        "the agent row carries its revocation: {}",
        rows[0]
    );
}
