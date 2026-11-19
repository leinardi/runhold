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

use super::{
    UpsertService, get_service_by_id, list_services, prune_services_not_in, upsert_service_rows,
};
use crate::db::repo::resource_tombstones::{get_resource_tombstone, resource_tombstone_blocks};
use crate::db::repo::tasks::{UpsertTask, upsert_task_rows};
use crate::db::testing::memory;

fn service(id: &str, name: &str, version: i64, collected_at: &str) -> UpsertService {
    UpsertService {
        service_id: id.to_owned(),
        name: name.to_owned(),
        mode: "replicated".to_owned(),
        image_ref: "nginx:latest".to_owned(),
        version,
        collected_at: collected_at.to_owned(),
        ..UpsertService::default()
    }
}

/// Go: `TestUpsertAndListServices`
#[tokio::test]
async fn upsert_and_list_services() {
    let db = memory().await;
    let mut row = service("svc-001", "my-service", 0, "2026-01-01T00:00:00Z");
    upsert_service_rows(&db, &row).await.unwrap();
    row.name = "my-service-renamed".to_owned();
    upsert_service_rows(&db, &row).await.unwrap();

    let services = list_services(&db).await.unwrap();
    assert_eq!(services.len(), 1, "an upsert, not a second row");
    assert_eq!(services[0].service_id, "svc-001");
    assert_eq!(services[0].name, "my-service-renamed");
}

/// Go: `TestGetServiceByID`
#[tokio::test]
async fn get_service_by_id_reads_the_row() {
    let db = memory().await;
    let mut row = service("svc-get-001", "lookup-me", 0, "2026-01-01T00:00:00Z");
    row.mode = "global".to_owned();
    upsert_service_rows(&db, &row).await.unwrap();

    let found = get_service_by_id(&db, "svc-get-001")
        .await
        .unwrap()
        .unwrap();
    assert_eq!(found.name, "lookup-me");
    assert!(get_service_by_id(&db, "missing").await.unwrap().is_none());
}

/// Go: `TestUpsertServiceRows_EqualVersionTiebreaksOnCollectedAt`
#[tokio::test]
async fn upsert_service_rows_equal_version_tiebreaks_on_collected_at() {
    let db = memory().await;
    let base = service("svc-tiebreak", "svc-tiebreak", 5, "2026-01-01T00:00:00Z");
    assert_eq!(upsert_service_rows(&db, &base).await.unwrap(), 1);

    let later = UpsertService {
        name: "svc-tiebreak-later".to_owned(),
        collected_at: "2026-01-01T00:00:05Z".to_owned(),
        ..base.clone()
    };
    assert_eq!(
        upsert_service_rows(&db, &later).await.unwrap(),
        1,
        "a later collection at an equal version applies"
    );

    let earlier = UpsertService {
        name: "svc-tiebreak-should-not-apply".to_owned(),
        collected_at: "2026-01-01T00:00:02Z".to_owned(),
        ..base
    };
    assert_eq!(
        upsert_service_rows(&db, &earlier).await.unwrap(),
        0,
        "an earlier collection at an equal version is refused"
    );
    let stored = get_service_by_id(&db, "svc-tiebreak")
        .await
        .unwrap()
        .unwrap();
    assert_eq!(stored.name, "svc-tiebreak-later");
}

/// Go: `TestUpsertServiceRows_CreatedAtRoundTripsAndSurvivesNull`
///
/// Go also reads it back through `ListServicesByStack`, a query only M5's handlers call; the two
/// reads this phase ports are checked.
#[tokio::test]
async fn upsert_service_rows_created_at_round_trips_and_survives_null() {
    const CREATED_AT: &str = "2026-04-02T09:30:00Z";
    let db = memory().await;
    let first = UpsertService {
        stack: Some("edge".to_owned()),
        created_at: Some(CREATED_AT.to_owned()),
        ..service("svc-created", "svc-created", 5, "2026-05-01T00:00:00Z")
    };
    upsert_service_rows(&db, &first).await.unwrap();

    let assert_created_at = |when: &'static str| {
        let db = db.clone();
        async move {
            let found = get_service_by_id(&db, "svc-created")
                .await
                .unwrap()
                .unwrap();
            let listed = list_services(&db).await.unwrap();
            assert_eq!(listed.len(), 1, "{when}");
            assert_eq!(found.created_at.as_deref(), Some(CREATED_AT), "{when}");
            assert_eq!(listed[0].created_at.as_deref(), Some(CREATED_AT), "{when}");
        }
    };
    assert_created_at("after the first write").await;

    let later = UpsertService {
        version: 6,
        collected_at: "2026-05-01T00:01:00Z".to_owned(),
        name: "svc-created-later".to_owned(),
        created_at: None,
        ..first
    };
    assert_eq!(upsert_service_rows(&db, &later).await.unwrap(), 1);
    let found = get_service_by_id(&db, "svc-created")
        .await
        .unwrap()
        .unwrap();
    assert_eq!(found.name, "svc-created-later");
    assert_created_at("after a later NULL write").await;
}

/// Go: `TestUpsertServiceRows_VersionOverridesSkewedClock`
#[tokio::test]
async fn upsert_service_rows_version_overrides_skewed_clock() {
    let db = memory().await;
    upsert_service_rows(
        &db,
        &service("svc-skew", "svc-skew-v1", 1, "2026-01-01T00:10:00Z"),
    )
    .await
    .unwrap();

    let newer = service("svc-skew", "svc-skew-v2", 2, "2026-01-01T00:05:00Z");
    assert_eq!(
        upsert_service_rows(&db, &newer).await.unwrap(),
        1,
        "a higher version applies despite an earlier collection"
    );
    assert_eq!(
        get_service_by_id(&db, "svc-skew")
            .await
            .unwrap()
            .unwrap()
            .name,
        "svc-skew-v2"
    );

    let replay = service(
        "svc-skew",
        "svc-skew-stale-v1-replay",
        1,
        "2026-01-01T00:20:00Z",
    );
    assert_eq!(
        upsert_service_rows(&db, &replay).await.unwrap(),
        0,
        "a stale version is refused despite a later collection"
    );
    assert_eq!(
        get_service_by_id(&db, "svc-skew")
            .await
            .unwrap()
            .unwrap()
            .name,
        "svc-skew-v2"
    );
}

/// Go: `TestUpsertServiceRows_LegacyZeroVersionFallsBackToCollectedAt`
#[tokio::test]
async fn upsert_service_rows_legacy_zero_version_falls_back_to_collected_at() {
    let db = memory().await;
    upsert_service_rows(
        &db,
        &service(
            "svc-legacy",
            "svc-legacy-upgraded",
            7,
            "2026-01-01T00:10:00Z",
        ),
    )
    .await
    .unwrap();

    let old_agent = service(
        "svc-legacy",
        "svc-legacy-old-agent",
        0,
        "2026-01-01T00:20:00Z",
    );
    assert_eq!(
        upsert_service_rows(&db, &old_agent).await.unwrap(),
        1,
        "version 0 with a later collection applies"
    );
    assert_eq!(
        get_service_by_id(&db, "svc-legacy")
            .await
            .unwrap()
            .unwrap()
            .name,
        "svc-legacy-old-agent"
    );

    let stale = service(
        "svc-legacy",
        "svc-legacy-stale-replay",
        0,
        "2026-01-01T00:15:00Z",
    );
    assert_eq!(
        upsert_service_rows(&db, &stale).await.unwrap(),
        0,
        "version 0 with an earlier collection is refused"
    );
}

/// Go: `TestGetServiceByID_ReplicasRunningIsLiveFromTasks`
#[tokio::test]
async fn get_service_by_id_replicas_running_is_live_from_tasks() {
    let db = memory().await;
    let stored = UpsertService {
        replicas_running: Some(5),
        ..service("svc-replicas", "svc-replicas", 0, "2026-01-01T00:00:00Z")
    };
    upsert_service_rows(&db, &stored).await.unwrap();
    for (id, state) in [
        ("task-r1", "running"),
        ("task-r2", "running"),
        ("task-done", "complete"),
    ] {
        upsert_task_rows(
            &db,
            &UpsertTask {
                task_id: id.to_owned(),
                service_id: Some("svc-replicas".to_owned()),
                image_ref: "nginx:latest".to_owned(),
                current_state: state.to_owned(),
                desired_state: "running".to_owned(),
                collected_at: "2026-01-01T00:00:00Z".to_owned(),
                ..UpsertTask::default()
            },
        )
        .await
        .unwrap();
    }

    let found = get_service_by_id(&db, "svc-replicas")
        .await
        .unwrap()
        .unwrap();
    assert_eq!(
        found.replicas_running,
        Some(2),
        "live from tasks, not the stored 5"
    );
    let listed = list_services(&db).await.unwrap();
    assert_eq!(listed.len(), 1);
    assert_eq!(listed[0].replicas_running, Some(2));
}

/// Go: `TestPruneServicesNotIn_DeletesRowsNotInKeep`
#[tokio::test]
async fn prune_services_not_in_deletes_rows_not_in_keep() {
    let db = memory().await;
    for id in ["svc-prune-absent", "svc-prune-kept"] {
        upsert_service_rows(&db, &service(id, id, 5, "2026-01-01T00:00:00Z"))
            .await
            .unwrap();
    }

    prune_services_not_in(&db, &["svc-prune-kept".to_owned()])
        .await
        .unwrap();

    assert!(
        get_service_by_id(&db, "svc-prune-absent")
            .await
            .unwrap()
            .is_none()
    );
    assert!(
        get_service_by_id(&db, "svc-prune-kept")
            .await
            .unwrap()
            .is_some()
    );
}

/// Go: `TestPruneServicesNotIn_TombstonePermanentlyBlocksResurrection`
#[tokio::test]
async fn prune_services_not_in_tombstone_permanently_blocks_resurrection() {
    let db = memory().await;
    upsert_service_rows(
        &db,
        &service("svc-tombstone", "svc-tombstone", 5, "2026-01-01T00:00:00Z"),
    )
    .await
    .unwrap();

    prune_services_not_in(&db, &[]).await.unwrap();

    assert!(
        get_service_by_id(&db, "svc-tombstone")
            .await
            .unwrap()
            .is_none()
    );
    let tombstone = get_resource_tombstone(&db, "service", "svc-tombstone")
        .await
        .unwrap()
        .unwrap();
    assert_eq!(tombstone.version, 5, "the deleted row's own version");
    assert_eq!(tombstone.collected_at, "2026-01-01T00:00:00Z");
    for check in ["first", "repeated"] {
        assert!(
            resource_tombstone_blocks(&db, "service", "svc-tombstone")
                .await
                .unwrap(),
            "{check} check: a tombstone always blocks and is never cleared"
        );
    }
}
