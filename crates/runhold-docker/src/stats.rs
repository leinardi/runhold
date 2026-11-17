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

//! On-demand CPU and memory samples (`internal/dockerclient/stats.go`): `docker stats
//! --no-stream` through the API, read-only, one reading, nothing kept.
//!
//! Each sample is moby's `ContainerStats` with `stream=false` and no one-shot (docker-client's
//! `stats_once`): the engine collects two cycles and answers the second, so the previous sample is
//! real and the CPU figure an instantaneous delta, not a since-boot average.

use docker_client::bollard::errors::Error as BollardError;
use docker_client::bollard::models::{ContainerMemoryStats, ContainerStatsResponse};
use docker_client::stats;
use futures_util::StreamExt as _;
use serde::Serialize;

use crate::client::{Client, rfc3339};
use crate::context::CallContext;
use crate::error::{Error, ErrorKind};

/// The fan-out of [`Client::container_stats`]: each sample holds a request open for a whole
/// collection cycle (`maxConcurrentStatsSamples`).
const MAX_CONCURRENT_STATS_SAMPLES: usize = 8;

/// A usage ratio as the percentage `docker stats` prints.
const PERCENT: f64 = 100.0;

/// One container's sample (`ContainerStats`), the `stats.containers` action's output payload, so
/// its field names are the wire's.
///
/// A zero CPU figure is a real reading (an idle container); `err` is the only sign a sample
/// failed.
#[derive(Clone, Debug, Default, PartialEq, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct ContainerStats {
    /// The container asked for.
    pub container_id: String,
    /// Its name, without the leading `/`.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub name: String,
    /// Its CPU time over the host's, times the online CPUs: two saturated cores read 200.
    pub cpu_percent: f64,
    /// Its memory use without the page cache.
    pub memory_bytes: u64,
    /// Its memory limit.
    pub memory_limit_bytes: u64,
    /// When it was sampled, RFC 3339 UTC.
    pub sampled_at: String,
    /// Whether the figures are this container's own (`confirmed`) or why that is not confirmed;
    /// set on success only.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub accounting: String,
    /// The engine's or the decoding's failure; empty on success.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub err: String,
}

impl Client {
    /// One sample of each container, one entry per ID in the order asked (`ContainerStats`). A
    /// container that fails (exited, removed) reports it in its entry's `err`, so one dead replica
    /// does not blank a service's aggregate. The engine's cgroup accounting is read once per
    /// batch, not cached: a daemon restarted with another driver changes it.
    ///
    /// # Errors
    ///
    /// `container stats: context canceled` (or `deadline exceeded`) when `cx` ends: only the
    /// whole batch fails.
    pub async fn container_stats(
        &self,
        cx: &CallContext,
        container_ids: &[String],
    ) -> Result<Vec<ContainerStats>, Error> {
        if container_ids.is_empty() {
            return Ok(Vec::new());
        }
        let accounting = self.cgroup_accounting(cx).await;
        // The futures built by an iterator rather than by a stream combinator's closure: a
        // closure there makes the whole call's future fail the compiler's `Send` check for every
        // lifetime, so it could not be boxed for a caller's trait object.
        let sampling: Vec<_> = container_ids
            .iter()
            .map(|id| self.sample_container(cx, id, accounting))
            .collect();
        let samples: Vec<ContainerStats> = futures_util::stream::iter(sampling)
            .buffered(MAX_CONCURRENT_STATS_SAMPLES)
            .collect()
            .await;
        if let Some(why) = cx.err() {
            let kind = match why {
                crate::context::ContextError::Canceled => ErrorKind::Cancelled,
                crate::context::ContextError::DeadlineExceeded => ErrorKind::Timeout,
            };
            return Err(Error::new(kind, format!("container stats: {why}")));
        }
        Ok(samples)
    }

    /// One reading, any failure in its `err`.
    async fn sample_container(
        &self,
        cx: &CallContext,
        id: &str,
        accounting: &str,
    ) -> ContainerStats {
        let mut sample = ContainerStats {
            container_id: id.to_owned(),
            sampled_at: rfc3339(self.now()),
            ..ContainerStats::default()
        };
        let answer = match self.config(cx).await {
            Ok(config) => stats::stats_once(&config, id, cx.remaining(), &cx.cancellation())
                .await
                .map_err(|error| sample_error(self.daemon_host(), &error)),
            Err(error) => Err(error.to_string()),
        };
        match answer {
            Ok(stats) => {
                sample.name = trim_container_name(stats.name.as_deref().unwrap_or_default());
                sample.cpu_percent = cpu_percent(&stats);
                let memory = stats.memory_stats.unwrap_or_default();
                sample.memory_bytes = memory_usage(&memory);
                sample.memory_limit_bytes = memory.limit.unwrap_or_default();
                accounting.clone_into(&mut sample.accounting);
            }
            Err(error) => sample.err = error,
        }
        sample
    }
}

/// A failed sample's text: moby's for the call, `decode stats: …` for an answer that does not
/// decode.
fn sample_error(host: &str, error: &docker_client::Error) -> String {
    match error.engine() {
        Some(BollardError::JsonSerdeError { err }) => format!("decode stats: {err}"),
        _ => Error::bare(host, error).to_string(),
    }
}

/// The Docker CLI's Linux CPU figure (`cpuPercent`): the container's CPU-time delta over the
/// host's, times the online CPUs, a share of the whole host.
fn cpu_percent(stats: &ContainerStatsResponse) -> f64 {
    let total = |cpu: Option<&docker_client::bollard::models::ContainerCpuStats>| {
        cpu.and_then(|cpu| cpu.cpu_usage.as_ref())
            .and_then(|usage| usage.total_usage)
            .unwrap_or_default()
    };
    let system = |cpu: Option<&docker_client::bollard::models::ContainerCpuStats>| {
        cpu.and_then(|cpu| cpu.system_cpu_usage).unwrap_or_default()
    };
    let (now, before) = (stats.cpu_stats.as_ref(), stats.precpu_stats.as_ref());
    // Each figure becomes a float before the subtraction, as Go converts them.
    let cpu_delta = as_float(total(now)) - as_float(total(before));
    let system_delta = as_float(system(now)) - as_float(system(before));
    let mut online = f64::from(now.and_then(|cpu| cpu.online_cpus).unwrap_or_default());
    if online == 0.0 {
        let per_cpu = now
            .and_then(|cpu| cpu.cpu_usage.as_ref())
            .and_then(|usage| usage.percpu_usage.as_ref())
            .map_or(0, Vec::len);
        online = as_float(u64::try_from(per_cpu).unwrap_or(u64::MAX));
    }
    if system_delta <= 0.0 || cpu_delta <= 0.0 {
        return 0.0;
    }
    cpu_delta / system_delta * online * PERCENT
}

/// Go's `float64(n)` for a `uint64`: the nearest double.
#[expect(
    clippy::cast_precision_loss,
    reason = "Go's float64 conversion rounds the same way; the figures are CPU nanoseconds"
)]
const fn as_float(value: u64) -> f64 {
    value as f64
}

/// The usage without the page cache, as `docker stats` reports it (`memoryUsage`): cgroup v1's
/// `total_inactive_file`, else v2's `inactive_file`, each only when below the usage.
fn memory_usage(memory: &ContainerMemoryStats) -> u64 {
    let usage = memory.usage.unwrap_or_default();
    let cache = |key: &str| {
        memory
            .stats
            .as_ref()
            .and_then(|stats| stats.get(key).copied())
    };
    if let Some(cache) = cache("total_inactive_file")
        && cache < usage
    {
        return usage - cache;
    }
    if let Some(cache) = cache("inactive_file")
        && cache < usage
    {
        return usage - cache;
    }
    usage
}

/// The name without the leading `/` the stats endpoint reports it with.
fn trim_container_name(name: &str) -> String {
    name.strip_prefix('/').unwrap_or(name).to_owned()
}

#[cfg(test)]
mod tests {
    use docker_client::test_util::Reply;

    use super::*;
    use crate::engine::{
        ACCOUNTING_CGROUP_DRIVER_NONE, ACCOUNTING_CGROUP_DRIVER_UNKNOWN, ACCOUNTING_CONFIRMED,
        ACCOUNTING_ENGINE_INFO_FAILED,
    };
    use crate::test_support::{Engine, NOW, PIN_INFO};

    const CONTAINER: &str = "c1c1c1c1c1c1";

    /// Go's `pinStats`.
    const PIN_STATS: &str = r#"{
  "name": "/web", "id": "c1c1c1c1c1c1",
  "read": "2026-01-01T00:00:01Z", "preread": "2026-01-01T00:00:00Z",
  "cpu_stats": {"cpu_usage": {"total_usage": 2000000, "usage_in_kernelmode": 0,
    "usage_in_usermode": 0}, "system_cpu_usage": 20000000, "online_cpus": 4,
    "throttling_data": {"periods": 0, "throttled_periods": 0, "throttled_time": 0}},
  "precpu_stats": {"cpu_usage": {"total_usage": 1000000, "usage_in_kernelmode": 0,
    "usage_in_usermode": 0}, "system_cpu_usage": 10000000, "online_cpus": 4,
    "throttling_data": {"periods": 0, "throttled_periods": 0, "throttled_time": 0}},
  "memory_stats": {"usage": 104857600, "stats": {"inactive_file": 4857600}, "limit": 1073741824},
  "pids_stats": {"current": 3}, "blkio_stats": {}, "num_procs": 0, "storage_stats": {},
  "networks": {}
}"#;

    fn stats_route() -> (String, Reply) {
        (
            format!("/containers/{CONTAINER}/stats"),
            Reply::ok(PIN_STATS),
        )
    }

    /// Go: `TestWirePin_Stats`. moby v0.6.2 writes `stream=false` where v28 wrote `stream=0`.
    #[tokio::test]
    async fn wire_pin_stats() {
        let (path, reply) = stats_route();
        let engine = Engine::start(&[("/info", Reply::ok(PIN_INFO)), (&path, reply)]);
        let samples = engine
            .client()
            .container_stats(&engine.cx(), &[CONTAINER.to_owned()])
            .await
            .unwrap();
        assert_eq!(
            engine.sent(),
            [
                "GET /v1.47/info".to_owned(),
                format!("GET /v1.47/containers/{CONTAINER}/stats?stream=false"),
            ]
        );
        assert_eq!(
            samples,
            [ContainerStats {
                container_id: CONTAINER.to_owned(),
                name: "web".to_owned(),
                cpu_percent: 40.0,
                memory_bytes: 100_000_000,
                memory_limit_bytes: 1_073_741_824,
                sampled_at: NOW.to_owned(),
                accounting: ACCOUNTING_CONFIRMED.to_owned(),
                err: String::new(),
            }]
        );
    }

    /// Go: `TestContainerStats_Accounting`
    #[tokio::test]
    async fn container_stats_accounting() {
        let info = |driver: &str| {
            Reply::ok(&format!(
                r#"{{"ID": "ENGINE-1", "CgroupDriver": "{driver}", "CgroupVersion": "2"}}"#
            ))
        };
        for (name, reply, want) in [
            ("cgroupfs", info("cgroupfs"), ACCOUNTING_CONFIRMED),
            ("systemd", info("systemd"), ACCOUNTING_CONFIRMED),
            ("none", info("none"), ACCOUNTING_CGROUP_DRIVER_NONE),
            ("empty driver", info(""), ACCOUNTING_CGROUP_DRIVER_UNKNOWN),
            (
                "unknown driver",
                info("other"),
                ACCOUNTING_CGROUP_DRIVER_UNKNOWN,
            ),
            (
                "info fails",
                Reply::error(500, "boom"),
                ACCOUNTING_ENGINE_INFO_FAILED,
            ),
            (
                "info is malformed",
                Reply::ok(r#"{"CgroupDriver": "#),
                ACCOUNTING_ENGINE_INFO_FAILED,
            ),
        ] {
            let (path, stats) = stats_route();
            let engine = Engine::start(&[("/info", reply), (&path, stats)]);
            let samples = engine
                .client()
                .container_stats(&engine.cx(), &[CONTAINER.to_owned()])
                .await
                .unwrap();
            assert!(
                engine.sent().contains(&format!(
                    "GET /v1.47/containers/{CONTAINER}/stats?stream=false"
                )),
                "{name}: the container is sampled regardless"
            );
            assert_eq!(samples.len(), 1, "{name}");
            assert_eq!(samples[0].err, "", "{name}");
            assert_eq!(samples[0].memory_bytes, 100_000_000, "{name}");
            assert_eq!(samples[0].accounting, want, "{name}");
        }
    }

    /// Go: `TestContainerStats_FailedSampleCarriesNoAccounting`
    #[tokio::test]
    async fn container_stats_failed_sample_carries_no_accounting() {
        // No stats route: the fake engine answers 404, as the daemon does for a removed container.
        let engine = Engine::start(&[("/info", Reply::ok(PIN_INFO))]);
        let samples = engine
            .client()
            .container_stats(&engine.cx(), &[CONTAINER.to_owned()])
            .await
            .unwrap();
        assert_eq!(samples.len(), 1);
        assert!(
            samples[0].err.starts_with("Error response from daemon: "),
            "{samples:?}"
        );
        assert_eq!(samples[0].accounting, "");
    }

    /// Go: `TestContainerStats_EmptyBatchAsksNothing`
    #[tokio::test]
    async fn container_stats_empty_batch_asks_nothing() {
        let engine = Engine::start(&[("/info", Reply::ok(PIN_INFO))]);
        let samples = engine
            .client()
            .container_stats(&engine.cx(), &[])
            .await
            .unwrap();
        assert!(samples.is_empty());
        assert!(engine.requests().is_empty());
    }

    /// Go: `TestContainerStats_CanceledBeforeInfo`
    #[tokio::test]
    async fn container_stats_canceled_before_info() {
        let (path, stats) = stats_route();
        let engine = Engine::start(&[("/info", Reply::ok(PIN_INFO)), (&path, stats)]);
        let cx = engine.cx();
        cx.cancel();
        let error = engine
            .client()
            .container_stats(&cx, &[CONTAINER.to_owned()])
            .await
            .unwrap_err();
        assert_eq!(error.kind(), ErrorKind::Cancelled);
        assert_eq!(error.to_string(), "container stats: context canceled");
    }

    /// Go: `TestContainerStats_CancelledReturnsContextError` (`streamend_internal_test.go`): a
    /// sample cut by the caller's cancellation fails the batch with the context's own error.
    #[tokio::test]
    async fn container_stats_cancelled_returns_context_error() {
        let engine = Engine::start(&[
            ("/info", Reply::ok(PIN_INFO)),
            (&format!("/containers/{CONTAINER}/stats"), Reply::Stalled),
        ]);
        let cx = engine.cx();
        let cancel = cx.clone();
        tokio::spawn(async move {
            tokio::time::sleep(std::time::Duration::from_millis(100)).await;
            cancel.cancel();
        });
        let error = engine
            .client()
            .container_stats(&cx, &[CONTAINER.to_owned()])
            .await
            .unwrap_err();
        assert_eq!(error.to_string(), "container stats: context canceled");
    }

    /// The order asked is the order answered, the fan-out bounded.
    #[tokio::test]
    async fn the_samples_keep_the_order_asked() {
        let ids: Vec<String> = (0..20).map(|index| format!("c{index:02}")).collect();
        let routes: Vec<(String, Reply)> = ids
            .iter()
            .map(|id| {
                (
                    format!("/containers/{id}/stats"),
                    Reply::ok(&PIN_STATS.replace("/web", &format!("/{id}"))),
                )
            })
            .collect();
        let mut routes: Vec<(&str, Reply)> = routes
            .iter()
            .map(|(path, reply)| (path.as_str(), reply.clone()))
            .collect();
        routes.push(("/info", Reply::ok(PIN_INFO)));
        let engine = Engine::start(&routes);
        let samples = engine
            .client()
            .container_stats(&engine.cx(), &ids)
            .await
            .unwrap();
        let names: Vec<&str> = samples.iter().map(|sample| sample.name.as_str()).collect();
        assert_eq!(names, ids);
    }

    /// The payload's JSON is Go's: the omitempty fields dropped, the float laid out as Go does.
    #[test]
    fn a_sample_encodes_as_go_does() {
        let failed = ContainerStats {
            container_id: "c1".to_owned(),
            sampled_at: NOW.to_owned(),
            err: "boom".to_owned(),
            ..ContainerStats::default()
        };
        assert_eq!(
            String::from_utf8(runhold_protocol::go_json::to_vec(&failed).unwrap()).unwrap(),
            r#"{"containerId":"c1","cpuPercent":0,"memoryBytes":0,"memoryLimitBytes":0,"sampledAt":"2026-11-15T10:00:00Z","err":"boom"}"#
        );
    }

    /// cgroup v1's cache key wins over v2's, each only below the usage.
    #[test]
    fn memory_usage_drops_the_page_cache() {
        let memory = |stats: &[(&str, u64)]| ContainerMemoryStats {
            usage: Some(100),
            stats: Some(
                stats
                    .iter()
                    .map(|(key, value)| ((*key).to_owned(), *value))
                    .collect(),
            ),
            ..ContainerMemoryStats::default()
        };
        assert_eq!(memory_usage(&memory(&[("total_inactive_file", 30)])), 70);
        assert_eq!(memory_usage(&memory(&[("inactive_file", 20)])), 80);
        assert_eq!(
            memory_usage(&memory(&[
                ("total_inactive_file", 30),
                ("inactive_file", 20)
            ])),
            70
        );
        assert_eq!(memory_usage(&memory(&[("inactive_file", 200)])), 100);
    }
}
