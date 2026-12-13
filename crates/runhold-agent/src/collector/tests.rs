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

//! The collector over a fake engine (`run_test.go`, `identity_test.go`, `network_update_test.go`,
//! `collector_test.go`, `container_record_test.go` and `docker_events_test.go`'s handler test).

use std::collections::{HashMap, HashSet};
use std::sync::atomic::{AtomicUsize, Ordering};
use std::sync::{Arc, Mutex};
use std::time::Duration;

use futures_util::future::BoxFuture;
use runhold_docker::{
    CallContext, ConfigInfo, ContainerInfo, DiskUsageOptions, EngineInfo, Event, NetworkInfo,
    NodeInfo, ReclaimableUsage, SecretInfo, ServiceInfo, TaskInfo, VolumeInfo,
};
use runhold_protocol::wire::{
    ConfigRecord, InventoryKind, InventorySnapshotPayload, Message, MessageType, SecretRecord,
};
use tokio::sync::mpsc;

use super::telemetry::{DEFAULT_VOLUME_INTERVAL, HeldVolumes};
use super::{CollectError, Collector, DiskUsageSource, DockerApi, EventStream, Shared, records};
use crate::health::{EngineInfoSource, Probe, Snapshot};
use crate::outbound::Outbound;
use crate::test_support::wait_for;

const NODE_A: &str = "node-a";
const NODE_B: &str = "node-b";

/// The probe's view of the daemon, changeable between collections.
pub(super) struct Switchable(Mutex<Result<EngineInfo, String>>);

impl Switchable {
    pub(super) fn new(info: EngineInfo) -> Arc<Self> {
        Arc::new(Self(Mutex::new(Ok(info))))
    }

    pub(super) fn set(&self, info: EngineInfo) {
        *self.0.lock().expect("lock") = Ok(info);
    }

    fn role(&self, node_id: &str, role: &str) {
        self.set(EngineInfo {
            swarm_node_id: node_id.to_owned(),
            swarm_role: role.to_owned(),
            ..EngineInfo::default()
        });
    }

    pub(super) fn fail(&self) {
        *self.0.lock().expect("lock") = Err("engine down".to_owned());
    }
}

impl EngineInfoSource for Switchable {
    fn info<'call>(
        &'call self,
        _cx: &'call CallContext,
    ) -> BoxFuture<'call, Result<EngineInfo, String>> {
        let answer = self.0.lock().expect("lock").clone();
        Box::pin(async move { answer })
    }
}

/// A disk-usage reader nothing should ask.
struct NoDisk;

impl DiskUsageSource for NoDisk {
    fn disk_usage<'call>(
        &'call self,
        _cx: &'call CallContext,
        _options: DiskUsageOptions,
    ) -> BoxFuture<'call, Result<ReclaimableUsage, String>> {
        Box::pin(async { Err("not asked".to_owned()) })
    }
}

/// One subscription: its context, so a test can see it cancelled, and its event queue (the
/// daemon's buffer: an event raised while the subscriber is busy waits there).
struct Subscription {
    cx: CallContext,
    events: mpsc::UnboundedSender<Event>,
}

struct Stream(mpsc::UnboundedReceiver<Event>);

impl EventStream for Stream {
    fn next(&mut self) -> BoxFuture<'_, Result<Event, String>> {
        Box::pin(async move { self.0.recv().await.ok_or_else(|| "EOF".to_owned()) })
    }
}

type OnList = Box<dyn Fn(usize, &FakeDocker) + Send + Sync>;
type NodeListAnswer = Box<dyn Fn(usize) -> Result<Vec<NodeInfo>, String> + Send + Sync>;

/// Records every call in order, hands out one subscription per subscribe, and fails the container
/// lists a test names.
#[derive(Default)]
pub(crate) struct FakeDocker {
    calls: Mutex<Vec<String>>,
    subscriptions: Mutex<Vec<Subscription>>,
    fail_list_on: HashSet<usize>,
    list_calls: AtomicUsize,
    on_list: Option<OnList>,
    subscribe_err: HashMap<usize, String>,
    containers: Vec<ContainerInfo>,
    networks: Vec<NetworkInfo>,
    nodes: Vec<NodeInfo>,
    /// Answers the node list in place of `nodes`, given the 1-based call number.
    node_list: Option<NodeListAnswer>,
    node_list_calls: AtomicUsize,
}

impl FakeDocker {
    fn record(&self, call: &str) {
        self.calls.lock().expect("lock").push(call.to_owned());
    }

    fn call_log(&self) -> Vec<String> {
        self.calls.lock().expect("lock").clone()
    }

    /// Queues `event` on the first subscription.
    fn raise(&self, event: Event) {
        let subscriptions = self.subscriptions.lock().expect("lock");
        let first = subscriptions.first().expect("a subscription");
        first.events.send(event).expect("the stream is open");
    }

    fn first_cancelled(&self) -> bool {
        let subscriptions = self.subscriptions.lock().expect("lock");
        subscriptions
            .first()
            .is_some_and(|subscription| subscription.cx.err().is_some())
    }
}

fn ready<'call, T: Send + 'call>(answer: T) -> BoxFuture<'call, T> {
    Box::pin(async move { answer })
}

impl DockerApi for FakeDocker {
    fn subscribe<'call>(
        &'call self,
        cx: &'call CallContext,
    ) -> BoxFuture<'call, Result<Box<dyn EventStream>, String>> {
        self.record("subscribe");
        let mut subscriptions = self.subscriptions.lock().expect("lock");
        let (events, receiver) = mpsc::unbounded_channel();
        let refused = self.subscribe_err.get(&subscriptions.len()).cloned();
        subscriptions.push(Subscription {
            cx: cx.clone(),
            events,
        });
        ready(match refused {
            Some(error) => Err(error),
            None => Ok(Box::new(Stream(receiver)) as Box<dyn EventStream>),
        })
    }

    fn list_containers<'call>(
        &'call self,
        _cx: &'call CallContext,
    ) -> BoxFuture<'call, Result<Vec<ContainerInfo>, String>> {
        self.record("list-containers");
        let call = self.list_calls.fetch_add(1, Ordering::SeqCst) + 1;
        if let Some(on_list) = &self.on_list {
            on_list(call, self);
        }
        ready(if self.fail_list_on.contains(&call) {
            Err("list failed".to_owned())
        } else {
            Ok(self.containers.clone())
        })
    }

    fn list_networks<'call>(
        &'call self,
        _cx: &'call CallContext,
    ) -> BoxFuture<'call, Result<Vec<NetworkInfo>, String>> {
        ready(Ok(self.networks.clone()))
    }

    fn list_volumes<'call>(
        &'call self,
        _cx: &'call CallContext,
    ) -> BoxFuture<'call, Result<Vec<VolumeInfo>, String>> {
        ready(Ok(Vec::new()))
    }

    fn list_services<'call>(
        &'call self,
        _cx: &'call CallContext,
    ) -> BoxFuture<'call, Result<Vec<ServiceInfo>, String>> {
        ready(Ok(Vec::new()))
    }

    fn list_tasks<'call>(
        &'call self,
        _cx: &'call CallContext,
    ) -> BoxFuture<'call, Result<Vec<TaskInfo>, String>> {
        ready(Ok(Vec::new()))
    }

    fn list_configs<'call>(
        &'call self,
        _cx: &'call CallContext,
    ) -> BoxFuture<'call, Result<Vec<ConfigInfo>, String>> {
        ready(Ok(Vec::new()))
    }

    fn list_secrets<'call>(
        &'call self,
        _cx: &'call CallContext,
    ) -> BoxFuture<'call, Result<Vec<SecretInfo>, String>> {
        ready(Ok(Vec::new()))
    }

    fn node_list<'call>(
        &'call self,
        _cx: &'call CallContext,
    ) -> BoxFuture<'call, Result<Vec<NodeInfo>, String>> {
        let call = self.node_list_calls.fetch_add(1, Ordering::SeqCst) + 1;
        ready(match &self.node_list {
            Some(answer) => answer(call),
            None => Ok(self.nodes.clone()),
        })
    }
}

/// A collector's parts with test defaults: no disk reader, the system clock, the real statfs.
pub(super) fn shared(
    docker: Arc<dyn DockerApi>,
    disk: Arc<dyn DiskUsageSource>,
    probe: Probe,
) -> Shared {
    Shared {
        docker,
        disk,
        probe,
        identity: None,
        clock: Arc::new(clock::SystemClock),
        statfs: super::telemetry::statfs,
        resync_interval: Duration::from_secs(3600),
        confirm_resync: Duration::from_secs(3600),
        baseline_backoff: Duration::from_millis(1),
        refresh: tokio::sync::Notify::new(),
        generation: std::sync::atomic::AtomicI64::new(0),
        volumes: Mutex::new(HeldVolumes::new(DEFAULT_VOLUME_INTERVAL)),
    }
}

/// Polls `condition` until it holds, failing after 5 s (Go's `testsync.WaitFor`).
fn container_start(actor_id: &str) -> Event {
    Event {
        event_type: "container".to_owned(),
        action: "start".to_owned(),
        actor_id: actor_id.to_owned(),
        ..Event::default()
    }
}

/// A collector running over `docker` and a reachable non-Swarm engine, its sends recorded in the
/// engine's call log as `send:<type>`, in order.
struct RunHarness {
    docker: Arc<FakeDocker>,
    sent: Arc<Mutex<Vec<MessageType>>>,
    cx: CallContext,
    running: tokio::task::JoinHandle<()>,
}

impl RunHarness {
    async fn start(docker: FakeDocker, resync: Duration) -> Self {
        Self::start_confirming(docker, resync, Duration::from_secs(3600)).await
    }

    /// [`RunHarness::start`] with the first resync at `confirm`.
    async fn start_confirming(docker: FakeDocker, resync: Duration, confirm: Duration) -> Self {
        let docker = Arc::new(docker);
        let probe = Probe::new(Switchable::new(EngineInfo {
            engine_id: "engine".to_owned(),
            swarm_role: "none".to_owned(),
            ..EngineInfo::default()
        }));
        probe.recheck(&CallContext::new()).await;
        let mut parts = shared(
            Arc::clone(&docker) as Arc<dyn DockerApi>,
            Arc::new(NoDisk),
            probe,
        );
        parts.resync_interval = resync;
        parts.confirm_resync = confirm;
        let collector = Collector::from_shared(parts);
        let sent: Arc<Mutex<Vec<MessageType>>> = Arc::default();
        let outbound = {
            let (docker, sent) = (Arc::clone(&docker), Arc::clone(&sent));
            Outbound::new(move |message| {
                let message_type = message.message_type();
                docker.record(&format!("send:{message_type}"));
                sent.lock().expect("lock").push(message_type);
                Box::pin(async { Ok(()) })
            })
        };
        let cx = CallContext::new();
        let running = {
            let cx = cx.clone();
            tokio::spawn(async move { collector.run(&cx, &outbound).await })
        };
        Self {
            docker,
            sent,
            cx,
            running,
        }
    }

    fn sent_count(&self, message_type: &MessageType) -> usize {
        self.sent
            .lock()
            .expect("lock")
            .iter()
            .filter(|sent| *sent == message_type)
            .count()
    }

    async fn stop(self) {
        self.cx.cancel();
        self.running.await.expect("run ends");
    }
}

fn index_of(calls: &[String], call: &str) -> Option<usize> {
    calls.iter().position(|found| found == call)
}

fn last_index(calls: &[String], call: &str) -> Option<usize> {
    calls.iter().rposition(|found| found == call)
}

/// A second full snapshot follows the baseline soon, long before the periodic resync: the
/// controller trusts a session's complete lists only from its second claim.
#[tokio::test]
async fn run_sends_a_second_snapshot_soon_after_the_baseline() {
    let harness = RunHarness::start_confirming(
        FakeDocker::default(),
        Duration::from_secs(3600),
        Duration::from_millis(50),
    )
    .await;
    wait_for("the confirming snapshot", || {
        harness.sent_count(&MessageType::InventorySnapshot) >= 2
    })
    .await;
    harness.stop().await;
}

/// Go: `TestRunSubscribesBeforeTheSnapshot`
#[tokio::test]
async fn run_subscribes_before_the_snapshot() {
    let harness = RunHarness::start(FakeDocker::default(), Duration::from_secs(3600)).await;
    wait_for("the baseline snapshot", || {
        harness.sent_count(&MessageType::InventorySnapshot) > 0
    })
    .await;
    let calls = harness.docker.call_log();
    let (subscribe, list) = (
        index_of(&calls, "subscribe"),
        index_of(&calls, "list-containers"),
    );
    assert!(
        subscribe
            .zip(list)
            .is_some_and(|(subscribe, list)| subscribe < list),
        "calls = {calls:?}, want subscribe strictly before the first container list"
    );
    harness.stop().await;
}

/// Go: `TestRunHandlesAnEventRaisedDuringTheSnapshot`
#[tokio::test]
async fn run_handles_an_event_raised_during_the_snapshot() {
    let docker = FakeDocker {
        on_list: Some(Box::new(|call, docker| {
            if call == 1 {
                let mut event = container_start("c1");
                event.attributes.insert("name".to_owned(), "web".to_owned());
                docker.raise(event);
            }
        })),
        ..FakeDocker::default()
    };
    let harness = RunHarness::start(docker, Duration::from_secs(3600)).await;
    wait_for("the event to be handled", || {
        let calls = harness.docker.call_log();
        index_of(&calls, "list-containers") != last_index(&calls, "list-containers")
    })
    .await;
    let calls = harness.docker.call_log();
    let sent = index_of(&calls, "send:inventory.snapshot");
    let second_list = last_index(&calls, "list-containers");
    assert!(
        sent.zip(second_list)
            .is_some_and(|(sent, list)| sent < list),
        "calls = {calls:?}, want the event's re-list after the baseline was sent"
    );
    harness.stop().await;
}

/// Go: `TestRunTakesTheFailurePathForAFailedSubscription`
#[tokio::test]
async fn run_takes_the_failure_path_for_a_failed_subscription() {
    let docker = FakeDocker {
        subscribe_err: HashMap::from([(0, "list failed".to_owned())]),
        ..FakeDocker::default()
    };
    let harness = RunHarness::start(docker, Duration::from_secs(3600)).await;
    wait_for("the retried baseline", || {
        harness.sent_count(&MessageType::InventorySnapshot) > 0
    })
    .await;
    let calls = harness.docker.call_log();
    assert!(
        calls.len() >= 2 && calls[0] == "subscribe" && calls[1] == "subscribe",
        "calls = {calls:?}, want the failed subscription followed directly by a new one"
    );
    assert!(
        harness.docker.first_cancelled(),
        "the failed subscription's context was not cancelled"
    );
    harness.stop().await;
}

/// Go: `TestRunRetriesAFailedBaselineWithoutProcessingEvents`
#[tokio::test]
async fn run_retries_a_failed_baseline_without_processing_events() {
    let docker = FakeDocker {
        fail_list_on: HashSet::from([1]),
        // Queued on the first subscription: were the failed iteration to handle events, this
        // would be a container list on a subscription with no baseline.
        on_list: Some(Box::new(|call, docker| {
            if call == 1 {
                docker.raise(container_start("c1"));
            }
        })),
        ..FakeDocker::default()
    };
    let harness = RunHarness::start(docker, Duration::from_secs(3600)).await;
    wait_for("the retried baseline", || {
        harness.sent_count(&MessageType::InventorySnapshot) > 0
    })
    .await;
    assert!(
        harness.docker.first_cancelled(),
        "the failed iteration's subscription context was not cancelled"
    );
    let calls = harness.docker.call_log();
    let want = [
        "subscribe",
        "list-containers",
        "subscribe",
        "list-containers",
    ];
    assert!(
        calls.len() >= want.len() && calls[..want.len()] == want,
        "calls = {calls:?}, want {want:?} first: no event handled between the two baselines"
    );
    assert_eq!(harness.sent_count(&MessageType::DockerEvent), 0);
    harness.stop().await;
}

/// Go: `TestRunKeepsTheEventLoopThroughAFailedPeriodicSnapshot`
#[tokio::test]
async fn run_keeps_the_event_loop_through_a_failed_periodic_snapshot() {
    let docker = FakeDocker {
        fail_list_on: HashSet::from([2]),
        ..FakeDocker::default()
    };
    let harness = RunHarness::start(docker, Duration::from_millis(5)).await;
    wait_for("a periodic snapshot after the failed one", || {
        harness.sent_count(&MessageType::InventorySnapshot) >= 2
    })
    .await;
    let subscribes = harness
        .docker
        .call_log()
        .iter()
        .filter(|call| *call == "subscribe")
        .count();
    assert_eq!(
        subscribes, 1,
        "a failed periodic snapshot must not leave the loop"
    );
    harness.stop().await;
}

/// A collector over a fake engine holding one non-Swarm container, its probe reading a
/// switchable engine that starts as node A's manager.
async fn identity_collector(docker: FakeDocker) -> (Collector, Arc<Switchable>, Arc<FakeDocker>) {
    let engine = Switchable::new(EngineInfo::default());
    engine.role(NODE_A, "manager");
    let probe = Probe::new(Arc::clone(&engine) as Arc<dyn EngineInfoSource>);
    probe.recheck(&CallContext::new()).await;
    let docker = Arc::new(FakeDocker {
        containers: vec![ContainerInfo {
            container_id: "standalone".to_owned(),
            ..ContainerInfo::default()
        }],
        nodes: vec![NodeInfo {
            node_id: NODE_A.to_owned(),
            ..NodeInfo::default()
        }],
        ..docker
    });
    let collector = Collector::from_shared(shared(
        Arc::clone(&docker) as Arc<dyn DockerApi>,
        Arc::new(NoDisk),
        probe,
    ));
    (collector, engine, docker)
}

async fn recheck(collector: &Collector) {
    collector.shared.probe.recheck(&CallContext::new()).await;
}

fn has_kind(snapshot: &InventorySnapshotPayload, kind: &InventoryKind) -> bool {
    snapshot
        .kinds
        .as_ref()
        .is_some_and(|kinds| kinds.contains(kind))
}

fn snapshots(sent: &Mutex<Vec<Message>>) -> Vec<InventorySnapshotPayload> {
    sent.lock()
        .expect("lock")
        .iter()
        .filter_map(|message| {
            if let Message::InventorySnapshot(snapshot) = message {
                Some(snapshot.clone())
            } else {
                None
            }
        })
        .collect()
}

/// Go: `TestBuildFollowsARoleChange`
#[tokio::test]
async fn build_follows_a_role_change() {
    let (collector, engine, _) = identity_collector(FakeDocker::default()).await;
    let cx = CallContext::new();
    let manager = collector.build_full_snapshot(&cx).await.expect("build");
    assert!(
        has_kind(&manager, &InventoryKind::Service) && has_kind(&manager, &InventoryKind::Node),
        "kinds = {:?}, want a manager's cluster-wide kinds",
        manager.kinds
    );
    engine.role(NODE_A, "worker");
    recheck(&collector).await;
    let worker = collector.build_full_snapshot(&cx).await.expect("build");
    assert!(
        !has_kind(&worker, &InventoryKind::Service)
            && !has_kind(&worker, &InventoryKind::Node)
            && worker.nodes.is_none(),
        "kinds = {:?} nodes = {:?}, want a demoted node to claim no cluster-wide kind",
        worker.kinds,
        worker.nodes
    );
}

/// Go: `TestContainersFollowANodeIDChange`
#[tokio::test]
async fn containers_follow_a_node_id_change() {
    let (collector, engine, _) = identity_collector(FakeDocker::default()).await;
    let (outbound, sent) = Outbound::recording(None);
    let cx = CallContext::new();
    collector
        .send_container_update(&cx, &outbound)
        .await
        .expect("update");
    engine.role(NODE_B, "worker");
    recheck(&collector).await;
    collector
        .send_container_update(&cx, &outbound)
        .await
        .expect("update");
    let stamped: Vec<String> = snapshots(&sent)
        .into_iter()
        .map(|snapshot| snapshot.containers.expect("containers")[0].node_id.clone())
        .collect();
    assert_eq!(stamped, [NODE_A, NODE_B]);
}

/// Go: `TestBuildReadsTheIdentityOnce`
#[tokio::test]
async fn build_reads_the_identity_once() {
    let (collector, _, docker) = identity_collector(FakeDocker::default()).await;
    let reads = Arc::new(AtomicUsize::new(0));
    let mut parts = shared(docker, Arc::new(NoDisk), collector.shared.probe.clone());
    parts.identity = Some({
        let reads = Arc::clone(&reads);
        Box::new(move || {
            let (node_id, role) = if reads.fetch_add(1, Ordering::SeqCst).is_multiple_of(2) {
                (NODE_A, "manager")
            } else {
                (NODE_B, "worker")
            };
            Snapshot {
                available: true,
                info: Some(EngineInfo {
                    swarm_node_id: node_id.to_owned(),
                    swarm_role: role.to_owned(),
                    ..EngineInfo::default()
                }),
                err_msg: String::new(),
                checked: true,
            }
        })
    });
    let collector = Collector::from_shared(parts);
    for _ in 0..4 {
        let before = reads.load(Ordering::SeqCst);
        let snapshot = collector
            .build_full_snapshot(&CallContext::new())
            .await
            .expect("build");
        assert_eq!(
            reads.load(Ordering::SeqCst) - before,
            1,
            "identity reads in one build"
        );
        let manager = has_kind(&snapshot, &InventoryKind::Service);
        let stamped_a = snapshot.containers.as_ref().expect("containers")[0].node_id == NODE_A;
        let one_node = snapshot
            .nodes
            .as_ref()
            .is_some_and(|nodes| nodes.len() == 1);
        assert!(
            manager == has_kind(&snapshot, &InventoryKind::Node)
                && manager == one_node
                && manager == stamped_a,
            "a build mixed identities: {snapshot:?}"
        );
    }
}

/// Go: `TestNothingIsSentWhileTheProbeIsUnavailable`
#[tokio::test]
async fn nothing_is_sent_while_the_probe_is_unavailable() {
    let (collector, engine, _) = identity_collector(FakeDocker::default()).await;
    engine.fail();
    recheck(&collector).await;
    let (outbound, sent) = Outbound::recording(None);
    let cx = CallContext::new();
    assert_eq!(
        collector.collect_and_send(&cx, &outbound).await,
        Err(CollectError::Unavailable)
    );
    assert_eq!(
        collector.send_container_update(&cx, &outbound).await,
        Err(CollectError::Unavailable),
        "containers"
    );
    assert_eq!(
        collector.send_service_update(&cx, &outbound).await,
        Err(CollectError::Unavailable),
        "services"
    );
    assert_eq!(
        collector.send_task_update(&cx, &outbound).await,
        Err(CollectError::Unavailable),
        "tasks"
    );
    assert!(sent.lock().expect("lock").is_empty());
}

/// Go: `TestIdentityUnderConcurrentCollections`: event handling and resyncs on one collector
/// while the probe's answer changes, on a multi-threaded runtime.
#[tokio::test(flavor = "multi_thread", worker_threads = 4)]
async fn identity_under_concurrent_collections() {
    let (collector, engine, _) = identity_collector(FakeDocker::default()).await;
    let (outbound, _) = Outbound::recording(None);
    let workers: Vec<_> = (0..4_usize)
        .map(|worker| {
            let (collector, engine, outbound) =
                (collector.clone(), Arc::clone(&engine), outbound.clone());
            tokio::spawn(async move {
                let cx = CallContext::new();
                let event = container_start("");
                for iteration in 0..20_usize {
                    match (worker + iteration) % 3 {
                        0 => collector.handle_event(&cx, &event, &outbound).await,
                        1 => {
                            let _ = collector.send_snapshot(&cx, &outbound).await;
                        }
                        _ => {
                            if iteration.is_multiple_of(2) {
                                engine.role(NODE_B, "worker");
                            } else {
                                engine.role(NODE_A, "manager");
                            }
                            recheck(&collector).await;
                        }
                    }
                }
            })
        })
        .collect();
    for worker in workers {
        worker.await.expect("worker");
    }
}

/// Go: `TestNetworkRemovalIsReportedAsAList`
#[tokio::test]
async fn network_removal_is_reported_as_a_list() {
    for action in ["destroy", "remove"] {
        let (collector, _, _) = identity_collector(FakeDocker {
            networks: vec![NetworkInfo {
                network_id: "net-still-here".to_owned(),
                scope: "local".to_owned(),
                ..NetworkInfo::default()
            }],
            ..FakeDocker::default()
        })
        .await;
        let (outbound, sent) = Outbound::recording(None);
        let event = Event {
            event_type: "network".to_owned(),
            action: action.to_owned(),
            actor_id: "net-overlay".to_owned(),
            ..Event::default()
        };
        collector
            .handle_event(&CallContext::new(), &event, &outbound)
            .await;
        let deltas = sent
            .lock()
            .expect("lock")
            .iter()
            .filter(|message| matches!(message, Message::InventoryDelta(_)))
            .count();
        assert_eq!(deltas, 0, "{action}: deltas");
        let snapshots = snapshots(&sent);
        assert_eq!(snapshots.len(), 1, "{action}: want one network list");
        assert_eq!(
            snapshots[0].kinds.as_deref(),
            Some(&[InventoryKind::Network][..])
        );
        let networks = snapshots[0].networks.as_ref().expect("networks");
        assert_eq!(networks.len(), 1);
        assert_eq!(networks[0].network_id, "net-still-here");
    }
}

/// Go: `TestNetworkListLeadership`
#[tokio::test]
async fn network_list_leadership() {
    fn nodes(status: &str) -> Vec<NodeInfo> {
        vec![NodeInfo {
            node_id: NODE_A.to_owned(),
            manager_status: status.to_owned(),
            ..NodeInfo::default()
        }]
    }
    fn answers(first: &'static str, second: &'static str, fail_on: usize) -> NodeListAnswer {
        Box::new(move |call| {
            if call == fail_on {
                return Err("node list failed".to_owned());
            }
            Ok(nodes(if call == 1 { first } else { second }))
        })
    }
    let cases = [
        (
            "leader throughout",
            "manager",
            answers("leader", "leader", 0),
            true,
            2,
        ),
        (
            "lost leadership during the list",
            "manager",
            answers("leader", "reachable", 0),
            false,
            2,
        ),
        (
            "won leadership during the list",
            "manager",
            answers("reachable", "leader", 0),
            false,
            1,
        ),
        (
            "node list failed before",
            "manager",
            answers("leader", "leader", 1),
            false,
            1,
        ),
        (
            "node list failed after",
            "manager",
            answers("leader", "leader", 2),
            false,
            2,
        ),
        ("worker", "worker", answers("leader", "leader", 0), false, 0),
    ];
    for (name, role, node_list, want_leader, want_calls) in cases {
        let (collector, engine, docker) = identity_collector(FakeDocker {
            node_list: Some(node_list),
            ..FakeDocker::default()
        })
        .await;
        engine.role(NODE_A, role);
        recheck(&collector).await;
        let (outbound, sent) = Outbound::recording(None);
        collector
            .send_network_update(&CallContext::new(), &outbound)
            .await
            .expect("send network update");
        let snapshots = snapshots(&sent);
        assert_eq!(snapshots.len(), 1, "{name}");
        assert_eq!(snapshots[0].is_leader, want_leader, "{name}");
        assert_eq!(
            docker.node_list_calls.load(Ordering::SeqCst),
            want_calls,
            "{name}: node list calls"
        );
    }
}

/// Go: `TestHandleEvent_ExecActionsSendNothing`: no message and no engine call.
#[tokio::test]
async fn handle_event_exec_actions_send_nothing() {
    let (collector, _, docker) = identity_collector(FakeDocker::default()).await;
    let (outbound, sent) = Outbound::recording(None);
    for action in [
        "exec_create: /bin/sh -c healthcheck",
        "exec_start: /bin/sh -c healthcheck",
        "exec_die",
        "exec_detach",
    ] {
        let event = Event {
            action: action.to_owned(),
            ..container_start("cnt-1")
        };
        collector
            .handle_event(&CallContext::new(), &event, &outbound)
            .await;
    }
    assert!(sent.lock().expect("lock").is_empty());
    assert!(docker.call_log().is_empty(), "{:?}", docker.call_log());
    assert_eq!(docker.node_list_calls.load(Ordering::SeqCst), 0);
}

/// Go: `TestTriggerRefresh_NonBlocking`: a second request while one is pending is absorbed, and
/// one is accepted again once the pending one is taken.
#[tokio::test(start_paused = true)]
async fn trigger_refresh_non_blocking() {
    let (collector, _, _) = identity_collector(FakeDocker::default()).await;
    let pending = || async {
        tokio::time::timeout(
            Duration::from_millis(1),
            collector.shared.refresh.notified(),
        )
        .await
        .is_ok()
    };
    collector.trigger_refresh();
    collector.trigger_refresh();
    assert!(pending().await, "the first request is pending");
    assert!(!pending().await, "the second was absorbed by the first");
    collector.trigger_refresh();
    assert!(
        pending().await,
        "a request after the drain is pending again"
    );
}

fn forbidden_fields(json: &serde_json::Value) -> Vec<&'static str> {
    ["value", "data", "spec"]
        .into_iter()
        .filter(|field| json.get(field).is_some())
        .collect()
}

/// Go: `TestInventorySnapshot_SecretNoValue`
#[test]
fn inventory_snapshot_secret_no_value() {
    let record = SecretRecord {
        secret_id: "sec-1".to_owned(),
        name: "db-pass".to_owned(),
        ..SecretRecord::default()
    };
    let json = serde_json::to_value(&record).expect("marshal");
    assert_eq!(forbidden_fields(&json), Vec::<&str>::new());
}

/// Go: `TestInventorySnapshot_ConfigNoValue`
#[test]
fn inventory_snapshot_config_no_value() {
    let record = ConfigRecord {
        config_id: "cfg-1".to_owned(),
        name: "app.conf".to_owned(),
        ..ConfigRecord::default()
    };
    let json = serde_json::to_value(&record).expect("marshal");
    assert_eq!(forbidden_fields(&json), Vec::<&str>::new());
}

/// Go: `TestContainerInfoToRecord_CarriesTheRunState`
#[test]
fn container_info_to_record_carries_the_run_state() {
    let info = ContainerInfo {
        container_id: "c-oom".to_owned(),
        status: "exited".to_owned(),
        state_known: true,
        started_at: "2026-01-02T03:04:05Z".to_owned(),
        finished_at: "2026-01-02T04:00:00Z".to_owned(),
        exit_code: Some(137),
        oom_killed: Some(true),
        error: Some("no space left on device".to_owned()),
        ..ContainerInfo::default()
    };
    let record = records::container(info.clone(), NODE_A);
    assert_eq!(
        (record.started_at, record.finished_at),
        (info.started_at, info.finished_at)
    );
    assert_eq!(record.exit_code, Some(137));
    assert_eq!(record.oom_killed, Some(true));
    assert_eq!(record.error.as_deref(), Some("no space left on device"));
    let unread = records::container(
        ContainerInfo {
            container_id: "c-gone".to_owned(),
            ..ContainerInfo::default()
        },
        NODE_A,
    );
    assert_eq!(
        (unread.exit_code, unread.oom_killed, unread.error),
        (None, None, None)
    );
}
