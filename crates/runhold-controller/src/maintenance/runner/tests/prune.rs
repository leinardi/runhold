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

//! The prune job and the node-scoped prune (`prune_test.go`'s runner tests, `nodeprune_test.go`
//! and `runner_audit_test.go`'s prune rows).

use std::sync::Arc;
use std::time::Duration;

use runhold_protocol::wire::{ActionResultPayload, ActionStatus};
use serde_json::{Value, json};
use service_kit::tokio_util::sync::CancellationToken;

use super::*;
use crate::config::{PrunePolicy, PruneTargets};
use crate::maintenance::runner::NodePruneError;
use crate::maintenance::testing::{Sent, success};

/// A policy pruning `containers` and `images` as asked.
fn policy(containers: bool, images: bool) -> PrunePolicy {
    PrunePolicy {
        until: jiff::SignedDuration::ZERO,
        containers,
        networks: false,
        images,
        build_cache: false,
        all_images: false,
        volumes: false,
        volume_prune_acknowledgement: String::new(),
    }
}

/// The jobs of `newTestPruneJobs`: the prune job over `targets` with `policy`.
fn prune_jobs(targets: PruneTargets, policy: PrunePolicy, dry_run: bool) -> Vec<JobDefinition> {
    let mut config = Maintenance::default();
    config.prune.enabled = true;
    config.prune.schedule = "30 4 * * 0".to_owned();
    config.prune.dry_run = dry_run;
    config.prune.targets = targets;
    config.prune.policy = policy;
    jobs_from_config(&config).expect("the prune jobs")
}

/// Every node.
fn all() -> PruneTargets {
    PruneTargets {
        nodes: vec!["all".to_owned()],
        ..PruneTargets::default()
    }
}

/// A runner over `db` whose prunes go through `dispatch`.
fn prune_runner(db: &SqlitePool, dispatch: Arc<FakeDispatch>, jobs: Vec<JobDefinition>) -> Runner {
    Runner::new(runner_parts(
        db,
        Arc::new(FakeChecker::default()),
        dispatch as Arc<dyn Dispatch>,
        jobs,
    ))
}

/// A runner over `db` pruning containers on every node, through `dispatch`.
fn default_prune_runner(db: &SqlitePool, dispatch: Arc<FakeDispatch>) -> Runner {
    prune_runner(db, dispatch, prune_jobs(all(), policy(true, false), false))
}

/// A run's options.
fn options(trigger: Trigger, dry_run: bool, persist: bool, override_protect: bool) -> RunOptions {
    RunOptions {
        trigger,
        actor: "roberto".to_owned(),
        dry_run,
        persist,
        override_protect,
        caller: Caller {
            actor: "roberto".to_owned(),
            trigger,
            run_id: String::new(),
        },
        cancel: CancellationToken::new(),
    }
}

/// The dispatches `dispatch` was sent to `node_id`.
fn sent_to(dispatch: &FakeDispatch, node_id: &str) -> Vec<Sent> {
    dispatch
        .sent()
        .into_iter()
        .filter(|sent| sent.target_id == node_id)
        .collect()
}

/// The last dispatch to `node_id`'s `param`.
fn param(dispatch: &FakeDispatch, node_id: &str, param: &str) -> String {
    sent_to(dispatch, node_id)
        .last()
        .and_then(|sent| sent.params.get(param).cloned())
        .unwrap_or_default()
}

/// Polls until `run_id` reaches a terminal status (`waitForOpsRun`).
async fn wait_for_run(db: &SqlitePool, run_id: &str) -> ops_history::OpsRun {
    let deadline = tokio::time::Instant::now() + Duration::from_secs(3);
    loop {
        if let Some(run) = ops_history::get_ops_run_by_run_id(db, run_id)
            .await
            .expect("a query")
            && run.status != "running"
        {
            return run;
        }
        assert!(
            tokio::time::Instant::now() < deadline,
            "run {run_id} never reached a terminal status"
        );
        tokio::time::sleep(Duration::from_millis(10)).await;
    }
}

/// Go: `TestRunner_Run_Prune_DispatchesToAllOnlineNodes`
#[tokio::test]
async fn a_prune_dispatches_to_every_online_node() {
    let db = memory().await;
    seed_node(&db, "node-1", Some(("agent-1", "online")), None).await;
    seed_node(&db, "node-2", Some(("agent-2", "online")), None).await;
    let dispatch = Arc::new(FakeDispatch::succeeding());
    let report = default_prune_runner(&db, Arc::clone(&dispatch))
        .run(
            JOB_NAME_PRUNE,
            options(Trigger::Schedule, false, true, false),
        )
        .await
        .expect("the run");
    assert_eq!(report.status, "completed");
    assert_eq!(report.summary.updated, 2);
    assert_eq!(dispatch.sent().len(), 2);
    assert!(
        report.targets.iter().all(|line| line.result == "pruned"),
        "{:?}",
        report.targets
    );
}

/// Go: `TestRunner_Run_Prune_OfflineAgentReportsFailed`: an unreachable node is a failure, not a
/// skip, and is never dispatched to.
#[tokio::test]
async fn an_offline_node_is_a_failed_prune() {
    let db = memory().await;
    seed_node(&db, "node-1", Some(("agent-1", "online")), None).await;
    seed_node(&db, "node-2", Some(("agent-2", "offline")), None).await;
    let dispatch = Arc::new(FakeDispatch::succeeding());
    let report = default_prune_runner(&db, Arc::clone(&dispatch))
        .run(
            JOB_NAME_PRUNE,
            options(Trigger::Schedule, false, false, false),
        )
        .await
        .expect("the run");
    assert_eq!((report.summary.updated, report.summary.failed), (1, 1));
    assert_eq!(report.status, "partial");
    assert_eq!(dispatch.sent().len(), 1);
}

/// Go: `TestRunner_Run_Prune_AllNodesOfflineReportsFailedRun`
#[tokio::test]
async fn every_node_offline_is_a_failed_run() {
    let db = memory().await;
    seed_node(&db, "node-1", Some(("agent-1", "offline")), None).await;
    let dispatch = Arc::new(FakeDispatch::succeeding());
    let report = default_prune_runner(&db, Arc::clone(&dispatch))
        .run(
            JOB_NAME_PRUNE,
            options(Trigger::Schedule, false, false, false),
        )
        .await
        .expect("the run");
    assert_eq!(report.status, "failed");
    assert!(dispatch.sent().is_empty());
}

/// The node IDs of a run's lines.
fn node_lines(report: &RunReport) -> Vec<&str> {
    report
        .targets
        .iter()
        .map(|line| line.service_id.as_str())
        .collect()
}

/// Go: `TestRunner_Run_Prune_ExplicitNodeListFiltersTargets`
#[tokio::test]
async fn an_explicit_node_list_filters_the_targets() {
    let db = memory().await;
    seed_node(&db, "node-included", Some(("agent-1", "online")), None).await;
    seed_node(&db, "node-excluded", Some(("agent-2", "online")), None).await;
    let targets = PruneTargets {
        nodes: vec!["node-included".to_owned()],
        ..PruneTargets::default()
    };
    let report = prune_runner(
        &db,
        Arc::new(FakeDispatch::succeeding()),
        prune_jobs(targets, policy(true, false), false),
    )
    .run(
        JOB_NAME_PRUNE,
        options(Trigger::Schedule, false, false, false),
    )
    .await
    .expect("the run");
    assert_eq!(node_lines(&report), ["node-included"]);
}

/// Go: `TestRunner_Run_Prune_NodeLabelIncludeFiltersTargets` and
/// `TestRunner_Run_Prune_NodeLabelExcludeFiltersTargets`
#[tokio::test]
async fn node_labels_filter_the_targets() {
    let scope = |value: &str| {
        std::collections::BTreeMap::from([("runhold.scope".to_owned(), value.to_owned())])
    };
    for (include, kept) in [(true, "node-edge"), (false, "node-core")] {
        let db = memory().await;
        seed_node(
            &db,
            "node-edge",
            Some(("agent-1", "online")),
            Some(r#"{"runhold.scope":"edge"}"#),
        )
        .await;
        seed_node(
            &db,
            "node-core",
            Some(("agent-2", "online")),
            Some(r#"{"runhold.scope":"core"}"#),
        )
        .await;
        let targets = if include {
            PruneTargets {
                include_labels: scope("edge"),
                ..all()
            }
        } else {
            PruneTargets {
                exclude_labels: scope("edge"),
                ..all()
            }
        };
        let report = prune_runner(
            &db,
            Arc::new(FakeDispatch::succeeding()),
            prune_jobs(targets, policy(true, false), false),
        )
        .run(
            JOB_NAME_PRUNE,
            options(Trigger::Schedule, false, false, false),
        )
        .await
        .expect("the run");
        assert_eq!(node_lines(&report), [kept], "include {include}");
    }
}

/// Go: `TestRunner_Run_Prune_DryRunNeverDispatchesDeletion`
#[tokio::test]
async fn a_dry_run_prune_only_previews() {
    let db = memory().await;
    seed_node(&db, "node-1", Some(("agent-1", "online")), None).await;
    let dispatch = Arc::new(FakeDispatch::succeeding());
    let report = default_prune_runner(&db, Arc::clone(&dispatch))
        .run(JOB_NAME_PRUNE, options(Trigger::Manual, true, false, false))
        .await
        .expect("the run");
    assert_eq!(report.targets.len(), 1);
    assert_eq!(report.targets[0].result, "would_prune");
    assert_eq!(param(&dispatch, "node-1", "dry_run"), "true");
}

/// Go: `TestRunner_Run_Prune_ConflictsWithActiveDigestRefresh`
#[tokio::test]
async fn a_prune_conflicts_with_an_active_digest_refresh() {
    let db = memory().await;
    seed_node(&db, "node-1", Some(("agent-1", "online")), None).await;
    let dispatch = Arc::new(FakeDispatch::succeeding());
    let parts = runner_parts(
        &db,
        Arc::new(FakeChecker::default()),
        Arc::clone(&dispatch) as Arc<dyn Dispatch>,
        prune_jobs(all(), policy(true, false), false),
    );
    let locks = parts.locks.clone();
    let runner = Runner::new(parts);
    let _held = locks
        .try_acquire(
            JobType::DigestRefresh,
            HolderInfo {
                run_id: "already-running".to_owned(),
                job_name: JOB_NAME_DIGEST_REFRESH.to_owned(),
                trigger: "schedule".to_owned(),
                since: Timestamp::UNIX_EPOCH,
            },
        )
        .expect("the first lock");
    let error = runner
        .run(JOB_NAME_PRUNE, options(Trigger::Manual, false, true, false))
        .await
        .expect_err("locked out");
    assert!(matches!(error, RunError::Locked(_)), "{error}");
    assert!(dispatch.sent().is_empty());
}

/// Go: `TestRunner_Run_Prune_ManualOverrideSetsProtectOverrideParam` and
/// `TestRunner_Run_Prune_ScheduledTriggerIgnoresOverride`: only a manual run drops
/// `runhold.prune.protect`.
#[tokio::test]
async fn only_a_manual_prune_overrides_the_protect_label() {
    for (trigger, want) in [(Trigger::Manual, "true"), (Trigger::Schedule, "false")] {
        let db = memory().await;
        seed_node(&db, "node-1", Some(("agent-1", "online")), None).await;
        let dispatch = Arc::new(FakeDispatch::succeeding());
        default_prune_runner(&db, Arc::clone(&dispatch))
            .run(JOB_NAME_PRUNE, options(trigger, false, true, true))
            .await
            .expect("the run");
        assert_eq!(
            param(&dispatch, "node-1", "protect_override"),
            want,
            "{trigger}"
        );
    }
}

/// Go: `TestRunner_Run_Prune_ProtectOverride_AuditEventsShareRunID`: an override run records
/// `job.run` and `prune.protect_override`, two operations sharing the run's ID, the override
/// read as a decision about targets.
#[tokio::test]
async fn an_override_run_audits_both_rows_under_its_run() {
    let db = memory().await;
    seed_node(&db, "node-1", Some(("agent-1", "online")), None).await;
    let report = default_prune_runner(&db, Arc::new(FakeDispatch::succeeding()))
        .run(JOB_NAME_PRUNE, options(Trigger::Manual, false, true, true))
        .await
        .expect("the run");
    let rows: Vec<(String, String, Option<String>)> = sqlx::query_as(
        "SELECT action, operation_id, outcome FROM audit_events WHERE run_id = ? ORDER BY id",
    )
    .bind(&report.run_id)
    .fetch_all(&db)
    .await
    .expect("the rows");
    assert_eq!(rows.len(), 2, "{rows:?}");
    assert!(rows.iter().all(|row| !row.1.is_empty()));
    assert_ne!(rows[0].1, rows[1].1);
    let actions: Vec<&str> = rows.iter().map(|row| row.0.as_str()).collect();
    assert!(actions.contains(&"job.run") && actions.contains(&"prune.protect_override"));
    let override_row = rows
        .iter()
        .find(|row| row.0 == "prune.protect_override")
        .expect("the override row");
    let outcome: Value =
        serde_json::from_str(override_row.2.as_deref().expect("an outcome")).expect("JSON");
    assert_eq!(outcome["kind"], "reason", "{outcome}");
    assert_eq!(
        outcome["reason"]["reason"], "protect-labels-overridden",
        "{outcome}"
    );
}

/// A dispatcher answering every prune with `envelope` inline.
fn answering_envelope(envelope: Value) -> FakeDispatch {
    FakeDispatch::answering(move |_| Ok(success(Some(&envelope.to_string()))))
}

/// The run's own row: action and outcome.
async fn run_row(db: &SqlitePool, run_id: &str) -> (String, Value) {
    let (action, outcome): (String, Option<String>) = sqlx::query_as(
        "SELECT action, outcome FROM audit_events WHERE run_id = ? AND target_type = 'job'",
    )
    .bind(run_id)
    .fetch_one(db)
    .await
    .expect("the run row");
    (
        action,
        outcome.map_or(Value::Null, |text| {
            serde_json::from_str(&text).expect("JSON")
        }),
    )
}

/// Go: `TestRunner_Run_PruneJobAuditReadsAsAPrune`: a prune run's row reads as a prune summed
/// over its targets.
#[tokio::test]
async fn a_prune_run_row_reads_as_a_prune() {
    let db = memory().await;
    seed_node(&db, "node-1", Some(("agent-1", "online")), None).await;
    seed_node(&db, "node-2", Some(("agent-2", "online")), None).await;
    let dispatch = Arc::new(answering_envelope(json!({"result": {
        "containers": {"count": 3, "spaceReclaimed": 1_000_000},
        "images": {"count": 2, "spaceReclaimed": 500_000, "protectedSkipped": 1},
    }})));
    let report = prune_runner(&db, dispatch, prune_jobs(all(), policy(true, true), false))
        .run(JOB_NAME_PRUNE, options(Trigger::Manual, true, true, false))
        .await
        .expect("the run");
    let (action, outcome) = run_row(&db, &report.run_id).await;
    assert_eq!(action, "job.dry_run");
    assert_eq!(
        outcome,
        json!({"kind": "prune", "prune": {
            "dryRun": true,
            "reclaimedBytes": 3_000_000,
            "removed": 10,
            "containers": 6,
            "images": 4,
            "protectedSkipped": 2,
        }})
    );
}

/// Go: `TestRunner_Run_FailedPruneJobAuditKeepsItsCounts`: when no target reported a prune, the
/// row keeps the run's counts rather than reading "nothing to prune".
#[tokio::test]
async fn a_failed_prune_run_row_keeps_its_counts() {
    let db = memory().await;
    seed_node(&db, "node-1", Some(("agent-1", "online")), None).await;
    seed_node(&db, "node-2", Some(("agent-2", "online")), None).await;
    let dispatch = Arc::new(FakeDispatch::answering(|_| {
        Ok(ActionResultPayload {
            status: ActionStatus::Failure,
            ..success(None)
        })
    }));
    let report = prune_runner(&db, dispatch, prune_jobs(all(), policy(true, false), false))
        .run(JOB_NAME_PRUNE, options(Trigger::Manual, true, true, false))
        .await
        .expect("the run");
    let (_, outcome) = run_row(&db, &report.run_id).await;
    assert_eq!(
        outcome,
        json!({"kind": "run", "run": {
            "dryRun": true, "scanned": 2, "updated": 0, "skipped": 0, "failed": 2,
        }})
    );
}

/// Go: `TestRunner_PlanNodePrune_ReturnsDryRunTarget`: the job's policy, always dry, never
/// overriding.
#[tokio::test]
async fn a_node_plan_is_a_dry_run_under_the_job_s_policy() {
    let db = memory().await;
    seed_node(&db, "node-1", Some(("agent-1", "online")), None).await;
    let dispatch = Arc::new(FakeDispatch::succeeding());
    let plan = default_prune_runner(&db, Arc::clone(&dispatch))
        .plan_node_prune(Caller::from_identity(None, ""), "node-1")
        .await
        .expect("the plan");
    assert_eq!(plan.target.result, "would_prune");
    assert_eq!(param(&dispatch, "node-1", "dry_run"), "true");
    assert_eq!(param(&dispatch, "node-1", "protect_override"), "false");
}

/// Go: `TestRunner_PlanNodePrune_QuarantinedNodeStillPlans`: a preview is no mutation, so a
/// quarantine does not stop it; the plan is read-only, which the dispatcher lets through.
#[tokio::test]
async fn a_quarantined_node_still_plans() {
    let db = memory().await;
    seed_node(&db, "node-1", Some(("agent-1", "online")), None).await;
    sqlx::query(
        "INSERT INTO action_quarantines (target_type, target_id, operation_id, reason, \
         created_at) VALUES ('node', 'node-1', 'op-node-1', 'indeterminate_outcome', \
         '2026-11-18T10:00:00Z')",
    )
    .execute(&db)
    .await
    .expect("quarantine the node");
    let dispatch = Arc::new(FakeDispatch::succeeding());
    let plan = default_prune_runner(&db, Arc::clone(&dispatch))
        .plan_node_prune(Caller::from_identity(None, ""), "node-1")
        .await
        .expect("the plan");
    assert_eq!(plan.target.result, "would_prune", "{}", plan.target.detail);
    assert!(
        sent_to(&dispatch, "node-1")
            .iter()
            .all(|sent| sent.read_only)
    );
}

/// Go: `TestRunner_PlanNodePrune_OfflineAgentReportsFailed`
#[tokio::test]
async fn an_offline_node_plans_as_failed() {
    let db = memory().await;
    seed_node(&db, "node-1", Some(("agent-1", "offline")), None).await;
    let plan = default_prune_runner(&db, Arc::new(FakeDispatch::succeeding()))
        .plan_node_prune(Caller::from_identity(None, ""), "node-1")
        .await
        .expect("the plan");
    assert_eq!(plan.target.result, "failed");
}

/// Go: `TestRunner_PlanNodePrune_UnknownNodeReturnsError`
#[tokio::test]
async fn an_unknown_node_has_no_plan() {
    let db = memory().await;
    let error = default_prune_runner(&db, Arc::new(FakeDispatch::succeeding()))
        .plan_node_prune(Caller::from_identity(None, ""), "does-not-exist")
        .await
        .expect_err("no such node");
    assert!(matches!(error, NodePruneError::NodeNotFound(_)), "{error}");
}

/// Go: `TestRunner_RunNodePrune_RecordsAPruneJobRun`: one node pruned now, recorded in the prune
/// job's history, answered while it runs.
#[tokio::test]
async fn a_node_prune_is_a_prune_job_run() {
    let db = memory().await;
    seed_node(&db, "node-1", Some(("agent-1", "online")), None).await;
    let dispatch = Arc::new(FakeDispatch::succeeding());
    let report = default_prune_runner(&db, Arc::clone(&dispatch))
        .run_node_prune("node-1", options(Trigger::Manual, false, true, false))
        .await
        .expect("the node prune");
    assert_eq!(report.status, "running");
    let run = wait_for_run(&db, &report.run_id).await;
    assert_eq!(
        (run.job_name.as_str(), run.job_type.as_str()),
        (JOB_NAME_PRUNE, "prune")
    );
    assert_eq!(
        (run.trigger.as_str(), run.actor.as_str()),
        ("manual", "roberto")
    );
    assert!(!run.dry_run);
    assert_eq!(run.status, "completed");
    assert_eq!(param(&dispatch, "node-1", "dry_run"), "false");
}

/// A node prune is among the active runs while its dispatch waits, so the shutdown's cutoff
/// decides that dispatch and the drain waits for its report, as for a scheduled prune.
#[tokio::test]
async fn a_node_prune_is_an_active_run_while_it_dispatches() {
    let db = memory().await;
    seed_node(&db, "node-1", Some(("agent-1", "online")), None).await;
    let slot: Arc<std::sync::Mutex<Option<Runner>>> = Arc::default();
    let seen: Arc<std::sync::Mutex<Vec<String>>> = Arc::default();
    let dispatch = {
        let slot = Arc::clone(&slot);
        let seen = Arc::clone(&seen);
        Arc::new(FakeDispatch::answering(move |_| {
            let runner = slot.lock().expect("lock").clone().expect("the runner");
            seen.lock().expect("lock").extend(runner.active_run_ids());
            Ok(success(None))
        }))
    };
    let runner = default_prune_runner(&db, dispatch);
    *slot.lock().expect("lock") = Some(runner.clone());
    let report = runner
        .run_node_prune("node-1", options(Trigger::Manual, false, true, false))
        .await
        .expect("the node prune");
    wait_for_run(&db, &report.run_id).await;
    assert_eq!(
        *seen.lock().expect("lock"),
        std::slice::from_ref(&report.run_id)
    );
}

/// A preview leases nothing, so no dispatcher gate ends its wait: the shutdown's cutoff does, and
/// the run stores its report as interrupted instead of waiting for an agent that went quiet.
#[tokio::test]
async fn the_cutoff_ends_a_node_prune_preview() {
    let db = memory().await;
    seed_node(&db, "node-1", Some(("agent-1", "online")), None).await;
    let dispatch = Arc::new(FakeDispatch::hanging());
    let runner = default_prune_runner(&db, Arc::clone(&dispatch));
    let report = runner
        .run_node_prune("node-1", options(Trigger::Manual, true, true, false))
        .await
        .expect("the node prune");
    crate::hub::testing::wait_for(Duration::from_secs(3), "the preview to be sent", || {
        !dispatch.sent().is_empty()
    })
    .await;
    runner.begin_shutdown();
    runner.cut_off();
    let run = wait_for_run(&db, &report.run_id).await;
    assert_eq!(run.status, crate::maintenance::report::STATUS_INTERRUPTED);
    assert!(dispatch.sent()[0].read_only, "a preview");
}

/// Go: `TestRunner_RunNodePrune_OfflineAgentIsRefused`
#[tokio::test]
async fn a_node_prune_refuses_an_offline_agent() {
    let db = memory().await;
    seed_node(&db, "node-1", Some(("agent-1", "offline")), None).await;
    let dispatch = Arc::new(FakeDispatch::succeeding());
    let error = default_prune_runner(&db, Arc::clone(&dispatch))
        .run_node_prune("node-1", options(Trigger::Manual, false, true, false))
        .await
        .expect_err("offline");
    assert!(matches!(error, NodePruneError::AgentOffline), "{error}");
    assert!(dispatch.sent().is_empty());
}

/// Go: `TestRunner_RunNodePrune_LockedByAnotherPruneRun`: skipped, not queued.
#[tokio::test]
async fn a_node_prune_is_skipped_while_a_prune_runs() {
    let db = memory().await;
    seed_node(&db, "node-1", Some(("agent-1", "online")), None).await;
    let dispatch = Arc::new(FakeDispatch::succeeding());
    let parts = runner_parts(
        &db,
        Arc::new(FakeChecker::default()),
        Arc::clone(&dispatch) as Arc<dyn Dispatch>,
        prune_jobs(all(), policy(true, false), false),
    );
    let locks = parts.locks.clone();
    let runner = Runner::new(parts);
    let _held = locks
        .try_acquire(
            JobType::Prune,
            HolderInfo {
                run_id: "other-run".to_owned(),
                job_name: JOB_NAME_PRUNE.to_owned(),
                trigger: "schedule".to_owned(),
                since: Timestamp::UNIX_EPOCH,
            },
        )
        .expect("the prune lock");
    let error = runner
        .run_node_prune("node-1", options(Trigger::Manual, false, true, false))
        .await
        .expect_err("locked");
    let NodePruneError::Run(RunError::Locked(report)) = &error else {
        panic!("a lock conflict, got {error}");
    };
    assert_eq!(report.status, "skipped");
    assert!(dispatch.sent().is_empty());
}

/// Go: `TestRunner_RunNodePrune_OverrideOnlyOnManualTrigger`
#[tokio::test]
async fn a_node_prune_overrides_only_when_manual() {
    for (trigger, want) in [(Trigger::Manual, "true"), (Trigger::Schedule, "false")] {
        let db = memory().await;
        seed_node(&db, "node-1", Some(("agent-1", "online")), None).await;
        let dispatch = Arc::new(FakeDispatch::succeeding());
        let report = default_prune_runner(&db, Arc::clone(&dispatch))
            .run_node_prune("node-1", options(trigger, false, true, true))
            .await
            .expect("the node prune");
        wait_for_run(&db, &report.run_id).await;
        assert_eq!(
            param(&dispatch, "node-1", "protect_override"),
            want,
            "{trigger}"
        );
    }
}

/// Go: `TestRunner_RunNodePrune_HonoursConfiguredDryRun`: `prune.dry_run` holds on the node
/// route too.
#[tokio::test]
async fn a_node_prune_honours_the_job_s_dry_run() {
    let db = memory().await;
    seed_node(&db, "node-1", Some(("agent-1", "online")), None).await;
    let dispatch = Arc::new(FakeDispatch::succeeding());
    let report = prune_runner(
        &db,
        Arc::clone(&dispatch),
        prune_jobs(all(), policy(true, false), true),
    )
    .run_node_prune("node-1", options(Trigger::Manual, false, true, false))
    .await
    .expect("the node prune");
    assert!(report.dry_run);
    assert!(wait_for_run(&db, &report.run_id).await.dry_run);
    assert_eq!(param(&dispatch, "node-1", "dry_run"), "true");
}

/// The shutdown begins while the first node prunes, whose dispatch the cutoff abandons: no
/// further node is pruned, and the run ends `interrupted` with the cut line unresolved.
#[tokio::test]
async fn a_prune_run_the_shutdown_cuts_starts_no_further_node() {
    let db = memory().await;
    seed_node(&db, "node-1", Some(("agent-1", "online")), None).await;
    seed_node(&db, "node-2", Some(("agent-2", "online")), None).await;
    let slot: Arc<std::sync::Mutex<Option<Runner>>> = Arc::default();
    let seen = Arc::clone(&slot);
    let dispatch = Arc::new(FakeDispatch::answering(move |options| {
        let runner = seen.lock().expect("lock").clone().expect("the runner");
        runner.begin_shutdown();
        Err(crate::dispatcher::DispatchError::Abandoned {
            operation_id: format!("op-{}", options.target_id),
        })
    }));
    let runner = default_prune_runner(&db, Arc::clone(&dispatch));
    *slot.lock().expect("lock") = Some(runner.clone());
    let report = runner
        .run(
            JOB_NAME_PRUNE,
            options(Trigger::Schedule, false, true, false),
        )
        .await
        .expect("the run");
    assert_eq!(dispatch.sent().len(), 1, "one node was pruned");
    let mut results: Vec<&str> = report
        .targets
        .iter()
        .map(|line| line.result.as_str())
        .collect();
    results.sort_unstable();
    assert_eq!(results, ["not_started", "unresolved"]);
    assert_eq!(report.status, "interrupted");
    assert_eq!((report.summary.failed, report.summary.skipped), (1, 1));
}
