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

//! The revocation fence (`revoke_test.go`).

use std::collections::BTreeMap;
use std::time::Duration;

use runhold_protocol::wire::{
    ActionResultPayload, ActionStatus, Envelope, InventoryKind, InventorySnapshotPayload,
    MessageType, NodeRecord,
};
use sqlx::SqlitePool;
use tokio::sync::oneshot;

use super::super::testing::{
    Client, Options, SESSION_WAIT, closed_within, envelope, setup, wait_for, write,
};
use super::super::{Hub, PendingOutcome, SendError};
use crate::eventbus::{EventType, Subscription};

/// The test's commit could not be made.
#[derive(Debug, PartialEq, Eq)]
struct CommitRefused;

/// What Go's `RevokeAgent` query writes (M4 phase 6 ports it): the stamp and the sentinel.
async fn revoke_row(db: &SqlitePool, agent_id: &str) -> Result<(), CommitRefused> {
    sqlx::query(
        "UPDATE agents SET revoked_at = '2026-11-18T10:00:00Z', token_hash = '!revoked' \
         WHERE agent_id = ? AND revoked_at IS NULL",
    )
    .bind(agent_id)
    .execute(db)
    .await
    .map(|_| ())
    .map_err(|_| CommitRefused)
}

/// The revocation run with its commit held until `release` (`revokeFence`): `entered` fires
/// once it holds the agent's fence.
fn revoke_fence(
    hub: &Hub,
    db: &SqlitePool,
    agent_id: &'static str,
) -> (
    oneshot::Receiver<()>,
    oneshot::Sender<()>,
    tokio::task::JoinHandle<Result<(), CommitRefused>>,
) {
    let (entered_send, entered) = oneshot::channel();
    let (release, released) = oneshot::channel::<()>();
    let hub = hub.clone();
    let db = db.clone();
    let done = tokio::spawn(async move {
        hub.revoke_agent(agent_id, async {
            let _ = entered_send.send(());
            let _ = released.await;
            revoke_row(&db, agent_id).await
        })
        .await
    });
    (entered, release, done)
}

async fn wait_revoked(done: tokio::task::JoinHandle<Result<(), CommitRefused>>) {
    tokio::time::timeout(SESSION_WAIT, done)
        .await
        .expect("the revocation finishes in time")
        .expect("the revocation task")
        .expect("RevokeAgent");
}

async fn last_seen(db: &SqlitePool, agent_id: &str) -> Option<String> {
    sqlx::query_scalar("SELECT last_seen_at FROM agents WHERE agent_id = ?")
        .bind(agent_id)
        .fetch_one(db)
        .await
        .unwrap()
}

async fn agent_row(db: &SqlitePool, agent_id: &str) -> (String, Option<String>) {
    sqlx::query_as("SELECT status, revoked_at FROM agents WHERE agent_id = ?")
        .bind(agent_id)
        .fetch_one(db)
        .await
        .unwrap()
}

fn raw(text: &str) -> Box<serde_json::value::RawValue> {
    serde_json::value::RawValue::from_string(text.to_owned()).unwrap()
}

/// `agent.revoked` arrives for the agent, and no offline status change before it
/// (`assertAgentRevokedPublished`).
async fn assert_agent_revoked_published(events: &mut Subscription, agent_id: &str) {
    let found = tokio::time::timeout(Duration::from_secs(5), async {
        while let Some(event) = events.recv().await {
            let Some(payload) = event.payload::<BTreeMap<&str, String>>() else {
                continue;
            };
            if payload.get("agentId").map(String::as_str) != Some(agent_id) {
                continue;
            }
            if event.event_type == EventType::AgentRevoked {
                return;
            }
            if event.event_type == EventType::AgentStatusChanged {
                assert_ne!(
                    payload.get("status").map(String::as_str),
                    Some("offline"),
                    "revocation published an offline status change instead of agent.revoked"
                );
            }
        }
        panic!("event subscription closed before agent.revoked arrived");
    })
    .await;
    assert!(found.is_ok(), "timed out waiting for agent.revoked");
}

async fn assert_closed(client: &mut Client) {
    assert!(
        closed_within(client, Duration::from_secs(5)).await,
        "the server did not close the revoked session"
    );
}

/// Messages waiting on the fence when the revocation commits are dropped: no inventory, no
/// last-seen; the agent is offline and revoked, `agent.revoked` is published and the socket
/// closed.
/// Go: `TestRevokeAgent_MessageBlockedOnTheFenceIsDropped`
#[tokio::test]
async fn revoke_agent_message_blocked_on_the_fence_is_dropped() {
    let fixture = setup(Options {
        ping: None,
        with_bus: true,
    })
    .await;
    let mut events = fixture.bus.as_ref().unwrap().subscribe();
    let mut client = fixture.dial(fixture.agent_id).await;
    let (entered, release, done) = revoke_fence(&fixture.hub, &fixture.db, fixture.agent_id);
    entered
        .await
        .expect("the revocation takes the agent's fence");
    let snapshot = InventorySnapshotPayload {
        kinds: Some(vec![InventoryKind::Node]),
        collected_at: "2026-11-18T10:00:00Z".to_owned(),
        generation: 1,
        nodes: Some(vec![NodeRecord {
            node_id: "node-behind-the-fence".to_owned(),
            hostname: "revoked-host".to_owned(),
            role: "worker".to_owned(),
            availability: "active".to_owned(),
            status: "ready".to_owned(),
            engine_version: "27.0.0".to_owned(),
            os: "linux".to_owned(),
            arch: "amd64".to_owned(),
            ..NodeRecord::default()
        }]),
        ..InventorySnapshotPayload::default()
    };
    write(
        &mut client,
        &envelope(
            MessageType::InventorySnapshot,
            "snapshot-behind-the-fence",
            &snapshot,
        ),
    )
    .await;
    write(
        &mut client,
        &Envelope {
            message_type: MessageType::Heartbeat,
            id: "heartbeat-behind-the-fence".to_owned(),
            payload: Some(raw("{}")),
            ..Envelope::default()
        },
    )
    .await;
    let _ = release.send(());
    wait_revoked(done).await;
    let nodes: i64 = sqlx::query_scalar("SELECT COUNT(*) FROM nodes")
        .fetch_one(&fixture.db)
        .await
        .unwrap();
    assert_eq!(nodes, 0, "inventory from a revoked session was written");
    assert_eq!(last_seen(&fixture.db, fixture.agent_id).await, None);
    let (status, revoked_at) = agent_row(&fixture.db, fixture.agent_id).await;
    assert_eq!(status, "offline");
    assert!(revoked_at.is_some(), "revoked_at is set after RevokeAgent");
    assert_agent_revoked_published(&mut events, fixture.agent_id).await;
    assert_closed(&mut client).await;
}

/// A result held on the fence is not accepted: the teardown finishes the entry disconnected.
/// Go: `TestRevokeAgent_ActionResultIsNotAccepted`
#[tokio::test]
async fn revoke_agent_action_result_is_not_accepted() {
    let fixture = setup(Options::default()).await;
    let mut client = fixture.dial(fixture.agent_id).await;
    let entry = fixture
        .hub
        .register_pending_for_test(fixture.agent_id, "action-in-flight")
        .expect("the agent has a session to own the entry");
    let (entered, release, done) = revoke_fence(&fixture.hub, &fixture.db, fixture.agent_id);
    entered
        .await
        .expect("the revocation takes the agent's fence");
    let result = ActionResultPayload {
        status: ActionStatus::Success,
        ..ActionResultPayload::default()
    };
    write(
        &mut client,
        &envelope(MessageType::ActionResult, "action-in-flight", &result),
    )
    .await;
    let _ = release.send(());
    wait_revoked(done).await;
    let outcome = tokio::time::timeout(SESSION_WAIT, entry.outcome())
        .await
        .expect("the revoked session's teardown finishes its entry");
    fixture.hub.release_pending(&entry);
    assert_eq!(outcome.0, PendingOutcome::Disconnected);
}

/// A session authenticated before the revocation and registering behind its fence is refused.
/// Go: `TestRevokeAgent_SessionRegisteringBehindTheFenceIsRefused`
#[tokio::test]
async fn revoke_agent_session_registering_behind_the_fence_is_refused() {
    let fixture = setup(Options::default()).await;
    let (entered, release, done) = revoke_fence(&fixture.hub, &fixture.db, fixture.agent_id);
    entered
        .await
        .expect("the revocation takes the agent's fence");
    let mut client = fixture.dial_unregistered(fixture.agent_id).await;
    let _ = release.send(());
    wait_revoked(done).await;
    assert_closed(&mut client).await;
    let sent = fixture.hub.send(
        fixture.agent_id,
        Envelope {
            message_type: MessageType::ActionRequest,
            id: "after".to_owned(),
            ..Envelope::default()
        },
    );
    assert_eq!(
        sent,
        Err(SendError::NotConnected(fixture.agent_id.to_owned()))
    );
    let (status, _) = agent_row(&fixture.db, fixture.agent_id).await;
    assert_ne!(
        status, "online",
        "a refused session marked the agent online"
    );
}

/// A failed commit leaves everything as it was: not revoked, online, still handling messages.
/// Go: `TestRevokeAgent_FailedCommitLeavesTheSessionAlone`
#[tokio::test]
async fn revoke_agent_failed_commit_leaves_the_session_alone() {
    let fixture = setup(Options::default()).await;
    let mut client = fixture.dial(fixture.agent_id).await;
    let revoked = fixture
        .hub
        .revoke_agent(fixture.agent_id, async { Err(CommitRefused) })
        .await;
    assert_eq!(revoked, Err(CommitRefused));
    let (status, revoked_at) = agent_row(&fixture.db, fixture.agent_id).await;
    assert_eq!(revoked_at, None, "a failed commit left the agent revoked");
    assert_eq!(status, "online");
    write(
        &mut client,
        &Envelope {
            message_type: MessageType::Heartbeat,
            id: "heartbeat-after-failed-revoke".to_owned(),
            payload: Some(raw("{}")),
            ..Envelope::default()
        },
    )
    .await;
    let db = fixture.db.clone();
    let agent_id = fixture.agent_id;
    let deadline = tokio::time::Instant::now() + Duration::from_secs(5);
    while last_seen(&db, agent_id).await.is_none() {
        assert!(
            tokio::time::Instant::now() < deadline,
            "timed out waiting for the heartbeat to be recorded"
        );
        tokio::time::sleep(Duration::from_millis(5)).await;
    }
    wait_for(SESSION_WAIT, "the session to stay", || {
        fixture.hub.current_session_id(fixture.agent_id).is_some()
    })
    .await;
}

/// Go: `TestRevokeAgent_DisconnectedAgentStillPublishesRevoked`
#[tokio::test]
async fn revoke_agent_disconnected_agent_still_publishes_revoked() {
    let fixture = setup(Options {
        ping: None,
        with_bus: true,
    })
    .await;
    let mut events = fixture.bus.as_ref().unwrap().subscribe();
    let db = fixture.db.clone();
    fixture
        .hub
        .revoke_agent(fixture.agent_id, revoke_row(&db, fixture.agent_id))
        .await
        .expect("RevokeAgent");
    assert_agent_revoked_published(&mut events, fixture.agent_id).await;
}
