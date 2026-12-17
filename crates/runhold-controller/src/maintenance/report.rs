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

//! A run's report (`runner.go`'s `TargetResult`, `RunSummary` and `RunReport`, and `prune.go`'s
//! `PrunePolicySummary`), in the JSON shapes Go writes to `ops_history` and the bus.

#[cfg(test)]
mod tests;

use runhold_protocol::go_json::GoTime;
use runhold_protocol::go_text::format_duration;
use runhold_protocol::wire::PruneResult;
use serde::{Deserialize, Serialize, Serializer};

use super::jobs::NotifyPolicy;
use super::model::{JobType, TargetRef};
use crate::audit::{TargetType, Trigger};
use crate::config::PrunePolicy;

/// A target that was refreshed.
pub const RESULT_UPDATED: &str = "updated";
/// A dry run's target that would be refreshed.
pub const RESULT_WOULD_REFRESH: &str = "would_refresh";
/// A target passed over, with its reason.
pub const RESULT_SKIPPED: &str = "skipped";
/// A target that failed.
pub const RESULT_FAILED: &str = "failed";
/// A target the controller's shutdown kept from being sent (maintenance.md §10.14).
pub const RESULT_NOT_STARTED: &str = "not_started";
/// A target sent but unanswered when the controller's shutdown cut it off.
pub const RESULT_UNRESOLVED: &str = "unresolved";

/// A run in progress (`ops_history.status`, maintenance.md §10.11).
pub const STATUS_RUNNING: &str = "running";
/// A run whose every target succeeded or was skipped.
pub const STATUS_COMPLETED: &str = "completed";
/// A run that failed outright, or whose every target failed.
pub const STATUS_FAILED: &str = "failed";
/// A run with failures beside successes or skips.
pub const STATUS_PARTIAL: &str = "partial";
/// A run a lock conflict refused.
pub const STATUS_SKIPPED: &str = "skipped";
/// A run the controller's shutdown cut short (maintenance.md §10.14).
pub const STATUS_INTERRUPTED: &str = "interrupted";

/// One target's line in a run (`TargetResult`, maintenance.md §10.7).
///
/// The run-level skip line of a refused run has no target, so its identity is omitted rather than
/// empty. `serviceId` and `service` are the Swarm spelling of the identity, empty for a target
/// that is no Swarm service; a node line has always carried its node there.
#[derive(Debug, Clone, Default, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct TargetResult {
    /// The audit target type.
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub target_type: String,
    /// The target's ID.
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub target_id: String,
    /// The name an operator knows it by.
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub target_name: String,
    /// The Swarm service ID, or a prune line's node ID.
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub service_id: String,
    /// The Swarm service name, or a prune line's hostname.
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub service: String,
    /// The node it runs on.
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub node: String,
    /// The reference; always written.
    #[serde(default)]
    pub image: String,
    /// The digest before.
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub old_digest: String,
    /// The digest after, or the one a dry run would move to.
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub new_digest: String,
    /// One of the `RESULT_*` values, or a prune's.
    #[serde(default)]
    pub result: String,
    /// The sentence the console shows.
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub detail: String,
    /// How long the target took.
    #[serde(default, rename = "durationMs")]
    pub duration_ms: i64,
    /// A prune line's per-category outcome: the real outcome for a real run, the estimate for a
    /// dry run.
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub prune: Option<PruneResult>,
    /// The preview a real prune computed just before it ran (maintenance.md §10.6); none for a
    /// dry run, whose `prune` already is the preview.
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub prune_plan: Option<PruneResult>,
    /// How the controller's shutdown decided this target, if it did: what makes a run
    /// `interrupted`. Never stored or served; set only where the shutdown decides a target.
    #[serde(skip)]
    pub cut: Option<Cut>,
}

/// How the controller's shutdown decided a target.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Cut {
    /// Kept from starting, or from being sent.
    NotStarted,
    /// Sent and left without an answer, handed to the next start.
    HandedOff,
    /// Dispatched, its rollout's wait ended by the shutdown before the rollout did.
    WaitCut,
}

impl TargetResult {
    /// A line about `target` in both spellings of its identity (`newTargetResult`): the legacy
    /// pair only for a service or a node, which have always had one.
    #[must_use]
    pub fn new(target: &TargetRef, image_ref: &str) -> Self {
        let legacy = matches!(target.target_type, TargetType::Service | TargetType::Node);
        Self {
            target_type: target.target_type.as_str().to_owned(),
            target_id: target.id.clone(),
            target_name: target.name.clone(),
            service_id: if legacy {
                target.id.clone()
            } else {
                String::new()
            },
            service: if legacy {
                target.name.clone()
            } else {
                String::new()
            },
            image: image_ref.to_owned(),
            ..Self::default()
        }
    }
}

/// A run's tally (`RunSummary`).
#[derive(Debug, Clone, Copy, Default, PartialEq, Eq, Serialize, Deserialize)]
pub struct RunSummary {
    /// Targets evaluated.
    #[serde(default)]
    pub scanned: usize,
    /// Refreshed, or would be.
    #[serde(default)]
    pub updated: usize,
    /// Passed over.
    #[serde(default)]
    pub skipped: usize,
    /// Failed.
    #[serde(default)]
    pub failed: usize,
}

impl RunSummary {
    /// Counts one line (`add`).
    pub fn add(&mut self, result: &str) {
        self.scanned += 1;
        match result {
            RESULT_UPDATED | RESULT_WOULD_REFRESH => self.updated += 1,
            // Never sent: passed over, as a skip is.
            RESULT_SKIPPED | RESULT_NOT_STARTED => self.skipped += 1,
            // Sent, with no known outcome: it needs looking at, as a failure does.
            RESULT_FAILED | RESULT_UNRESOLVED => self.failed += 1,
            _ => {}
        }
    }

    /// Adds another half's counts (`merge`).
    pub fn merge(&mut self, other: Self) {
        self.scanned += other.scanned;
        self.updated += other.updated;
        self.skipped += other.skipped;
        self.failed += other.failed;
    }
}

/// The line a dispatch the controller's shutdown cut off reads as, and how the shutdown decided
/// it; `None` for any other error.
#[must_use]
pub const fn shutdown_result(
    error: &crate::dispatcher::DispatchError,
) -> Option<(&'static str, Cut)> {
    match error {
        crate::dispatcher::DispatchError::NotSent
        | crate::dispatcher::DispatchError::NotSentUnreleased { .. } => {
            Some((RESULT_NOT_STARTED, Cut::NotStarted))
        }
        crate::dispatcher::DispatchError::HandedOff { .. }
        | crate::dispatcher::DispatchError::Abandoned { .. } => {
            Some((RESULT_UNRESOLVED, Cut::HandedOff))
        }
        crate::dispatcher::DispatchError::AgentTimeout
        | crate::dispatcher::DispatchError::Canceled(_)
        | crate::dispatcher::DispatchError::AgentDisconnected { .. }
        | crate::dispatcher::DispatchError::ShuttingDown
        | crate::dispatcher::DispatchError::TargetBusy { .. }
        | crate::dispatcher::DispatchError::TargetQuarantined { .. }
        | crate::dispatcher::DispatchError::AuditIncomplete { .. }
        | crate::dispatcher::DispatchError::Send { .. }
        | crate::dispatcher::DispatchError::Encode { .. }
        | crate::dispatcher::DispatchError::Store(_)
        | crate::dispatcher::DispatchError::NoResult => None,
    }
}

/// The status a tally gives a run (`runStatus`).
#[must_use]
pub const fn run_status(summary: &RunSummary) -> &'static str {
    if summary.failed > 0 && summary.updated == 0 && summary.skipped == 0 {
        STATUS_FAILED
    } else if summary.failed > 0 {
        STATUS_PARTIAL
    } else {
        STATUS_COMPLETED
    }
}

/// A run's tally as `ops_history.summary_json` stores it: the counts, and the run's notes beside
/// them, so a reader of the counts alone reads what it always read.
#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
pub struct StoredSummary {
    /// The counts.
    #[serde(flatten)]
    pub summary: RunSummary,
    /// The run's notes.
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub notes: Vec<String>,
}

/// A whole run (`RunReport`), also the payload of `job.run_completed` and `job.run_skipped`.
#[derive(Debug, Clone, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct RunReport {
    /// The run's UUID.
    pub run_id: String,
    /// The job's name.
    pub job_name: String,
    /// The job's type.
    #[serde(serialize_with = "job_type_text")]
    pub job_type: JobType,
    /// What started it.
    pub trigger: Trigger,
    /// Who.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub actor: String,
    /// One of the `STATUS_*` values.
    pub status: &'static str,
    /// Whether it changed nothing by design.
    pub dry_run: bool,
    /// When it started.
    pub started: GoTime,
    /// When it ended; Go's zero time while it runs.
    pub ended: GoTime,
    /// Its tally.
    pub summary: RunSummary,
    /// Its lines.
    #[serde(skip_serializing_if = "Vec::is_empty")]
    pub targets: Vec<TargetResult>,
    /// What the run could not establish and an operator should know, such as Runhold's own
    /// services not all being identified (maintenance.md §10.14).
    #[serde(skip_serializing_if = "Vec::is_empty")]
    pub notes: Vec<String>,
    /// Why a refused run never started.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub skip_reason: String,
    /// A prune run's policy; never persisted.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub prune_policy: Option<PrunePolicySummary>,
    /// The job's notify config, for the notifier.
    pub notify: NotifyPolicy,
}

#[expect(
    clippy::trivially_copy_pass_by_ref,
    reason = "serde's serialize_with hands the field over by reference"
)]
fn job_type_text<S: Serializer>(job_type: &JobType, serializer: S) -> Result<S::Ok, S::Error> {
    serializer.serialize_str(job_type.as_str())
}

/// The prune policy a job applies, as the console shows it (`PrunePolicySummary`).
#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize)]
#[serde(rename_all = "camelCase")]
#[expect(
    clippy::struct_excessive_bools,
    reason = "the contract's shape: one flag per kind of prune, as the console reads it"
)]
pub struct PrunePolicySummary {
    /// The age filter, as configured (`168h`); empty without one.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub until: String,
    /// Stopped containers.
    pub containers: bool,
    /// Unused networks.
    pub networks: bool,
    /// Dangling images.
    pub images: bool,
    /// The build cache.
    pub build_cache: bool,
    /// Every unused image, not only dangling ones.
    pub all_images: bool,
    /// Unused volumes.
    pub volumes: bool,
}

impl PrunePolicySummary {
    /// The summary of `policy` (`NewPrunePolicySummary`).
    #[must_use]
    pub fn new(policy: &PrunePolicy) -> Self {
        let until = if policy.until.is_positive() {
            policy
                .until
                .try_into()
                .map(compact_duration)
                .unwrap_or_default()
        } else {
            String::new()
        };
        Self {
            until,
            containers: policy.containers,
            networks: policy.networks,
            images: policy.images,
            build_cache: policy.build_cache,
            all_images: policy.all_images,
            volumes: policy.volumes,
        }
    }
}

/// A duration as an operator writes it (`compactDuration`): Go's text without its trailing zero
/// units, so `168h0m0s` reads `168h` and `1h0m5s` keeps its `0m`.
#[must_use]
pub fn compact_duration(duration: std::time::Duration) -> String {
    let mut text = format_duration(duration);
    if text.ends_with("m0s") {
        text.truncate(text.len() - "0s".len());
    }
    if text.ends_with("h0m") {
        text.truncate(text.len() - "0m".len());
    }
    text
}
