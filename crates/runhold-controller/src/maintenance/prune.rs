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

//! The node prune engine (`prune.go`): the `node.prune` dispatch, its run-report line, its
//! audit outcome and the counters, shared by the prune job and the node routes.
//!
//! Infrastructure-as-code safety: a prune removes only what the agent's `runhold-docker` prune removes (stopped
//! containers, unused engine-local networks, images, build cache and, opted into, volumes), and
//! honours `runhold.prune.protect` unless a manual run overrides it; nothing here edits a service,
//! a stack or a declaration.

#[cfg(test)]
mod tests;

use std::collections::BTreeMap;
use std::fmt::Write as _;
use std::sync::Arc;
use std::time::Duration;

use runhold_protocol::go_text::format_duration;
use runhold_protocol::wire::{
    ActionResultPayload, ActionStatus, ActionType, PruneCategoryResult, PruneResult,
};
use serde::{Deserialize, Serialize};
use service_kit::tokio_util::sync::CancellationToken;
use tokio::time::Instant;

use super::model::TargetRef;
use super::refresh::Dispatch;
use super::refresh::run_until;
use super::report::{
    PrunePolicySummary, RESULT_FAILED, RESULT_NOT_STARTED, RESULT_SKIPPED, TargetResult,
    shutdown_result,
};
use crate::audit::{Outcome, PruneOutcome, TargetType};
use crate::config::PrunePolicy;
use crate::db::repo::nodes::Node;
use crate::dispatcher::{DispatchError, Options, Origin, OutcomeFn};
use crate::metrics::Recorder;

/// A real prune's line (`pruneResultPruned`).
pub const RESULT_PRUNED: &str = "pruned";
/// A dry run's line (`pruneResultWouldPrune`).
pub const RESULT_WOULD_PRUNE: &str = "would_prune";

/// Dispatches `node.prune` to a node's agent and reports its outcome (`Pruner`). Cheap to clone.
#[derive(Clone)]
pub struct Pruner {
    dispatch: Arc<dyn Dispatch>,
    metrics: Arc<dyn Recorder>,
}

impl std::fmt::Debug for Pruner {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        formatter.debug_struct("Pruner").finish_non_exhaustive()
    }
}

/// The output of a `node.prune` dispatch (`pruneDispatchEnvelope`, the agent's
/// `prunePlanEnvelope`).
#[derive(Debug, Default, Deserialize)]
struct Envelope {
    #[serde(default)]
    plan: Option<PruneResult>,
    #[serde(default)]
    result: Option<PruneResult>,
}

/// The node-scoped prune preview (`NodePrunePlan`): the prune job's dry-run line, plus the policy
/// that produced it.
#[derive(Debug, Clone, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct NodePrunePlan {
    /// The line.
    #[serde(flatten)]
    pub target: TargetResult,
    /// The policy.
    pub prune_policy: PrunePolicySummary,
}

impl Pruner {
    /// A pruner dispatching through `dispatch` (`NewPruner`), counting on `metrics`.
    #[must_use]
    pub fn new(dispatch: Arc<dyn Dispatch>, metrics: Arc<dyn Recorder>) -> Self {
        Self { dispatch, metrics }
    }

    /// Prunes `node` (or previews it, `dry_run`) and answers its line (`Prune`). `override_protect`
    /// drops `runhold.prune.protect` for this dispatch only; the caller gates it to a manual run.
    /// Never fails: a failed dispatch is a failed line, so callers tally it as any other.
    pub async fn prune(
        &self,
        origin: Origin<'_>,
        node: &Node,
        policy: &PrunePolicy,
        dry_run: bool,
        override_protect: bool,
    ) -> TargetResult {
        let never = CancellationToken::new();
        self.prune_until(origin, node, policy, dry_run, override_protect, &never)
            .await
    }

    /// [`Pruner::prune`] for a run that `cancel` can end (Go's context): a dispatch the
    /// cancellation cuts short is a failed line reading `context canceled`.
    pub async fn prune_until(
        &self,
        origin: Origin<'_>,
        node: &Node,
        policy: &PrunePolicy,
        dry_run: bool,
        override_protect: bool,
        cancel: &CancellationToken,
    ) -> TargetResult {
        let start = Instant::now();
        let mut line = TargetResult::new(&TargetRef::node(node), "");
        line.node.clone_from(&node.node_id);
        let options = Options {
            target_name: node.hostname.clone(),
            node_id: node.node_id.clone(),
            params: prune_policy_params(policy, dry_run, override_protect),
            // The counts and bytes are in the agent's answer, so the outcome is read from it.
            outcome_fn: Some(prune_outcome_fn(dry_run)),
            // A dry run removes nothing, so it takes no lease and is not refused for a quarantine:
            // seeing what a prune would do is what an operator needs before acknowledging one.
            read_only: dry_run,
            ..Options::new(
                node.agent_id.as_deref().unwrap_or_default(),
                ActionType::NodePrune,
                TargetType::Node,
                &node.node_id,
            )
        };
        match run_until(self.dispatch.as_ref(), origin, options, cancel).await {
            // A guard doing its job is not a failed prune: reported as one it would count a
            // failure, notify and raise a problem for a prune the controller rightly declined.
            Err(
                error
                @ (DispatchError::TargetBusy { .. } | DispatchError::TargetQuarantined { .. }),
            ) => {
                RESULT_SKIPPED.clone_into(&mut line.result);
                line.detail = format!("skipped: {error}");
            }
            // Cut off by the controller's shutdown: never sent, or sent and left unanswered.
            Err(error) if let Some((verdict, how)) = shutdown_result(&error) => {
                verdict.clone_into(&mut line.result);
                line.detail = error.to_string();
                line.cut = Some(how);
            }
            Err(error) => {
                RESULT_FAILED.clone_into(&mut line.result);
                line.detail = error.to_string();
            }
            Ok(result) if result.status == ActionStatus::Failure => {
                RESULT_FAILED.clone_into(&mut line.result);
                if let Some(failure) = &result.error {
                    failure.message.clone_into(&mut line.detail);
                }
            }
            Ok(result) => fill_prune_outcome(&mut line, &result, dry_run),
        }
        line.duration_ms = i64::try_from(start.elapsed().as_millis()).unwrap_or(i64::MAX);
        // A skipped or never-sent line was never dispatched, so it is no prune run at all.
        if line.result == RESULT_SKIPPED || line.result == RESULT_NOT_STARTED {
            return line;
        }
        // Sent and left unanswered by the shutdown counts as the run's report counts it: failed.
        self.metrics.record_prune_run(
            line.result == RESULT_FAILED || line.result == super::report::RESULT_UNRESOLVED,
        );
        // Only a real run reclaims anything: a dry run's figure is the estimate.
        if line.result == RESULT_PRUNED
            && let Some(prune) = &line.prune
        {
            self.metrics
                .add_prune_reclaimed_bytes(reclaimed_bytes(prune));
        }
        line
    }
}

/// The categories of a result, in Go's order.
fn categories(result: &PruneResult) -> [Option<&PruneCategoryResult>; 5] {
    [
        result.containers.as_ref(),
        result.networks.as_ref(),
        result.images.as_ref(),
        result.build_cache.as_ref(),
        result.volumes.as_ref(),
    ]
}

/// The bytes the enabled categories reclaimed (`reclaimedBytes`), wrapping as Go's `uint64`
/// sum does.
fn reclaimed_bytes(result: &PruneResult) -> u64 {
    categories(result)
        .into_iter()
        .flatten()
        .fold(0_u64, |total, category| {
            total.wrapping_add(category.space_reclaimed)
        })
}

/// The line of a dispatch the agent answered as done (`fillPruneOutcome`): `pruned`, or
/// `would_prune` for a dry run. An unreadable report keeps the line `pruned` with the decode
/// error as its detail: the prune ran, only its account is unreadable, and calling it failed would
/// notify for a prune that happened. The audit row is stricter and records it as malformed.
fn fill_prune_outcome(line: &mut TargetResult, result: &ActionResultPayload, dry_run: bool) {
    let verdict = if dry_run {
        RESULT_WOULD_PRUNE
    } else {
        RESULT_PRUNED
    };
    verdict.clone_into(&mut line.result);
    let envelope = match decode_prune_envelope(result) {
        Ok(Some(envelope)) => envelope,
        Ok(None) => return,
        Err(error) => {
            line.detail = error;
            return;
        }
    };
    line.prune = envelope.result;
    line.prune_plan = envelope.plan;
    if let Some(prune) = &line.prune {
        line.detail = format_prune_detail(prune);
    }
}

/// Reads the `node.prune` answer (`decodePruneEnvelope`), one decoder for the line and the audit
/// outcome. `Ok(None)` when the agent reported no payload, which is not one that could not be
/// read.
fn decode_prune_envelope(result: &ActionResultPayload) -> Result<Option<Envelope>, String> {
    let Some(inline) = result
        .output_ref
        .as_ref()
        .map(|output| output.inline.as_slice())
        .filter(|inline| !inline.is_empty())
    else {
        return Ok(None);
    };
    // Go's `json.Unmarshal` reads a JSON `null` as leaving the envelope empty.
    serde_json::from_slice::<Option<Envelope>>(inline)
        .map(|envelope| Some(envelope.unwrap_or_default()))
        .map_err(|error| format!("decode prune result: {error}"))
}

/// The audit outcome read from the agent's answer (`pruneOutcomeFn`). A failed prune is
/// described by its error, never by counts: `None` lets the dispatcher record the agent's code.
fn prune_outcome_fn(dry_run: bool) -> OutcomeFn {
    Arc::new(move |result: &ActionResultPayload| {
        if result.status == ActionStatus::Failure {
            return Ok(None);
        }
        let envelope = decode_prune_envelope(result)?;
        Ok(envelope
            .and_then(|envelope| envelope.result)
            .map(|prune| Outcome::Prune(prune_outcome_of(&prune, dry_run))))
    })
}

/// The enabled categories' totals (`pruneOutcomeOf`); a prune that removed nothing still has an
/// outcome. The bytes are clamped once, on the total, so the sum cannot wrap negative.
pub(crate) fn prune_outcome_of(result: &PruneResult, dry_run: bool) -> PruneOutcome {
    let mut arm = PruneOutcome {
        dry_run,
        ..PruneOutcome::default()
    };
    let as_i64 = |value: u64| i64::try_from(value).unwrap_or(i64::MAX);
    let mut reclaimed: u64 = 0;
    let slots: [(Option<&PruneCategoryResult>, &mut i64); 5] = [
        (result.containers.as_ref(), &mut arm.containers),
        (result.networks.as_ref(), &mut arm.networks),
        (result.images.as_ref(), &mut arm.images),
        (result.build_cache.as_ref(), &mut arm.build_cache),
        (result.volumes.as_ref(), &mut arm.volumes),
    ];
    let mut removed: i64 = 0;
    let mut protected: i64 = 0;
    for (category, count) in slots {
        let Some(category) = category else {
            continue;
        };
        *count = as_i64(category.count);
        removed = removed.wrapping_add(as_i64(category.count));
        reclaimed = reclaimed.wrapping_add(category.space_reclaimed);
        protected = protected.wrapping_add(as_i64(category.protected_skipped));
    }
    arm.removed = removed;
    arm.protected_skipped = protected;
    arm.reclaimed_bytes = as_i64(reclaimed);
    arm
}

/// The per-category sentence (`formatPruneDetail`, maintenance.md §10.6); a category the policy
/// left out is omitted.
fn format_prune_detail(result: &PruneResult) -> String {
    let names = ["containers", "networks", "images", "build cache", "volumes"];
    let parts: Vec<String> = names
        .into_iter()
        .zip(categories(result))
        .filter_map(|(name, category)| {
            let category = category?;
            let mut detail = format!(
                "{name}: {} ({})",
                category.count,
                format_bytes(category.space_reclaimed)
            );
            if category.protected_skipped > 0 {
                // Writing to a String cannot fail.
                let _ = write!(detail, ", {} protected skipped", category.protected_skipped);
            }
            Some(detail)
        })
        .collect();
    if parts.is_empty() {
        return "nothing to prune".to_owned();
    }
    parts.join("; ")
}

/// The decimal unit of [`format_bytes`] (`bytesUnit`).
const BYTES_UNIT: u64 = 1000;

/// A byte count in decimal units (`formatBytes`): `4.7 GB`.
fn format_bytes(bytes: u64) -> String {
    if bytes < BYTES_UNIT {
        return format!("{bytes} B");
    }
    let (mut div, mut exp) = (BYTES_UNIT, 0_usize);
    let mut rest = bytes / BYTES_UNIT;
    while rest >= BYTES_UNIT {
        div *= BYTES_UNIT;
        exp += 1;
        rest /= BYTES_UNIT;
    }
    #[expect(
        clippy::cast_precision_loss,
        reason = "Go's float64(bytesCount) / float64(div): a display figure with one decimal"
    )]
    let value = bytes as f64 / div as f64;
    let unit = "KMGTPE".chars().nth(exp).unwrap_or('E');
    format!("{value:.1} {unit}B")
}

/// The `node.prune` parameters of a policy (`prunePolicyParams`), the agent's
/// `parsePrunePolicy` keys.
fn prune_policy_params(
    policy: &PrunePolicy,
    dry_run: bool,
    override_protect: bool,
) -> BTreeMap<String, String> {
    let mut params: BTreeMap<String, String> = [
        ("containers", policy.containers),
        ("networks", policy.networks),
        ("images", policy.images),
        ("build_cache", policy.build_cache),
        ("all_images", policy.all_images),
        ("volumes", policy.volumes),
        ("dry_run", dry_run),
        ("protect_override", override_protect),
    ]
    .into_iter()
    .map(|(key, value)| (key.to_owned(), value.to_string()))
    .collect();
    if policy.until.is_positive() {
        let until: Duration = policy.until.try_into().unwrap_or_default();
        params.insert("until".to_owned(), format_duration(until));
    }
    params
}
