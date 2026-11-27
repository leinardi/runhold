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

//! The removal endpoints end to end, through live agents (`internal/server`'s
//! `removal_dispatch_test.go` and `removal_matrix_test.go`): which agent a removal is sent to,
//! and the answer each kind gives for an unused, an in-use and an unknown target.

use std::collections::BTreeMap;
use std::time::Duration;

use futures_util::StreamExt as _;
use runhold_protocol::wire::{
    ActionRequestPayload, ActionResultPayload, ActionStatus, ActionType, ConfigRecord,
    ContainerRecord, Envelope, HelloPayload, InventoryKind, InventorySnapshotPayload, MessageType,
    MountRef, NetworkRecord, NodeRecord, ObjectRef, SecretRecord, ServiceRecord, VolumeRecord,
};
use tokio::sync::mpsc::{self, UnboundedReceiver, UnboundedSender};
use tokio::task::JoinHandle;
use tokio_tungstenite::tungstenite::Message;

use super::agent_flow::{Live, eventually, live, wait_registered};
use super::audit_rows::{CONFIG, NETWORK, NODE, SECRET, VOLUME, snapshot};
use super::*;
use crate::db::repo::{networks, volumes};
use crate::db::stamp;
use crate::hub::testing::{Client, envelope, write};

const WAIT: Duration = Duration::from_secs(5);
/// How long an agent that must receive nothing is watched.
const QUIET: Duration = Duration::from_millis(500);

const OVERLAY_NETWORK: &str = "net-overlay-fixture";
const MANAGER_NODE: &str = "node-manager";
const WORKER_NODE: &str = "node-worker";
const IN_USE_NETWORK: &str = "net-in-use-fixture";
const IN_USE_VOLUME: &str = "vol-in-use-fixture";
const IN_USE_CONFIG: &str = "cfg-in-use-fixture";
const IN_USE_SECRET: &str = "sec-in-use-fixture";

/// Enrolls an agent, opens its socket and says hello as a manager on `node_id`
/// (`connectRemovalAgent`): its ID and its socket.
async fn connect(live: &Live, hostname: &str, node_id: &str) -> (String, Client) {
    let (agent_id, token) = live.enroll_as(hostname).await;
    let mut client = live.dial(&agent_id, &token).await;
    let hello = HelloPayload {
        hostname: hostname.to_owned(),
        os: "linux".to_owned(),
        arch: "amd64".to_owned(),
        engine_version: "26.0.0".to_owned(),
        swarm_role: "manager".to_owned(),
        docker_available: true,
        // Bound to its node: without a binding the coverage cannot establish a Swarm at all,
        // and every answer is unknown.
        self_node_id: node_id.to_owned(),
        protocol_version: runhold_protocol::wire::PROTOCOL_VERSION,
        ..HelloPayload::default()
    };
    write(
        &mut client,
        &envelope(MessageType::Hello, "hello-1", &hello),
    )
    .await;
    super::agent_flow::declare_no_compose(live, &mut client).await;
    wait_registered(live, &agent_id).await;
    (agent_id, client)
}

/// A fake agent that answers every action with a success and hands each request to the test
/// (`startRecordingAgentResponder`), and writes what the test sends it in between.
struct Responder {
    task: JoinHandle<()>,
    actions: UnboundedReceiver<ActionRequestPayload>,
    outgoing: UnboundedSender<Envelope>,
}

impl Responder {
    fn start(mut client: Client) -> Self {
        let (actions, received) = mpsc::unbounded_channel();
        let (outgoing, mut to_send) = mpsc::unbounded_channel::<Envelope>();
        let task = tokio::spawn(async move {
            loop {
                tokio::select! {
                    message = client.next() => {
                        let Some(Ok(message)) = message else {
                            return;
                        };
                        let Message::Text(text) = message else {
                            continue;
                        };
                        let request: Envelope = serde_json::from_str(&text).expect("an envelope");
                        if request.message_type != MessageType::ActionRequest {
                            continue;
                        }
                        if let Some(action) = request
                            .payload
                            .as_ref()
                            .and_then(|raw| serde_json::from_str(raw.get()).ok())
                        {
                            let _ = actions.send(action);
                        }
                        let answer = ActionResultPayload {
                            operation_id: request.id.clone(),
                            status: ActionStatus::Success,
                            ..ActionResultPayload::default()
                        };
                        write(
                            &mut client,
                            &envelope(MessageType::ActionResult, &request.id, &answer),
                        )
                        .await;
                    }
                    Some(message) = to_send.recv() => write(&mut client, &message).await,
                }
            }
        });
        Self {
            task,
            actions: received,
            outgoing,
        }
    }

    fn send(&self, message: Envelope) {
        self.outgoing.send(message).expect("the agent is running");
    }

    /// The next action the controller sent, failing after [`WAIT`].
    async fn next_action(&mut self, what: &str) -> ActionRequestPayload {
        tokio::time::timeout(WAIT, self.actions.recv())
            .await
            .unwrap_or_else(|_| panic!("{what}"))
            .expect("the agent is running")
    }

    /// Fails if the controller sends an action within [`QUIET`].
    async fn assert_no_action(&mut self, what: &str) {
        if let Ok(Some(action)) = tokio::time::timeout(QUIET, self.actions.recv()).await {
            panic!("{what}: {:?}", action.action);
        }
    }

    /// Drops the socket, as an agent that went away.
    async fn close(self) {
        self.task.abort();
        let _ = self.task.await;
    }
}

fn now(live: &Live) -> String {
    stamp::rfc3339(live.services.clock.now())
}

/// One local volume named `name`, the volumes complete (`sendVolumeSnapshot`).
fn volume_snapshot(collected_at: &str, name: &str) -> InventorySnapshotPayload {
    InventorySnapshotPayload {
        kinds: Some(vec![InventoryKind::Volume, InventoryKind::Container]),
        completeness: BTreeMap::from([
            (InventoryKind::Volume, true),
            (InventoryKind::Container, true),
        ]),
        collected_at: collected_at.to_owned(),
        volumes: Some(vec![VolumeRecord {
            volume_name: name.to_owned(),
            driver: "local".to_owned(),
            scope: "local".to_owned(),
            collected_at: collected_at.to_owned(),
            ..VolumeRecord::default()
        }]),
        containers: Some(Vec::new()),
        ..InventorySnapshotPayload::default()
    }
}

/// The overlay network, from the leader with the cluster's two nodes and an empty service list,
/// or from a worker alone (`sendOverlaySnapshot`). The empty service list is not padding:
/// cluster-wide authority is decided only on a snapshot declaring a manager-only kind.
fn overlay_snapshot(collected_at: &str, leader: bool) -> InventorySnapshotPayload {
    let mut kinds = vec![InventoryKind::Network, InventoryKind::Container];
    let mut snapshot = InventorySnapshotPayload {
        collected_at: collected_at.to_owned(),
        is_leader: leader,
        networks: Some(vec![NetworkRecord {
            network_id: OVERLAY_NETWORK.to_owned(),
            name: "overlay-net".to_owned(),
            driver: "overlay".to_owned(),
            scope: "swarm".to_owned(),
            collected_at: collected_at.to_owned(),
            ..NetworkRecord::default()
        }]),
        containers: Some(Vec::new()),
        ..InventorySnapshotPayload::default()
    };
    if leader {
        kinds.extend([InventoryKind::Node, InventoryKind::Service]);
        let node = |node_id: &str, hostname: &str, role: &str| NodeRecord {
            node_id: node_id.to_owned(),
            hostname: hostname.to_owned(),
            role: role.to_owned(),
            availability: "active".to_owned(),
            status: "ready".to_owned(),
            engine_version: "26.0.0".to_owned(),
            os: "linux".to_owned(),
            arch: "amd64".to_owned(),
            ..NodeRecord::default()
        };
        snapshot.nodes = Some(vec![
            node(MANAGER_NODE, "manager-node", "manager"),
            node(WORKER_NODE, "worker-node", "worker"),
        ]);
        snapshot.services = Some(Vec::new());
    }
    snapshot.completeness = kinds.iter().map(|kind| (kind.clone(), true)).collect();
    snapshot.kinds = Some(kinds);
    snapshot
}

/// One consumer for each removable kind: a container attached to a network and mounting a
/// volume, and a service referencing a config and a secret (`inUseSnapshot`).
fn in_use_snapshot(collected_at: &str) -> InventorySnapshotPayload {
    // Only the kinds it carries: a snapshot that declares a kind but leaves its list out is
    // refused, since a missing list cannot be told from "every one of this kind is gone".
    let kinds = [
        InventoryKind::Container,
        InventoryKind::Network,
        InventoryKind::Volume,
        InventoryKind::Service,
        InventoryKind::Config,
        InventoryKind::Secret,
    ];
    let reference = |id: &str| ObjectRef {
        id: id.to_owned(),
        ..ObjectRef::default()
    };
    InventorySnapshotPayload {
        kinds: Some(kinds.to_vec()),
        completeness: kinds.iter().map(|kind| (kind.clone(), true)).collect(),
        collected_at: collected_at.to_owned(),
        is_leader: true,
        networks: Some(vec![NetworkRecord {
            network_id: IN_USE_NETWORK.to_owned(),
            name: "in-use-net".to_owned(),
            driver: "bridge".to_owned(),
            scope: "local".to_owned(),
            collected_at: collected_at.to_owned(),
            ..NetworkRecord::default()
        }]),
        volumes: Some(vec![VolumeRecord {
            volume_name: IN_USE_VOLUME.to_owned(),
            driver: "local".to_owned(),
            scope: "local".to_owned(),
            collected_at: collected_at.to_owned(),
            ..VolumeRecord::default()
        }]),
        configs: Some(vec![ConfigRecord {
            config_id: IN_USE_CONFIG.to_owned(),
            name: "in-use-cfg".to_owned(),
            collected_at: collected_at.to_owned(),
            ..ConfigRecord::default()
        }]),
        secrets: Some(vec![SecretRecord {
            secret_id: IN_USE_SECRET.to_owned(),
            name: "in-use-sec".to_owned(),
            collected_at: collected_at.to_owned(),
            ..SecretRecord::default()
        }]),
        containers: Some(vec![ContainerRecord {
            container_id: "ctr-attached".to_owned(),
            name: "attached".to_owned(),
            image_ref: "nginx:1".to_owned(),
            status: "running".to_owned(),
            networks: Some(vec![reference(IN_USE_NETWORK)]),
            mounts: Some(vec![MountRef {
                mount_type: "volume".to_owned(),
                name: IN_USE_VOLUME.to_owned(),
                destination: "/data".to_owned(),
                driver: "local".to_owned(),
            }]),
            collected_at: collected_at.to_owned(),
            ..ContainerRecord::default()
        }]),
        services: Some(vec![ServiceRecord {
            service_id: "svc-consumer".to_owned(),
            name: "consumer".to_owned(),
            mode: "replicated".to_owned(),
            image_ref: "nginx:1".to_owned(),
            config_refs: Some(vec![reference(IN_USE_CONFIG)]),
            secret_refs: Some(vec![reference(IN_USE_SECRET)]),
            collected_at: collected_at.to_owned(),
            ..ServiceRecord::default()
        }]),
        ..InventorySnapshotPayload::default()
    }
}

async fn volume_exists(live: &Live, name: &str, agent_id: &str) -> bool {
    volumes::get_volume_by_name_and_agent(&live.db, name, agent_id)
        .await
        .expect("a query")
        .is_some()
}

/// Two nodes each hold a volume called `data`: removing one leaves the other alone, is audited
/// under an identity naming its node, and is sent to the node that holds it.
/// Go: `TestRemovalDispatch_DuplicateVolumeNamesStayDistinct`
#[tokio::test]
async fn duplicate_volume_names_stay_distinct() {
    const SHARED: &str = "data";
    let live = live().await;
    let (first_id, mut first) = connect(&live, "dispatch-node-a", "node-a").await;
    let (second_id, mut second) = connect(&live, "dispatch-node-b", "node-b").await;
    let collected_at = now(&live);
    for client in [&mut first, &mut second] {
        write(
            client,
            &envelope(
                MessageType::InventorySnapshot,
                "snapshot-1",
                &volume_snapshot(&collected_at, SHARED),
            ),
        )
        .await;
    }
    eventually("both nodes' volumes must be collected", || async {
        volume_exists(&live, SHARED, &first_id).await
            && volume_exists(&live, SHARED, &second_id).await
    })
    .await;
    let mut first = Responder::start(first);
    let mut second = Responder::start(second);

    let answer = call(
        &live.router,
        "DELETE",
        &format!("/api/volumes/{SHARED}?agentId={first_id}"),
    )
    .await;

    assert_eq!(answer.status, StatusCode::ACCEPTED, "{}", answer.body);
    assert!(
        volume_exists(&live, SHARED, &second_id).await,
        "removing one node's volume must not remove the other's"
    );
    let qualified = format!("{first_id}:{SHARED}");
    eventually(
        "the volume removal must be audited under a node-qualified target",
        || async {
            sqlx::query_scalar::<_, i64>(
                "SELECT COUNT(*) FROM audit_events WHERE target_type = 'volume' AND target_id = ?",
            )
            .bind(&qualified)
            .fetch_one(&live.db)
            .await
            .expect("a count")
                > 0
        },
    )
    .await;
    let action = first
        .next_action("the owning agent never received the removal")
        .await;
    assert_eq!(action.action, ActionType::VolumeRemove);
    assert_eq!(
        action.target_id, SHARED,
        "the agent is asked for the bare name; the qualification is Runhold's own bookkeeping"
    );
    second
        .assert_no_action("the other node received an action for a volume it does not own")
        .await;
}

/// A swarm-scoped network's row names whoever reported it last, routinely a worker; its removal
/// goes to the confirmed manager instead (`dispatcher.Router`).
/// Go: `TestRemovalDispatch_SwarmNetworkGoesToAManagerNotTheLastReporter`
#[tokio::test]
async fn a_swarm_network_goes_to_a_manager_not_the_last_reporter() {
    let live = live().await;
    let (manager_id, mut manager) = connect(&live, "manager-node", MANAGER_NODE).await;
    let (worker_id, mut worker) = connect(&live, "worker-node", WORKER_NODE).await;
    // Twice: cluster authority is confirmed only after consecutive claims from one session.
    for id in ["snapshot-1", "snapshot-2"] {
        write(
            &mut manager,
            &envelope(
                MessageType::InventorySnapshot,
                id,
                &overlay_snapshot(&now(&live), true),
            ),
        )
        .await;
    }
    // The manager's snapshots land first, or the last reporter would be a race.
    eventually(
        "the manager's overlay network must be collected first",
        || async {
            networks::get_network_by_id(&live.db, OVERLAY_NETWORK)
                .await
                .expect("a query")
                .is_some()
        },
    )
    .await;
    // Confirmed only on the second claim, which the hub decides before that snapshot's network
    // upsert: the manager's write can still land after a worker report sent now, so the worker
    // reports again until its report is the row's last.
    eventually("the manager's authority must be confirmed", || async {
        live.services.hub.cluster_authority_agent_id().as_deref() == Some(manager_id.as_str())
    })
    .await;
    let last_reporter = |live: &Live| {
        let live_db = live.db.clone();
        let worker_id = worker_id.clone();
        async move {
            networks::get_network_by_id(&live_db, OVERLAY_NETWORK)
                .await
                .expect("a query")
                .is_some_and(|row| row.agent_id.as_deref() == Some(worker_id.as_str()))
        }
    };
    let deadline = tokio::time::Instant::now() + WAIT;
    'reported: for attempt in 1.. {
        write(
            &mut worker,
            &envelope(
                MessageType::InventorySnapshot,
                &format!("snapshot-{attempt}"),
                &overlay_snapshot(&now(&live), false),
            ),
        )
        .await;
        for _ in 0..10 {
            if last_reporter(&live).await {
                break 'reported;
            }
            tokio::time::sleep(Duration::from_millis(20)).await;
        }
        assert!(
            tokio::time::Instant::now() < deadline,
            "precondition: the worker must be the row's last reporter"
        );
    }
    let mut manager = Responder::start(manager);
    let mut worker = Responder::start(worker);

    let answer = call(
        &live.router,
        "DELETE",
        &format!("/api/networks/{OVERLAY_NETWORK}"),
    )
    .await;

    assert_eq!(
        answer.status,
        StatusCode::ACCEPTED,
        "removal refused: {}",
        answer.body
    );
    let action = manager
        .next_action("the confirmed manager never received the removal")
        .await;
    assert_eq!(action.action, ActionType::NetworkRemove);
    worker
        .assert_no_action("the worker received an action for a swarm-scoped network")
        .await;
}

/// Every removal endpoint through the three answers the consumer projection gives: an unused
/// target is removed, an in-use one refused as `in_use`, and one no live session vouches for
/// refused as `safety_unknown`, never treated as a weaker `safe`.
/// Go: `TestRemovalMatrix_PerTypeSafetyStates`
#[tokio::test]
async fn every_kind_answers_unused_in_use_and_unknown() {
    let live = live().await;
    let (agent_id, mut client) = connect(&live, "removal-host", NODE).await;
    let collected_at = now(&live);
    for id in ["snapshot-1", "snapshot-2"] {
        write(
            &mut client,
            &envelope(MessageType::InventorySnapshot, id, &snapshot(&collected_at)),
        )
        .await;
    }
    for path in [
        format!("/api/networks/{NETWORK}"),
        format!("/api/configs/{CONFIG}"),
        format!("/api/secrets/{SECRET}"),
    ] {
        eventually(&format!("{path} never appeared"), || async {
            call(&live.router, "GET", &path).await.status == StatusCode::OK
        })
        .await;
    }
    let agent = Responder::start(client);

    for (kind, path) in [
        ("network", format!("/api/networks/{NETWORK}")),
        (
            "volume",
            format!("/api/volumes/{VOLUME}?agentId={agent_id}"),
        ),
        ("config", format!("/api/configs/{CONFIG}")),
        ("secret", format!("/api/secrets/{SECRET}")),
    ] {
        let answer = call(&live.router, "DELETE", &path).await;
        assert_eq!(
            answer.status,
            StatusCode::ACCEPTED,
            "removing an unused {kind}: {}",
            answer.body
        );
    }

    // Each kind has its own consumer: a handler reading another kind's answers would pass a
    // network-only test while removing a volume something mounts.
    agent.send(envelope(
        MessageType::InventorySnapshot,
        "snapshot-3",
        &in_use_snapshot(&now(&live)),
    ));
    let in_use = [
        ("network", format!("/api/networks/{IN_USE_NETWORK}")),
        (
            "volume",
            format!("/api/volumes/{IN_USE_VOLUME}?agentId={agent_id}"),
        ),
        ("config", format!("/api/configs/{IN_USE_CONFIG}")),
        ("secret", format!("/api/secrets/{IN_USE_SECRET}")),
    ];
    for (kind, path) in &in_use {
        eventually(
            &format!("an in-use {kind} must be refused as in_use"),
            || async {
                let answer = call(&live.router, "DELETE", path).await;
                answer.status == StatusCode::CONFLICT && answer.code() == "in_use"
            },
        )
        .await;
    }

    // The rows survive the socket, but the session that vouched for them is gone.
    agent.close().await;
    for (kind, path) in &in_use {
        eventually(
            &format!("a {kind} with no live evidence must be refused as safety_unknown"),
            || async {
                let answer = call(&live.router, "DELETE", path).await;
                answer.status == StatusCode::CONFLICT && answer.code() == "safety_unknown"
            },
        )
        .await;
    }
}
