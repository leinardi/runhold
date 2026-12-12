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

//! What the agent says about itself on a session: the hello, the heartbeat with its report, the
//! disk sample the heartbeat carries and the declared Compose project set.

use std::sync::{Arc, Mutex, MutexGuard};
use std::time::Duration;

use clock::Clock;
use futures_util::future::BoxFuture;
use jiff::SignedDuration;
use runhold_docker::CallContext;
use runhold_protocol::wire::{
    AGENT_REPORT_VERSION, AgentReport, ComposeCapability, DiskTelemetry, HeartbeatPayload,
    HelloPayload, Message,
};
use tokio::sync::Notify;
use tokio::time::{Instant, MissedTickBehavior};

use super::compose::ComposeReporter;
use crate::collector::Collector;
use crate::health::{Probe, Snapshot};
use crate::outbound::{Outbound, SendError};

/// The cadence when none was configured; `controller.heartbeat_interval`'s own default.
pub(super) const DEFAULT_HEARTBEAT_INTERVAL: Duration = Duration::from_secs(30);

/// The ceiling on one capability evaluation; see [`capability_budget`].
const COMPOSE_CAPABILITY_TIMEOUT: Duration = Duration::from_secs(10);

/// How often the declared project set is republished: the collector's resync interval, so the
/// declarations and the inventory they are matched against age together.
pub(super) const COMPOSE_DECLARATIONS_INTERVAL: Duration = Duration::from_mins(5);

/// The sooner retry after a set that could not be enumerated in full: until one is, the
/// controller treats this agent's coverage as unknown and calls nothing safe to remove.
pub(super) const COMPOSE_DECLARATIONS_RETRY_INTERVAL: Duration = Duration::from_secs(60);

/// One acquisition's bound: it shells out per project, but a hung CLI must delay a set, not
/// wedge the session.
const COMPOSE_DECLARATIONS_TIMEOUT: Duration = Duration::from_secs(60);

/// One disk sample's bound: a `docker system df` on a busy host is slow, and a slow answer must
/// expire rather than pile a second sample on the first. The previous reading stays.
const DISK_TELEMETRY_TIMEOUT: Duration = Duration::from_secs(30);

/// The cadence a configured interval beats at; zero is "not configured".
pub(super) fn heartbeat_every(configured: Duration) -> Duration {
    if configured.is_zero() {
        DEFAULT_HEARTBEAT_INTERVAL
    } else {
        configured
    }
}

/// How long one capability evaluation may take: half the interval, at most 10 s. It runs inline
/// in the heartbeat, and the interval is operator-set down to 5 s, so a fixed 10 s would let a
/// slow evaluation displace the next heartbeat.
pub(super) fn capability_budget(interval: Duration) -> Duration {
    COMPOSE_CAPABILITY_TIMEOUT.min(interval / 2)
}

/// Takes one reading of this host's disk; `None` is no reading, never zero bytes.
pub trait DiskSampler: Send + Sync {
    /// One sample.
    fn sample<'call>(
        &'call self,
        cx: &'call CallContext,
    ) -> BoxFuture<'call, Option<DiskTelemetry>>;
}

impl DiskSampler for Collector {
    fn sample<'call>(
        &'call self,
        cx: &'call CallContext,
    ) -> BoxFuture<'call, Option<DiskTelemetry>> {
        Box::pin(self.disk_usage(cx))
    }
}

/// The hello as the probe's availability transitions left it, and the signal they raise.
pub(super) struct HelloCache {
    hello: Mutex<HelloPayload>,
    pub(super) changed: Notify,
}

impl HelloCache {
    #[expect(clippy::expect_used, reason = "lock poisoning is fatal")]
    pub(super) fn hello(&self) -> MutexGuard<'_, HelloPayload> {
        self.hello.lock().expect("hello lock poisoned")
    }
}

/// The probe-derived fields of `snapshot` laid over `hello`. An unavailable Docker clears the
/// node ID rather than keeping a stale one: "unknown" is never "confirmed non-Swarm".
fn overlay(hello: &mut HelloPayload, snapshot: &Snapshot) {
    hello.docker_available = snapshot.available;
    hello.docker_error.clone_from(&snapshot.err_msg);
    match snapshot.info.as_ref().filter(|_| snapshot.available) {
        Some(info) => {
            hello.hostname.clone_from(&info.hostname);
            hello.os.clone_from(&info.os);
            hello.arch.clone_from(&info.arch);
            hello.engine_version.clone_from(&info.engine_version);
            hello.swarm_role.clone_from(&info.swarm_role);
            hello.self_node_id.clone_from(&info.swarm_node_id);
        }
        None => hello.self_node_id.clear(),
    }
}

/// A disk sampler and its cadence.
pub(super) struct Telemetry {
    pub(super) sampler: Arc<dyn DiskSampler>,
    pub(super) interval: Duration,
}

/// The session's reports, shared by its loops and across sessions.
pub(super) struct Beat {
    pub(super) probe: Probe,
    pub(super) hello: Arc<HelloCache>,
    pub(super) compose: Option<Arc<dyn ComposeReporter>>,
    /// The configured cadence; zero is the default.
    pub(super) heartbeat_interval: Duration,
    pub(super) telemetry: Option<Telemetry>,
    /// The most recent sample, kept across sessions.
    pub(super) disk: Mutex<Option<DiskTelemetry>>,
    pub(super) clock: Arc<dyn Clock>,
}

impl Beat {
    /// Reports over `probe`, starting from `hello`. Each availability transition updates the
    /// cached hello and asks the heartbeat loop for an immediate hello and heartbeat.
    pub(super) fn new(probe: Probe, hello: HelloPayload, clock: Arc<dyn Clock>) -> Self {
        let cache = Arc::new(HelloCache {
            hello: Mutex::new(hello),
            changed: Notify::new(),
        });
        {
            let cache = Arc::clone(&cache);
            probe.on_change(move |snapshot| {
                overlay(&mut cache.hello(), snapshot);
                cache.changed.notify_one();
            });
        }
        Self {
            probe,
            hello: cache,
            compose: None,
            heartbeat_interval: Duration::ZERO,
            telemetry: None,
            disk: Mutex::new(None),
            clock,
        }
    }

    #[expect(clippy::expect_used, reason = "lock poisoning is fatal")]
    fn disk(&self) -> MutexGuard<'_, Option<DiskTelemetry>> {
        self.disk.lock().expect("disk sample lock poisoned")
    }

    /// The hello to put on the wire: the cache with every probe-derived field laid over from the
    /// probe's current snapshot. The cache follows availability transitions only, and the probe
    /// refreshes its info on every poll, so a Swarm join or leave with Docker up throughout would
    /// otherwise re-assert a stale node ID, which the hub binds the agent's node from.
    pub(super) fn current_hello(&self) -> HelloPayload {
        let mut hello = self.hello.hello().clone();
        overlay(&mut hello, &self.probe.snapshot());
        hello
    }

    /// Heartbeats until `cx` ends or a send fails: one at once (the controller clears the
    /// Compose capability on every connect), then every interval, and a hello and a heartbeat
    /// whenever the probe's availability changes.
    pub(super) async fn heartbeat_loop(&self, cx: &CallContext, outbound: &Outbound) {
        let every = heartbeat_every(self.heartbeat_interval);
        let mut ticker = tokio::time::interval_at(Instant::now() + every, every);
        ticker.set_missed_tick_behavior(MissedTickBehavior::Skip);
        if self.send_heartbeat(cx, outbound).await.is_err() {
            return;
        }
        loop {
            tokio::select! {
                _ = cx.done() => return,
                () = self.hello.changed.notified() => {
                    if let Err(error) = outbound.send(Message::Hello(self.current_hello())).await {
                        tracing::warn!(err = %error, "re-send hello failed");
                        return;
                    }
                    if self.send_heartbeat(cx, outbound).await.is_err() {
                        return;
                    }
                }
                _ = ticker.tick() => {
                    if self.send_heartbeat(cx, outbound).await.is_err() {
                        return;
                    }
                }
            }
        }
    }

    /// One heartbeat. The node ID is this snapshot's, not the cached hello's, for the reason
    /// [`Beat::current_hello`] gives; the disk reading is the last one sampled, never one taken
    /// here, so a slow `docker system df` cannot delay a heartbeat.
    pub(super) async fn send_heartbeat(
        &self,
        cx: &CallContext,
        outbound: &Outbound,
    ) -> Result<(), SendError> {
        let snapshot = self.probe.snapshot();
        let self_node_id = snapshot
            .info
            .as_ref()
            .filter(|_| snapshot.available)
            .map(|info| info.swarm_node_id.clone())
            .unwrap_or_default();
        let compose = self.compose_capability(cx).await;
        let disk = self.disk().clone();
        let payload = HeartbeatPayload {
            docker_available: snapshot.available,
            docker_error: snapshot.err_msg,
            report: AgentReport {
                version: AGENT_REPORT_VERSION,
                self_node_id,
                self_identity: self.hello.hello().self_identity.clone(),
                compose,
                disk,
            },
        };
        outbound
            .send(Message::Heartbeat(payload))
            .await
            .inspect_err(|error| tracing::warn!(err = %error, "heartbeat failed"))
    }

    /// The capability under its own deadline: a hung probe must not stop the heartbeat, and an
    /// interrupted evaluation is a report the builder marks incomplete.
    async fn compose_capability(&self, cx: &CallContext) -> Option<ComposeCapability> {
        let reporter = self.compose.as_ref()?;
        let budget = capability_budget(heartbeat_every(self.heartbeat_interval));
        reporter.capability(&cx.with_timeout(budget)).await
    }

    /// Publishes the declared project set for one session: at once, then every 5 min, or every
    /// 60 s after a set that was not complete. Generations count from 1 within the session.
    pub(super) async fn declarations_loop(&self, cx: &CallContext, outbound: &Outbound) {
        let Some(reporter) = &self.compose else {
            return;
        };
        let mut generation = 0;
        loop {
            generation += 1;
            let complete = publish_declarations(&**reporter, cx, outbound, generation).await;
            let wait = if complete {
                COMPOSE_DECLARATIONS_INTERVAL
            } else {
                COMPOSE_DECLARATIONS_RETRY_INTERVAL
            };
            tokio::select! {
                _ = cx.done() => return,
                () = tokio::time::sleep(wait) => {}
            }
        }
    }

    /// Refreshes the disk sample for the session's life, sending nothing: the next heartbeat
    /// carries it. The first sample is taken only when nothing worth carrying is held, so a
    /// flapping connection does not pay a `docker system df` per reconnect. It waits for the
    /// probe's first check, at most one interval (difference 38): a session that connects before
    /// the probe has seen the engine would otherwise sample nothing and wait a whole interval.
    pub(super) async fn telemetry_loop(&self, cx: &CallContext) {
        let Some(telemetry) = &self.telemetry else {
            return;
        };
        if telemetry.interval.is_zero() {
            return;
        }
        let mut ticker =
            tokio::time::interval_at(Instant::now() + telemetry.interval, telemetry.interval);
        ticker.set_missed_tick_behavior(MissedTickBehavior::Skip);
        if self.needs_immediate_sample(telemetry.interval) {
            // Biased, so a probe that has already checked samples even on an ending session, as
            // before the wait existed.
            tokio::select! {
                biased;
                () = self.probe.wait_checked() => {}
                _ = cx.done() => return,
                () = tokio::time::sleep(telemetry.interval) => {}
            }
            self.sample_disk(cx, &*telemetry.sampler).await;
            // One attempt per due sample: a wait bounded at the first tick must not sample twice.
            ticker.reset();
        }
        loop {
            tokio::select! {
                _ = cx.done() => return,
                _ = ticker.tick() => self.sample_disk(cx, &*telemetry.sampler).await,
            }
        }
    }

    /// Whether nothing is held, or what is held is at least `interval` old by its own stamp.
    fn needs_immediate_sample(&self, interval: Duration) -> bool {
        let held = self
            .disk()
            .as_ref()
            .and_then(|held| held.collected_at.timestamp());
        let Some(collected_at) = held else {
            return true;
        };
        let age = self.clock.now().duration_since(collected_at);
        SignedDuration::try_from(interval).is_ok_and(|interval| age >= interval)
    }

    /// One bounded sample. A failed one keeps the previous reading: "this sample failed" is not
    /// evidence the disk stopped being measurable, and the reading carries its own stamp.
    pub(super) async fn sample_disk(&self, cx: &CallContext, sampler: &dyn DiskSampler) {
        if let Some(sample) = sampler
            .sample(&cx.with_timeout(DISK_TELEMETRY_TIMEOUT))
            .await
        {
            *self.disk() = Some(sample);
        }
    }
}

/// One set, sent; whether it was complete. A failed send is not complete.
async fn publish_declarations(
    reporter: &dyn ComposeReporter,
    cx: &CallContext,
    outbound: &Outbound,
    generation: i64,
) -> bool {
    let Some(snapshot) = reporter
        .declarations(&cx.with_timeout(COMPOSE_DECLARATIONS_TIMEOUT), generation)
        .await
    else {
        return false;
    };
    let complete = snapshot.complete;
    match outbound
        .send(Message::ComposeProjectsSnapshot(snapshot))
        .await
    {
        Ok(()) => complete,
        Err(error) => {
            tracing::warn!(err = %error, "compose declarations publish failed");
            false
        }
    }
}

#[cfg(test)]
mod tests;
