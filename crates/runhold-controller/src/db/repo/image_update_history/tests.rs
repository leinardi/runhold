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

//! The refresh history's vocabulary and reads (`internal/db`).

use std::collections::{BTreeMap, BTreeSet};

use super::{
    ImageUpdateHistory, LastAppliedRefresh, insert_image_update_run,
    latest_applied_image_update_run_per_target, list_image_update_runs_by_image,
    list_image_update_runs_by_target, list_recent_failed_image_update_runs,
};
use crate::db::testing::memory;

fn run(
    target_type: &str,
    target_id: &str,
    image_ref: &str,
    outcome: &str,
    at: i64,
) -> ImageUpdateHistory {
    ImageUpdateHistory {
        id: uuid::Uuid::new_v4().to_string(),
        target_type: target_type.to_owned(),
        target_id: target_id.to_owned(),
        image_ref: image_ref.to_owned(),
        outcome: outcome.to_owned(),
        actor: "scheduler".to_owned(),
        started_at: at,
        ..ImageUpdateHistory::default()
    }
}

/// A fixed "now": the reads order by it, and no test reads the wall clock.
const fn now() -> i64 {
    1_800_000_000
}

const OUTCOMES: [&str; 5] = ["applied", "skipped", "failed", "partial", "timeout"];

/// Go: `TestImageUpdateHistoryOutcomeVocabulary`
#[tokio::test]
async fn image_update_history_outcome_vocabulary() {
    let db = memory().await;
    for outcome in OUTCOMES {
        insert_image_update_run(
            &db,
            &run("service", "svc-1", "registry.example/api:1", outcome, now()),
        )
        .await
        .unwrap_or_else(|error| panic!("insert {outcome}: {error}"));
    }
    let refused = insert_image_update_run(
        &db,
        &run(
            "service",
            "svc-1",
            "registry.example/api:1",
            "mostly-fine",
            now(),
        ),
    )
    .await;
    assert!(
        refused.is_err(),
        "a value outside the vocabulary was accepted"
    );
}

/// Go: `TestListRecentFailedImageUpdateRunsIncludesPartialAndTimeout`
#[tokio::test]
async fn list_recent_failed_image_update_runs_includes_partial_and_timeout() {
    let db = memory().await;
    for outcome in OUTCOMES {
        insert_image_update_run(
            &db,
            &run(
                "service",
                &format!("svc-{outcome}"),
                "registry.example/api:1",
                outcome,
                now(),
            ),
        )
        .await
        .expect("insert");
    }
    let listed: BTreeSet<String> = list_recent_failed_image_update_runs(&db, 50)
        .await
        .expect("list")
        .into_iter()
        .map(|row| row.outcome)
        .collect();
    assert_eq!(
        listed,
        BTreeSet::from([
            "failed".to_owned(),
            "partial".to_owned(),
            "timeout".to_owned()
        ])
    );
}

/// Go: `TestListImageUpdateRunsByTargetSeparatesTheTypes`
#[tokio::test]
async fn list_image_update_runs_by_target_separates_the_types() {
    let db = memory().await;
    for (target_type, outcome) in [("service", "applied"), ("compose_service", "partial")] {
        let mut row = run(
            target_type,
            "same-id",
            "registry.example/api:1",
            outcome,
            now(),
        );
        row.target_name = Some("web".to_owned());
        insert_image_update_run(&db, &row).await.expect("insert");
    }
    for target_type in ["service", "compose_service"] {
        let runs = list_image_update_runs_by_target(&db, target_type, "same-id")
            .await
            .expect("list");
        assert_eq!(runs.len(), 1, "{target_type}: {runs:?}");
        assert_eq!(runs[0].target_type, target_type);
    }
}

/// Go: `TestListImageUpdateRunsByImageFindsEverySpelling`
#[tokio::test]
async fn list_image_update_runs_by_image_finds_every_spelling() {
    let db = memory().await;
    let digest = "sha256:bbbb000000000000000000000000000000000000000000000000000000000000";
    let pinned = format!("ghcr.io/acme/app:stable@{digest}");
    let refs = BTreeMap::from([
        ("ghcr.io/acme/app:stable", true),
        (pinned.as_str(), true),
        ("ghcr.io/acme/app:edge", false),
        ("ghcr.io/acme/app_two:stable", false),
        ("ghcr.io/other/app:stable", false),
    ]);
    for image_ref in refs.keys() {
        insert_image_update_run(&db, &run("service", "svc-1", image_ref, "applied", now()))
            .await
            .expect("insert");
    }
    let found: BTreeSet<String> = list_image_update_runs_by_image(&db, &pinned)
        .await
        .expect("list")
        .into_iter()
        .map(|row| row.image_ref)
        .collect();
    for (image_ref, wanted) in refs {
        assert_eq!(found.contains(image_ref), wanted, "{image_ref}");
    }
}

/// Go: `TestListImageUpdateRunsByImageReadsPastAFullPage`
#[tokio::test]
async fn list_image_update_runs_by_image_reads_past_a_full_page() {
    let db = memory().await;
    let now = now();
    for at in [now - 1000, now - 1001] {
        insert_image_update_run(
            &db,
            &run("service", "svc-1", "ghcr.io/acme/app:stable", "applied", at),
        )
        .await
        .expect("insert");
    }
    for offset in 0..600 {
        insert_image_update_run(
            &db,
            &run(
                "service",
                "svc-1",
                "ghcr.io/acme/app:edge",
                "applied",
                now - offset,
            ),
        )
        .await
        .expect("insert");
    }
    let runs = list_image_update_runs_by_image(&db, "ghcr.io/acme/app:stable")
        .await
        .expect("list");
    assert_eq!(runs.len(), 2, "the two behind the sibling tag's page");
}

/// Each target's latest applied run, both halves of its identity apart, and nothing for a target
/// whose runs never landed (`LatestAppliedImageUpdateRunPerTarget`, which Go reads only through
/// the problems feed).
#[tokio::test]
async fn latest_applied_image_update_run_per_target_keys_both_halves() {
    let db = memory().await;
    for row in [
        run("service", "shared", "api:1", "applied", now() - 20),
        run("service", "shared", "api:1", "applied", now() - 10),
        run("service", "shared", "api:1", "failed", now()),
        run("compose_service", "shared", "api:1", "applied", now() - 30),
        run("service", "never", "api:1", "failed", now()),
    ] {
        insert_image_update_run(&db, &row).await.expect("insert");
    }
    let mut applied = latest_applied_image_update_run_per_target(&db)
        .await
        .expect("list");
    applied.sort_by(|left, right| left.target_type.cmp(&right.target_type));
    let target = |target_type: &str, at: i64| LastAppliedRefresh {
        target_type: target_type.to_owned(),
        target_id: "shared".to_owned(),
        last_applied_at: at,
    };
    assert_eq!(
        applied,
        [
            target("compose_service", now() - 30),
            target("service", now() - 10)
        ]
    );
}
