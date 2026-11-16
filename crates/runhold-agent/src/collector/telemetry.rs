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

//! One reading of the host's disk (`telemetry.go`, `statfs_unix.go`): how full the filesystem
//! under Docker's data root is, and what each prune would free.

use std::path::Path;
use std::time::Duration;

use futures_util::future::BoxFuture;
use runhold_docker::{CallContext, Client, DiskUsageOptions, ReclaimableUsage};
use runhold_protocol::go_json::GoTime;
use runhold_protocol::wire::{DiskTelemetry, ReclaimableBytes};
use tokio::time::Instant;

use super::Collector;

/// `telemetry.volume_interval`'s default, for a collector nobody configured.
pub(super) const DEFAULT_VOLUME_INTERVAL: Duration = Duration::from_hours(6);

/// One reading of the filesystem holding a path.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct FilesystemStat {
    /// Its size.
    pub total_bytes: i64,
    /// What is used on it.
    pub used_bytes: i64,
}

/// Reads the filesystem holding a path, or why it could not.
pub type Statfs = fn(&Path) -> Result<FilesystemStat, String>;

/// The one query a sample asks the engine, so a test can stand in for it.
pub trait DiskUsageSource: Send + Sync {
    /// What each prune would free, volumes included when asked.
    fn disk_usage<'call>(
        &'call self,
        cx: &'call CallContext,
        options: DiskUsageOptions,
    ) -> BoxFuture<'call, Result<ReclaimableUsage, String>>;
}

impl DiskUsageSource for Client {
    fn disk_usage<'call>(
        &'call self,
        cx: &'call CallContext,
        options: DiskUsageOptions,
    ) -> BoxFuture<'call, Result<ReclaimableUsage, String>> {
        Box::pin(async move {
            Client::disk_usage(self, cx, options)
                .await
                .map_err(|error| error.to_string())
        })
    }
}

/// Used, not free: total minus free is what `df` reports as used. The blocks reserved for root
/// are used by nobody, and counting them would overstate every ext4 filesystem by its reserve.
///
/// An error almost always means the agent runs in a container without the host's data root
/// mounted, a supported deployment, so the caller reports the reading as unavailable.
pub(super) fn statfs(path: &Path) -> Result<FilesystemStat, String> {
    let stat = rustix::fs::statfs(path)
        .map_err(|error| format!("statfs \"{}\": {error}", path.display()))?;
    // Go converts each count to int64 and multiplies; no real filesystem's byte total comes
    // near i64::MAX, and a wrap would be Go's too.
    let block_size = to_i64(stat.f_bsize);
    let blocks = to_i64(stat.f_blocks);
    let used = to_i64(stat.f_blocks.saturating_sub(stat.f_bfree));
    Ok(FilesystemStat {
        total_bytes: blocks.wrapping_mul(block_size),
        used_bytes: used.wrapping_mul(block_size),
    })
}

/// A statfs count as Go's `int64(…)`; generic because the field types differ between platforms.
fn to_i64<T: TryInto<i64>>(count: T) -> i64 {
    count.try_into().unwrap_or(i64::MAX)
}

/// The engine and data root a volume figure was measured on.
#[derive(Debug, Clone, PartialEq, Eq)]
struct EngineIdentity {
    engine_id: String,
    root_dir: String,
}

/// The last measured volume figure and what it belongs to.
///
/// Sizing volumes is almost the whole cost of the engine's estimate, so the figure is measured on
/// its own slow cadence and carried between samples. A different daemon, or the same one on a
/// different data root, never inherits another's bytes; a daemon that merely restarted keeps its
/// ID and its volumes, and the figure survives that.
#[derive(Debug)]
pub(super) struct HeldVolumes {
    interval: Duration,
    held: Option<Held>,
}

#[derive(Debug)]
struct Held {
    bytes: i64,
    at: Instant,
    identity: EngineIdentity,
}

/// What a sample may do about volumes.
enum VolumePlan {
    /// The estimate is off: the engine is not asked.
    Disabled,
    /// The held figure stands in.
    Reuse(i64),
    /// Volumes are measured with the rest.
    Measure,
}

impl HeldVolumes {
    pub(super) const fn new(interval: Duration) -> Self {
        Self {
            interval,
            held: None,
        }
    }

    pub(super) const fn set_interval(&mut self, interval: Duration) {
        self.interval = interval;
    }

    /// A figure held for another engine or data root is dropped here, before anything could
    /// report it.
    fn plan(&mut self, identity: &EngineIdentity, now: Instant) -> VolumePlan {
        if self.interval.is_zero() {
            return VolumePlan::Disabled;
        }
        if self
            .held
            .as_ref()
            .is_some_and(|held| held.identity != *identity)
        {
            self.held = None;
        }
        match &self.held {
            Some(held) if now.saturating_duration_since(held.at) < self.interval => {
                VolumePlan::Reuse(held.bytes)
            }
            _ => VolumePlan::Measure,
        }
    }

    pub(super) fn drop_figure(&mut self) {
        self.held = None;
    }
}

impl Collector {
    /// Sets how long a measured volume figure is reused (`telemetry.volume_interval`). Zero turns
    /// the engine's estimate off; the filesystem half is unaffected.
    pub fn set_volume_interval(&self, interval: Duration) {
        self.volumes().set_interval(interval);
    }

    /// One reading of this host's disk, or `None` when none could be taken.
    ///
    /// `None` means "no reading", never "no disk pressure": with Docker unreachable there is
    /// neither a data root to measure nor an engine to ask, and the agent's Docker health already
    /// says why. Whatever engine answers next is not known to be the one the held volume figure
    /// came from, so the figure is dropped.
    pub async fn disk_usage(&self, cx: &CallContext) -> Option<DiskTelemetry> {
        let snapshot = self.shared.probe.snapshot();
        let Some(info) = snapshot.info.filter(|_| snapshot.available) else {
            self.volumes().drop_figure();
            return None;
        };
        let identity = EngineIdentity {
            engine_id: info.engine_id,
            root_dir: info.docker_root_dir,
        };
        let mut sample = DiskTelemetry {
            docker_root_dir: identity.root_dir.clone(),
            collected_at: GoTime::utc(self.shared.clock.now()),
            ..DiskTelemetry::default()
        };
        self.read_filesystem(&mut sample);
        sample.reclaimable = self.read_reclaimable(cx, &identity).await;
        Some(sample)
    }

    /// Fills in the disk figures, leaving the reading unavailable when the path cannot be read:
    /// logged at debug, since a container without the host's data root mounted is supported and
    /// would otherwise warn on every sample.
    fn read_filesystem(&self, sample: &mut DiskTelemetry) {
        if sample.docker_root_dir.is_empty() {
            return;
        }
        match (self.shared.statfs)(Path::new(&sample.docker_root_dir)) {
            Ok(stat) => {
                sample.available = true;
                sample.total_bytes = stat.total_bytes;
                sample.used_bytes = stat.used_bytes;
            }
            Err(error) => tracing::debug!(
                path = sample.docker_root_dir,
                err = error,
                "disk telemetry: data root not readable"
            ),
        }
    }

    /// What a prune would free, absent when the engine could not say: zero is the claim "a prune
    /// frees nothing". A present estimate always carries a measured volume figure; a failed
    /// volume-inclusive call drops the held one, so the next sample measures again.
    async fn read_reclaimable(
        &self,
        cx: &CallContext,
        identity: &EngineIdentity,
    ) -> Option<ReclaimableBytes> {
        let now = Instant::now();
        let plan = self.volumes().plan(identity, now);
        let held = match plan {
            VolumePlan::Disabled => return None,
            VolumePlan::Reuse(bytes) => Some(bytes),
            VolumePlan::Measure => None,
        };
        let options = DiskUsageOptions {
            volumes: held.is_none(),
        };
        let usage = match self.shared.disk.disk_usage(cx, options).await {
            Ok(usage) => usage,
            Err(error) => {
                if held.is_none() {
                    self.volumes().drop_figure();
                }
                tracing::debug!(
                    err = error,
                    "disk telemetry: engine could not report reclaimable space"
                );
                return None;
            }
        };
        let volumes = held.unwrap_or_else(|| {
            self.volumes().held = Some(Held {
                bytes: usage.volumes,
                at: now,
                identity: identity.clone(),
            });
            usage.volumes
        });
        Some(ReclaimableBytes {
            images: usage.images,
            containers: usage.containers,
            volumes,
            build_cache: usage.build_cache,
        })
    }
}

#[cfg(test)]
mod tests;
