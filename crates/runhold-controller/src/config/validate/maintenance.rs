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

//! Go's `validateMaintenance` and `validatePrune`. A schedule is checked even when its job is
//! disabled, so a typo surfaces at startup rather than on the first would-be run.

use config_layer::text::{duration, quote};

use super::{Report, cron, quoted};
use crate::config::Maintenance;
use crate::config::bytesize::parse_byte_size;

/// The only scan mode: a scan never changes runtime state.
const MONITOR_ONLY: &str = "monitor-only";

/// The string `maintenance.prune.policy.volumes` needs beside it: a deliberate speed bump, not a
/// secret.
const VOLUME_ACKNOWLEDGEMENT: &str = "I_UNDERSTAND_THIS_CAN_DELETE_DATA";

/// The values Go's validators rewrite in place, as Go reads them afterwards.
pub(super) fn normalize(maintenance: &mut Maintenance) {
    if maintenance.timezone.is_empty() {
        "UTC".clone_into(&mut maintenance.timezone);
    }
    maintenance.digest_refresh.concurrency = maintenance.digest_refresh.concurrency.max(1);
    if maintenance.image_scan.mode.is_empty() {
        MONITOR_ONLY.clone_into(&mut maintenance.image_scan.mode);
    }
    maintenance.prune.concurrency_per_node = maintenance.prune.concurrency_per_node.max(1);
}

pub(super) fn validate(report: &mut Report<'_>) {
    let maintenance = &report.config().maintenance;
    let timezone = maintenance.timezone.as_str();
    if !is_zone(timezone) {
        let message = format!("{}: unknown time zone {timezone}", quote(timezone));
        report.push("maintenance.timezone", &[], message);
    }
    schedule(
        report,
        "maintenance.digest_refresh.schedule",
        &maintenance.digest_refresh.schedule,
    );
    // A job with nothing to act on would succeed on every tick while doing nothing, the shape of a
    // maintenance job an operator believes is keeping their images current.
    let targets = &maintenance.digest_refresh.targets;
    if !targets.swarm_services.enabled && !targets.compose_containers.enabled {
        report.push(
            "maintenance.digest_refresh.targets",
            &["maintenance.digest_refresh", "maintenance"],
            "enable swarm_services, compose_containers, or both",
        );
    }
    let scan = &maintenance.image_scan;
    schedule(report, "maintenance.image_scan.schedule", &scan.schedule);
    if scan.mode != MONITOR_ONLY {
        let message = format!(
            "{}: must be {} or empty",
            quote(&scan.mode),
            quote(MONITOR_ONLY)
        );
        report.push("maintenance.image_scan.mode", &[], message);
    }
    let window = maintenance.digest_refresh.resume_window;
    if window.is_negative() {
        let message = format!("must be >= 0, got {}", duration(window));
        report.push("maintenance.digest_refresh.resume_window", &[], message);
    }
    // Zero would release every slot at once, which is the unbounded parallel rollout the wait
    // exists to prevent.
    let rollout = maintenance.digest_refresh.rollout_timeout;
    if !rollout.is_positive() {
        let message = format!("must be > 0, got {}", duration(rollout));
        report.push("maintenance.digest_refresh.rollout_timeout", &[], message);
    }
    // Only zero means disabled; a negative window has no meaning.
    if scan.stale_after.is_negative() {
        let message = format!("must be >= 0, got {}", duration(scan.stale_after));
        report.push("maintenance.image_scan.stale_after", &[], message);
    }

    let prune = &maintenance.prune;
    schedule(report, "maintenance.prune.schedule", &prune.schedule);
    if prune.policy.until.is_negative() {
        let message = format!("{}: must not be negative", quoted(prune.policy.until));
        report.push("maintenance.prune.policy.until", &[], message);
    }
    if prune.policy.volumes && prune.policy.volume_prune_acknowledgement != VOLUME_ACKNOWLEDGEMENT {
        let message = format!(
            "true requires policy.volume_prune_acknowledgement {}",
            quote(VOLUME_ACKNOWLEDGEMENT)
        );
        report.push("maintenance.prune.policy.volumes", &[], message);
    }
    let size = &prune.notify.on_reclaimed_space_over;
    if !size.is_empty()
        && let Err(error) = parse_byte_size(size)
    {
        let message = format!("{}: {error}", quote(size));
        report.push(
            "maintenance.prune.notify.on_reclaimed_space_over",
            &[],
            message,
        );
    }
}

/// A schedule, unless empty, is robfig's standard spec less difference 4's forms.
fn schedule(report: &mut Report<'_>, path: &str, spec: &str) {
    if spec.is_empty() {
        return;
    }
    if let Err(error) = cron::parse_standard(spec) {
        report.push(path, &[], format!("{}: {error}", quote(spec)));
    }
}

/// Go's `time.LoadLocation`: `UTC` and `Local`, or a name the system's zoneinfo holds (the
/// directory `TZDIR` names, else `/usr/share/zoneinfo`), spelled exactly as its file is (jiff's
/// lookup alone ignores case, which no Linux file system Go reads zoneinfo from does).
pub(super) fn is_zone(name: &str) -> bool {
    matches!(name, "UTC" | "Local")
        || jiff::tz::db()
            .get(name)
            .is_ok_and(|zone| zone.iana_name() == Some(name))
}
