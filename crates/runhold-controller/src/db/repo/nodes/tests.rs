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

use super::{
    Node, UpsertNode, apply_node_membership, get_node_by_id, list_nodes, upsert_node_rows,
};
use crate::db::repo::seed_agent;
use crate::db::testing::memory;

fn node(node_id: &str, role: &str, collected_at: &str) -> UpsertNode {
    UpsertNode {
        node_id: node_id.to_owned(),
        hostname: format!("{node_id}.local"),
        role: role.to_owned(),
        availability: "active".to_owned(),
        status: "ready".to_owned(),
        engine_version: "27.0.0".to_owned(),
        os: "linux".to_owned(),
        arch: "amd64".to_owned(),
        collected_at: collected_at.to_owned(),
        ..UpsertNode::default()
    }
}

async fn stored(db: &SqlitePool, node_id: &str) -> Node {
    get_node_by_id(db, node_id)
        .await
        .unwrap()
        .unwrap_or_else(|| panic!("node {node_id} must exist"))
}

/// Go: `TestUpsertAndListNodes`
#[tokio::test]
async fn upsert_and_list_nodes() {
    let db = memory().await;
    let mut row = UpsertNode {
        last_seen_at: Some("2026-01-01T00:00:00Z".to_owned()),
        ..node("node-xyz", "manager", "")
    };
    upsert_node_rows(&db, &row).await.unwrap();
    row.hostname = "node-xyz-renamed.local".to_owned();
    upsert_node_rows(&db, &row).await.unwrap();

    let nodes = list_nodes(&db).await.unwrap();
    assert_eq!(nodes.len(), 1, "an upsert, not a second row");
    assert_eq!(nodes[0].node_id, "node-xyz");
    assert_eq!(nodes[0].hostname, "node-xyz-renamed.local");
    assert_eq!(nodes[0].os, "linux");
}

/// Go: `TestApplyNodeMembership_MarksAbsentPreservesPresentAndClearsOnRejoin`
#[tokio::test]
async fn apply_node_membership_marks_absent_preserves_present_and_clears_on_rejoin() {
    let db = memory().await;
    for node_id in ["node-mem-stays", "node-mem-leaves"] {
        upsert_node_rows(&db, &node(node_id, "worker", "2026-01-01T00:00:00Z"))
            .await
            .unwrap();
    }
    let removed_at: Timestamp = "2026-01-01T00:05:00Z".parse().unwrap();

    apply_node_membership(&db, &["node-mem-stays".to_owned()], removed_at)
        .await
        .unwrap();
    assert_eq!(stored(&db, "node-mem-stays").await.removed_at, None);
    assert_eq!(
        stored(&db, "node-mem-leaves").await.removed_at.as_deref(),
        Some("2026-01-01T00:05:00Z"),
        "a state, not a deletion"
    );

    let both = ["node-mem-stays".to_owned(), "node-mem-leaves".to_owned()];
    apply_node_membership(&db, &both, removed_at).await.unwrap();
    assert_eq!(
        stored(&db, "node-mem-leaves").await.removed_at,
        None,
        "a rejoin clears it"
    );
}

/// Binds `agent_id` to node-derive. `ApplyAgentNodeBinding` moves with the agent hub, so the
/// handoff it performs (the previous holder released, the claimant bound) is written directly.
async fn bind(db: &SqlitePool, agent_id: &str) {
    sqlx::query(
        "UPDATE agent_node_bindings SET state = 'unknown', node_id = NULL
         WHERE node_id = 'node-derive'",
    )
    .execute(db)
    .await
    .unwrap();
    sqlx::query(
        "INSERT INTO agent_node_bindings (agent_id, state, node_id, session_id, observed_at)
         VALUES (?, 'swarm_node', 'node-derive', ?, '2026-01-01T00:00:00Z')
         ON CONFLICT (agent_id) DO UPDATE SET state = excluded.state, node_id = excluded.node_id",
    )
    .bind(agent_id)
    .bind(format!("sess-{agent_id}"))
    .execute(db)
    .await
    .unwrap();
}

/// Go: `TestUpsertNode_DerivesAgentIDFromBinding`
#[tokio::test]
async fn upsert_node_derives_agent_id_from_binding() {
    let db = memory().await;
    for agent_id in ["agent-derive-old", "agent-derive-new"] {
        seed_agent(&db, agent_id).await;
    }
    let upsert = |collected_at: &'static str| {
        let db = db.clone();
        async move {
            upsert_node_rows(&db, &node("node-derive", "worker", collected_at))
                .await
                .unwrap();
            stored(&db, "node-derive").await.agent_id
        }
    };

    assert_eq!(
        upsert("2026-01-01T00:00:00Z").await,
        None,
        "unbound: NULL, never the reporting manager"
    );

    bind(&db, "agent-derive-old").await;
    assert_eq!(
        upsert("2026-01-01T00:01:00Z").await.as_deref(),
        Some("agent-derive-old")
    );

    bind(&db, "agent-derive-new").await;
    assert_eq!(
        upsert("2026-01-01T00:02:00Z").await.as_deref(),
        Some("agent-derive-new"),
        "a later snapshot reflects the handoff, never reverts it"
    );
}

/// Go: `TestUpsertNodeRows_VersionOverridesSkewedClock`
#[tokio::test]
async fn upsert_node_rows_version_overrides_skewed_clock() {
    let db = memory().await;
    let current = UpsertNode {
        version: 2,
        ..node("node-skew", "manager", "2026-01-01T00:10:00Z")
    };
    upsert_node_rows(&db, &current).await.unwrap();

    let stale = UpsertNode {
        hostname: "node-skew-stale.local".to_owned(),
        status: "down".to_owned(),
        version: 1,
        ..node("node-skew", "manager", "2026-01-01T00:20:00Z")
    };
    assert_eq!(
        upsert_node_rows(&db, &stale).await.unwrap(),
        0,
        "a lower version with a later collection is refused"
    );
    assert_eq!(stored(&db, "node-skew").await.status, "ready");
}
