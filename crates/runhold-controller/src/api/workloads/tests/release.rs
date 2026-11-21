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

//! The release column (`release_test.go`).

use super::*;
use crate::db::testing::memory;

/// One release row for `image_ref` (`seedRelease`).
async fn seed_release(db: &SqlitePool, image_ref: &str, status: &str, latest_major: &str) {
    let now = now().as_second();
    sqlx::query(
        "INSERT INTO image_release_checks (image_ref, repository, running_tag, status, \
         latest_major, candidates_json, checked_at, last_success_at) VALUES (?, ?, '1.2.3', ?, ?, \
         '[{\"tag\":\"2.0.0\",\"kind\":\"major\"}]', ?, ?)",
    )
    .bind(image_ref)
    .bind(format!("index.docker.io/library/{image_ref}"))
    .bind(status)
    .bind((!latest_major.is_empty()).then_some(latest_major))
    .bind(now)
    .bind(now)
    .execute(db)
    .await
    .unwrap_or_else(|error| panic!("seed release check {image_ref}: {error}"));
}

fn replicated<'seed>(id: &'seed str, name: &'seed str, image: &'seed str) -> ServiceSeed<'seed> {
    ServiceSeed {
        id,
        name,
        image,
        desired: 1,
        running: 1,
        ..ServiceSeed::default()
    }
}

const RELEASE_CHECK_OFF: &str = r#"{"runhold.release-check":"off"}"#;

/// Go: `TestWorkloads_ReleaseChipCountsAndFilter`
#[tokio::test]
async fn release_chip_counts_and_filter() {
    let db = memory().await;
    seed_agent(&db, "online").await;
    seed_service(&db, &replicated("svc-major", "api", "api:1.2.3")).await;
    seed_service(&db, &replicated("svc-none", "web", "web:1.2.3")).await;
    seed_service(
        &db,
        &ServiceSeed {
            labels: RELEASE_CHECK_OFF,
            ..replicated("svc-off", "cache", "cache:1.2.3")
        },
    )
    .await;
    seed_release(&db, "api:1.2.3", "major-available", "2.0.0").await;
    seed_release(&db, "web:1.2.3", "none", "").await;
    seed_release(&db, "cache:1.2.3", "major-available", "2.0.0").await;

    let body = list(&db, "").await;
    assert_eq!(body["counts"]["all"], 3);
    // Only the one a newer release its own policy admits.
    assert_eq!(body["counts"]["releasesAvailable"], 1);
    assert_eq!(
        body["counts"]["updatesAvailable"], 0,
        "a newer release is not a digest update"
    );

    let filtered = list(&db, "chip=newRelease").await;
    assert_eq!(names(&filtered), ["api"]);
    assert_eq!(items(&filtered)[0]["release"]["status"], "major-available");
    // The chip's count and the filter's page agree.
    assert_eq!(
        filtered["counts"]["releasesAvailable"],
        items(&filtered).len()
    );
}

/// Go: `TestWorkloads_ReleasePolicyIsPerWorkload`
#[tokio::test]
async fn release_policy_is_per_workload() {
    let db = memory().await;
    seed_agent(&db, "online").await;
    seed_service(&db, &replicated("svc-on", "api", "api:1.2.3")).await;
    seed_service(
        &db,
        &ServiceSeed {
            labels: RELEASE_CHECK_OFF,
            ..replicated("svc-off", "api-canary", "api:1.2.3")
        },
    )
    .await;
    seed_release(&db, "api:1.2.3", "major-available", "2.0.0").await;

    let all = by_name(&list(&db, "").await);
    assert_eq!(all["api"]["release"]["status"], "major-available");
    assert_eq!(all["api-canary"]["release"]["status"], "disabled");
    assert_ne!(
        all["api-canary"]["updateState"], "major-available",
        "a workload that turned release detection off was raised to major-available"
    );
}
