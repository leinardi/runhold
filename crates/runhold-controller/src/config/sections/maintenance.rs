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

//! `maintenance.*`: the scheduled jobs (`internal/config/types.go`), with Go's defaults.

use std::collections::BTreeMap;

use jiff::SignedDuration;

/// A label selector of a maintenance job's targets.
#[derive(Debug, Clone, PartialEq, Eq, Default)]
pub struct TargetSelector {
    /// Whether the job acts on this kind.
    pub enabled: bool,
    /// Labels a target must carry, keys as written.
    pub include_labels: BTreeMap<String, String>,
    /// Labels that exclude a target, keys as written.
    pub exclude_labels: BTreeMap<String, String>,
}

/// `maintenance.digest_refresh.targets.*`: at least one kind is enabled.
#[derive(Debug, Clone, PartialEq, Eq, Default)]
pub struct Targets {
    /// Swarm services.
    pub swarm_services: TargetSelector,
    /// Compose containers.
    pub compose_containers: TargetSelector,
}

/// `maintenance.digest_refresh.notify.*`.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Default)]
pub struct DigestRefreshNotify {
    /// On a run that succeeded.
    pub on_success: bool,
    /// On a run that changed something.
    pub on_change: bool,
    /// On a run that failed.
    pub on_failure: bool,
}

/// `maintenance.digest_refresh.*`.
#[derive(Debug, Clone, PartialEq, Eq, Default)]
pub struct DigestRefresh {
    /// Whether the job runs.
    pub enabled: bool,
    /// The cron schedule, as written; empty means none.
    pub schedule: String,
    /// The target kinds.
    pub targets: Targets,
    /// Targets refreshed at once; at least 1.
    pub concurrency: i64,
    /// Report without acting.
    pub dry_run: bool,
    /// The run notifications.
    pub notify: DigestRefreshNotify,
    /// How long after it started an interrupted run may still be resumed; zero turns resuming
    /// off.
    pub resume_window: SignedDuration,
    /// How long a refreshed service's rollout may hold the run's slot before it reads failed and
    /// the next target starts; more than zero.
    pub rollout_timeout: SignedDuration,
}

/// `maintenance.image_scan.notify.*`.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Default)]
pub struct ImageScanNotify {
    /// On a run that succeeded.
    pub on_success: bool,
    /// On a run that failed.
    pub on_failure: bool,
}

/// `maintenance.image_scan.*`.
#[derive(Debug, Clone, PartialEq, Eq, Default)]
pub struct ImageScan {
    /// Whether the job runs.
    pub enabled: bool,
    /// The cron schedule, as written; empty means none.
    pub schedule: String,
    /// Always `monitor-only`: a scan never changes runtime state.
    pub mode: String,
    /// The run notifications.
    pub notify: ImageScanNotify,
    /// How long an image may go unchecked before it is stale; zero disables the check.
    pub stale_after: SignedDuration,
}

/// `maintenance.prune.targets.*`.
#[derive(Debug, Clone, PartialEq, Eq, Default)]
pub struct PruneTargets {
    /// `["all"]` (written `nodes: all`) or the node IDs.
    pub nodes: Vec<String>,
    /// Node labels a node must carry, keys as written.
    pub include_labels: BTreeMap<String, String>,
    /// Node labels that exclude a node, keys as written.
    pub exclude_labels: BTreeMap<String, String>,
}

impl PruneTargets {
    /// Whether the selector is every node rather than a list.
    #[must_use]
    pub fn is_all(&self) -> bool {
        matches!(self.nodes.as_slice(), [only] if only == "all")
    }
}

/// `maintenance.prune.policy.*`.
#[derive(Debug, Clone, PartialEq, Eq, Default)]
#[expect(
    clippy::struct_excessive_bools,
    reason = "one switch per prune category, as the keys are written and the prune calls take them"
)]
pub struct PrunePolicy {
    /// The age filter; never negative.
    pub until: SignedDuration,
    /// Prune stopped containers.
    pub containers: bool,
    /// Prune unused networks.
    pub networks: bool,
    /// Prune dangling images.
    pub images: bool,
    /// Prune the build cache.
    pub build_cache: bool,
    /// Prune every unused image, not only dangling ones.
    pub all_images: bool,
    /// Prune volumes; needs the acknowledgement.
    pub volumes: bool,
    /// `I_UNDERSTAND_THIS_CAN_DELETE_DATA` when `volumes` is set.
    pub volume_prune_acknowledgement: String,
}

/// `maintenance.prune.notify.*`.
#[derive(Debug, Clone, PartialEq, Eq, Default)]
pub struct PruneNotify {
    /// On a run that succeeded.
    pub on_success: bool,
    /// A byte size (`5GB`, read by [`crate::config::parse_byte_size`]); empty means never.
    pub on_reclaimed_space_over: String,
    /// On a run that failed.
    pub on_failure: bool,
}

/// `maintenance.prune.*`.
#[derive(Debug, Clone, PartialEq, Eq, Default)]
pub struct Prune {
    /// Whether the job runs.
    pub enabled: bool,
    /// The cron schedule, as written; empty means none.
    pub schedule: String,
    /// The nodes it runs on.
    pub targets: PruneTargets,
    /// What it deletes.
    pub policy: PrunePolicy,
    /// Prunes at once on one node; at least 1.
    pub concurrency_per_node: i64,
    /// The random delay before a run.
    pub jitter: SignedDuration,
    /// Report without acting.
    pub dry_run: bool,
    /// The run notifications.
    pub notify: PruneNotify,
}

/// `maintenance.*`.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Maintenance {
    /// The jobs' time zone, an IANA name; empty is `UTC`.
    pub timezone: String,
    /// The same-reference digest refresh.
    pub digest_refresh: DigestRefresh,
    /// The monitor-only image scan.
    pub image_scan: ImageScan,
    /// The node prune.
    pub prune: Prune,
}

impl Default for Maintenance {
    fn default() -> Self {
        let minutes = |count: i64| SignedDuration::from_secs(count.saturating_mul(60));
        Self {
            timezone: "UTC".to_owned(),
            digest_refresh: DigestRefresh {
                schedule: "0 4 * * *".to_owned(),
                targets: Targets {
                    swarm_services: TargetSelector {
                        enabled: true,
                        ..TargetSelector::default()
                    },
                    compose_containers: TargetSelector::default(),
                },
                concurrency: 1,
                notify: DigestRefreshNotify {
                    on_success: false,
                    on_change: true,
                    on_failure: true,
                },
                resume_window: minutes(60),
                rollout_timeout: minutes(10),
                ..DigestRefresh::default()
            },
            image_scan: ImageScan {
                schedule: "30 8 * * *".to_owned(),
                mode: "monitor-only".to_owned(),
                notify: ImageScanNotify {
                    on_success: false,
                    on_failure: true,
                },
                stale_after: minutes(72 * 60),
                ..ImageScan::default()
            },
            prune: Prune {
                schedule: "30 4 * * 0".to_owned(),
                targets: PruneTargets {
                    nodes: vec!["all".to_owned()],
                    ..PruneTargets::default()
                },
                policy: PrunePolicy {
                    until: minutes(168 * 60),
                    containers: true,
                    networks: true,
                    images: true,
                    build_cache: true,
                    ..PrunePolicy::default()
                },
                concurrency_per_node: 1,
                jitter: minutes(5),
                notify: PruneNotify {
                    on_success: false,
                    on_reclaimed_space_over: "5GB".to_owned(),
                    on_failure: true,
                },
                ..Prune::default()
            },
        }
    }
}
