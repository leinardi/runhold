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

use super::*;
use crate::db::repo::agents::{InsertAgent, insert_agent};
use crate::db::testing::memory;

fn coverage(generation: i64, complete: bool, collected_at: &str) -> InventoryCoverage {
    InventoryCoverage {
        agent_id: "agent-cov-1".to_owned(),
        kind: "container".to_owned(),
        session_id: "sess-1".to_owned(),
        generation,
        complete,
        collected_at: collected_at.to_owned(),
    }
}

/// Go: `TestInventoryCoverage_UpsertAndGet`
#[tokio::test]
async fn inventory_coverage_upsert_and_get() {
    let pool = memory().await;
    insert_agent(
        &pool,
        &InsertAgent {
            agent_id: "agent-cov-1",
            token_hash: "hash",
            hostname: "agent-cov-1-host",
            display_name: "",
            os: "linux",
            arch: "amd64",
            engine_version: "27.0.0",
            swarm_role: "manager",
            enrolled_at: "2026-11-18T09:00:00Z".parse().unwrap(),
        },
    )
    .await
    .unwrap();

    let first = coverage(1, true, "2020-01-01T00:00:00Z");
    upsert_inventory_coverage(&pool, &first).await.unwrap();
    assert_eq!(
        get_inventory_coverage(&pool, "agent-cov-1", "container")
            .await
            .unwrap(),
        Some(first)
    );

    // A later report overwrites the same (agent_id, kind) row rather than adding one.
    let second = coverage(2, false, "2020-01-01T00:05:00Z");
    upsert_inventory_coverage(&pool, &second).await.unwrap();
    assert_eq!(
        get_inventory_coverage(&pool, "agent-cov-1", "container")
            .await
            .unwrap(),
        Some(second.clone())
    );
    assert_eq!(list_inventory_coverage(&pool).await.unwrap(), vec![second]);
    assert_eq!(
        get_inventory_coverage(&pool, "agent-cov-1", "node")
            .await
            .unwrap(),
        None
    );
}
