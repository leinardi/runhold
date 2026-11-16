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

//! Go: `telemetry_test.go`. The clock is tokio's paused one, so a test moves the held volume
//! figure's age and the sample's stamp together with `tokio::time::advance`.

use std::path::Path;
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{Arc, Mutex};
use std::time::Duration;

use futures_util::future::BoxFuture;
use runhold_docker::{CallContext, DiskUsageOptions, EngineInfo, ReclaimableUsage};
use runhold_protocol::wire::DiskTelemetry;

use super::{DEFAULT_VOLUME_INTERVAL, DiskUsageSource, FilesystemStat, Statfs};
use crate::collector::Collector;
use crate::collector::tests::{FakeDocker, Switchable, shared};
use crate::health::{EngineInfoSource, Probe};

const ROOT_DIR: &str = "/var/lib/docker";
const ENGINE_ID: &str = "engine-a";

/// Answers the disk-usage query and records what each call asked for; volumes only when asked,
/// as the daemon.
struct FakeUsage {
    usage: ReclaimableUsage,
    volumes: Mutex<i64>,
    fail: AtomicBool,
    asked: Mutex<Vec<DiskUsageOptions>>,
}

impl FakeUsage {
    fn full() -> Arc<Self> {
        Arc::new(Self {
            usage: ReclaimableUsage {
                images: 4,
                containers: 3,
                volumes: 0,
                build_cache: 1,
            },
            volumes: Mutex::new(2),
            fail: AtomicBool::new(false),
            asked: Mutex::new(Vec::new()),
        })
    }

    fn failing() -> Arc<Self> {
        let usage = Self::full();
        usage.fail.store(true, Ordering::SeqCst);
        usage
    }

    fn last_asked_volumes(&self) -> bool {
        self.asked
            .lock()
            .expect("lock")
            .last()
            .expect("the engine was asked")
            .volumes
    }

    fn calls(&self) -> usize {
        self.asked.lock().expect("lock").len()
    }

    fn set_volumes(&self, volumes: i64) {
        *self.volumes.lock().expect("lock") = volumes;
    }
}

impl DiskUsageSource for FakeUsage {
    fn disk_usage<'call>(
        &'call self,
        _cx: &'call CallContext,
        options: DiskUsageOptions,
    ) -> BoxFuture<'call, Result<ReclaimableUsage, String>> {
        self.asked.lock().expect("lock").push(options);
        let answer = if self.fail.load(Ordering::SeqCst) {
            Err("engine unreachable".to_owned())
        } else {
            let mut usage = self.usage;
            if options.volumes {
                usage.volumes = *self.volumes.lock().expect("lock");
            }
            Ok(usage)
        };
        Box::pin(async move { answer })
    }
}

#[expect(clippy::unnecessary_wraps, reason = "a Statfs the tests inject")]
fn ok_statfs(_path: &Path) -> Result<FilesystemStat, String> {
    Ok(FilesystemStat {
        total_bytes: 500 * 1000 * 1000 * 1000,
        used_bytes: 420 * 1000 * 1000 * 1000,
    })
}

fn failing_statfs(_path: &Path) -> Result<FilesystemStat, String> {
    Err("no such file or directory".to_owned())
}

/// A collector wired to fakes: an engine the probe reads and a disk-usage reader.
struct Sampler {
    collector: Collector,
    engine: Arc<Switchable>,
    usage: Arc<FakeUsage>,
}

fn engine_info(engine_id: &str, root_dir: &str) -> EngineInfo {
    EngineInfo {
        engine_id: engine_id.to_owned(),
        docker_root_dir: root_dir.to_owned(),
        ..EngineInfo::default()
    }
}

impl Sampler {
    async fn new(root_dir: &str, statfs: Statfs, usage: Arc<FakeUsage>) -> Self {
        let engine = Switchable::new(engine_info(ENGINE_ID, root_dir));
        let probe = Probe::new(Arc::clone(&engine) as Arc<dyn EngineInfoSource>);
        let mut parts = shared(
            Arc::new(FakeDocker::default()),
            Arc::clone(&usage) as Arc<dyn DiskUsageSource>,
            probe,
        );
        parts.statfs = statfs;
        parts.clock = Arc::new(clock::TokioClock::new(
            "2026-09-21T12:00:00Z".parse().expect("time"),
        ));
        let sampler = Self {
            collector: Collector::from_shared(parts),
            engine,
            usage,
        };
        sampler.recheck().await;
        sampler
    }

    /// Makes the probe read the engine again, as its poll would.
    async fn recheck(&self) {
        self.collector
            .shared
            .probe
            .recheck(&CallContext::new())
            .await;
    }

    async fn sample(&self) -> Option<DiskTelemetry> {
        self.collector.disk_usage(&CallContext::new()).await
    }
}

fn total(sample: &DiskTelemetry) -> Option<i64> {
    sample
        .reclaimable
        .map(|bytes| bytes.images + bytes.containers + bytes.volumes + bytes.build_cache)
}

/// Go: `TestDiskTelemetry_ReportsBothHalves`
#[tokio::test(start_paused = true)]
async fn disk_telemetry_reports_both_halves() {
    let sampler = Sampler::new(ROOT_DIR, ok_statfs, FakeUsage::full()).await;
    let sample = sampler.sample().await.expect("a sample");
    assert!(sample.available);
    assert!(
        sample.total_bytes != 0 && sample.used_bytes != 0,
        "{sample:?}"
    );
    assert_eq!(total(&sample), Some(10));
    assert_eq!(sample.docker_root_dir, ROOT_DIR);
    assert_eq!(
        sample.collected_at.rfc3339_nano(),
        "2026-09-21T12:00:00Z",
        "a sample carries when it was taken"
    );
}

/// Go: `TestDiskTelemetry_UnreadableRootIsUnavailableNotEmpty`
#[tokio::test(start_paused = true)]
async fn disk_telemetry_unreadable_root_is_unavailable_not_empty() {
    let sampler = Sampler::new(ROOT_DIR, failing_statfs, FakeUsage::full()).await;
    let sample = sampler.sample().await.expect("a sample");
    assert!(!sample.available);
    assert_eq!((sample.total_bytes, sample.used_bytes), (0, 0));
    assert_eq!(
        sample.docker_root_dir, ROOT_DIR,
        "names the path it could not read"
    );
    assert_eq!(
        total(&sample),
        Some(10),
        "the engine's answer despite the mount"
    );
}

/// Go: `TestDiskTelemetry_EngineFailureKeepsTheFilesystemReading`
#[tokio::test(start_paused = true)]
async fn disk_telemetry_engine_failure_keeps_the_filesystem_reading() {
    let sampler = Sampler::new(ROOT_DIR, ok_statfs, FakeUsage::failing()).await;
    let sample = sampler.sample().await.expect("a sample");
    assert!(sample.available && sample.total_bytes != 0);
    assert_eq!(sample.reclaimable, None, "absent, not zero");
}

static STATFS_CALLED: AtomicBool = AtomicBool::new(false);

fn recording_statfs(path: &Path) -> Result<FilesystemStat, String> {
    STATFS_CALLED.store(true, Ordering::SeqCst);
    ok_statfs(path)
}

/// Go: `TestDiskTelemetry_NoRootDirTakesNoReading`
#[tokio::test(start_paused = true)]
async fn disk_telemetry_no_root_dir_takes_no_reading() {
    let sampler = Sampler::new("", recording_statfs, FakeUsage::full()).await;
    let sample = sampler.sample().await.expect("a sample");
    assert!(
        !STATFS_CALLED.load(Ordering::SeqCst),
        "statfs must not be called"
    );
    assert!(!sample.available);
}

/// Go: `TestDiskUsage_NoSampleWhileDockerIsUnreachable`
#[tokio::test(start_paused = true)]
async fn disk_usage_no_sample_while_docker_is_unreachable() {
    let sampler = Sampler::new(ROOT_DIR, ok_statfs, FakeUsage::full()).await;
    sampler.engine.fail();
    sampler.recheck().await;
    assert_eq!(sampler.sample().await, None);
}

/// Go: `TestDiskTelemetry_VolumesOnTheirOwnCadence`
#[tokio::test(start_paused = true)]
async fn disk_telemetry_volumes_on_their_own_cadence() {
    let sampler = Sampler::new(ROOT_DIR, ok_statfs, FakeUsage::full()).await;
    let first = sampler.sample().await.expect("a sample");
    assert!(sampler.usage.last_asked_volumes(), "nothing is held yet");
    assert_eq!(first.reclaimable.map(|bytes| bytes.volumes), Some(2));
    // The daemon's volumes change, but inside the interval nobody asks it.
    sampler.usage.set_volumes(7);
    tokio::time::advance(DEFAULT_VOLUME_INTERVAL.saturating_sub(Duration::from_secs(1))).await;
    let inside = sampler.sample().await.expect("a sample");
    assert!(!sampler.usage.last_asked_volumes(), "inside the interval");
    assert_eq!(inside.reclaimable.map(|bytes| bytes.volumes), Some(2));
    tokio::time::advance(Duration::from_secs(1)).await;
    let due = sampler.sample().await.expect("a sample");
    assert!(sampler.usage.last_asked_volumes(), "at the interval");
    assert_eq!(due.reclaimable.map(|bytes| bytes.volumes), Some(7));
}

/// Go: `TestDiskTelemetry_FailedVolumeMeasurementIsNotCarried`
#[tokio::test(start_paused = true)]
async fn disk_telemetry_failed_volume_measurement_is_not_carried() {
    let sampler = Sampler::new(ROOT_DIR, ok_statfs, FakeUsage::full()).await;
    sampler.sample().await;
    tokio::time::advance(DEFAULT_VOLUME_INTERVAL).await;
    sampler.usage.fail.store(true, Ordering::SeqCst);
    let failed = sampler.sample().await.expect("a sample");
    assert_eq!(failed.reclaimable, None);
    assert!(failed.available);
    sampler.usage.fail.store(false, Ordering::SeqCst);
    tokio::time::advance(Duration::from_secs(60)).await;
    sampler.sample().await;
    assert!(
        sampler.usage.last_asked_volumes(),
        "after a failed measurement the next sample measures again"
    );
}

/// Go: `TestDiskTelemetry_HeldFigureBelongsToOneEngine`
#[tokio::test(start_paused = true)]
async fn disk_telemetry_held_figure_belongs_to_one_engine() {
    for case in [
        "a different engine ID",
        "a different data root",
        "Docker unavailable in between",
    ] {
        let sampler = Sampler::new(ROOT_DIR, ok_statfs, FakeUsage::full()).await;
        sampler.sample().await;
        match case {
            "a different engine ID" => sampler.engine.set(engine_info("engine-b", ROOT_DIR)),
            "a different data root" => sampler.engine.set(engine_info(ENGINE_ID, "/srv/docker")),
            _ => {
                sampler.engine.fail();
                sampler.recheck().await;
                assert_eq!(sampler.sample().await, None, "{case}");
                sampler.engine.set(engine_info(ENGINE_ID, ROOT_DIR));
            }
        }
        sampler.recheck().await;
        // Well inside the interval: only the identity can make this sample measure.
        tokio::time::advance(Duration::from_secs(60)).await;
        sampler.sample().await;
        assert!(
            sampler.usage.last_asked_volumes(),
            "{case}: the held figure survived"
        );
    }
}

/// Go: `TestDiskTelemetry_ZeroVolumeIntervalSkipsTheEngine`
#[tokio::test(start_paused = true)]
async fn disk_telemetry_zero_volume_interval_skips_the_engine() {
    let sampler = Sampler::new(ROOT_DIR, ok_statfs, FakeUsage::full()).await;
    sampler.collector.set_volume_interval(Duration::ZERO);
    let sample = sampler.sample().await.expect("a sample");
    assert_eq!(sampler.usage.calls(), 0);
    assert_eq!(sample.reclaimable, None);
    assert!(sample.available && sample.total_bytes != 0);
}

/// The real statfs reads a path every test host has, and refuses one nobody has.
#[test]
fn statfs_reads_a_filesystem() {
    let found = super::statfs(Path::new("/")).expect("statfs /");
    assert!(
        found.total_bytes > 0 && found.used_bytes <= found.total_bytes,
        "{found:?}"
    );
    let error = super::statfs(Path::new("/nonexistent/runhold")).expect_err("refused");
    assert!(
        error.starts_with("statfs \"/nonexistent/runhold\": "),
        "{error}"
    );
}
