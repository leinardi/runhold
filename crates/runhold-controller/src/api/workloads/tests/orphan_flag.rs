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

//! The orphaned Compose container flag on a workload (`orphan_flag_test.go`).

use std::time::Duration;

use super::*;
use crate::db::repo::compose_declarations::{self, ProjectDeclaration, Snapshot};
use crate::db::testing::memory;
use crate::inventory::consumers::testing::FakeSessions;

const ORPHAN_FLAG: &str = "orphaned-compose-container";
/// `inventory.completeness_stale_after`'s default (`testStaleAfter`).
const TEST_STALE_AFTER: Duration = Duration::from_mins(15);
const TEST_AGENT_ID: &str = "agent-1";
const TEST_SESSION_ID: &str = "session-agent-1";

fn compose<'seed>(
    id: &'seed str,
    name: &'seed str,
    service: &'seed str,
    image: &'seed str,
    status: &'seed str,
) -> ContainerSeed<'seed> {
    ContainerSeed {
        id,
        name,
        project: "media",
        service,
        image,
        status,
        ..ContainerSeed::default()
    }
}

/// The workloads' flags, listed with declaration authority, by name (`workloadFlags`).
async fn workload_flags(db: &SqlitePool) -> HashMap<String, Value> {
    let sessions = Arc::new(FakeSessions::default());
    sessions.set(TEST_AGENT_ID, TEST_SESSION_ID);
    let projector = Projector::new(
        db.clone(),
        sessions as Arc<dyn SessionSource>,
        TEST_STALE_AFTER,
        crate::api::Services::TEST_RECLAIM_AFTER,
        crate::hub::testing::test_clock(),
    );
    let body = list_from(&handler_with(db, Some(projector), None), "").await;
    by_name(&body)
}

/// A complete, current-session declaration for the test agent (`declareProject`).
async fn declare_project(db: &SqlitePool, project: &str, services: &[&str]) {
    let now = stamp::rfc3339(now());
    let applied = compose_declarations::apply_compose_declarations(
        db,
        &Snapshot {
            agent_id: TEST_AGENT_ID.to_owned(),
            session_id: TEST_SESSION_ID.to_owned(),
            generation: 1,
            complete: true,
            collected_at: now.clone(),
            projects: vec![ProjectDeclaration {
                agent_id: TEST_AGENT_ID.to_owned(),
                project: project.to_owned(),
                services: services
                    .iter()
                    .map(|service| (*service).to_owned())
                    .collect(),
                collected_at: now.clone(),
                ..ProjectDeclaration::default()
            }],
            ..Snapshot::default()
        },
        &now,
    )
    .await
    .expect("apply declarations");
    assert!(applied, "declarations were rejected as stale");
}

/// Go: `TestWorkloads_ComposeOrphanFlag`
#[tokio::test]
async fn compose_orphan_flag() {
    let db = memory().await;
    seed_agent(&db, "online").await;
    seed_container(
        &db,
        &compose("ctr-web", "media_web_1", "web", "nginx:1", "exited"),
    )
    .await;
    seed_container(
        &db,
        &compose("ctr-cache", "media_cache_1", "cache", "redis:7", "running"),
    )
    .await;
    declare_project(&db, "media", &["web", "db"]).await;

    let all = workload_flags(&db).await;
    assert!(
        !has_flag(&all["web"], ORPHAN_FLAG),
        "a still-declared service must not be orphaned: {}",
        all["web"]["flags"]
    );
    assert!(
        has_flag(&all["cache"], ORPHAN_FLAG),
        "a service the configured project no longer declares must be orphaned: {}",
        all["cache"]["flags"]
    );
}

/// Go: `TestWorkloads_ComposeOrphanFlagNeedsAuthority`
#[tokio::test]
async fn compose_orphan_flag_needs_authority() {
    let db = memory().await;
    seed_agent(&db, "online").await;
    seed_container(
        &db,
        &compose("ctr-cache", "media_cache_1", "cache", "redis:7", "running"),
    )
    .await;
    let body = list(&db, "").await;
    for item in items(&body) {
        assert!(
            !has_flag(item, ORPHAN_FLAG),
            "{}: no declaration authority means no orphan flag",
            item["name"]
        );
    }
}
