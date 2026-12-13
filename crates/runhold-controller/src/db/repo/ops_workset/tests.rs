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

//! The workset's progress moves with the lease, the release and the settlement.

use jiff::Timestamp;
use sqlx::SqlitePool;

use super::*;
use crate::db::repo::action_lifecycle::{self, ActionIntent, Progress};
use crate::db::repo::audit_events::NewAuditEvent;
use crate::db::repo::ops_history::{self, NewOpsRun};
use crate::db::testing::memory;

fn at(text: &str) -> Timestamp {
    text.parse().expect("a test timestamp")
}

async fn run(db: &SqlitePool, run_id: &str) {
    ops_history::insert_ops_run(
        db,
        &NewOpsRun {
            run_id,
            job_name: "refresh",
            job_type: "digest_refresh",
            trigger: "schedule",
            actor: "scheduler",
            status: "running",
            dry_run: false,
            started_at: at("2026-03-01T10:00:00Z"),
        },
    )
    .await
    .expect("the run");
}

fn target(ordinal: i64, target_id: &str) -> NewTarget<'_> {
    NewTarget {
        ordinal,
        target_type: "service",
        target_id,
        target_name: target_id,
        planned_ref: "docker.io/library/nginx:latest",
        planned_old_digest: "sha256:old",
    }
}

fn intent(operation_id: &str, run_id: Option<&str>, target_id: &str) -> ActionIntent {
    ActionIntent {
        operation_id: operation_id.to_owned(),
        trigger: "schedule".to_owned(),
        actor: "scheduler".to_owned(),
        target_type: "service".to_owned(),
        target_id: target_id.to_owned(),
        target_name: None,
        node_id: None,
        action: "service.image_digest_refresh".to_owned(),
        prev_state: None,
        run_id: run_id.map(str::to_owned),
        started_at: at("2026-03-01T10:00:01Z"),
        params: None,
    }
}

fn row<'a>(operation_id: &'a str, result: &'a str) -> NewAuditEvent<'a> {
    NewAuditEvent {
        operation_id,
        run_id: None,
        trigger: "schedule",
        actor: "scheduler",
        target_type: "service",
        target_id: "web",
        target_name: None,
        node_id: None,
        action: "service.image_digest_refresh",
        prev_state: None,
        result,
        error_details: None,
        started_at: at("2026-03-01T10:00:01Z"),
        ended_at: Some(at("2026-03-01T10:00:02Z")),
        outcome: None,
    }
}

async fn state_of(db: &SqlitePool, run_id: &str, target_id: &str) -> Target {
    list_workset(db, run_id)
        .await
        .expect("the workset")
        .into_iter()
        .find(|target| target.target_id == target_id)
        .expect("the target")
}

/// The workset reads back in the run's order, every target pending.
#[tokio::test]
async fn a_workset_reads_back_in_order() {
    let db = memory().await;
    run(&db, "run-1").await;
    insert_workset(&db, "run-1", &[target(1, "web"), target(0, "api")])
        .await
        .expect("the workset");
    let workset = list_workset(&db, "run-1").await.expect("the workset");
    let order: Vec<&str> = workset
        .iter()
        .map(|target| target.target_id.as_str())
        .collect();
    assert_eq!(order, ["api", "web"]);
    assert!(workset.iter().all(|target| target.state == STATE_PENDING));
}

/// The lease marks the target dispatched under its operation and digest, with a recorded gate
/// now waiting; the settlement marks it done with its result, in the same transaction.
#[tokio::test]
async fn the_lease_and_the_settlement_move_the_progress() {
    let db = memory().await;
    run(&db, "run-1").await;
    insert_workset(&db, "run-1", &[target(0, "web")])
        .await
        .expect("the workset");
    set_gate_baseline(&db, "run-1", "web", "{}")
        .await
        .expect("the baseline");
    action_lifecycle::lease_action_intent(
        &db,
        &intent("op-1", Some("run-1"), "web"),
        Some("sha256:new"),
    )
    .await
    .expect("the lease");
    let leased = state_of(&db, "run-1", "web").await;
    assert_eq!(leased.state, STATE_DISPATCHED);
    assert_eq!(leased.operation_id.as_deref(), Some("op-1"));
    assert_eq!(leased.planned_new_digest.as_deref(), Some("sha256:new"));
    assert_eq!(leased.gate_state, GATE_WAITING);
    assert!(
        action_lifecycle::settle_action_as(
            &db,
            &row("op-1", "success"),
            None,
            None,
            Progress::Settled
        )
        .await
        .expect("the settlement")
    );
    let settled = state_of(&db, "run-1", "web").await;
    assert_eq!(settled.state, STATE_DONE);
    assert_eq!(settled.result.as_deref(), Some("success"));
}

/// A request never sent returns its target to pending with its gate unrecorded, so a resume can
/// still send it.
#[tokio::test]
async fn a_release_returns_the_target_to_pending() {
    let db = memory().await;
    run(&db, "run-1").await;
    insert_workset(&db, "run-1", &[target(0, "web")])
        .await
        .expect("the workset");
    set_gate_baseline(&db, "run-1", "web", "{}")
        .await
        .expect("the baseline");
    action_lifecycle::lease_action_intent(
        &db,
        &intent("op-1", Some("run-1"), "web"),
        Some("sha256:new"),
    )
    .await
    .expect("the lease");
    action_lifecycle::settle_action_as(
        &db,
        &row("op-1", "failure"),
        None,
        None,
        Progress::Released,
    )
    .await
    .expect("the release");
    let released = state_of(&db, "run-1", "web").await;
    assert_eq!(released.state, STATE_PENDING);
    assert_eq!(released.operation_id, None);
    assert_eq!(released.planned_new_digest, None);
    assert_eq!(released.gate_state, GATE_NONE);
}

/// A resumed run's lease lands on the workset of the run it continues.
#[tokio::test]
async fn a_resumed_run_moves_its_root_s_progress() {
    let db = memory().await;
    run(&db, "root").await;
    run(&db, "child").await;
    sqlx::query("UPDATE ops_history SET resumed_from = 'root' WHERE run_id = 'child'")
        .execute(&db)
        .await
        .expect("the link");
    insert_workset(&db, "root", &[target(0, "web")])
        .await
        .expect("the workset");
    action_lifecycle::lease_action_intent(&db, &intent("op-1", Some("child"), "web"), None)
        .await
        .expect("the lease");
    assert_eq!(state_of(&db, "root", "web").await.state, STATE_DISPATCHED);
}

/// A lease outside any run, or of a target its run does not hold, moves nothing; a skip moves
/// only a pending target.
#[tokio::test]
async fn only_the_run_s_own_pending_targets_move() {
    let db = memory().await;
    run(&db, "run-1").await;
    insert_workset(&db, "run-1", &[target(0, "web"), target(1, "api")])
        .await
        .expect("the workset");
    action_lifecycle::lease_action_intent(&db, &intent("op-manual", None, "web"), None)
        .await
        .expect("a manual lease");
    assert_eq!(state_of(&db, "run-1", "web").await.state, STATE_PENDING);
    action_lifecycle::settle_action(&db, &row("op-manual", "success"), None)
        .await
        .expect("the manual settlement");
    action_lifecycle::lease_action_intent(&db, &intent("op-1", Some("run-1"), "api"), None)
        .await
        .expect("the lease");
    assert_eq!(
        mark_skipped(&db, "run-1", "service", "api", "skipped")
            .await
            .expect("a skip"),
        0,
        "a dispatched target keeps its action's progress"
    );
    assert_eq!(
        mark_skipped(&db, "run-1", "service", "web", "skipped")
            .await
            .expect("a skip"),
        1
    );
    assert_eq!(state_of(&db, "run-1", "web").await.state, STATE_SKIPPED);
}
