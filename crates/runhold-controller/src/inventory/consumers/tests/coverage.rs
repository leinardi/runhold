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
//! Coverage: when the evidence behind an answer is current (`coverage_test.go`).

use super::*;
use crate::inventory::consumers::{ConsumerType, Safety};

/// Go: `TestProject_UnusedResourceIsSafeWhenCovered`
#[tokio::test]
async fn unused_resource_is_safe_when_covered() {
    let world = fully_covered_single_host().await;
    world.add_network("net-idle", "idle", AGENT_A).await;
    let got = world.network("net-idle").await;
    assert_eq!(got.safe_to_remove, Safety::Safe, "{}", got.unknown_reason);
    assert!(got.used_by.is_empty(), "{:?}", got.used_by);
}

/// Go: `TestProject_ContainerAttachmentMakesNetworkInUse`
#[tokio::test]
async fn container_attachment_makes_network_in_use() {
    let world = fully_covered_single_host().await;
    world.add_network("net-used", "frontend", AGENT_A).await;
    let attached = [ObjectRef {
        name: "frontend".to_owned(),
        ..by_id("net-used")
    }];
    world
        .add_container("ctr-1", "web", AGENT_A, Some(&attached), None)
        .await;
    let got = world.network("net-used").await;
    assert_eq!(got.safe_to_remove, Safety::InUse);
    assert_eq!(got.used_by.len(), 1, "{:?}", got.used_by);
    assert_eq!(got.used_by[0].consumer_type, ConsumerType::Container);
    assert_eq!(got.used_by[0].id, "ctr-1");
}

/// A container's existence is the evidence, not its status.
/// Go: `TestProject_StoppedContainerStillConsumes`
#[tokio::test]
async fn stopped_container_still_consumes() {
    let world = fully_covered_single_host().await;
    world.add_network("net-stopped", "frontend", AGENT_A).await;
    let attached = [by_id("net-stopped")];
    world
        .add_container("ctr-stopped", "web", AGENT_A, Some(&attached), None)
        .await;
    world
        .upsert_container(UpsertContainer {
            container_id: "ctr-stopped".to_owned(),
            agent_id: Some(AGENT_A.to_owned()),
            name: "web".to_owned(),
            status: "exited".to_owned(),
            networks_json: Some(json_of(Some(&attached))),
            mounts_json: Some(json_of(Some(&[] as &[MountRef]))),
            ..UpsertContainer::default()
        })
        .await;
    assert_eq!(
        world.network("net-stopped").await.safe_to_remove,
        Safety::InUse
    );
}

/// A service with no running task still owns its configs and secrets.
/// Go: `TestProject_ScaledToZeroServiceStillHoldsConfigAndSecret`
#[tokio::test]
async fn scaled_to_zero_service_still_holds_config_and_secret() {
    let world = fully_covered_single_host().await;
    world.sessions.set_authority(AGENT_A);
    world.add_config("cfg-1", "nginx-conf").await;
    world.add_secret("sec-1", "db-password").await;
    let config = [ObjectRef {
        name: "nginx-conf".to_owned(),
        ..by_id("cfg-1")
    }];
    let secret = [ObjectRef {
        name: "db-password".to_owned(),
        ..by_id("sec-1")
    }];
    world
        .add_service("svc-zero", "zero", None, Some(&config), Some(&secret))
        .await;
    world.scale_to_zero("svc-zero").await;
    let projection = world.project().await;
    let got = &projection.configs["cfg-1"];
    assert_eq!(got.safe_to_remove, Safety::InUse, "{}", got.unknown_reason);
    let got = &projection.secrets["sec-1"];
    assert_eq!(got.safe_to_remove, Safety::InUse, "{}", got.unknown_reason);
}

/// Go: `TestProject_TombstonedServiceDoesNotSustainInUse`
#[tokio::test]
async fn tombstoned_service_does_not_sustain_in_use() {
    let world = fully_covered_single_host().await;
    world.sessions.set_authority(AGENT_A);
    world.add_config("cfg-ghost", "ghost-conf").await;
    world
        .add_service(
            "svc-ghost",
            "ghost",
            None,
            Some(&[by_id("cfg-ghost")]),
            None,
        )
        .await;
    world.tombstone_service("svc-ghost").await;
    let projection = world.project().await;
    let got = &projection.configs["cfg-ghost"];
    assert_eq!(got.safe_to_remove, Safety::Safe, "{:?}", got.used_by);
}

/// A task's container and its service are one workload; an orphaned task container stays a
/// container consumer.
/// Go: `TestProject_TaskContainerCountsAsItsService`
#[tokio::test]
async fn task_container_counts_as_its_service() {
    let cases = [
        (
            "a live service",
            Some(false),
            ConsumerType::Service,
            "svc-web",
        ),
        (
            "a service never seen",
            None,
            ConsumerType::Container,
            "task-web-1",
        ),
        (
            "a tombstoned service",
            Some(true),
            ConsumerType::Container,
            "task-web-1",
        ),
    ];
    for (name, service, want_type, want_id) in cases {
        let world = fully_covered_single_host().await;
        world.sessions.set_authority(AGENT_A);
        world.add_network("net-app", "app", AGENT_A).await;
        world
            .add_task_container("task-web-1", "svc-web", &[by_id("net-app")])
            .await;
        if let Some(tombstoned) = service {
            world
                .add_service("svc-web", "web", Some(&[by_id("net-app")]), None, None)
                .await;
            if tombstoned {
                world.tombstone_service("svc-web").await;
            }
        }
        let got = world.network("net-app").await;
        assert_eq!(
            got.safe_to_remove,
            Safety::InUse,
            "{name}: {}",
            got.unknown_reason
        );
        assert_eq!(got.used_by.len(), 1, "{name}: {:?}", got.used_by);
        assert_eq!(got.used_by[0].consumer_type, want_type, "{name}");
        assert_eq!(got.used_by[0].id, want_id, "{name}");
    }
}

/// Go: `TestProject_OfflineAgentYieldsUnknown`
#[tokio::test]
async fn offline_agent_yields_unknown() {
    let world = fully_covered_single_host().await;
    world.add_network("net-offline", "idle", AGENT_A).await;
    world.set_status(AGENT_A, "offline").await;
    assert_eq!(
        world.network("net-offline").await.safe_to_remove,
        Safety::Unknown
    );
}

/// Degraded reaches the controller but not Docker, so its inventory is stale by definition.
/// Go: `TestProject_DegradedAgentYieldsUnknown`
#[tokio::test]
async fn degraded_agent_yields_unknown() {
    let world = fully_covered_single_host().await;
    world.add_network("net-degraded", "idle", AGENT_A).await;
    world.set_status(AGENT_A, "degraded").await;
    assert_eq!(
        world.network("net-degraded").await.safe_to_remove,
        Safety::Unknown
    );
}

/// A row from a superseded connection is never current, however recent.
/// Go: `TestProject_ReconnectInvalidatesCoverage`
#[tokio::test]
async fn reconnect_invalidates_coverage() {
    let world = fully_covered_single_host().await;
    world.add_network("net-reconnect", "idle", AGENT_A).await;
    world.sessions.set(AGENT_A, SESS_B);
    assert_eq!(
        world.network("net-reconnect").await.safe_to_remove,
        Safety::Unknown
    );
}

/// Go: `TestProject_NoLiveSessionYieldsUnknown`
#[tokio::test]
async fn no_live_session_yields_unknown() {
    let world = fully_covered_single_host().await;
    world.add_network("net-nosession", "idle", AGENT_A).await;
    world.sessions.remove(AGENT_A);
    assert_eq!(
        world.network("net-nosession").await.safe_to_remove,
        Safety::Unknown
    );
}

/// Go: `TestProject_StaleCoverageYieldsUnknown`
#[tokio::test]
async fn stale_coverage_yields_unknown() {
    let world = World::new().await;
    world.add_agent(AGENT_A, "online", SESS_A).await;
    world
        .cover(
            AGENT_A,
            SESS_A,
            &[InventoryKind::Network, InventoryKind::Volume],
        )
        .await;
    world
        .cover_stale(AGENT_A, SESS_A, &InventoryKind::Container)
        .await;
    world.add_network("net-stale", "idle", AGENT_A).await;
    assert_eq!(
        world.network("net-stale").await.safe_to_remove,
        Safety::Unknown
    );
}

/// Go: `TestProject_IncompleteCoverageYieldsUnknown`
#[tokio::test]
async fn incomplete_coverage_yields_unknown() {
    let world = World::new().await;
    world.add_agent(AGENT_A, "online", SESS_A).await;
    world
        .cover(
            AGENT_A,
            SESS_A,
            &[InventoryKind::Network, InventoryKind::Volume],
        )
        .await;
    world
        .cover_incomplete(AGENT_A, SESS_A, &InventoryKind::Container)
        .await;
    world.add_network("net-incomplete", "idle", AGENT_A).await;
    assert_eq!(
        world.network("net-incomplete").await.safe_to_remove,
        Safety::Unknown
    );
}

/// The milestone's acceptance case: an attachment makes a network in use, and its agent stopping
/// flips the answer to unknown, the stale list kept for context.
/// Go: `TestProject_FailedCoverageFlipsInUseToUnknown`
#[tokio::test]
async fn failed_coverage_flips_in_use_to_unknown() {
    let world = fully_covered_single_host().await;
    world.add_network("net-flip", "frontend", AGENT_A).await;
    world
        .add_volume(
            "vol-flip",
            AGENT_A,
            Some(world.ago(SignedDuration::from_hours(1))),
            None,
            None,
        )
        .await;
    world
        .add_container(
            "ctr-flip",
            "web",
            AGENT_A,
            Some(&[by_id("net-flip")]),
            Some(&[volume_mount("vol-flip")]),
        )
        .await;
    let before = world.project().await;
    assert_eq!(network(&before, "net-flip").safe_to_remove, Safety::InUse);
    assert_eq!(
        volume(&before, "vol-flip", AGENT_A).verdict.safe_to_remove,
        Safety::InUse
    );

    world.sessions.remove(AGENT_A);
    world.set_status(AGENT_A, "offline").await;
    let after = world.project().await;
    let got = network(&after, "net-flip");
    assert_eq!(got.safe_to_remove, Safety::Unknown);
    assert_eq!(
        got.used_by.len(),
        1,
        "usedBy is kept for context: {:?}",
        got.used_by
    );
    assert!(
        !got.unknown_reason.is_empty(),
        "unknown must carry a reason"
    );
    assert_eq!(
        volume(&after, "vol-flip", AGENT_A).verdict.safe_to_remove,
        Safety::Unknown
    );
}

/// A local network is answered from its own engine's evidence alone.
/// Go: `TestProject_LocalNetworkUsesOwningAgentEvidence`
#[tokio::test]
async fn local_network_uses_owning_agent_evidence() {
    let world = World::new().await;
    world.add_agent(AGENT_A, "online", SESS_A).await;
    world.add_agent(AGENT_B, "offline", "").await;
    world.cover(AGENT_A, SESS_A, ENGINE_KINDS).await;
    world
        .add_scoped_network("net-local-a", "bridge", AGENT_A, "local")
        .await;
    world
        .add_scoped_network("net-local-b", "bridge", AGENT_B, "local")
        .await;
    let projection = world.project().await;
    let got = network(&projection, "net-local-a");
    assert_eq!(got.safe_to_remove, Safety::Safe, "{}", got.unknown_reason);
    assert_eq!(
        network(&projection, "net-local-b").safe_to_remove,
        Safety::Unknown
    );
}

/// Leader evidence is tracked per kind.
/// Go: `TestProject_MissingSecretInventoryDoesNotAffectNetworks`
#[tokio::test]
async fn missing_secret_inventory_does_not_affect_networks() {
    let world = World::new().await;
    world.add_agent(AGENT_A, "online", SESS_A).await;
    world.sessions.set_authority(AGENT_A);
    world.cover(AGENT_A, SESS_A, &ALL_REPORTED[..5]).await;
    world
        .add_network("net-independent", "frontend", AGENT_A)
        .await;
    world.add_config("cfg-independent", "conf").await;
    world.add_secret("sec-uncovered", "pass").await;
    let projection = world.project().await;
    let got = network(&projection, "net-independent");
    assert_eq!(got.safe_to_remove, Safety::Safe, "{}", got.unknown_reason);
    let got = &projection.configs["cfg-independent"];
    assert_eq!(got.safe_to_remove, Safety::Safe, "{}", got.unknown_reason);
    assert_eq!(
        projection.secrets["sec-uncovered"].safe_to_remove,
        Safety::Unknown
    );
}

/// A member node no agent claims is a hole in the evidence.
/// Go: `TestProject_MemberNodeWithNoBoundAgentIsUncovered`
#[tokio::test]
async fn member_node_with_no_bound_agent_is_uncovered() {
    let world = World::new().await;
    world.add_agent(AGENT_A, "online", SESS_A).await;
    world.sessions.set_authority(AGENT_A);
    world.cover(AGENT_A, SESS_A, ALL_REPORTED).await;
    world.add_network("net-orphan-node", "idle", AGENT_A).await;
    world.add_node("node-unclaimed", "worker", "ready").await;
    world.apply_membership(&["node-unclaimed"]).await;
    assert_eq!(
        world.network("net-orphan-node").await.safe_to_remove,
        Safety::Unknown
    );
}

/// A departed node is not required evidence.
/// Go: `TestProject_DepartedNodeDoesNotBlockCoverage`
#[tokio::test]
async fn departed_node_does_not_block_coverage() {
    let world = World::new().await;
    world.add_agent(AGENT_A, "online", SESS_A).await;
    world.add_agent(AGENT_B, "offline", "").await;
    world.sessions.set_authority(AGENT_A);
    world.cover(AGENT_A, SESS_A, ALL_REPORTED).await;
    world
        .add_network("net-after-removal", "idle", AGENT_A)
        .await;
    for node_id in ["node-a", "node-gone"] {
        world.add_node(node_id, "worker", "ready").await;
    }
    world.bind(AGENT_A, "node-a").await;
    world.bind(AGENT_B, "node-gone").await;
    world.apply_membership(&["node-a"]).await;
    let got = world.network("net-after-removal").await;
    assert_eq!(got.safe_to_remove, Safety::Safe, "{}", got.unknown_reason);
}

/// An agent clock running fast must not keep its coverage fresh forever.
/// Go: `TestProject_FutureCollectedAtIsNotFresh`
#[tokio::test]
async fn future_collected_at_is_not_fresh() {
    let world = fully_covered_single_host().await;
    world
        .add_scoped_network("net-future", "bridge", AGENT_A, "local")
        .await;
    let future = world
        .now
        .checked_add(SignedDuration::from_hours(48))
        .expect("a timestamp");
    world
        .cover_row(AGENT_A, SESS_A, &InventoryKind::Container, true, 2, future)
        .await;
    assert_eq!(
        world.network("net-future").await.safe_to_remove,
        Safety::Unknown
    );
}

/// An ID-or-name target is settled against the network inventory.
/// Go: `TestProject_UndecidableNetworkTargetResolvesBothWays`
#[tokio::test]
async fn undecidable_network_target_resolves_both_ways() {
    let world = fully_covered_single_host().await;
    world.sessions.set_authority(AGENT_A);
    world.add_network("net-by-id", "alpha", AGENT_A).await;
    world.add_network("net-by-name-id", "beta", AGENT_A).await;
    let target = |target: &str| ObjectRef {
        target: target.to_owned(),
        ..ObjectRef::default()
    };
    world
        .add_service(
            "svc-targets",
            "targets",
            Some(&[target("net-by-id"), target("beta")]),
            None,
            None,
        )
        .await;
    let projection = world.project().await;
    assert_eq!(
        network(&projection, "net-by-id").safe_to_remove,
        Safety::InUse
    );
    assert_eq!(
        network(&projection, "net-by-name-id").safe_to_remove,
        Safety::InUse
    );
}
