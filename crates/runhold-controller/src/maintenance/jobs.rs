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

//! The maintenance jobs (`jobs.go`): `maintenance.*` normalized at startup into one flat job per
//! dedicated key, every job returned even when disabled, so the API can show its configuration.

#[cfg(test)]
mod tests;

use std::collections::BTreeMap;
use std::time::Duration;

use jiff::tz::TimeZone;
use serde::Serialize;

use super::model::{JOB_NAME_DIGEST_REFRESH, JOB_NAME_IMAGE_SCAN, JOB_NAME_PRUNE, JobType};
use crate::config::{Maintenance, PrunePolicy, PruneTargets, Targets};

/// The only job source (`jobSourceFile`): jobs are defined in the configuration file.
pub const JOB_SOURCE_FILE: &str = "file";

/// The digest refresh's key in the configuration file (`configKeyDigestRefresh`): a job names
/// its key rather than the file's path, so the API never tells a viewer where the file is.
pub const CONFIG_KEY_DIGEST_REFRESH: &str = "maintenance.digest_refresh";
/// The image scan's key.
pub const CONFIG_KEY_IMAGE_SCAN: &str = "maintenance.image_scan";
/// The prune's key.
pub const CONFIG_KEY_PRUNE: &str = "maintenance.prune";

/// A job's `notify:` keys (`NotifyPolicy`), carried on a run report so the notifier classifies
/// a run without its own copy of the configuration. Its JSON keys are Go's field names: the struct
/// has no tags.
#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, serde::Deserialize)]
#[serde(rename_all = "PascalCase")]
pub struct NotifyPolicy {
    /// On a run that succeeded.
    pub on_success: bool,
    /// On a run that changed something; the digest refresh's only.
    pub on_change: bool,
    /// On a run that failed.
    pub on_failure: bool,
    /// A byte size (`5GB`); the prune's only, empty otherwise.
    pub on_reclaimed_space_over: String,
}

/// One configured job (`JobDefinition`), normalized.
#[derive(Debug, Clone, PartialEq)]
pub struct JobDefinition {
    /// The stable name.
    pub name: &'static str,
    /// The kind.
    pub job_type: JobType,
    /// Whether the scheduler registers it; a disabled job still runs on request.
    pub enabled: bool,
    /// The cron schedule, as written.
    pub schedule: String,
    /// The zone the schedule fires in.
    pub location: TimeZone,
    /// The digest refresh's target kinds; empty for the others.
    pub targets: Targets,
    /// Targets evaluated at once; at least 1 for the digest refresh and the prune, 0 (the
    /// default) for the scan.
    pub concurrency: usize,
    /// Report without acting.
    pub dry_run: bool,
    /// Where it is defined.
    pub source: &'static str,
    /// Its key in the configuration file.
    pub config_key: &'static str,
    /// The prune's random start delay; zero for the others.
    pub jitter: Duration,
    /// The prune's nodes.
    pub prune_targets: PruneTargets,
    /// The prune's policy.
    pub prune_policy: PrunePolicy,
    /// The run notifications.
    pub notify: NotifyPolicy,
    /// The scan's `image_check.stale` threshold; zero disables it.
    pub stale_after: Duration,
    /// How long after it started an interrupted digest refresh may still be resumed; zero for
    /// the others, and when resuming is off.
    pub resume_window: Duration,
    /// How long a digest refresh waits for a refreshed service's rollout; zero for the others.
    pub rollout_timeout: Duration,
}

/// `maintenance.timezone` names no zone (`JobsFromConfig`'s `LoadLocation` failure).
#[derive(Debug, Clone, PartialEq, Eq, thiserror::Error)]
#[error("load maintenance timezone {}: unknown time zone {name}", runhold_protocol::go_text::quote(.name))]
pub struct LocationError {
    /// The name.
    pub name: String,
}

/// The zone `name` is, as Go's `time.LoadLocation` reads it: empty and `UTC` are UTC, `Local`
/// the system's, anything else a name the system's zoneinfo holds, spelled as its file is.
///
/// # Errors
///
/// [`LocationError`] for a name the zoneinfo does not hold.
pub fn location(name: &str) -> Result<TimeZone, LocationError> {
    match name {
        "" | "UTC" => Ok(TimeZone::UTC),
        "Local" => Ok(TimeZone::system()),
        _ => jiff::tz::db()
            .get(name)
            .ok()
            .filter(|zone| zone.iana_name() == Some(name))
            .ok_or_else(|| LocationError {
                name: name.to_owned(),
            }),
    }
}

/// A non-negative configured duration as Go's `time.Duration` holds it; a negative one, which
/// every reader treats as none, is zero.
fn duration(value: jiff::SignedDuration) -> Duration {
    Duration::try_from(value).unwrap_or_default()
}

/// The three jobs of `maintenance` (`JobsFromConfig`), digest refresh, image scan and prune,
/// in that order, each in the zone `maintenance.timezone` names.
///
/// # Errors
///
/// [`LocationError`] when the zone is unknown, which config validation already refuses.
pub fn jobs_from_config(config: &Maintenance) -> Result<Vec<JobDefinition>, LocationError> {
    let location = location(&config.timezone)?;
    let at_least_one = |value: i64| usize::try_from(value.max(1)).unwrap_or(1);
    let refresh = &config.digest_refresh;
    let scan = &config.image_scan;
    let prune = &config.prune;
    Ok(vec![
        JobDefinition {
            name: JOB_NAME_DIGEST_REFRESH,
            job_type: JobType::DigestRefresh,
            enabled: refresh.enabled,
            schedule: refresh.schedule.clone(),
            location: location.clone(),
            targets: refresh.targets.clone(),
            concurrency: at_least_one(refresh.concurrency),
            dry_run: refresh.dry_run,
            source: JOB_SOURCE_FILE,
            config_key: CONFIG_KEY_DIGEST_REFRESH,
            jitter: Duration::ZERO,
            prune_targets: PruneTargets::default(),
            prune_policy: PrunePolicy::default(),
            notify: NotifyPolicy {
                on_success: refresh.notify.on_success,
                on_change: refresh.notify.on_change,
                on_failure: refresh.notify.on_failure,
                on_reclaimed_space_over: String::new(),
            },
            stale_after: Duration::ZERO,
            resume_window: duration(refresh.resume_window),
            rollout_timeout: duration(refresh.rollout_timeout),
        },
        JobDefinition {
            name: JOB_NAME_IMAGE_SCAN,
            job_type: JobType::Scan,
            enabled: scan.enabled,
            schedule: scan.schedule.clone(),
            location: location.clone(),
            targets: Targets::default(),
            concurrency: 0,
            dry_run: false,
            source: JOB_SOURCE_FILE,
            config_key: CONFIG_KEY_IMAGE_SCAN,
            jitter: Duration::ZERO,
            prune_targets: PruneTargets::default(),
            prune_policy: PrunePolicy::default(),
            notify: NotifyPolicy {
                on_success: scan.notify.on_success,
                on_failure: scan.notify.on_failure,
                ..NotifyPolicy::default()
            },
            stale_after: duration(scan.stale_after),
            resume_window: Duration::ZERO,
            rollout_timeout: Duration::ZERO,
        },
        JobDefinition {
            name: JOB_NAME_PRUNE,
            job_type: JobType::Prune,
            enabled: prune.enabled,
            schedule: prune.schedule.clone(),
            location,
            targets: Targets::default(),
            concurrency: at_least_one(prune.concurrency_per_node),
            dry_run: prune.dry_run,
            source: JOB_SOURCE_FILE,
            config_key: CONFIG_KEY_PRUNE,
            jitter: duration(prune.jitter),
            prune_targets: prune.targets.clone(),
            prune_policy: prune.policy.clone(),
            notify: NotifyPolicy {
                on_success: prune.notify.on_success,
                on_failure: prune.notify.on_failure,
                on_reclaimed_space_over: prune.notify.on_reclaimed_space_over.clone(),
                ..NotifyPolicy::default()
            },
            stale_after: Duration::ZERO,
            resume_window: Duration::ZERO,
            rollout_timeout: Duration::ZERO,
        },
    ])
}

/// Whether `labels` carries every `include` pair (none matches everything) and none of the
/// `exclude` pairs (`matchesLabels`). A missing key reads as the empty value, as Go's map does,
/// so an include of `key: ""` matches a target without the key.
#[must_use]
pub fn matches_labels(
    labels: &BTreeMap<String, String>,
    include: &BTreeMap<String, String>,
    exclude: &BTreeMap<String, String>,
) -> bool {
    let value = |key: &String| labels.get(key).map_or("", String::as_str);
    include.iter().all(|(key, wanted)| value(key) == wanted)
        && !exclude.iter().any(|(key, unwanted)| value(key) == unwanted)
}
