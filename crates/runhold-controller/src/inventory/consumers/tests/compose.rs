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
//! Compose declarations: what a stopped project still holds (`compose_test.go`).

use runhold_protocol::labels::compose::{NETWORK, PROJECT, VOLUME};

use super::*;
use crate::inventory::consumers::{Consumer, ConsumerType, Safety};

/// The single-host Compose baseline every case starts from: agent A online, publishing
/// declarations, its engine covered, definitively outside a Swarm.
async fn compose_host() -> World {
    let world = World::new().await;
    world.add_agent(AGENT_A, "online", SESS_A).await;
    world.publishes_declarations(AGENT_A).await;
    world.cover(AGENT_A, SESS_A, ENGINE_KINDS).await;
    world.bind_non_swarm(AGENT_A).await;
    world
}

fn types(used: &[Consumer]) -> Vec<ConsumerType> {
    used.iter().map(|consumer| consumer.consumer_type).collect()
}

/// Go: `TestProject_ComposeDeclarationKeepsAStoppedProjectsResourcesInUse`
#[tokio::test]
async fn compose_declaration_keeps_a_stopped_projects_resources_in_use() {
    let world = compose_host().await;
    world
        .add_labeled_network(
            "net-backend",
            "media_backend",
            AGENT_A,
            "local",
            Some(&[(PROJECT, "media"), (NETWORK, "backend")]),
        )
        .await;
    world
        .add_labeled_volume(
            "media_data",
            AGENT_A,
            Some(&[(PROJECT, "media"), (VOLUME, "data")]),
        )
        .await;
    world
        .declare_compose(
            AGENT_A,
            SESS_A,
            true,
            vec![project("media", &["backend"], &["data"])],
        )
        .await;
    let projection = world.project().await;
    let got = network(&projection, "net-backend");
    assert_eq!(got.safe_to_remove, Safety::InUse, "{got:?}");
    assert_eq!(
        types(&got.used_by),
        [ConsumerType::ComposeProject],
        "{got:?}"
    );
    assert_eq!(got.used_by[0].name, "media");
    let got = volume(&projection, "media_data", AGENT_A);
    assert_eq!(got.verdict.safe_to_remove, Safety::InUse, "{got:?}");
}

/// QA-67: a running project is not counted beside its own containers, and another project's
/// container does not hide it.
/// Go: `TestProject_ARunningProjectIsNotCountedBesideItsContainers`
#[tokio::test]
async fn a_running_project_is_not_counted_beside_its_containers() {
    let world = compose_host().await;
    world
        .add_labeled_network(
            "net-backend",
            "media_backend",
            AGENT_A,
            "local",
            Some(&[(PROJECT, "media"), (NETWORK, "backend")]),
        )
        .await;
    world
        .add_labeled_network(
            "net-cache",
            "media_cache",
            AGENT_A,
            "local",
            Some(&[(PROJECT, "media"), (NETWORK, "cache")]),
        )
        .await;
    world
        .add_labeled_volume(
            "media_data",
            AGENT_A,
            Some(&[(PROJECT, "media"), (VOLUME, "data")]),
        )
        .await;
    world
        .add_compose_container(
            "ctr-web",
            "media",
            Some(&[by_id("net-backend")]),
            Some(&[volume_mount("media_data")]),
        )
        .await;
    world
        .add_compose_container("ctr-other", "other", Some(&[by_id("net-cache")]), None)
        .await;
    world
        .declare_compose(
            AGENT_A,
            SESS_A,
            true,
            vec![project("media", &["backend", "cache"], &["data"])],
        )
        .await;
    let projection = world.project().await;
    assert_eq!(
        types(&network(&projection, "net-backend").used_by),
        [ConsumerType::Container]
    );
    assert_eq!(
        types(&volume(&projection, "media_data", AGENT_A).verdict.used_by),
        [ConsumerType::Container]
    );
    let cache = types(&network(&projection, "net-cache").used_by);
    assert_eq!(
        cache.len(),
        2,
        "the other project's container and media itself: {cache:?}"
    );
}

/// Go: `TestProject_ComposeDeclarationsMatchLabelsAndNeverNames`
#[tokio::test]
async fn compose_declarations_match_labels_and_never_names() {
    let world = compose_host().await;
    world
        .add_scoped_network("net-lookalike", "media_backend", AGENT_A, "local")
        .await;
    world.add_labeled_volume("media_data", AGENT_A, None).await;
    world
        .declare_compose(
            AGENT_A,
            SESS_A,
            true,
            vec![project("media", &["backend"], &["data"])],
        )
        .await;
    let projection = world.project().await;
    let got = network(&projection, "net-lookalike");
    assert!(
        !types(&got.used_by).contains(&ConsumerType::ComposeProject),
        "the project was attributed by name: {:?}",
        got.used_by
    );
    assert_eq!(got.safe_to_remove, Safety::Unknown, "{got:?}");
    assert!(
        got.unknown_reason.contains("media"),
        "reason {:?} does not name the project",
        got.unknown_reason
    );
    assert_eq!(
        volume(&projection, "media_data", AGENT_A)
            .verdict
            .safe_to_remove,
        Safety::Unknown
    );
}

/// A swarm-scoped network's agent column names only its last reporter.
/// Go: `TestProject_ComposeDeclarationsMatchASwarmScopedNetworkClusterWide`
#[tokio::test]
async fn compose_declarations_match_a_swarm_scoped_network_cluster_wide() {
    let world = World::new().await;
    world.add_agent(AGENT_A, "online", SESS_A).await;
    world.add_agent(AGENT_B, "online", SESS_B).await;
    world.publishes_declarations(AGENT_A).await;
    world.publishes_declarations(AGENT_B).await;
    world.cover(AGENT_A, SESS_A, MANAGER_KINDS).await;
    world.cover(AGENT_B, SESS_B, ENGINE_KINDS).await;
    world.add_node("node-a", "manager", "ready").await;
    world.bind(AGENT_A, "node-a").await;
    world.apply_membership(&["node-a"]).await;
    world.sessions.set_authority(AGENT_A);
    world
        .add_labeled_network(
            "net-overlay",
            "media_backend",
            AGENT_B,
            "swarm",
            Some(&[(PROJECT, "media"), (NETWORK, "backend")]),
        )
        .await;
    world
        .declare_compose(
            AGENT_A,
            SESS_A,
            true,
            vec![project("media", &["backend"], &[])],
        )
        .await;
    world.declare_compose(AGENT_B, SESS_B, true, vec![]).await;
    let got = world.network("net-overlay").await;
    assert_eq!(got.safe_to_remove, Safety::InUse, "{got:?}");
    assert_eq!(got.used_by.len(), 1, "{got:?}");
    assert_eq!(got.used_by[0].name, "media");
}

/// An unresolved declaration clouds only the networks it could be.
/// Go: `TestProject_AnUnresolvedDeclarationOnlyCloudsWhatItCouldBe`
#[tokio::test]
async fn an_unresolved_declaration_only_clouds_what_it_could_be() {
    let world = compose_host().await;
    world
        .declare_compose(
            AGENT_A,
            SESS_A,
            true,
            vec![
                project("media", &["shared-proxy"], &[]),
                project("blog", &["backend"], &[]),
            ],
        )
        .await;
    world
        .add_scoped_network("net-candidate", "proxy", AGENT_A, "local")
        .await;
    world
        .add_labeled_network(
            "net-adopted",
            "infra_proxy",
            AGENT_A,
            "local",
            Some(&[(PROJECT, "infra"), (NETWORK, "proxy")]),
        )
        .await;
    world
        .add_labeled_network(
            "net-other-project",
            "blog_backend",
            AGENT_A,
            "local",
            Some(&[(PROJECT, "blog"), (NETWORK, "backend")]),
        )
        .await;
    world
        .add_labeled_network(
            "net-leftover",
            "blog_oldnet",
            AGENT_A,
            "local",
            Some(&[(PROJECT, "blog"), (NETWORK, "oldnet")]),
        )
        .await;
    world
        .add_scoped_network("net-in-use", "attached", AGENT_A, "local")
        .await;
    world
        .add_container("ctr-1", "app", AGENT_A, Some(&[by_id("net-in-use")]), None)
        .await;
    world.add_labeled_volume("data", AGENT_A, None).await;
    let projection = world.project().await;
    for (network_id, want) in [
        ("net-candidate", Safety::Unknown),
        ("net-adopted", Safety::Unknown),
        ("net-other-project", Safety::InUse),
        ("net-leftover", Safety::Unknown),
        ("net-in-use", Safety::InUse),
    ] {
        let got = network(&projection, network_id);
        assert_eq!(got.safe_to_remove, want, "{network_id}: {got:?}");
    }
    assert_eq!(
        volume(&projection, "data", AGENT_A).verdict.safe_to_remove,
        Safety::Safe,
        "an unresolved network key is not about volumes"
    );
}

/// Another node's project of the same name is a different project.
/// Go: `TestProject_ComposeDeclarationsAreScopedToTheDeclaringAgent`
#[tokio::test]
async fn compose_declarations_are_scoped_to_the_declaring_agent() {
    let world = World::new().await;
    world.add_agent(AGENT_A, "online", SESS_A).await;
    world.add_agent(AGENT_B, "online", SESS_B).await;
    world.publishes_declarations(AGENT_A).await;
    world.publishes_declarations(AGENT_B).await;
    world.cover(AGENT_A, SESS_A, ENGINE_KINDS).await;
    world.cover(AGENT_B, SESS_B, ENGINE_KINDS).await;
    world.bind_non_swarm(AGENT_A).await;
    world
        .add_labeled_network(
            "net-b",
            "media_backend",
            AGENT_B,
            "local",
            Some(&[(PROJECT, "media"), (NETWORK, "backend")]),
        )
        .await;
    world
        .declare_compose(
            AGENT_A,
            SESS_A,
            true,
            vec![project("media", &["backend"], &[])],
        )
        .await;
    world.declare_compose(AGENT_B, SESS_B, true, vec![]).await;
    assert_eq!(world.network("net-b").await.safe_to_remove, Safety::Safe);
}

/// Go: `TestProject_UnusableComposeDeclarationsYieldUnknownRatherThanSafe`
#[tokio::test]
async fn unusable_compose_declarations_yield_unknown_rather_than_safe() {
    let cases = [
        "the agent could not enumerate everything",
        "the set is older than the freshness window",
        "the set belongs to a session that has been replaced",
        "the agent publishes declarations but has sent none",
    ];
    for case in cases {
        let world = compose_host().await;
        world
            .add_scoped_network("net-local", "backend", AGENT_A, "local")
            .await;
        world.add_labeled_volume("data", AGENT_A, None).await;
        match case {
            "the agent could not enumerate everything" => {
                world.declare_compose(AGENT_A, SESS_A, false, vec![]).await;
            }
            "the set is older than the freshness window" => {
                let collected_at = world.ago(stale_after() * 2);
                world
                    .declare_compose_at(AGENT_A, SESS_A, true, collected_at, vec![])
                    .await;
            }
            "the set belongs to a session that has been replaced" => {
                world
                    .declare_compose(AGENT_A, "sess-old", true, vec![])
                    .await;
            }
            _ => {}
        }
        let projection = world.project().await;
        let got = network(&projection, "net-local");
        assert_eq!(got.safe_to_remove, Safety::Unknown, "{case}: {got:?}");
        assert!(
            got.unknown_reason.contains("Compose"),
            "{case}: reason {:?} does not say what is missing",
            got.unknown_reason
        );
        assert_eq!(
            volume(&projection, "data", AGENT_A).verdict.safe_to_remove,
            Safety::Unknown,
            "{case}"
        );
    }
}

/// Go: `TestProject_ADepartedNodesAgentDoesNotPinSwarmNetworksToUnknown`
#[tokio::test]
async fn a_departed_nodes_agent_does_not_pin_swarm_networks_to_unknown() {
    let world = World::new().await;
    world.add_agent(AGENT_A, "online", SESS_A).await;
    world.add_agent(AGENT_B, "offline", "").await;
    world.publishes_declarations(AGENT_A).await;
    world.publishes_declarations(AGENT_B).await;
    world.cover(AGENT_A, SESS_A, MANAGER_KINDS).await;
    for node_id in ["node-a", "node-gone"] {
        world.add_node(node_id, "manager", "ready").await;
    }
    world.bind(AGENT_A, "node-a").await;
    world.bind(AGENT_B, "node-gone").await;
    world.apply_membership(&["node-a"]).await;
    world.sessions.set_authority(AGENT_A);
    world.add_network("net-overlay", "idle", AGENT_A).await;
    world.declare_compose(AGENT_A, SESS_A, true, vec![]).await;
    let got = world.network("net-overlay").await;
    assert_eq!(got.safe_to_remove, Safety::Safe, "{got:?}");
}

/// An agent predating declaration publishing never had anything to say.
/// Go: `TestProject_AnAgentThatNeverPublishesDeclarationsIsUnaffected`
#[tokio::test]
async fn an_agent_that_never_publishes_declarations_is_unaffected() {
    let world = World::new().await;
    world.add_agent(AGENT_A, "online", SESS_A).await;
    world.cover(AGENT_A, SESS_A, ENGINE_KINDS).await;
    world.bind_non_swarm(AGENT_A).await;
    world
        .add_scoped_network("net-local", "backend", AGENT_A, "local")
        .await;
    world.add_labeled_volume("data", AGENT_A, None).await;
    let projection = world.project().await;
    assert_eq!(
        network(&projection, "net-local").safe_to_remove,
        Safety::Safe
    );
    assert_eq!(
        volume(&projection, "data", AGENT_A).verdict.safe_to_remove,
        Safety::Safe
    );
}
