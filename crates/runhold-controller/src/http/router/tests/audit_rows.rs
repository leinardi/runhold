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

//! Every ported mutating route records its audit row, through a live server and a fake agent
//! (`internal/server/audit_coverage_test.go`'s `TestMutatingRoutesProduceAuditEvents`): the
//! action, a success, the target type and the outcome its Activity phrase is rendered from, read
//! back through `GET /api/audit/{operationId}`.

use std::collections::BTreeMap;
use std::time::Duration;

use futures_util::StreamExt as _;
use runhold_protocol::wire::{
    ActionRequestPayload, ActionResultPayload, ActionStatus, ActionType, ConfigRecord,
    ContainerRecord, Envelope, HelloPayload, InventoryKind, InventorySnapshotPayload, MessageType,
    NetworkRecord, NodeRecord, RolloutKind, SecretRecord, ServiceRecord, ServiceUpdateResult,
    VolumeRecord,
};
use tokio_tungstenite::tungstenite::Message;

use super::agent_flow::{Live, live, wait_registered};
use super::*;
use crate::db::stamp;
use crate::hub::testing::{Client, envelope, write};

#[path = "audit_rows/maintenance.rs"]
pub(super) mod maintenance;

pub(super) const NODE: &str = "node-audit";
const CONTAINER: &str = "c-audit";
const SERVICE: &str = "svc-audit";
pub(super) const NETWORK: &str = "net-audit";
pub(super) const VOLUME: &str = "vol-audit";
pub(super) const CONFIG: &str = "cfg-audit";
pub(super) const SECRET: &str = "sec-audit";
const WAIT: Duration = Duration::from_secs(5);

/// One route's case (`auditCoverageCases`): the request, and the row it must leave.
struct Case {
    method: &'static str,
    path: String,
    action: &'static str,
    target_type: &'static str,
    lifecycle: Value,
}

/// The manager's one snapshot of everything the cases act on, each kind complete, so the consumer
/// projection answers `safe` (`seedAuditInventory`).
pub(super) fn snapshot(collected_at: &str) -> InventorySnapshotPayload {
    let kinds = [
        InventoryKind::Node,
        InventoryKind::Service,
        InventoryKind::Container,
        InventoryKind::Network,
        InventoryKind::Volume,
        InventoryKind::Config,
        InventoryKind::Secret,
    ];
    InventorySnapshotPayload {
        collected_at: collected_at.to_owned(),
        is_leader: true,
        completeness: kinds
            .iter()
            .map(|kind| (kind.clone(), true))
            .collect::<BTreeMap<_, _>>(),
        kinds: Some(kinds.to_vec()),
        nodes: Some(vec![NodeRecord {
            node_id: NODE.to_owned(),
            hostname: "audit-host".to_owned(),
            role: "manager".to_owned(),
            availability: "active".to_owned(),
            status: "ready".to_owned(),
            engine_version: "26.0.0".to_owned(),
            os: "linux".to_owned(),
            arch: "amd64".to_owned(),
            ..NodeRecord::default()
        }]),
        services: Some(vec![ServiceRecord {
            service_id: SERVICE.to_owned(),
            name: "audit-coverage-svc".to_owned(),
            mode: "replicated".to_owned(),
            image_ref: "nginx:1".to_owned(),
            collected_at: collected_at.to_owned(),
            ..ServiceRecord::default()
        }]),
        containers: Some(vec![ContainerRecord {
            container_id: CONTAINER.to_owned(),
            name: "audit-coverage-cont".to_owned(),
            image_ref: "nginx:1".to_owned(),
            status: "running".to_owned(),
            collected_at: collected_at.to_owned(),
            ..ContainerRecord::default()
        }]),
        // Unused, and of the kinds Runhold removes: a local bridge network and a local volume.
        networks: Some(vec![NetworkRecord {
            network_id: NETWORK.to_owned(),
            name: "audit-coverage-net".to_owned(),
            driver: "bridge".to_owned(),
            scope: "local".to_owned(),
            collected_at: collected_at.to_owned(),
            ..NetworkRecord::default()
        }]),
        volumes: Some(vec![VolumeRecord {
            volume_name: VOLUME.to_owned(),
            driver: "local".to_owned(),
            scope: "local".to_owned(),
            collected_at: collected_at.to_owned(),
            ..VolumeRecord::default()
        }]),
        configs: Some(vec![ConfigRecord {
            config_id: CONFIG.to_owned(),
            name: "audit-coverage-cfg".to_owned(),
            collected_at: collected_at.to_owned(),
            ..ConfigRecord::default()
        }]),
        secrets: Some(vec![SecretRecord {
            secret_id: SECRET.to_owned(),
            name: "audit-coverage-sec".to_owned(),
            collected_at: collected_at.to_owned(),
            ..SecretRecord::default()
        }]),
        ..InventorySnapshotPayload::default()
    }
}

/// Answers every action request with a success (`startFakeAgentResponder`).
fn respond(mut client: Client) {
    tokio::spawn(async move {
        while let Some(Ok(message)) = client.next().await {
            let Message::Text(text) = message else {
                continue;
            };
            let request: Envelope = serde_json::from_str(&text).expect("an envelope");
            if request.message_type != MessageType::ActionRequest {
                continue;
            }
            let mut answer = ActionResultPayload {
                operation_id: request.id.clone(),
                status: ActionStatus::Success,
                ..ActionResultPayload::default()
            };
            let action: Option<ActionRequestPayload> = request
                .payload
                .as_ref()
                .and_then(|raw| serde_json::from_str(raw.get()).ok());
            let action = action.map(|action| action.action);
            if action == Some(ActionType::ComposeDigestRefresh) {
                // A bare success carries nothing to build a phrase from: a real agent answers a
                // Compose refresh with what it observed afterwards, and the audited outcome is
                // derived from exactly that.
                answer.compose_refresh = Some(maintenance::landed());
            }
            if action == Some(ActionType::ServiceDigestRefresh)
                || action == Some(ActionType::ServiceDigestRefreshPinned)
            {
                // A real agent says what a Swarm refresh wrote; one that wrote nothing to roll
                // out leaves the job's run nothing to wait for.
                answer.service_update = Some(ServiceUpdateResult {
                    rollout: RolloutKind::None,
                    ..ServiceUpdateResult::default()
                });
            }
            write(
                &mut client,
                &envelope(MessageType::ActionResult, &request.id, &answer),
            )
            .await;
        }
    });
}

/// A live controller whose manager agent has reported the inventory and answers every action.
async fn seeded() -> (Live, String) {
    seeded_on(live().await, |_| {}).await
}

/// [`seeded`] on `live`, the agent's hello and snapshot adjusted by `adjust` before they are
/// sent; `adjust` may also write to the agent first.
async fn seeded_on(live: Live, adjust: impl FnOnce(&mut Seeding)) -> (Live, String) {
    let (agent_id, token) = live.enroll().await;
    let mut client = live.dial(&agent_id, &token).await;
    let hello = HelloPayload {
        hostname: "audit-host".to_owned(),
        os: "linux".to_owned(),
        arch: "amd64".to_owned(),
        engine_version: "26.0.0".to_owned(),
        swarm_role: "manager".to_owned(),
        docker_available: true,
        self_node_id: NODE.to_owned(),
        protocol_version: runhold_protocol::wire::PROTOCOL_VERSION,
        // A current agent says what it runs as; one that does not gets no Compose refresh.
        self_identity: Some(runhold_protocol::selfid::SelfIdentity::Native),
        // ...and, of this build, that it executes a pinned digest refresh.
        capabilities: vec![runhold_protocol::wire::CAPABILITY_PINNED_REFRESH.to_owned()],
        ..HelloPayload::default()
    };
    let collected_at = stamp::rfc3339(live.services.clock.now());
    let mut seeding = Seeding {
        hello,
        snapshot: snapshot(&collected_at),
        after: Vec::new(),
    };
    adjust(&mut seeding);
    let Seeding {
        hello,
        snapshot,
        after,
    } = seeding;
    write(
        &mut client,
        &envelope(MessageType::Hello, "hello-1", &hello),
    )
    .await;
    super::agent_flow::declare_no_compose(&live, &mut client).await;
    wait_registered(&live, &agent_id).await;
    // Twice: cluster-wide authority is confirmed only after consecutive leader claims from one
    // session, and configs and secrets need it for their coverage and their routing.
    for id in ["snapshot-1", "snapshot-2"] {
        write(
            &mut client,
            &envelope(MessageType::InventorySnapshot, id, &snapshot),
        )
        .await;
    }
    for (index, (message_type, payload)) in after.into_iter().enumerate() {
        write(
            &mut client,
            &envelope(message_type, &format!("after-{index}"), &payload),
        )
        .await;
    }
    let deadline = tokio::time::Instant::now() + WAIT;
    for path in [
        format!("/api/services/{SERVICE}"),
        format!("/api/containers/{CONTAINER}"),
        format!("/api/nodes/{NODE}"),
        format!("/api/networks/{NETWORK}"),
        format!("/api/configs/{CONFIG}"),
        format!("/api/secrets/{SECRET}"),
    ] {
        while call(&live.router, "GET", &path).await.status != StatusCode::OK {
            assert!(
                tokio::time::Instant::now() < deadline,
                "{path} never appeared"
            );
            tokio::time::sleep(Duration::from_millis(20)).await;
        }
    }
    respond(client);
    (live, agent_id)
}

/// What [`seeded_on`] sends: the hello, the snapshot (twice), then each message of `after`.
struct Seeding {
    hello: HelloPayload,
    snapshot: InventorySnapshotPayload,
    after: Vec<(MessageType, Value)>,
}

/// The lifecycle outcome of `fields`, as the audit API writes it.
fn lifecycle(fields: &[(&str, &str)]) -> Value {
    fields
        .iter()
        .map(|(key, value)| ((*key).to_owned(), Value::from(*value)))
        .collect::<serde_json::Map<_, _>>()
        .into()
}

/// Sends `case` and checks the row its 202 names.
async fn check(live: &Live, case: &Case) -> Value {
    let answer = call(&live.router, case.method, &case.path).await;
    assert_eq!(
        answer.status,
        StatusCode::ACCEPTED,
        "{}: {}",
        case.path,
        answer.body
    );
    let accepted: Value = serde_json::from_str(&answer.body).expect("JSON");
    let operation_id = accepted["operationId"].as_str().expect("an operation");
    let audit = call(&live.router, "GET", &format!("/api/audit/{operation_id}")).await;
    assert_eq!(audit.status, StatusCode::OK, "{}", audit.body);
    let event: Value = serde_json::from_str(&audit.body).expect("JSON");
    assert_eq!(event["action"], case.action, "{event}");
    assert_eq!(event["result"], "success", "{event}");
    assert_eq!(
        event["targetType"], case.target_type,
        "the action must be audited under its own target type: {event}"
    );
    assert_eq!(event["outcome"]["kind"], "lifecycle", "{event}");
    assert_eq!(event["outcome"]["lifecycle"], case.lifecycle, "{event}");
    event
}

/// The container restart, stop and removal and the service restart and removal record their
/// rows, each with its lifecycle outcome.
/// Go: `TestMutatingRoutesProduceAuditEvents`
#[tokio::test]
pub(super) async fn the_workload_actions_produce_their_audit_rows() {
    let (live, _) = seeded().await;
    let cases = [
        Case {
            method: "POST",
            path: format!("/api/containers/{CONTAINER}/restart"),
            action: "container.restart",
            target_type: "container",
            lifecycle: lifecycle(&[
                ("op", "restart"),
                ("objectKind", "container"),
                ("priorState", "running"),
            ]),
        },
        Case {
            method: "POST",
            path: format!("/api/containers/{CONTAINER}/stop"),
            action: "container.stop",
            target_type: "container",
            lifecycle: lifecycle(&[
                ("op", "stop"),
                ("objectKind", "container"),
                ("priorState", "running"),
            ]),
        },
        Case {
            method: "DELETE",
            path: format!("/api/containers/{CONTAINER}"),
            action: "container.remove",
            target_type: "container",
            lifecycle: lifecycle(&[
                ("op", "remove"),
                ("objectKind", "container"),
                ("priorState", "running"),
            ]),
        },
        Case {
            method: "POST",
            path: format!("/api/services/{SERVICE}/restart"),
            action: "service.restart",
            target_type: "service",
            lifecycle: lifecycle(&[
                ("op", "restart"),
                ("objectKind", "service"),
                ("mode", "rolling"),
            ]),
        },
        Case {
            method: "DELETE",
            path: format!("/api/services/{SERVICE}"),
            action: "service.remove",
            target_type: "service",
            lifecycle: lifecycle(&[("op", "remove"), ("objectKind", "service")]),
        },
    ];
    for case in &cases {
        check(&live, case).await;
    }
}

/// The network, volume, config and secret removals record their rows; a volume's target is
/// node-qualified, with a colon an acknowledgement's one path segment can carry, and names its
/// node.
/// Go: `TestMutatingRoutesProduceAuditEvents`
#[tokio::test]
pub(super) async fn the_resource_removals_produce_their_audit_rows() {
    let (live, agent_id) = seeded().await;
    let removal = |kind| lifecycle(&[("op", "remove"), ("objectKind", kind)]);
    let cases = [
        Case {
            method: "DELETE",
            path: format!("/api/networks/{NETWORK}"),
            action: "network.remove",
            target_type: "network",
            lifecycle: removal("network"),
        },
        Case {
            method: "DELETE",
            path: format!("/api/volumes/{VOLUME}?agentId={agent_id}"),
            action: "volume.remove",
            target_type: "volume",
            lifecycle: removal("volume"),
        },
        Case {
            method: "DELETE",
            path: format!("/api/configs/{CONFIG}"),
            action: "config.remove",
            target_type: "config",
            lifecycle: removal("config"),
        },
        Case {
            method: "DELETE",
            path: format!("/api/secrets/{SECRET}"),
            action: "secret.remove",
            target_type: "secret",
            lifecycle: removal("secret"),
        },
    ];
    for case in &cases {
        let event = check(&live, case).await;
        if case.action == "volume.remove" {
            assert_eq!(event["targetId"], format!("{agent_id}:{VOLUME}"), "{event}");
            assert_eq!(
                event["nodeId"], NODE,
                "a volume removal records its node: {event}"
            );
        }
    }
}
