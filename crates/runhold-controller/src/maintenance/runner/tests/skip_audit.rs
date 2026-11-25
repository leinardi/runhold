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

//! The `refresh.skipped` row (`skipaudit_test.go`): a skip is written when it is news and
//! stays silent while nothing else happened to the target.

use std::sync::Arc;

use serde_json::Value;
use service_kit::tokio_util::sync::CancellationToken;

use super::*;
use crate::audit::{AuditResult, Event, TargetType};

/// The one service every test seeds without an agent, so every run decides the same
/// agent-offline skip about it.
const OFFLINE: &str = "svc-offline";

/// A run's options, as `skipaudit_test.go` gives them.
fn options(trigger: Trigger, dry_run: bool) -> RunOptions {
    RunOptions {
        trigger,
        actor: "scheduler".to_owned(),
        dry_run,
        persist: true,
        override_protect: false,
        caller: Caller::from_identity(None, ""),
        cancel: CancellationToken::new(),
    }
}

/// The `refresh.skipped` rows of `target_id`: result, outcome and node, oldest first.
async fn skip_rows(db: &SqlitePool, target_id: &str) -> Vec<(String, Value, Option<String>)> {
    let rows: Vec<(String, Option<String>, Option<String>)> = sqlx::query_as(
        "SELECT result, outcome, node_id FROM audit_events \
         WHERE action = 'refresh.skipped' AND target_id = ? ORDER BY started_at, id",
    )
    .bind(target_id)
    .fetch_all(db)
    .await
    .expect("the skip rows");
    rows.into_iter()
        .map(|(result, outcome, node)| {
            let outcome = outcome.map_or(Value::Null, |text| {
                serde_json::from_str(&text).expect("a JSON outcome")
            });
            (result, outcome, node)
        })
        .collect()
}

/// A runner whose audit rows land in `db`, which the deduper reads (`newSkipRunner`).
fn skip_runner(db: &SqlitePool, checker: FakeChecker) -> Runner {
    Runner::new(runner_parts(
        db,
        Arc::new(checker),
        Arc::new(FakeDispatch::succeeding()),
        test_jobs(|_| {}),
    ))
}

/// Go: `TestNoteRefreshSkip_WritesOnChangeStaysSilentOnRepeat`: a condition that persists across
/// runs is recorded once, with no node for a Swarm service.
#[tokio::test]
async fn a_skip_is_written_on_change_and_not_on_repeat() {
    let db = memory().await;
    seed_service(&db, OFFLINE, None, None).await;
    let runner = skip_runner(&db, FakeChecker::default());
    runner
        .run(JOB_NAME_DIGEST_REFRESH, options(Trigger::Schedule, false))
        .await
        .expect("the run");
    let rows = skip_rows(&db, OFFLINE).await;
    assert_eq!(rows.len(), 1, "{rows:?}");
    assert_eq!(rows[0].0, "success");
    assert_eq!(
        rows[0].1["reason"]["reason"], "agent-offline",
        "{}",
        rows[0].1
    );
    assert!(
        rows[0].2.as_deref().unwrap_or_default().is_empty(),
        "no node for a Swarm service"
    );
    runner
        .run(JOB_NAME_DIGEST_REFRESH, options(Trigger::Schedule, false))
        .await
        .expect("the repeat run");
    assert_eq!(skip_rows(&db, OFFLINE).await.len(), 1);
}

/// Go: `TestNoteRefreshSkip_WritesAgainAfterAnotherEvent`: once something else is recorded about
/// the target, the next skip is news again.
#[tokio::test]
async fn a_skip_is_written_again_after_another_event() {
    let db = memory().await;
    seed_service(&db, OFFLINE, None, None).await;
    let runner = skip_runner(&db, FakeChecker::default());
    runner
        .run(JOB_NAME_DIGEST_REFRESH, options(Trigger::Schedule, false))
        .await
        .expect("the run");
    let now = test_clock_now();
    crate::audit::Auditor::new(db.clone(), None, None)
        .record(&mut Event {
            operation_id: String::new(),
            run_id: String::new(),
            trigger: Trigger::Manual,
            actor: "roberto".to_owned(),
            target_type: TargetType::Service,
            target_id: OFFLINE.to_owned(),
            target_name: OFFLINE.to_owned(),
            node_id: String::new(),
            action: "service.restart".to_owned(),
            prev_state: String::new(),
            result: AuditResult::Success,
            error_details: String::new(),
            started_at: now,
            ended_at: None,
            outcome: None,
        })
        .await
        .expect("record the intervening event");
    runner
        .run(JOB_NAME_DIGEST_REFRESH, options(Trigger::Schedule, false))
        .await
        .expect("the run after it");
    assert_eq!(skip_rows(&db, OFFLINE).await.len(), 2);
}

/// Go: `TestNoteRefreshSkip_DryRunRecordsNothing`
#[tokio::test]
async fn a_dry_run_records_no_skip() {
    let db = memory().await;
    seed_service(&db, OFFLINE, None, None).await;
    skip_runner(&db, FakeChecker::default())
        .run(JOB_NAME_DIGEST_REFRESH, options(Trigger::Manual, true))
        .await
        .expect("the run");
    assert!(skip_rows(&db, OFFLINE).await.is_empty());
}

/// Go: `TestNoteRefreshSkip_PinnedServiceRecordsItsPolicy`: a digest pin records `pinned`, and a
/// disabled label on a semver-pinned tag, which reads monitor, records `monitor`.
#[tokio::test]
async fn a_pinned_service_records_its_policy() {
    let disabled = CheckResult {
        reason: crate::image::checkmodel::REASON_UPDATE_DISABLED.to_owned(),
        ..check(crate::image::checkmodel::STATE_MONITOR, "")
    };
    for (name, result, reason) in [
        ("digest pin", check(STATE_PINNED, ""), "pinned"),
        ("disabled label on a semver-pinned tag", disabled, "monitor"),
    ] {
        let db = memory().await;
        seed_service(&db, "svc-pinned", Some("agent-1"), None).await;
        skip_runner(&db, FakeChecker::answering([("svc-pinned", result)]))
            .run(JOB_NAME_DIGEST_REFRESH, options(Trigger::Schedule, false))
            .await
            .expect("the run");
        let rows = skip_rows(&db, "svc-pinned").await;
        assert_eq!(rows.len(), 1, "{name}: {rows:?}");
        assert_eq!(
            rows[0].1["reason"]["phase"], "policy",
            "{name}: {}",
            rows[0].1
        );
        assert_eq!(
            rows[0].1["reason"]["reason"], reason,
            "{name}: {}",
            rows[0].1
        );
    }
}

/// The test clock's now.
fn test_clock_now() -> Timestamp {
    crate::hub::testing::test_clock().now()
}
