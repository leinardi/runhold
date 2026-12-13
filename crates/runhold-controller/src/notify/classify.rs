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

//! A finished run's one notification decision (`classify.go`): exactly one per job execution,
//! from the run's aggregate summary and the job's own `notify:` policy (maintenance.md
//! §10.3/§10.5).

use super::EventName;
use crate::config::parse_byte_size;
use crate::maintenance::model::JobType;
use crate::maintenance::report::{
    RESULT_NOT_STARTED, RESULT_UNRESOLVED, RunReport, STATUS_INTERRUPTED, TargetResult,
};

/// The notification resource type of a maintenance job (`resourceTypeJob`).
pub(super) const RESOURCE_TYPE_JOB: &str = "job";

/// The event and summary of `report`, or `None` when the job's policy suppresses this outcome
/// (`classifyRunReport`).
pub(super) fn classify_run_report(report: &RunReport) -> Option<(EventName, String)> {
    match report.job_type {
        JobType::DigestRefresh => classify_digest_refresh(report),
        JobType::Scan => classify_scan(report),
        JobType::Prune => classify_prune(report),
    }
}

fn classify_digest_refresh(report: &RunReport) -> Option<(EventName, String)> {
    let summary = &report.summary;
    let policy = &report.notify;
    // Cut short by the shutdown: a failure to look at, whatever it refreshed before the cut.
    if let Some(text) = interrupted(report) {
        return policy
            .on_failure
            .then_some((EventName::DigestRefreshFailed, text));
    }
    if summary.failed > 0 {
        policy.on_failure.then(|| {
            (
                EventName::DigestRefreshFailed,
                format!("{} of {} targets failed", summary.failed, summary.scanned),
            )
        })
    } else if summary.updated > 0 {
        policy.on_change.then(|| {
            (
                EventName::DigestRefreshApplied,
                format!(
                    "{} of {} targets refreshed",
                    summary.updated, summary.scanned
                ),
            )
        })
    } else {
        policy.on_success.then(|| {
            (
                EventName::DigestRefreshSkipped,
                format!("no changes across {} targets", summary.scanned),
            )
        })
    }
}

/// A scan with failed checks follows `notify.on_failure` only: `notify.on_success` never silences
/// it, as it never silences `digest_refresh.failed` (`classifyScan`).
fn classify_scan(report: &RunReport) -> Option<(EventName, String)> {
    let summary = &report.summary;
    if let Some(text) = interrupted(report) {
        return report
            .notify
            .on_failure
            .then_some((EventName::ImageScanFailed, text));
    }
    if summary.failed > 0 {
        return report.notify.on_failure.then(|| {
            (
                EventName::ImageScanFailed,
                format!(
                    "scanned {} targets, {} failed",
                    summary.scanned, summary.failed
                ),
            )
        });
    }
    report.notify.on_success.then(|| {
        (
            EventName::ImageScanCompleted,
            format!("scanned {} targets", summary.scanned),
        )
    })
}

fn classify_prune(report: &RunReport) -> Option<(EventName, String)> {
    let summary = &report.summary;
    let reclaimed = sum_reclaimed(&report.targets);
    if let Some(text) = interrupted(report) {
        return report
            .notify
            .on_failure
            .then_some((EventName::PruneFailed, text));
    }
    if summary.failed > 0 {
        report.notify.on_failure.then(|| {
            (
                EventName::PruneFailed,
                format!("{} of {} nodes failed", summary.failed, summary.scanned),
            )
        })
    } else if threshold_exceeded(reclaimed, &report.notify.on_reclaimed_space_over) {
        Some((
            EventName::PruneThresholdExceeded,
            format!(
                "reclaimed {} across {} nodes",
                format_bytes(reclaimed),
                summary.scanned
            ),
        ))
    } else {
        report.notify.on_success.then(|| {
            (
                EventName::PruneCompleted,
                format!(
                    "reclaimed {} across {} nodes",
                    format_bytes(reclaimed),
                    summary.scanned
                ),
            )
        })
    }
}

/// The summary of a run the controller's shutdown cut short, `None` for any other: a failure to
/// look at for every job type, even when the cut left nothing counted as failed.
fn interrupted(report: &RunReport) -> Option<String> {
    if report.status != STATUS_INTERRUPTED {
        return None;
    }
    let unfinished = report
        .targets
        .iter()
        .filter(|line| line.result == RESULT_NOT_STARTED || line.result == RESULT_UNRESOLVED)
        .count();
    Some(format!(
        "interrupted by a controller shutdown: {unfinished} of {} targets not finished",
        report.summary.scanned
    ))
}

/// Every category's reclaimed bytes across every target (`sumReclaimed`); Go's unsigned sum
/// wraps, so this one does too.
fn sum_reclaimed(targets: &[TargetResult]) -> u64 {
    targets
        .iter()
        .filter_map(|target| target.prune.as_ref())
        .flat_map(|prune| {
            [
                prune.containers,
                prune.networks,
                prune.images,
                prune.build_cache,
                prune.volumes,
            ]
        })
        .flatten()
        .fold(0_u64, |total, category| {
            total.wrapping_add(category.space_reclaimed)
        })
}

/// Whether `reclaimed` meets the `on_reclaimed_space_over` threshold (`thresholdExceeded`); an
/// empty or unparsable one never triggers, and the loader already refuses an unparsable one.
fn threshold_exceeded(reclaimed: u64, threshold: &str) -> bool {
    if threshold.is_empty() {
        return false;
    }
    parse_byte_size(threshold).is_ok_and(|threshold| reclaimed >= threshold)
}

/// The decimal units of a byte count (`byteUnits`), as the run reports' details read.
const BYTE_UNITS: [&str; 6] = ["B", "KB", "MB", "GB", "TB", "PB"];

/// What one unit is of the next (`byteUnitDivisor`).
const BYTE_UNIT_DIVISOR: u64 = 1000;

/// A byte count in decimal units, `4.7 GB` (`formatBytes`).
pub(super) fn format_bytes(bytes: u64) -> String {
    if bytes < BYTE_UNIT_DIVISOR {
        return format!("{bytes} B");
    }
    #[expect(
        clippy::cast_precision_loss,
        reason = "Go's float64(bytesCount): a summary's one decimal never needs the lost digits"
    )]
    let mut value = bytes as f64;
    let divisor = 1000.0_f64;
    let mut unit = 0;
    while value >= divisor && unit < BYTE_UNITS.len() - 1 {
        value /= divisor;
        unit += 1;
    }
    format!("{value:.1} {}", BYTE_UNITS[unit])
}

#[cfg(test)]
mod tests;
