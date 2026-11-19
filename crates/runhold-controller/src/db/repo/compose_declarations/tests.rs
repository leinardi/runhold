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

use sqlx::SqlitePool;

use super::*;
use crate::db::repo::agents::{InsertAgent, insert_agent};
use crate::db::testing::memory;

const AGENT: &str = "agent-1";
const SESSION: &str = "session-a";
const UPDATED_AT: &str = "2026-11-18T10:00:00.5Z";

/// The declarations reference their agent, so a removed agent's rows go with it.
async fn pool_with_agent() -> SqlitePool {
    let pool = memory().await;
    insert_agent(
        &pool,
        &InsertAgent {
            agent_id: AGENT,
            token_hash: "hash",
            hostname: "agent-1-host",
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
    pool
}

fn project(name: &str, network_keys: &[&str], volume_keys: &[&str]) -> ProjectDeclaration {
    ProjectDeclaration {
        agent_id: AGENT.to_owned(),
        project: name.to_owned(),
        network_keys: network_keys.iter().map(|key| (*key).to_owned()).collect(),
        volume_keys: volume_keys.iter().map(|key| (*key).to_owned()).collect(),
        ..ProjectDeclaration::default()
    }
}

fn snapshot(
    session_id: &str,
    generation: i64,
    complete: bool,
    projects: Vec<ProjectDeclaration>,
) -> Snapshot {
    Snapshot {
        agent_id: AGENT.to_owned(),
        session_id: session_id.to_owned(),
        generation,
        complete,
        incomplete_reason: if complete {
            String::new()
        } else {
            "one project could not be enumerated".to_owned()
        },
        // Identical across generations: retraction is keyed on (session, generation), never on
        // the agent's own clock.
        collected_at: "2023-11-14T22:13:20Z".to_owned(),
        projects,
    }
}

/// Go's `applyDeclarations`: applies in the test session and requires it applied.
async fn apply(
    pool: &SqlitePool,
    generation: i64,
    complete: bool,
    projects: Vec<ProjectDeclaration>,
) {
    let applied = apply_compose_declarations(
        pool,
        &snapshot(SESSION, generation, complete, projects),
        UPDATED_AT,
    )
    .await
    .unwrap();
    assert!(applied, "generation {generation} was applied");
}

fn names(rows: &[ProjectDeclaration]) -> Vec<&str> {
    rows.iter().map(|row| row.project.as_str()).collect()
}

/// Go: `TestApplyComposeDeclarations_CompleteSnapshotRetractsAVanishedProject`
#[tokio::test]
async fn a_complete_snapshot_retracts_a_vanished_project() {
    let pool = pool_with_agent().await;
    apply(
        &pool,
        1,
        true,
        vec![
            project("media", &["backend"], &[]),
            project("blog", &[], &[]),
        ],
    )
    .await;
    apply(
        &pool,
        2,
        true,
        vec![project("media", &["backend", "frontend"], &[])],
    )
    .await;

    let rows = list_project_declarations(&pool).await.unwrap();
    assert_eq!(names(&rows), ["media"]);
    assert_eq!(rows[0].network_keys, ["backend", "frontend"]);
    assert!(rows[0].services.is_empty());
}

/// Go: `TestApplyComposeDeclarations_IncompleteSnapshotDeletesNothing`
#[tokio::test]
async fn an_incomplete_snapshot_deletes_nothing() {
    let pool = pool_with_agent().await;
    apply(
        &pool,
        1,
        true,
        vec![
            project("media", &[], &["data"]),
            project("blog", &[], &["posts"]),
        ],
    )
    .await;
    apply(&pool, 2, false, vec![project("media", &[], &["data"])]).await;

    assert_eq!(list_project_declarations(&pool).await.unwrap().len(), 2);
    let coverage = list_coverage(&pool).await.unwrap();
    assert_eq!(coverage.len(), 1);
    assert!(!coverage[0].complete);
    assert_eq!(
        coverage[0].incomplete_reason,
        "one project could not be enumerated"
    );
    assert_eq!(coverage[0].updated_at, UPDATED_AT);
}

/// Go: `TestApplyComposeDeclarations_FencesOnGenerationWithinASession`
#[tokio::test]
async fn a_superseded_generation_within_a_session_is_not_applied() {
    let pool = pool_with_agent().await;
    apply(&pool, 5, true, vec![project("media", &[], &[])]).await;

    let applied = apply_compose_declarations(
        &pool,
        &snapshot(SESSION, 4, true, vec![project("stale", &[], &[])]),
        UPDATED_AT,
    )
    .await
    .unwrap();

    assert!(!applied, "a superseded generation was applied");
    assert_eq!(
        names(&list_project_declarations(&pool).await.unwrap()),
        ["media"]
    );
}

/// Go: `TestApplyComposeDeclarations_ANewSessionRestartsTheComparison`
#[tokio::test]
async fn a_new_session_restarts_the_comparison() {
    let pool = pool_with_agent().await;
    apply(&pool, 9, true, vec![project("media", &[], &[])]).await;

    let applied = apply_compose_declarations(
        &pool,
        &snapshot("session-b", 1, true, vec![project("blog", &[], &[])]),
        UPDATED_AT,
    )
    .await
    .unwrap();

    assert!(applied, "a new session's first snapshot was rejected");
    assert_eq!(
        names(&list_project_declarations(&pool).await.unwrap()),
        ["blog"]
    );
}

/// The names are stored as Go's `json.Marshal` writes them, HTML escapes included.
#[tokio::test]
async fn names_are_stored_as_go_encodes_them() {
    let pool = pool_with_agent().await;
    apply(&pool, 1, true, vec![project("media", &["a<b&c"], &[])]).await;

    let stored: (String, String) = sqlx::query_as(
        "SELECT network_keys, volume_keys FROM compose_project_declarations WHERE project = 'media'",
    )
    .fetch_one(&pool)
    .await
    .unwrap();

    assert_eq!(
        stored,
        (r#"["a\u003cb\u0026c"]"#.to_owned(), "[]".to_owned())
    );
    let rows = list_project_declarations(&pool).await.unwrap();
    assert_eq!(rows[0].network_keys, ["a<b&c"]);
}
