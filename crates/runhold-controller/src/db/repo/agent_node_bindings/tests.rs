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

use jiff::Timestamp;
use sqlx::SqlitePool;

use super::*;
use crate::db::repo::agents::{
    InsertAgent, insert_agent, set_agent_offline_since, update_agent_status,
};
use crate::db::repo::inventory_coverage::{
    InventoryCoverage, list_inventory_coverage, upsert_inventory_coverage,
};
use crate::db::testing::memory;

const OBSERVED_AT: &str = "2026-11-18T10:00:00Z";

fn at(text: &str) -> Timestamp {
    text.parse().expect("a test timestamp")
}

/// A minimal agent row, as Go's `insertAgentForBindingTest`.
async fn insert_binding_agent(pool: &SqlitePool, agent_id: &str) {
    let hostname = format!("{agent_id}-host");
    insert_agent(
        pool,
        &InsertAgent {
            agent_id,
            token_hash: "hash",
            hostname: &hostname,
            display_name: "",
            os: "linux",
            arch: "amd64",
            engine_version: "27.0.0",
            swarm_role: "manager",
            enrolled_at: at("2026-11-18T09:00:00Z"),
        },
    )
    .await
    .unwrap();
}

/// A node row with no agent, as the leader's first snapshot writes it.
async fn insert_node(pool: &SqlitePool, node_id: &str) {
    sqlx::query(
        "INSERT INTO nodes (node_id, hostname, role, availability, status, engine_version, os,
                            arch, collected_at)
         VALUES (?, ?, 'worker', 'active', 'ready', '27.0.0', 'linux', 'amd64', ?)",
    )
    .bind(node_id)
    .bind(format!("{node_id}.local"))
    .bind(OBSERVED_AT)
    .execute(pool)
    .await
    .unwrap();
}

async fn node_agent_id(pool: &SqlitePool, node_id: &str) -> Option<String> {
    sqlx::query_scalar("SELECT agent_id FROM nodes WHERE node_id = ?")
        .bind(node_id)
        .fetch_one(pool)
        .await
        .unwrap()
}

fn claim<'a>(agent_id: &'a str, state: &'a str, node_id: &'a str) -> ApplyBinding<'a> {
    ApplyBinding {
        agent_id,
        state,
        node_id,
        session_id: "sess-1",
        observed_at: OBSERVED_AT,
        offline_handoff_cutoff: None,
    }
}

/// Go: `TestAgentNodeBindings_CheckConstraint_RejectsSwarmNodeWithoutNodeID`
#[tokio::test]
async fn a_swarm_node_binding_without_a_node_id_is_refused() {
    let pool = memory().await;
    insert_binding_agent(&pool, "agent-check-1").await;

    let refused = apply_agent_node_binding(&pool, &claim("agent-check-1", STATE_SWARM_NODE, ""))
        .await
        .unwrap_err();

    assert!(matches!(refused, BindingError::Invalid { .. }), "{refused}");
    assert_eq!(
        get_agent_node_binding(&pool, "agent-check-1")
            .await
            .unwrap(),
        None
    );
}

/// Go: `TestAgentNodeBindings_CheckConstraint_RejectsNonSwarmWithNodeID`
#[tokio::test]
async fn a_non_swarm_binding_with_a_node_id_is_refused_by_the_schema() {
    let pool = memory().await;
    insert_binding_agent(&pool, "agent-check-2").await;

    let inserted = sqlx::query(
        "INSERT INTO agent_node_bindings (agent_id, state, node_id, session_id, observed_at)
         VALUES (?, 'non_swarm', 'node-should-not-be-here', 'sess-1', ?)",
    )
    .bind("agent-check-2")
    .bind(OBSERVED_AT)
    .execute(&pool)
    .await;

    assert!(inserted.is_err(), "the CHECK constraint refuses it");
}

/// Go: `TestApplyAgentNodeBinding_SyncsNodeAgentIDAndReleasesPrevious`
#[tokio::test]
async fn apply_agent_node_binding_syncs_node_agent_id_and_releases_previous() {
    let pool = memory().await;
    insert_binding_agent(&pool, "agent-sync-1").await;
    insert_node(&pool, "node-sync-a").await;
    insert_node(&pool, "node-sync-b").await;

    apply_agent_node_binding(
        &pool,
        &claim("agent-sync-1", STATE_SWARM_NODE, "node-sync-a"),
    )
    .await
    .unwrap();
    assert_eq!(
        node_agent_id(&pool, "node-sync-a").await.as_deref(),
        Some("agent-sync-1")
    );

    let mut switch = claim("agent-sync-1", STATE_SWARM_NODE, "node-sync-b");
    switch.session_id = "sess-2";
    apply_agent_node_binding(&pool, &switch).await.unwrap();

    assert_eq!(node_agent_id(&pool, "node-sync-a").await, None, "released");
    assert_eq!(
        node_agent_id(&pool, "node-sync-b").await.as_deref(),
        Some("agent-sync-1")
    );
}

/// Go: `TestAgentNodeBindingsAndInventoryCoverage_CascadeDeleteWithAgent`
#[tokio::test]
async fn bindings_and_inventory_coverage_cascade_delete_with_agent() {
    let pool = memory().await;
    insert_binding_agent(&pool, "agent-cascade-1").await;
    apply_agent_node_binding(
        &pool,
        &claim("agent-cascade-1", STATE_SWARM_NODE, "node-cascade-1"),
    )
    .await
    .unwrap();
    upsert_inventory_coverage(
        &pool,
        &InventoryCoverage {
            agent_id: "agent-cascade-1".to_owned(),
            kind: "container".to_owned(),
            session_id: "sess-1".to_owned(),
            generation: 1,
            complete: true,
            collected_at: OBSERVED_AT.to_owned(),
        },
    )
    .await
    .unwrap();

    sqlx::query("DELETE FROM agents WHERE agent_id = ?")
        .bind("agent-cascade-1")
        .execute(&pool)
        .await
        .unwrap();

    assert_eq!(
        get_agent_node_binding(&pool, "agent-cascade-1")
            .await
            .unwrap(),
        None
    );
    assert!(list_inventory_coverage(&pool).await.unwrap().is_empty());
}

/// A transient `unknown` never releases a Swarm binding the agent holds.
#[tokio::test]
async fn an_unknown_report_preserves_a_swarm_binding() {
    let pool = memory().await;
    insert_binding_agent(&pool, "agent-1").await;
    apply_agent_node_binding(&pool, &claim("agent-1", STATE_SWARM_NODE, "node-1"))
        .await
        .unwrap();

    let applied = apply_agent_node_binding(&pool, &claim("agent-1", STATE_UNKNOWN, ""))
        .await
        .unwrap();

    assert!(applied.preserved);
    let binding = get_agent_node_binding(&pool, "agent-1")
        .await
        .unwrap()
        .unwrap();
    assert_eq!(binding.state, STATE_SWARM_NODE);
    assert_eq!(binding.node_id.as_deref(), Some("node-1"));
}

/// A competing claim is refused while the incumbent is not offline since the cutoff, and hands
/// the node over once it is.
#[tokio::test]
async fn a_competing_claim_is_refused_until_the_incumbent_is_offline_long_enough() {
    let pool = memory().await;
    insert_binding_agent(&pool, "incumbent").await;
    insert_binding_agent(&pool, "claimant").await;
    apply_agent_node_binding(&pool, &claim("incumbent", STATE_SWARM_NODE, "node-1"))
        .await
        .unwrap();
    let cutoff = at("2026-11-18T09:30:00Z");
    let mut competing = claim("claimant", STATE_SWARM_NODE, "node-1");
    competing.offline_handoff_cutoff = Some(cutoff);

    let refused = apply_agent_node_binding(&pool, &competing).await.unwrap();
    assert_eq!(refused.refused_by_agent_id.as_deref(), Some("incumbent"));
    let claimant = get_agent_node_binding(&pool, "claimant")
        .await
        .unwrap()
        .unwrap();
    assert_eq!(claimant.state, STATE_UNKNOWN);

    update_agent_status(&pool, "incumbent", "offline", "", cutoff)
        .await
        .unwrap();
    set_agent_offline_since(&pool, "incumbent", at("2026-11-18T09:00:00Z"))
        .await
        .unwrap();
    let handed = apply_agent_node_binding(&pool, &competing).await.unwrap();

    assert_eq!(handed.refused_by_agent_id, None);
    let owner = get_node_binding_owner(&pool, "node-1")
        .await
        .unwrap()
        .unwrap();
    assert_eq!(owner.agent_id, "claimant");
    let released = get_agent_node_binding(&pool, "incumbent")
        .await
        .unwrap()
        .unwrap();
    assert_eq!(released.state, STATE_UNKNOWN);
    assert_eq!(released.node_id, None);
}
