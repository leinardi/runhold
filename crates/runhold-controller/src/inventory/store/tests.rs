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

use std::sync::Arc;

use clock::FakeClock;
use runhold_protocol::wire::{ContainerRecord, NetworkRecord, NodeRecord, ServiceRecord};
use sqlx::SqlitePool;

use super::{NodeResult, ServiceResult, Store};
use crate::db::repo::containers::{Container, get_container_by_id};
use crate::db::repo::networks::forget_network;
use crate::db::repo::seed_agent;
use crate::db::repo::services::{Service, get_service_by_id};
use crate::db::testing::memory;

const TEST_AGENT_ID: &str = "agent-1";

/// A store over a fresh database holding the agent every record is reported by (`newStore`).
async fn new_store() -> (Store, SqlitePool) {
    let db = memory().await;
    seed_agent(&db, TEST_AGENT_ID).await;
    let clock = Arc::new(FakeClock::new("2026-04-01T00:00:00Z".parse().unwrap()));
    (Store::new(db.clone(), clock), db)
}

async fn container(db: &SqlitePool, container_id: &str) -> Container {
    get_container_by_id(db, container_id)
        .await
        .unwrap()
        .unwrap()
}

async fn service(db: &SqlitePool, service_id: &str) -> Service {
    get_service_by_id(db, service_id).await.unwrap().unwrap()
}

/// Go: `TestUpsertNetwork_TombstonedNetworkIsNotResurrected`
#[tokio::test]
async fn upsert_network_tombstoned_network_is_not_resurrected() {
    const NETWORK_ID: &str = "net-tombstoned";
    let (store, db) = new_store().await;
    let record = NetworkRecord {
        network_id: NETWORK_ID.to_owned(),
        name: "tombstone-net".to_owned(),
        driver: "overlay".to_owned(),
        scope: "swarm".to_owned(),
        collected_at: "2026-04-01T00:00:00Z".to_owned(),
        ..NetworkRecord::default()
    };
    store.upsert_network(TEST_AGENT_ID, &record).await.unwrap();

    // The removal path: forget the row and tombstone it, as the API handler does.
    let collected_at: String =
        sqlx::query_scalar("SELECT collected_at FROM networks WHERE network_id = ?")
            .bind(NETWORK_ID)
            .fetch_one(&db)
            .await
            .unwrap();
    forget_network(&db, NETWORK_ID, &collected_at)
        .await
        .unwrap();

    // The delayed record, as a lagging agent would send it.
    store.upsert_network(TEST_AGENT_ID, &record).await.unwrap();

    let rows: i64 = sqlx::query_scalar("SELECT COUNT(*) FROM networks WHERE network_id = ?")
        .bind(NETWORK_ID)
        .fetch_one(&db)
        .await
        .unwrap();
    assert_eq!(rows, 0, "a delayed upsert must leave it removed");
}

/// Go: `TestContainerState_UnreadableInspectPreservesStoredState`
#[tokio::test]
async fn container_state_unreadable_inspect_preserves_stored_state() {
    let (store, db) = new_store().await;
    let upsert = |record: ContainerRecord| {
        let (store, db) = (store.clone(), db.clone());
        async move {
            let record = ContainerRecord {
                container_id: "ctr-state".to_owned(),
                name: "state".to_owned(),
                image_ref: "nginx:1.27".to_owned(),
                status: "running".to_owned(),
                ..record
            };
            store
                .upsert_container(TEST_AGENT_ID, &record)
                .await
                .unwrap();
            container(&db, "ctr-state").await
        }
    };

    let stored = upsert(ContainerRecord {
        health_status: "unhealthy".to_owned(),
        restart_count: 7,
        state_known: true,
        collected_at: "2026-04-01T00:00:00Z".to_owned(),
        ..ContainerRecord::default()
    })
    .await;
    assert_eq!(stored.restart_count, 7);
    assert_eq!(stored.health_status.as_deref(), Some("unhealthy"));
    let stamped_at = stored.restart_count_changed_at;

    // One cycle later, with the inspect unreadable: no reading at all.
    let stored = upsert(ContainerRecord {
        collected_at: "2026-04-01T00:00:01Z".to_owned(),
        ..ContainerRecord::default()
    })
    .await;
    assert_eq!(stored.restart_count, 7, "the stored count");
    assert_eq!(
        stored.health_status.as_deref(),
        Some("unhealthy"),
        "the stored verdict"
    );

    // The reading comes back unchanged, which must not read as a restart.
    let stored = upsert(ContainerRecord {
        health_status: "unhealthy".to_owned(),
        restart_count: 7,
        state_known: true,
        collected_at: "2026-04-01T00:00:02Z".to_owned(),
        ..ContainerRecord::default()
    })
    .await;
    assert_eq!(
        stored.restart_count_changed_at, stamped_at,
        "an unreadable inspect invented a restart"
    );
}

/// Go: `TestUpsertContainer_RepoDigestsRoundTrip`
#[tokio::test]
async fn upsert_container_repo_digests_round_trip() {
    let (store, db) = new_store().await;
    let upsert = |digests: Option<Vec<&'static str>>| {
        let (store, db) = (store.clone(), db.clone());
        async move {
            let record = ContainerRecord {
                container_id: "ctr-digests".to_owned(),
                name: "digests".to_owned(),
                image_ref: "nginx:1.27".to_owned(),
                status: "running".to_owned(),
                repo_digests: digests
                    .map(|digests| digests.into_iter().map(str::to_owned).collect()),
                ..ContainerRecord::default()
            };
            store
                .upsert_container(TEST_AGENT_ID, &record)
                .await
                .unwrap();
            container(&db, "ctr-digests").await.repo_digests_json
        }
    };

    assert_eq!(
        upsert(Some(vec![
            "nginx@sha256:aaa",
            "mirror.example/nginx@sha256:aaa"
        ]))
        .await
        .as_deref(),
        Some(r#"["nginx@sha256:aaa","mirror.example/nginx@sha256:aaa"]"#)
    );
    assert_eq!(upsert(None).await, None, "a nil list after a populated one");
    upsert(Some(vec!["nginx@sha256:aaa"])).await;
    // An inspected image with no repo digests is a local build: kept as an empty list, not NULL.
    assert_eq!(
        upsert(Some(vec![])).await.as_deref(),
        Some("[]"),
        "an empty list after a populated one"
    );
}

/// Go: `TestUpsertService_ReportsTransitionsOnlyForRealChanges`
#[tokio::test]
async fn upsert_service_reports_transitions_only_for_real_changes() {
    let (store, _db) = new_store().await;
    let cases = [
        ("new and quiet", "", "2026-04-01T00:00:00Z", false, ""),
        (
            "update starts",
            "updating",
            "2026-04-01T00:00:01Z",
            true,
            "",
        ),
        (
            "same state again",
            "updating",
            "2026-04-01T00:00:02Z",
            false,
            "updating",
        ),
        // A stale write changes nothing, so it reports nothing either.
        (
            "stale write",
            "completed",
            "2026-03-01T00:00:00Z",
            false,
            "",
        ),
        (
            "update completes",
            "completed",
            "2026-04-01T00:00:03Z",
            true,
            "updating",
        ),
    ];

    // Sequential on purpose: each step reads the state the previous one stored.
    for (name, state, collected_at, transitioned, previous) in cases {
        let record = ServiceRecord {
            service_id: "svc-1".to_owned(),
            name: "web".to_owned(),
            mode: "replicated".to_owned(),
            image_ref: "nginx:1".to_owned(),
            update_state: state.to_owned(),
            collected_at: collected_at.to_owned(),
            ..ServiceRecord::default()
        };
        let got = store.upsert_service(TEST_AGENT_ID, &record).await.unwrap();
        let want = ServiceResult {
            transitioned,
            previous_update_state: previous.to_owned(),
        };
        assert_eq!(got, want, "{name}");
    }
}

/// Go: `TestUpsertService_PersistsCreatedAt`
#[tokio::test]
async fn upsert_service_persists_created_at() {
    let (store, db) = new_store().await;
    for (id, name, created_at) in [
        ("svc-known", "web", "2026-04-02T09:30:00Z"),
        ("svc-unknown", "api", ""),
    ] {
        let record = ServiceRecord {
            service_id: id.to_owned(),
            name: name.to_owned(),
            mode: "replicated".to_owned(),
            image_ref: "nginx:1".to_owned(),
            collected_at: "2026-05-01T00:00:00Z".to_owned(),
            created_at: created_at.to_owned(),
            ..ServiceRecord::default()
        };
        store.upsert_service(TEST_AGENT_ID, &record).await.unwrap();
    }

    assert_eq!(
        service(&db, "svc-known").await.created_at.as_deref(),
        Some("2026-04-02T09:30:00Z")
    );
    assert_eq!(
        service(&db, "svc-unknown").await.created_at,
        None,
        "NULL, not an empty string"
    );
}

/// Go: `TestUpsertService_StoresJobModesInTheAPISpelling`
#[tokio::test]
async fn upsert_service_stores_job_modes_in_the_api_spelling() {
    let (store, db) = new_store().await;
    for (reported, want) in [
        ("replicated_job", "replicated-job"),
        ("global_job", "global-job"),
        ("replicated-job", "replicated-job"),
        ("global", "global"),
    ] {
        let record = ServiceRecord {
            service_id: format!("svc-{reported}"),
            name: reported.to_owned(),
            mode: reported.to_owned(),
            image_ref: "busybox:1".to_owned(),
            collected_at: "2026-05-01T00:00:00Z".to_owned(),
            ..ServiceRecord::default()
        };
        store.upsert_service(TEST_AGENT_ID, &record).await.unwrap();
        assert_eq!(
            service(&db, &record.service_id).await.mode,
            want,
            "reported {reported}"
        );
    }
}

/// Go: `TestUpsertNode_ReportsPreviousStatusAndStaleWrites`
#[tokio::test]
async fn upsert_node_reports_previous_status_and_stale_writes() {
    let (store, _db) = new_store().await;
    let upsert = |status: &'static str, collected_at: &'static str| {
        let store = store.clone();
        async move {
            let record = NodeRecord {
                node_id: "node-1".to_owned(),
                hostname: "node-1".to_owned(),
                role: "worker".to_owned(),
                availability: "active".to_owned(),
                status: status.to_owned(),
                collected_at: collected_at.to_owned(),
                ..NodeRecord::default()
            };
            store.upsert_node(&record).await.unwrap()
        }
    };

    assert_eq!(
        upsert("ready", "2026-04-01T00:00:00Z").await,
        NodeResult {
            written: true,
            previous_status: String::new()
        },
        "new node"
    );
    assert_eq!(
        upsert("down", "2026-04-01T00:00:01Z").await,
        NodeResult {
            written: true,
            previous_status: "ready".to_owned()
        },
        "status change"
    );
    assert!(
        !upsert("ready", "2026-03-01T00:00:00Z").await.written,
        "a stale write is skipped"
    );
}

/// The run-state columns of a stored container.
#[derive(Debug, PartialEq, Eq)]
struct Run {
    started_at: Option<String>,
    finished_at: Option<String>,
    exit_code: Option<i64>,
    oom_killed: Option<i64>,
    error: Option<String>,
}

impl From<Container> for Run {
    fn from(stored: Container) -> Self {
        Self {
            started_at: stored.started_at,
            finished_at: stored.finished_at,
            exit_code: stored.exit_code,
            oom_killed: stored.oom_killed,
            error: stored.error,
        }
    }
}

/// Go: `TestUpsertContainer_RunStateRoundTrip`
#[tokio::test]
async fn upsert_container_run_state_round_trip() {
    let (store, db) = new_store().await;
    let upsert = |record: ContainerRecord| {
        let (store, db) = (store.clone(), db.clone());
        async move {
            let record = ContainerRecord {
                container_id: "ctr-run".to_owned(),
                name: "run".to_owned(),
                image_ref: "nginx:1.27".to_owned(),
                status: "exited".to_owned(),
                ..record
            };
            store
                .upsert_container(TEST_AGENT_ID, &record)
                .await
                .unwrap();
            Run::from(container(&db, "ctr-run").await)
        }
    };
    let measured = Run {
        started_at: Some(String::from("2026-04-01T00:00:00Z")),
        finished_at: Some(String::from("2026-04-01T01:00:00Z")),
        exit_code: Some(137),
        oom_killed: Some(1),
        error: Some(String::from("cannot start")),
    };

    let got = upsert(ContainerRecord {
        state_known: true,
        started_at: "2026-04-01T00:00:00Z".to_owned(),
        finished_at: "2026-04-01T01:00:00Z".to_owned(),
        exit_code: Some(137),
        oom_killed: Some(true),
        error: Some(String::from("cannot start")),
        ..ContainerRecord::default()
    })
    .await;
    assert_eq!(got, measured, "measured run state");

    // The inspect unreadable: nothing was learned, so nothing moves.
    let got = upsert(ContainerRecord::default()).await;
    assert_eq!(got, measured, "after an unreadable inspect");

    // An agent that reads the state but predates the exit fields: its times land, its silence on
    // the exit fields keeps them.
    let got = upsert(ContainerRecord {
        state_known: true,
        started_at: "2026-04-02T00:00:00Z".to_owned(),
        ..ContainerRecord::default()
    })
    .await;
    assert_eq!(
        got,
        Run {
            started_at: Some(String::from("2026-04-02T00:00:00Z")),
            finished_at: None,
            ..measured
        },
        "an older agent's snapshot"
    );

    // A clean run: exit 0, not OOM-killed, and the daemon's empty error, which is no error.
    let got = upsert(ContainerRecord {
        state_known: true,
        exit_code: Some(0),
        oom_killed: Some(false),
        error: Some(String::new()),
        ..ContainerRecord::default()
    })
    .await;
    assert_eq!(
        (got.exit_code, got.oom_killed, got.error),
        (Some(0), Some(0), None),
        "clean run"
    );
}

/// Go: `TestUpsertContainer_RunStateIsNotCarriedAcrossARun`
#[tokio::test]
async fn upsert_container_run_state_is_not_carried_across_a_run() {
    let (store, db) = new_store().await;
    let upsert = |record: ContainerRecord| {
        let (store, db) = (store.clone(), db.clone());
        async move {
            let record = ContainerRecord {
                container_id: "ctr-crash".to_owned(),
                name: "crash".to_owned(),
                image_ref: "nginx:1.27".to_owned(),
                ..record
            };
            store
                .upsert_container(TEST_AGENT_ID, &record)
                .await
                .unwrap();
            Run::from(container(&db, "ctr-crash").await)
        }
    };

    upsert(ContainerRecord {
        status: "running".to_owned(),
        state_known: true,
        started_at: "2026-04-01T00:00:00Z".to_owned(),
        exit_code: Some(0),
        oom_killed: Some(false),
        error: Some(String::new()),
        ..ContainerRecord::default()
    })
    .await;

    // Crashed, and the inspect failed.
    let got = upsert(ContainerRecord {
        status: "exited".to_owned(),
        ..ContainerRecord::default()
    })
    .await;
    assert_eq!(
        (got.exit_code, got.oom_killed, got.error, got.started_at),
        (None, None, None, None),
        "an unread status change leaves it all unknown"
    );

    upsert(ContainerRecord {
        status: "running".to_owned(),
        state_known: true,
        exit_code: Some(0),
        oom_killed: Some(false),
        ..ContainerRecord::default()
    })
    .await;

    // An agent that predates the exit fields: the times land, the old run's exit fields do not.
    let got = upsert(ContainerRecord {
        status: "exited".to_owned(),
        state_known: true,
        finished_at: "2026-04-01T02:00:00Z".to_owned(),
        ..ContainerRecord::default()
    })
    .await;
    assert_eq!(
        (got.exit_code, got.oom_killed),
        (None, None),
        "an older agent's status change"
    );
    assert_eq!(got.finished_at.as_deref(), Some("2026-04-01T02:00:00Z"));
}
