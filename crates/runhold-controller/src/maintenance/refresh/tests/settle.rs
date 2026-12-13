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

//! A Compose refresh's settlement (`composesettle_test.go`): history records what ran, then the
//! reference is re-checked through the real engine against a scripted registry, so the re-check
//! persists exactly what production would.

use std::sync::Arc;
use std::sync::atomic::Ordering;

use runhold_protocol::wire::{
    ActionResultPayload, ActionStatus, COMPOSE_REFRESH_RESULT_VERSION, ComposeRefreshResult,
};

use service_kit::tokio_util::sync::CancellationToken;

use super::*;
use crate::audit::DigestChange;
use crate::db::repo::image_checks::{ImageCheck, list_image_checks_for_ref};
use crate::db::repo::image_update_history::{ImageUpdateHistory, list_image_update_runs_by_target};
use crate::eventbus::{Bus, EventType};
use crate::image::check::Engine;
use crate::image::check::testing::FakeRegistry;
use crate::image::checkmodel::{STATE_CURRENT, STATE_UPDATE_AVAILABLE};
use crate::image::registry::{Kind, RemoteDigest};
use crate::maintenance::model::{
    ComposeSettlement, DispatchRecord, OUTCOME_APPLIED, TargetRef, compose_outcome_of,
};
use crate::maintenance::testing::FakeDispatch;
use crate::maintenance::testing::compose::{
    IMAGE, PROJECT, SERVICE, instance_row, replace_inventory, seed_workload, workload,
};

/// A, what the agent observed running after the refresh (`landedDigest`).
const LANDED: &str = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa";
/// B, what the registry resolves when the tag moved again after the pull (`movedDigest`).
const MOVED: &str = "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb";

/// The seeded workload and a refresher checking through the real engine against `registry`
/// (`settleWorldWithBus`).
async fn world<R: crate::image::check::Registry + 'static>(
    registry: Arc<R>,
) -> (sqlx::SqlitePool, Refresher, Bus) {
    let db = crate::db::testing::memory().await;
    seed_workload(&db).await;
    let bus = Bus::new();
    let engine = Engine::new(
        db.clone(),
        registry,
        Some(bus.clone()),
        runhold_protocol::labels::Defaults::default(),
        crate::hub::testing::test_clock(),
        Arc::new(crate::metrics::Noop),
    );
    let refresher = crate::maintenance::testing::refresher(
        &db,
        Arc::new(engine),
        Arc::new(FakeDispatch::succeeding()),
    );
    (db, refresher, bus)
}

/// A registry resolving every platform to `digest`.
fn resolving(digest: &str) -> Arc<FakeRegistry> {
    FakeRegistry::answering(RemoteDigest {
        digest: digest.to_owned(),
        ..RemoteDigest::default()
    })
}

/// The agent's answer to a refresh it ran and observed, `digest` running, in the repo-digest
/// form a Compose agent reads (`refreshedResult`).
fn refreshed(digest: &str) -> ActionResultPayload {
    ActionResultPayload {
        operation_id: "op-settle".to_owned(),
        status: ActionStatus::Success,
        compose_refresh: Some(ComposeRefreshResult {
            version: COMPOSE_REFRESH_RESULT_VERSION,
            determination: "refreshed".to_owned(),
            digest: if digest.is_empty() {
                String::new()
            } else {
                format!("nginx@{digest}")
            },
            instances: vec![runhold_protocol::wire::ComposeInstanceResult {
                number: 1,
                refreshed: true,
                settled: true,
                ..runhold_protocol::wire::ComposeInstanceResult::default()
            }],
            ..ComposeRefreshResult::default()
        }),
        ..ActionResultPayload::default()
    }
}

/// Settles `answer` for the seeded workload (`settle`).
async fn settle(db: &sqlx::SqlitePool, refresher: &Refresher, answer: ActionResultPayload) {
    settle_until(db, refresher, answer, &CancellationToken::new()).await;
}

/// [`settle`], its re-check ended by `stop`.
async fn settle_until(
    db: &sqlx::SqlitePool,
    refresher: &Refresher,
    answer: ActionResultPayload,
    stop: &CancellationToken,
) {
    refresher
        .settle_compose_refresh(
            &ComposeSettlement {
                record: DispatchRecord {
                    target: TargetRef {
                        target_type: crate::audit::TargetType::ComposeService,
                        id: workload(),
                        name: format!("{PROJECT}/{SERVICE}"),
                    },
                    image_ref: IMAGE.to_owned(),
                    old_digest: "nginx@sha256:old".to_owned(),
                    actor: "roberto".to_owned(),
                    started_at: crate::hub::testing::test_clock().now(),
                    answer: Ok(answer),
                },
                instance: Some(instance_row(db).await),
            },
            stop,
        )
        .await
        .expect("settle the refresh");
}

/// The shutdown's cutoff ends a re-check the registry never answers, never the history row: a
/// run cut off at shutdown must store its report within its reserve.
#[tokio::test]
async fn the_cutoff_ends_a_recheck_but_keeps_the_history() {
    // Never released: the re-check would wait for the whole of its minute.
    let registry = crate::image::check::testing::BlockingRegistry::new(RemoteDigest {
        digest: LANDED.to_owned(),
        ..RemoteDigest::default()
    });
    let (db, refresher, _) = world(Arc::clone(&registry)).await;
    let stop = CancellationToken::new();
    let settled = settle_until(&db, &refresher, refreshed(LANDED), &stop);
    let cut = async {
        registry.entered.notified().await;
        stop.cancel();
    };
    tokio::time::timeout(std::time::Duration::from_secs(5), async {
        tokio::join!(settled, cut)
    })
    .await
    .expect("the cutoff ends the re-check");
    assert_eq!(
        only_history_row(&db).await.new_digest.as_deref(),
        Some(LANDED)
    );
}

/// The one history row (`onlyHistoryRow`).
async fn only_history_row(db: &sqlx::SqlitePool) -> ImageUpdateHistory {
    let mut runs = list_image_update_runs_by_target(db, "compose_service", &workload())
        .await
        .expect("the history");
    assert_eq!(runs.len(), 1, "{runs:?}");
    runs.remove(0)
}

/// The one stored check (`storedCheck`).
async fn stored_check(db: &sqlx::SqlitePool) -> ImageCheck {
    let mut rows = list_image_checks_for_ref(db, IMAGE)
        .await
        .expect("the checks");
    assert_eq!(rows.len(), 1, "{rows:?}");
    rows.remove(0)
}

/// The workload's state as every surface derives it at read time (`displayedState`).
async fn displayed_state(db: &sqlx::SqlitePool) -> &'static str {
    let target = CheckTarget::from_container(&instance_row(db).await);
    let check = stored_check(db).await;
    crate::image::state::derive_for_target(
        &target,
        Some(&check),
        None,
        &runhold_protocol::labels::Defaults::default(),
    )
    .state
}

/// Go: `TestSettleComposeRefresh_RecordsWhatRanThenRechecks`: history records A, bare, as the
/// refresh settles; the re-check stores the registry's answer and announces it; the workload
/// reads current only once inventory reports the replacement running it.
#[tokio::test]
async fn a_settlement_records_what_ran_then_rechecks() {
    let registry = resolving(LANDED);
    let (db, refresher, bus) = world(Arc::clone(&registry)).await;
    let mut events = bus.subscribe();
    settle(&db, &refresher, refreshed(LANDED)).await;
    assert_eq!(
        events.try_recv().expect("an announcement").event_type,
        EventType::ImageCheckCompleted
    );
    let run = only_history_row(&db).await;
    assert_eq!(run.outcome, OUTCOME_APPLIED);
    assert_eq!(run.new_digest.as_deref(), Some(LANDED));
    assert_eq!(run.old_digest.as_deref(), Some("sha256:old"));
    assert!(
        registry.calls.load(Ordering::SeqCst) > 0,
        "never re-checked"
    );
    assert_eq!(
        stored_check(&db).await.remote_digest.as_deref(),
        Some(LANDED)
    );
    assert_eq!(displayed_state(&db).await, STATE_UPDATE_AVAILABLE);
    replace_inventory(&db, LANDED).await;
    assert_eq!(displayed_state(&db).await, STATE_CURRENT);
}

/// Go: `TestSettleComposeRefresh_MovingTagKeepsWhatRan`: the record keeps A; the workload reads
/// update-available against B, what the tag names now.
#[tokio::test]
async fn a_moving_tag_keeps_what_ran() {
    let (db, refresher, _) = world(resolving(MOVED)).await;
    settle(&db, &refresher, refreshed(LANDED)).await;
    assert_eq!(
        only_history_row(&db).await.new_digest.as_deref(),
        Some(LANDED)
    );
    let outcome = compose_outcome_of(Some(&refreshed(LANDED))).expect("an outcome");
    let Some(crate::audit::Outcome::Digest(digest)) = outcome else {
        panic!("a digest outcome: {outcome:?}");
    };
    assert_eq!(digest.to, LANDED);
    replace_inventory(&db, LANDED).await;
    assert_eq!(
        stored_check(&db).await.remote_digest.as_deref(),
        Some(MOVED)
    );
    assert_eq!(displayed_state(&db).await, STATE_UPDATE_AVAILABLE);
}

/// Go: `TestSettleComposeRefresh_RecheckFailureChangesNothing`: the refresh stays applied with A
/// and the last good check row stands.
#[tokio::test]
async fn a_failed_recheck_changes_nothing() {
    let registry = FakeRegistry::failing(Kind::Transport, "registry unavailable");
    let (db, refresher, _) = world(Arc::clone(&registry)).await;
    let before = stored_check(&db).await;
    settle(&db, &refresher, refreshed(LANDED)).await;
    let run = only_history_row(&db).await;
    assert_eq!(run.outcome, OUTCOME_APPLIED);
    assert_eq!(run.new_digest.as_deref(), Some(LANDED));
    assert!(
        registry.calls.load(Ordering::SeqCst) > 0,
        "never re-checked"
    );
    let after = stored_check(&db).await;
    assert_eq!(after.remote_digest, before.remote_digest);
    assert_eq!(after.failure_class, None);
    assert_eq!(after.last_check_at, before.last_check_at);
}

/// Go: `TestSettleComposeRefresh_NoReportedDigestIsUnconfirmed`: nothing is inferred, neither
/// from the registry nor from inventory.
#[tokio::test]
async fn no_reported_digest_is_unconfirmed() {
    let (db, refresher, _) = world(resolving(LANDED)).await;
    settle(&db, &refresher, refreshed("")).await;
    let run = only_history_row(&db).await;
    assert_eq!(run.outcome, OUTCOME_APPLIED);
    assert_eq!(run.new_digest, None);
    let outcome = compose_outcome_of(Some(&refreshed(""))).expect("an outcome");
    let Some(crate::audit::Outcome::Digest(digest)) = outcome else {
        panic!("a digest outcome: {outcome:?}");
    };
    assert_eq!(digest.change, DigestChange::Refreshed);
    assert_eq!(digest.to, "");
}

/// Go: `TestSettleComposeRefresh_NoRecheckWhenNothingRan`: a refused refresh changed nothing, so
/// the registry is not asked.
#[tokio::test]
async fn nothing_ran_so_nothing_is_rechecked() {
    let registry = resolving(LANDED);
    let (db, refresher, _) = world(Arc::clone(&registry)).await;
    settle(
        &db,
        &refresher,
        ActionResultPayload {
            operation_id: "op-refused".to_owned(),
            status: ActionStatus::Failure,
            compose_refresh: Some(ComposeRefreshResult {
                version: COMPOSE_REFRESH_RESULT_VERSION,
                determination: "refused".to_owned(),
                refusal: "instances-not-all-running".to_owned(),
                ..ComposeRefreshResult::default()
            }),
            ..ActionResultPayload::default()
        },
    )
    .await;
    assert_eq!(registry.calls.load(Ordering::SeqCst), 0);
}

/// Go: `TestComposeRefreshHasOneCompletion`: both Compose refresh paths settle through
/// `settle_compose_refresh`, and nothing outside the refresher writes a Compose refresh's history
/// on its own, or the re-check would run on one path and silently not on the other. Go reads the
/// syntax tree; the source text answers the same question here.
#[test]
fn a_compose_refresh_has_one_completion() {
    let source = |path: &str| {
        std::fs::read_to_string(format!("{}/src/{path}", env!("CARGO_MANIFEST_DIR")))
            .unwrap_or_else(|error| panic!("read {path}: {error}"))
    };
    for path in ["api/workloads/refresh.rs", "maintenance/runner/compose.rs"] {
        let text = source(path);
        assert!(
            text.contains(".settle_compose_refresh("),
            "{path} does not settle through settle_compose_refresh"
        );
        assert!(
            !text.contains(".record_dispatch("),
            "{path} writes history itself instead of through the completion"
        );
    }
    let root = format!("{}/src", env!("CARGO_MANIFEST_DIR"));
    let mut stack = vec![std::path::PathBuf::from(&root)];
    while let Some(dir) = stack.pop() {
        for entry in std::fs::read_dir(&dir).expect("read a source directory") {
            let path = entry.expect("an entry").path();
            if path.is_dir() {
                if path.file_name().is_some_and(|name| name != "tests") {
                    stack.push(path);
                }
                continue;
            }
            let relative = path
                .strip_prefix(&root)
                .expect("under src")
                .to_string_lossy()
                .into_owned();
            let exempt = [
                "maintenance/refresh/settle.rs",
                "maintenance/refresh/apply.rs",
            ];
            if std::path::Path::new(&relative)
                .extension()
                .is_none_or(|extension| extension != "rs")
                || relative.ends_with("tests.rs")
                || exempt.contains(&relative.as_str())
            {
                continue;
            }
            let text = std::fs::read_to_string(&path).expect("read a source file");
            assert!(
                !text.contains(".record_dispatch("),
                "{relative} calls record_dispatch directly; settle through settle_compose_refresh"
            );
        }
    }
}
