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

//! The local engine's inventory as snapshots and deltas (`internal/agent/collector`).
//!
//! A session subscribes to the engine's events first and only then sends its baseline snapshot,
//! so an event raised while the snapshot is built waits in the stream and is handled after it,
//! re-listing its kind at state at least as new. That is not a retention guarantee: the daemon's
//! buffer is bounded, and the periodic resync is the backstop.

use std::sync::atomic::{AtomicI64, Ordering};
use std::sync::{Arc, Mutex, MutexGuard};
use std::time::Duration;

use clock::Clock;
use futures_util::future::BoxFuture;
use runhold_docker::{
    CallContext, Client, ConfigInfo, ContainerInfo, Event, Events, NetworkInfo, NodeInfo,
    SecretInfo, ServiceInfo, TaskInfo, VolumeInfo,
};
use runhold_protocol::wire::{DeltaItem, InventoryDeltaPayload, InventoryKind, Message};
use tokio::sync::Notify;
use tokio::time::{Instant, MissedTickBehavior};

use self::events::{Tracked, is_exec_action};
use self::telemetry::{DEFAULT_VOLUME_INTERVAL, HeldVolumes};
pub use self::telemetry::{DiskUsageSource, FilesystemStat, Statfs};
use crate::health::{Probe, Snapshot};
use crate::outbound::{Outbound, SendError};

mod events;
mod records;
mod telemetry;
mod updates;

const DEFAULT_RESYNC_INTERVAL: Duration = Duration::from_mins(5);

/// When a session's second full snapshot goes, the first resync. The controller trusts a new
/// session's complete lists, for prunes and for the inventory readiness its maintenance waits on,
/// only from that session's second leadership claim (`CONFIRM_THRESHOLD`); left to the periodic
/// resync, a reconnected manager would hold both off for minutes, longer than the wait for an
/// upgraded agent.
const CONFIRM_RESYNC: Duration = Duration::from_secs(10);

/// The wait after a failed baseline, doubling to the maximum: an engine that answers `Info` but
/// fails a list would otherwise be asked for a full snapshot in a tight loop.
const BASELINE_BACKOFF_MIN: Duration = Duration::from_secs(1);
const BASELINE_BACKOFF_MAX: Duration = Duration::from_secs(60);

/// The engine's events, one at a time, until the subscription ends.
pub trait EventStream: Send {
    /// The next event, or why the subscription ended.
    fn next(&mut self) -> BoxFuture<'_, Result<Event, String>>;
}

impl EventStream for Events {
    fn next(&mut self) -> BoxFuture<'_, Result<Event, String>> {
        Box::pin(async move { Events::next(self).await.map_err(|error| error.to_string()) })
    }
}

/// The engine reads the collector makes, so a test can stand in for the daemon.
pub trait DockerApi: Send + Sync {
    /// Subscribes to the four followed event types, once the engine has accepted.
    fn subscribe<'call>(
        &'call self,
        cx: &'call CallContext,
    ) -> BoxFuture<'call, Result<Box<dyn EventStream>, String>>;
    /// The containers.
    fn list_containers<'call>(
        &'call self,
        cx: &'call CallContext,
    ) -> BoxFuture<'call, Result<Vec<ContainerInfo>, String>>;
    /// The networks.
    fn list_networks<'call>(
        &'call self,
        cx: &'call CallContext,
    ) -> BoxFuture<'call, Result<Vec<NetworkInfo>, String>>;
    /// The volumes.
    fn list_volumes<'call>(
        &'call self,
        cx: &'call CallContext,
    ) -> BoxFuture<'call, Result<Vec<VolumeInfo>, String>>;
    /// The services (a manager only).
    fn list_services<'call>(
        &'call self,
        cx: &'call CallContext,
    ) -> BoxFuture<'call, Result<Vec<ServiceInfo>, String>>;
    /// The tasks (a manager only).
    fn list_tasks<'call>(
        &'call self,
        cx: &'call CallContext,
    ) -> BoxFuture<'call, Result<Vec<TaskInfo>, String>>;
    /// The configs (a manager only).
    fn list_configs<'call>(
        &'call self,
        cx: &'call CallContext,
    ) -> BoxFuture<'call, Result<Vec<ConfigInfo>, String>>;
    /// The secrets (a manager only).
    fn list_secrets<'call>(
        &'call self,
        cx: &'call CallContext,
    ) -> BoxFuture<'call, Result<Vec<SecretInfo>, String>>;
    /// The Swarm's nodes (a manager only).
    fn node_list<'call>(
        &'call self,
        cx: &'call CallContext,
    ) -> BoxFuture<'call, Result<Vec<NodeInfo>, String>>;
}

macro_rules! forward_lists {
    ($($name:ident -> $info:ty;)*) => {
        $(
            fn $name<'call>(
                &'call self,
                cx: &'call CallContext,
            ) -> BoxFuture<'call, Result<Vec<$info>, String>> {
                Box::pin(async move { Client::$name(self, cx).await.map_err(|error| error.to_string()) })
            }
        )*
    };
}

impl DockerApi for Client {
    fn subscribe<'call>(
        &'call self,
        cx: &'call CallContext,
    ) -> BoxFuture<'call, Result<Box<dyn EventStream>, String>> {
        Box::pin(async move {
            Client::subscribe(self, cx)
                .await
                .map(|events| Box::new(events) as Box<dyn EventStream>)
                .map_err(|error| error.to_string())
        })
    }

    forward_lists! {
        list_containers -> ContainerInfo;
        list_networks -> NetworkInfo;
        list_volumes -> VolumeInfo;
        list_services -> ServiceInfo;
        list_tasks -> TaskInfo;
        list_configs -> ConfigInfo;
        list_secrets -> SecretInfo;
        node_list -> NodeInfo;
    }
}

/// Why a collection sent nothing.
#[derive(Debug, Clone, PartialEq, Eq, thiserror::Error)]
enum CollectError {
    /// The probe says the daemon is unreachable.
    #[error("docker is unavailable")]
    Unavailable,
    /// The subscription failed as it was being established.
    #[error("docker events subscription failed: {0}")]
    Subscription(String),
    /// At least one list of a full snapshot failed.
    #[error("build snapshot: {0}")]
    Build(String),
    /// A single-kind refresh could not list its kind.
    #[error("{0}")]
    List(String),
    /// The message could not be sent.
    #[error(transparent)]
    Send(#[from] SendError),
}

/// The agent's own Swarm identity, as one collection reads it.
#[derive(Debug, Clone, PartialEq, Eq)]
struct Identity {
    node_id: String,
    manager: bool,
}

type IdentityReader = dyn Fn() -> Snapshot + Send + Sync;

/// Builds the inventory from the local engine; cheap to clone, every clone the same collector.
#[derive(Clone)]
pub struct Collector {
    shared: Arc<Shared>,
}

impl std::fmt::Debug for Collector {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        formatter.debug_struct("Collector").finish_non_exhaustive()
    }
}

struct Shared {
    docker: Arc<dyn DockerApi>,
    disk: Arc<dyn DiskUsageSource>,
    probe: Probe,
    /// Stands in for the probe's snapshot in a test whose answer changes between reads.
    identity: Option<Box<IdentityReader>>,
    clock: Arc<dyn Clock>,
    statfs: Statfs,
    resync_interval: Duration,
    /// The first resync, sooner than [`Shared::resync_interval`] ([`CONFIRM_RESYNC`]).
    confirm_resync: Duration,
    baseline_backoff: Duration,
    refresh: Notify,
    /// The per-session snapshot counter: reset at each `run`, one up per snapshot sent.
    generation: AtomicI64,
    volumes: Mutex<HeldVolumes>,
}

impl Collector {
    /// A collector reading `docker`, gated on `probe`, which is also where every collection reads
    /// the agent's Swarm identity.
    #[must_use]
    pub fn new(docker: Arc<Client>, probe: Probe, clock: Arc<dyn Clock>) -> Self {
        Self::from_shared(Shared {
            disk: Arc::clone(&docker) as Arc<dyn DiskUsageSource>,
            docker,
            probe,
            identity: None,
            clock,
            statfs: telemetry::statfs,
            resync_interval: DEFAULT_RESYNC_INTERVAL,
            confirm_resync: CONFIRM_RESYNC,
            baseline_backoff: BASELINE_BACKOFF_MIN,
            refresh: Notify::new(),
            generation: AtomicI64::new(0),
            volumes: Mutex::new(HeldVolumes::new(DEFAULT_VOLUME_INTERVAL)),
        })
    }

    /// A collector over `docker` with the defaults `new` uses, for a test of another module.
    #[cfg(test)]
    pub(crate) fn over(docker: Arc<dyn DockerApi>, probe: Probe, clock: Arc<dyn Clock>) -> Self {
        Self::from_shared(Shared {
            disk: Arc::new(NoDiskUsage),
            docker,
            probe,
            identity: None,
            clock,
            statfs: telemetry::statfs,
            resync_interval: DEFAULT_RESYNC_INTERVAL,
            confirm_resync: CONFIRM_RESYNC,
            baseline_backoff: BASELINE_BACKOFF_MIN,
            refresh: Notify::new(),
            generation: AtomicI64::new(0),
            volumes: Mutex::new(HeldVolumes::new(DEFAULT_VOLUME_INTERVAL)),
        })
    }

    fn from_shared(shared: Shared) -> Self {
        Self {
            shared: Arc::new(shared),
        }
    }

    /// Schedules an immediate full snapshot, without waiting; a request already pending absorbs
    /// this one.
    pub fn trigger_refresh(&self) {
        self.shared.refresh.notify_one();
    }

    #[expect(clippy::expect_used, reason = "lock poisoning is fatal")]
    fn volumes(&self) -> MutexGuard<'_, HeldVolumes> {
        self.shared
            .volumes
            .lock()
            .expect("held volumes lock poisoned")
    }

    /// Collects until `cx` ends, through `outbound`.
    ///
    /// Each iteration waits for the daemon, subscribes, sends the baseline, then handles events as
    /// deltas and re-sends a full snapshot every resync. Everything an iteration starts runs
    /// under its own context, cancelled when it ends. A failed baseline backs off 1 s doubling to
    /// 60 s; a daemon that goes away mid-session pauses the loop rather than sending an empty
    /// snapshot, which would prune every row on the controller.
    pub async fn run(&self, cx: &CallContext, outbound: &Outbound) {
        self.shared.generation.store(0, Ordering::SeqCst);
        let mut backoff = self.shared.baseline_backoff;
        loop {
            if self.shared.probe.wait_available(cx).await.is_none() {
                return;
            }
            let baselined = self.run_iteration(cx, outbound).await;
            if cx.err().is_some() {
                return;
            }
            if baselined {
                // The events stream ended: back to waiting for the daemon, which answers at once
                // when it is still up.
                backoff = self.shared.baseline_backoff;
                continue;
            }
            tokio::select! {
                _ = cx.done() => return,
                () = tokio::time::sleep(backoff) => {}
            }
            backoff = (backoff * 2).min(BASELINE_BACKOFF_MAX);
        }
    }

    /// Subscribe, send the baseline, then handle events until the stream ends; whether a
    /// baseline was established.
    async fn run_iteration(&self, cx: &CallContext, outbound: &Outbound) -> bool {
        let iteration = cx.with_cancel();
        let _cancel = CancelOnDrop(&iteration);
        let baseline = match self.shared.docker.subscribe(&iteration).await {
            Err(error) => Err(CollectError::Subscription(error)),
            Ok(stream) => self
                .collect_and_send(&iteration, outbound)
                .await
                .map(|()| stream),
        };
        match baseline {
            Ok(stream) => {
                self.run_events(&iteration, stream, outbound).await;
                true
            }
            Err(error) => {
                iteration.cancel();
                if cx.err().is_none() {
                    tracing::warn!(err = %error, "session baseline failed");
                    // The daemon may be what failed: a fresh check keeps the next wait from
                    // answering with a stale "available".
                    self.shared.probe.recheck(cx).await;
                }
                false
            }
        }
    }

    async fn run_events(
        &self,
        cx: &CallContext,
        mut stream: Box<dyn EventStream>,
        outbound: &Outbound,
    ) {
        let resync = self.shared.resync_interval;
        let first = resync.min(self.shared.confirm_resync);
        let mut ticker = tokio::time::interval_at(Instant::now() + first, resync);
        ticker.set_missed_tick_behavior(MissedTickBehavior::Skip);
        loop {
            tokio::select! {
                _ = cx.done() => return,
                next = stream.next() => match next {
                    Ok(event) => self.handle_event(cx, &event, outbound).await,
                    Err(error) => {
                        tracing::warn!(err = error, "docker events disconnected");
                        // So the next wait does not answer with a stale "available".
                        self.shared.probe.recheck(cx).await;
                        return;
                    }
                },
                () = self.shared.refresh.notified() => {
                    if let Err(error) = self.send_snapshot(cx, outbound).await {
                        tracing::warn!(err = %error, "refresh snapshot failed");
                    }
                }
                _ = ticker.tick() => {
                    if let Err(error) = self.send_snapshot(cx, outbound).await {
                        tracing::warn!(err = %error, "periodic snapshot failed");
                    }
                }
            }
        }
    }

    /// The periodic and on-demand snapshot: an unreachable daemon and a failed build are logged
    /// and skipped, so the loop carries on; only a failed send is returned.
    async fn send_snapshot(&self, cx: &CallContext, outbound: &Outbound) -> Result<(), SendError> {
        match self.collect_and_send(cx, outbound).await {
            Ok(()) | Err(CollectError::Unavailable) => Ok(()),
            Err(CollectError::Send(error)) => Err(error),
            Err(error) => {
                // A partial snapshot would prune rows the daemon can no longer serve.
                tracing::warn!(err = %error, "snapshot skipped: one or more kind-lists failed");
                Ok(())
            }
        }
    }

    /// A full snapshot, sent; the baseline's strict form, since a session that handles events
    /// must have a baseline to apply them to.
    async fn collect_and_send(
        &self,
        cx: &CallContext,
        outbound: &Outbound,
    ) -> Result<(), CollectError> {
        let snapshot = self.build_full_snapshot(cx).await?;
        Ok(outbound.send(Message::InventorySnapshot(snapshot)).await?)
    }

    async fn handle_event(&self, cx: &CallContext, event: &Event, outbound: &Outbound) {
        // First: an exec changes nothing the inventory records, and a health-checked container
        // emits three per probe. No message, no container list (which inspects every container)
        // and no task refresh. health_status takes the full path: it changes the health.
        if is_exec_action(&event.action) {
            return;
        }
        // The raw event first: the refresh below reports current state, which cannot rebuild
        // the transition the timeline needs.
        self.forward(event, outbound).await;
        let remove = event.action == "destroy" || event.action == "remove";
        match Tracked::of(event) {
            Some(Tracked::Container) => {
                if remove {
                    delta_remove(outbound, InventoryKind::Container, &event.actor_id).await;
                    return;
                }
                if let Err(error) = self.send_container_update(cx, outbound).await {
                    tracing::warn!(err = %error, "container update failed");
                }
                // A task's container is what emits events (there is no task event type): its
                // die or start is often the first sign a task failed or started.
                self.send_task_update_best_effort(cx, outbound).await;
            }
            Some(Tracked::Service) => {
                // A removal too goes through the full list: services are cluster-wide, and a
                // delta-remove is an unconditional delete a delayed snapshot from another
                // manager could undo; the list is version- and tombstone-protected.
                if let Err(error) = self.send_service_update(cx, outbound).await {
                    tracing::warn!(err = %error, "service update failed");
                }
                self.send_task_update_best_effort(cx, outbound).await;
            }
            Some(Tracked::Network) => {
                // A removal too: a swarm-scoped network's destroy here means only that its last
                // task on this node left; only the leader's list can say it is gone.
                if let Err(error) = self.send_network_update(cx, outbound).await {
                    tracing::warn!(err = %error, "network update failed");
                }
            }
            Some(Tracked::Volume) => {
                if remove {
                    delta_remove(outbound, InventoryKind::Volume, &event.actor_id).await;
                    return;
                }
                if let Err(error) = self.send_volume_update(cx, outbound).await {
                    tracing::warn!(err = %error, "volume update failed");
                }
            }
            // Not delta-tracked: refreshed by the periodic snapshots.
            None => {}
        }
    }

    /// The event as the timeline keeps it, apart from the refresh it triggers.
    async fn forward(&self, event: &Event, outbound: &Outbound) {
        let Some(payload) = events::payload(event, self.shared.clock.now()) else {
            return;
        };
        let (event_type, action) = (payload.event_type.clone(), payload.action.clone());
        if let Err(error) = outbound.send(Message::DockerEvent(payload)).await {
            tracing::warn!(
                r#type = event_type,
                action,
                err = %error,
                "forward docker event failed"
            );
        }
    }

    /// The agent's Swarm identity from the probe's current snapshot; `None` while Docker is
    /// unavailable, and a caller then takes the unreachable-daemon path rather than collecting
    /// under an empty node ID.
    ///
    /// Read once per collection, by its entry point, and passed down, so one build never mixes two
    /// identities: the kinds it claims, the nodes it lists and the node ID it stamps.
    fn identity(&self) -> Option<Identity> {
        let snapshot = match &self.shared.identity {
            Some(read) => read(),
            None => self.shared.probe.snapshot(),
        };
        let info = snapshot.info.filter(|_| snapshot.available)?;
        Some(Identity {
            manager: info.swarm_role == "manager",
            node_id: info.swarm_node_id,
        })
    }

    fn next_generation(&self) -> i64 {
        self.shared.generation.fetch_add(1, Ordering::SeqCst) + 1
    }

    /// The collection cycle's stamp, RFC 3339 UTC to the second.
    fn snapshot_now(&self) -> String {
        self.shared
            .clock
            .now()
            .strftime("%Y-%m-%dT%H:%M:%SZ")
            .to_string()
    }
}

/// A disk-usage reader that never answers, for [`Collector::over`].
#[cfg(test)]
struct NoDiskUsage;

#[cfg(test)]
impl DiskUsageSource for NoDiskUsage {
    fn disk_usage<'call>(
        &'call self,
        _cx: &'call CallContext,
        _options: runhold_docker::DiskUsageOptions,
    ) -> BoxFuture<'call, Result<runhold_docker::ReclaimableUsage, String>> {
        Box::pin(async { Err("no engine".to_owned()) })
    }
}

/// Cancels the iteration's context however the iteration ends, so no stream outlives it.
struct CancelOnDrop<'cx>(&'cx CallContext);

impl Drop for CancelOnDrop<'_> {
    fn drop(&mut self) {
        self.0.cancel();
    }
}

async fn delta_remove(outbound: &Outbound, kind: InventoryKind, id: &str) {
    let delta = InventoryDeltaPayload {
        upsert: None,
        remove: Some(vec![DeltaItem {
            kind: kind.clone(),
            id: id.to_owned(),
        }]),
    };
    if let Err(error) = outbound.send(Message::InventoryDelta(delta)).await {
        tracing::warn!(kind = %kind, id, err = %error, "send delta remove failed");
    }
}

#[cfg(test)]
pub(crate) mod tests;
