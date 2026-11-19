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

//! `ListNetworks` and `GetNetworkByID` move with M5's handlers, so the rows are read back
//! directly.

use sqlx::SqlitePool;

use super::{
    UpsertNetwork, delete_local_network, prune_local_networks_not_in, prune_swarm_networks_not_in,
    upsert_network,
};
use crate::db::repo::resource_tombstones::get_resource_tombstone;
use crate::db::repo::seed_agent;
use crate::db::testing::memory;

/// Two agents with one row each of every shape the network prunes tell apart
/// (`seedScopedNetworks`): agent-a owns a local network and a swarm-scoped overlay it last
/// reported, agent-b another local network and the overlay the leader's list keeps.
async fn seed_scoped_networks() -> SqlitePool {
    let db = memory().await;
    for agent_id in ["agent-a", "agent-b"] {
        seed_agent(&db, agent_id).await;
    }
    for (id, agent, scope) in [
        ("net-local-a", "agent-a", "local"),
        ("net-local-b", "agent-b", "local"),
        ("net-overlay-gone", "agent-a", "swarm"),
        ("net-overlay-kept", "agent-b", "swarm"),
    ] {
        upsert_network(
            &db,
            &UpsertNetwork {
                network_id: id.to_owned(),
                agent_id: Some(agent.to_owned()),
                name: id.to_owned(),
                driver: "overlay".to_owned(),
                scope: scope.to_owned(),
                collected_at: "2026-01-01T00:00:00Z".to_owned(),
                ..UpsertNetwork::default()
            },
        )
        .await
        .unwrap();
    }
    db
}

async fn has_network(db: &SqlitePool, network_id: &str) -> bool {
    sqlx::query_scalar::<_, i64>("SELECT COUNT(*) FROM networks WHERE network_id = ?")
        .bind(network_id)
        .fetch_one(db)
        .await
        .unwrap()
        == 1
}

/// Asserts the network's tombstone: present with version 0 and the row's own collection stamp, or
/// absent (`requireNetworkTombstone`).
async fn assert_tombstone(db: &SqlitePool, network_id: &str, want: bool) {
    let tombstone = get_resource_tombstone(db, "network", network_id)
        .await
        .unwrap();
    match tombstone {
        Some(tombstone) => {
            assert!(want, "network {network_id} must not be tombstoned");
            assert_eq!(tombstone.version, 0, "{network_id}");
            assert_eq!(
                tombstone.collected_at, "2026-01-01T00:00:00Z",
                "{network_id}"
            );
        }
        None => assert!(!want, "network {network_id} must be tombstoned"),
    }
}

/// Go: `TestUpsertAndListNetworks`
#[tokio::test]
async fn upsert_and_list_networks() {
    let db = memory().await;
    let row = UpsertNetwork {
        network_id: "net-001".to_owned(),
        name: "overlay-net".to_owned(),
        driver: "overlay".to_owned(),
        scope: "swarm".to_owned(),
        collected_at: "2026-01-01T00:00:00Z".to_owned(),
        ..UpsertNetwork::default()
    };
    upsert_network(&db, &row).await.unwrap();

    let drivers: Vec<String> = sqlx::query_scalar("SELECT driver FROM networks")
        .fetch_all(&db)
        .await
        .unwrap();
    assert_eq!(drivers, ["overlay"]);
}

/// Go: `TestPruneSwarmNetworksNotIn_OnlySwarmRowsWithTombstones`
#[tokio::test]
async fn prune_swarm_networks_not_in_only_swarm_rows_with_tombstones() {
    let db = seed_scoped_networks().await;

    prune_swarm_networks_not_in(&db, &["net-overlay-kept".to_owned()])
        .await
        .unwrap();

    assert!(!has_network(&db, "net-overlay-gone").await);
    assert_tombstone(&db, "net-overlay-gone", true).await;
    assert!(has_network(&db, "net-overlay-kept").await);
    assert_tombstone(&db, "net-overlay-kept", false).await;
    for local in ["net-local-a", "net-local-b"] {
        assert!(has_network(&db, local).await, "{local}");
        assert_tombstone(&db, local, false).await;
    }
}

/// Go: `TestPruneSwarmNetworksNotIn_TombstoneFailureKeepsTheRow`
#[tokio::test]
async fn prune_swarm_networks_not_in_tombstone_failure_keeps_the_row() {
    let db = seed_scoped_networks().await;
    sqlx::query(
        "CREATE TRIGGER refuse_tombstones BEFORE INSERT ON resource_tombstones
         BEGIN SELECT RAISE(ABORT, 'tombstone refused'); END",
    )
    .execute(&db)
    .await
    .unwrap();

    let pruned = prune_swarm_networks_not_in(&db, &["net-overlay-kept".to_owned()]).await;
    assert!(
        pruned.is_err(),
        "prune must fail when its tombstone cannot be written"
    );
    assert!(has_network(&db, "net-overlay-gone").await);
}

/// Go: `TestPruneSwarmNetworksNotIn_EmptyKeep`
#[tokio::test]
async fn prune_swarm_networks_not_in_empty_keep() {
    let db = seed_scoped_networks().await;

    prune_swarm_networks_not_in(&db, &[]).await.unwrap();

    assert!(!has_network(&db, "net-overlay-gone").await);
    assert!(!has_network(&db, "net-overlay-kept").await);
    assert!(has_network(&db, "net-local-a").await);
    assert!(has_network(&db, "net-local-b").await);
}

/// Go: `TestPruneLocalNetworksNotIn_LeavesSwarmRows`
#[tokio::test]
async fn prune_local_networks_not_in_leaves_swarm_rows() {
    let db = seed_scoped_networks().await;

    prune_local_networks_not_in(&db, "agent-a", &[])
        .await
        .unwrap();

    assert!(!has_network(&db, "net-local-a").await);
    assert_tombstone(&db, "net-local-a", false).await;
    assert!(has_network(&db, "net-overlay-gone").await);
    assert!(has_network(&db, "net-local-b").await);
}

/// Go: `TestDeleteLocalNetwork_OwnerAndScope`
#[tokio::test]
async fn delete_local_network_owner_and_scope() {
    let db = seed_scoped_networks().await;

    // Swarm-scoped though agent-a owns it, and someone else's local network.
    for (id, agent) in [("net-overlay-gone", "agent-a"), ("net-local-b", "agent-a")] {
        delete_local_network(&db, id, agent).await.unwrap();
    }
    assert!(has_network(&db, "net-overlay-gone").await);
    assert!(has_network(&db, "net-local-b").await);

    delete_local_network(&db, "net-local-a", "agent-a")
        .await
        .unwrap();
    assert!(!has_network(&db, "net-local-a").await);
}
