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

//! The node prune engine (`prune_test.go`'s `TestPruner_*`): the line a dispatch answers, the
//! read-only preview, and the audit outcome read from the agent's own answer.

use std::sync::Arc;

use runhold_protocol::wire::{ActionResultPayload, ActionStatus, ErrorCode, ErrorPayload};
use serde_json::json;

use super::*;
use crate::audit::Trigger;
use crate::dispatcher::Caller;
use crate::maintenance::testing::{FakeDispatch, success};

/// The node of every `TestPruner_*` test.
fn node() -> Node {
    Node {
        node_id: "node-1".to_owned(),
        hostname: "node-1.local".to_owned(),
        agent_id: Some("agent-1".to_owned()),
        ..Node::default()
    }
}

/// A policy pruning containers only.
fn containers_only() -> PrunePolicy {
    PrunePolicy {
        until: jiff::SignedDuration::ZERO,
        containers: true,
        networks: false,
        images: false,
        build_cache: false,
        all_images: false,
        volumes: false,
        volume_prune_acknowledgement: String::new(),
    }
}

/// The scheduler's origin.
fn origin() -> Origin<'static> {
    Origin::Caller(Caller {
        actor: "scheduler".to_owned(),
        trigger: Trigger::Schedule,
        run_id: String::new(),
    })
}

/// Prunes the node once through a dispatcher answering `answer`: the line, and what was sent.
async fn prune_once(
    answer: ActionResultPayload,
    dry_run: bool,
) -> (TargetResult, crate::maintenance::testing::Sent) {
    let dispatch = Arc::new(FakeDispatch::answering(move |_| Ok(answer.clone())));
    let pruner = Pruner::new(
        Arc::clone(&dispatch) as Arc<dyn Dispatch>,
        Arc::new(crate::metrics::Noop),
    );
    let line = pruner
        .prune(origin(), &node(), &containers_only(), dry_run, false)
        .await;
    let mut sent = dispatch.sent();
    assert_eq!(sent.len(), 1, "one dispatch");
    (line, sent.remove(0))
}

/// The agent's answer carrying `envelope` inline (`inlinePrunePayload`).
fn inline(envelope: &serde_json::Value) -> ActionResultPayload {
    success(Some(&envelope.to_string()))
}

/// The audit outcome the pruner's `outcome_fn` reads from `answer` (`dispatchedPruneOutcome`).
async fn outcome_of(
    answer: ActionResultPayload,
    dry_run: bool,
) -> Result<Option<PruneOutcome>, String> {
    let (_, sent) = prune_once(answer, dry_run).await;
    sent.outcome
        .expect("the prune dispatch supplies an outcome reader")
        .map(|outcome| {
            outcome.map(|outcome| match outcome {
                Outcome::Prune(arm) => arm,
                other @ (Outcome::Lifecycle(_)
                | Outcome::Digest(_)
                | Outcome::Run(_)
                | Outcome::Reason(_)
                | Outcome::Terminal(_)
                | Outcome::Error(_)) => panic!("a prune outcome, got {other:?}"),
            })
        })
}

/// Go: `TestPruner_Prune_FormatsPerCategoryDetail`: a real prune's line carries the result and,
/// apart, the plan the agent computed before running it.
#[tokio::test]
async fn a_prune_line_summarises_each_category() {
    let (line, _) = prune_once(
        inline(&json!({
            "plan": {"containers": {"count": 15, "spaceReclaimed": 5_000_000_000_u64}},
            "result": {"containers": {"count": 12, "spaceReclaimed": 4_700_000_000_u64}},
        })),
        false,
    )
    .await;
    assert_eq!(line.result, RESULT_PRUNED);
    assert_eq!(line.detail, "containers: 12 (4.7 GB)");
    assert_eq!(
        line.prune
            .as_ref()
            .and_then(|prune| prune.containers.as_ref())
            .map(|category| category.count),
        Some(12)
    );
    assert_eq!(
        line.prune_plan
            .as_ref()
            .and_then(|plan| plan.containers.as_ref())
            .map(|category| category.count),
        Some(15)
    );
}

/// Go: `TestPruner_Prune_DryRun_HasNoSeparatePlan`: a preview's result is the plan itself.
#[tokio::test]
async fn a_preview_has_no_separate_plan() {
    let (line, _) = prune_once(
        inline(&json!({
            "result": {"containers": {"count": 12, "spaceReclaimed": 4_700_000_000_u64}},
        })),
        true,
    )
    .await;
    assert_eq!(line.result, RESULT_WOULD_PRUNE);
    assert!(line.prune_plan.is_none());
    assert_eq!(
        line.prune
            .as_ref()
            .and_then(|prune| prune.containers.as_ref())
            .map(|category| category.count),
        Some(12)
    );
}

/// Go: `TestPruner_Prune_DryRunDispatchesReadOnly`: a preview removes nothing, so it takes no
/// lease and is not refused for a quarantine; a real prune does both.
#[tokio::test]
async fn only_a_preview_dispatches_read_only() {
    for (dry_run, read_only) in [(true, true), (false, false)] {
        let (_, sent) = prune_once(success(None), dry_run).await;
        assert_eq!(sent.read_only, read_only, "dry run {dry_run}");
    }
}

/// Go: `TestPruner_PruneOutcome`: the counts and bytes come from the agent's own answer, one
/// decoding for the phrase and the breakdown.
#[tokio::test]
async fn the_prune_outcome_is_read_from_the_answer() {
    // A real run totals every enabled category, the result rather than the plan.
    let arm = outcome_of(
        inline(&json!({
            "plan": {"containers": {"count": 15, "spaceReclaimed": 5_000_000_000_u64}},
            "result": {
                "containers": {"count": 12, "spaceReclaimed": 1_840_000_000_u64, "protectedSkipped": 2},
                "images": {"count": 3, "spaceReclaimed": 160_000_000},
            },
        })),
        false,
    )
    .await
    .expect("an outcome")
    .expect("a prune arm");
    assert!(!arm.dry_run);
    assert_eq!((arm.removed, arm.reclaimed_bytes), (15, 2_000_000_000));
    assert_eq!(
        (arm.containers, arm.images, arm.protected_skipped),
        (12, 3, 2)
    );

    // A dry run says so.
    let arm = outcome_of(
        inline(&json!({"result": {"containers": {"count": 4, "spaceReclaimed": 400}}})),
        true,
    )
    .await
    .expect("an outcome")
    .expect("a prune arm");
    assert!(arm.dry_run);
    assert_eq!(arm.removed, 4);

    // Every category disabled contributes nothing.
    let arm = outcome_of(inline(&json!({"result": {}})), false)
        .await
        .expect("an outcome")
        .expect("a prune arm");
    assert_eq!(
        (arm.removed, arm.reclaimed_bytes, arm.containers),
        (0, 0, 0)
    );

    // Nothing to prune is still a result.
    let arm = outcome_of(
        inline(&json!({"result": {"containers": {"count": 0, "spaceReclaimed": 0}}})),
        false,
    )
    .await
    .expect("an outcome")
    .expect("a prune arm");
    assert_eq!(arm.removed, 0);

    // A payload that cannot be read is an outcome Runhold does not have.
    let unreadable = outcome_of(success(Some(r#"{"result":"#)), false).await;
    assert!(unreadable.is_err(), "{unreadable:?}");

    // A failed prune is described by its error, never by counts.
    let failed = ActionResultPayload {
        status: ActionStatus::Failure,
        error: Some(ErrorPayload {
            code: ErrorCode::DockerUnavailable,
            message: "prune node: cannot connect to the daemon".to_owned(),
        }),
        ..inline(&json!({"result": {"containers": {"count": 7, "spaceReclaimed": 700}}}))
    };
    assert_eq!(outcome_of(failed, false).await, Ok(None));

    // No payload at all is no phrase and no error.
    assert_eq!(outcome_of(success(None), false).await, Ok(None));
}
