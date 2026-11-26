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

//! Go: `client_hello_test.go`, `client_capability_test.go`, `client_declarations_test.go`,
//! `client_telemetry_test.go` and `client_ping_test.go`'s cadence tests.

use std::sync::atomic::{AtomicUsize, Ordering};
use std::sync::{Arc, Mutex};
use std::time::Duration;

use futures_util::future::BoxFuture;
use jiff::{SignedDuration, Timestamp};
use runhold_docker::{CallContext, EngineInfo};
use runhold_protocol::go_json::GoTime;
use runhold_protocol::wire::{
    COMPOSE_CAPABILITY_VERSION, COMPOSE_PROJECTS_SNAPSHOT_VERSION, ComposeCapability,
    ComposeProjectsSnapshot, DiskTelemetry, HeartbeatPayload, HelloPayload, Message,
};

use super::{
    Beat, COMPOSE_DECLARATIONS_INTERVAL, COMPOSE_DECLARATIONS_RETRY_INTERVAL,
    DEFAULT_HEARTBEAT_INTERVAL, DiskSampler, Telemetry, capability_budget, heartbeat_every,
};
use crate::health::{EngineInfoSource, Probe};
use crate::link::compose::ComposeReporter;
use crate::outbound::Outbound;

/// An engine whose answer a test swaps between probe cycles.
struct Engine(Mutex<Result<EngineInfo, String>>);

impl Engine {
    fn new(info: EngineInfo) -> Arc<Self> {
        Arc::new(Self(Mutex::new(Ok(info))))
    }

    fn set(&self, answer: Result<EngineInfo, String>) {
        *self.0.lock().expect("lock") = answer;
    }
}

impl EngineInfoSource for Engine {
    fn info<'call>(
        &'call self,
        _cx: &'call CallContext,
    ) -> BoxFuture<'call, Result<EngineInfo, String>> {
        let answer = self.0.lock().expect("lock").clone();
        Box::pin(async move { answer })
    }
}

fn host() -> EngineInfo {
    EngineInfo {
        hostname: "host".to_owned(),
        engine_version: "27.0.0".to_owned(),
        ..EngineInfo::default()
    }
}

fn now() -> Timestamp {
    "2026-09-21T12:00:00Z".parse().expect("time")
}

/// A beat over an engine answering `host()`, on a fake clock at `now()`.
fn beat() -> (Beat, Arc<clock::FakeClock>) {
    beat_on(Engine::new(host()))
}

/// A beat over `engine`, its probe not yet checked, on a fake clock at `now()`.
fn beat_on(engine: Arc<Engine>) -> (Beat, Arc<clock::FakeClock>) {
    let clock = Arc::new(clock::FakeClock::new(now()));
    let probe = Probe::new(engine);
    let beat = Beat::new(
        probe,
        HelloPayload::default(),
        Arc::clone(&clock) as Arc<dyn clock::Clock>,
    );
    (beat, clock)
}

fn cancelled() -> CallContext {
    let cx = CallContext::new();
    cx.cancel();
    cx
}

fn heartbeats(sent: &Mutex<Vec<Message>>) -> Vec<HeartbeatPayload> {
    sent.lock()
        .expect("lock")
        .iter()
        .filter_map(|message| {
            if let Message::Heartbeat(beat) = message {
                Some(beat.clone())
            } else {
                None
            }
        })
        .collect()
}

fn declared(sent: &Mutex<Vec<Message>>) -> Vec<ComposeProjectsSnapshot> {
    sent.lock()
        .expect("lock")
        .iter()
        .filter_map(|message| {
            if let Message::ComposeProjectsSnapshot(snapshot) = message {
                Some(snapshot.clone())
            } else {
                None
            }
        })
        .collect()
}

/// Go: `TestCurrentHello_UsesCurrentProbeSnapshot`
#[tokio::test]
async fn current_hello_uses_current_probe_snapshot() {
    let engine = Engine::new(EngineInfo {
        hostname: "host-a".to_owned(),
        os: "linux".to_owned(),
        arch: "amd64".to_owned(),
        engine_version: "27.0.0".to_owned(),
        swarm_role: "worker".to_owned(),
        swarm_node_id: "node-old".to_owned(),
        ..EngineInfo::default()
    });
    let probe = Probe::new(Arc::clone(&engine) as Arc<dyn EngineInfoSource>);
    let beat = Beat::new(
        probe.clone(),
        HelloPayload {
            hostname: "host-a".to_owned(),
            ..HelloPayload::default()
        },
        Arc::new(clock::FakeClock::new(now())),
    );
    let cx = CallContext::new();
    // An unavailable-to-available transition: the callback seeds the cache.
    probe.recheck(&cx).await;
    assert_eq!(beat.hello.hello().self_node_id, "node-old");
    // The Swarm identity changes with Docker reachable throughout: no transition, so the cache
    // deliberately stays stale.
    engine.set(Ok(EngineInfo {
        hostname: "host-a".to_owned(),
        os: "linux".to_owned(),
        arch: "amd64".to_owned(),
        engine_version: "27.0.0".to_owned(),
        swarm_role: "manager".to_owned(),
        swarm_node_id: "node-new".to_owned(),
        ..EngineInfo::default()
    }));
    probe.recheck(&cx).await;
    assert_eq!(beat.hello.hello().self_node_id, "node-old", "precondition");
    let hello = beat.current_hello();
    assert_eq!(hello.self_node_id, "node-new");
    assert_eq!(hello.swarm_role, "manager");
    assert!(hello.docker_available);
    // Unreachable clears the node ID: "unknown" is never "confirmed non-Swarm".
    engine.set(Err(
        "dial unix /var/run/docker.sock: connection refused".to_owned()
    ));
    probe.recheck(&cx).await;
    let hello = beat.current_hello();
    assert_eq!(hello.self_node_id, "");
    assert!(!hello.docker_available);
}

/// Go: `TestHeartbeatEvery_UsesTheConfiguredIntervalAndFallsBackToTheDefault`
#[test]
fn heartbeat_every_uses_the_configured_interval_and_falls_back_to_the_default() {
    assert_eq!(
        heartbeat_every(Duration::from_secs(7)),
        Duration::from_secs(7)
    );
    assert_eq!(heartbeat_every(Duration::ZERO), DEFAULT_HEARTBEAT_INTERVAL);
}

/// Go: `TestCapabilityBudget_NeverDisplacesTheNextHeartbeat`
#[test]
fn capability_budget_never_displaces_the_next_heartbeat() {
    for (interval, want) in [
        (Duration::from_secs(5), Duration::from_millis(2500)),
        (Duration::from_secs(15), Duration::from_millis(7500)),
        (Duration::from_secs(30), Duration::from_secs(10)),
        (Duration::from_mins(10), Duration::from_secs(10)),
    ] {
        let found = capability_budget(interval);
        assert_eq!(found, want, "{interval:?}");
        assert!(
            found < interval,
            "{interval:?}: displaces the next heartbeat"
        );
    }
}

/// A reporter answering with a fixed capability and set, recording the capability's deadline.
struct Reporter {
    capability: Option<ComposeCapability>,
    complete: bool,
    remaining: Mutex<Option<Duration>>,
}

impl Reporter {
    fn new(capability: Option<ComposeCapability>, complete: bool) -> Arc<Self> {
        Arc::new(Self {
            capability,
            complete,
            remaining: Mutex::new(None),
        })
    }
}

impl ComposeReporter for Reporter {
    fn capability<'call>(
        &'call self,
        cx: &'call CallContext,
    ) -> BoxFuture<'call, Option<ComposeCapability>> {
        *self.remaining.lock().expect("lock") = Some(cx.remaining());
        let answer = self.capability.clone();
        Box::pin(async move { answer })
    }

    fn declarations<'call>(
        &'call self,
        _cx: &'call CallContext,
        generation: i64,
    ) -> BoxFuture<'call, Option<ComposeProjectsSnapshot>> {
        let complete = self.complete;
        Box::pin(async move {
            Some(ComposeProjectsSnapshot {
                version: COMPOSE_PROJECTS_SNAPSHOT_VERSION,
                generation,
                complete,
                ..ComposeProjectsSnapshot::default()
            })
        })
    }
}

/// Go: `TestHeartbeatLoop_ReportsCapabilityImmediatelyOnConnect`
#[tokio::test]
async fn heartbeat_loop_reports_capability_immediately_on_connect() {
    let (mut beat, _) = beat();
    beat.compose = Some(Reporter::new(
        Some(ComposeCapability {
            version: COMPOSE_CAPABILITY_VERSION,
            cli_version: "2.40.0".to_owned(),
            capability_complete: true,
            ..ComposeCapability::default()
        }),
        true,
    ));
    let (outbound, sent) = Outbound::recording(None);
    // Cancelled before the loop starts: whatever it sends, it sent before waiting for a tick.
    beat.heartbeat_loop(&cancelled(), &outbound).await;
    let beats = heartbeats(&sent);
    assert_eq!(beats.len(), 1, "exactly the immediate one");
    assert_eq!(
        beats[0]
            .report
            .compose
            .as_ref()
            .map(|compose| compose.cli_version.as_str()),
        Some("2.40.0")
    );
}

/// The first heartbeat can go out before the probe's first check, with no Docker error; a first
/// check that fails re-sends the hello and a heartbeat at once, carrying the error, rather than
/// leaving the controller without it until the next tick.
#[tokio::test(start_paused = true)]
async fn heartbeat_loop_a_first_failed_check_resends_the_error_at_once() {
    let engine = Engine::new(host());
    engine.set(Err("connection refused".to_owned()));
    let (beat, _) = beat_on(Arc::clone(&engine));
    let beat = Arc::new(beat);
    let (outbound, sent) = Outbound::recording(None);
    let cx = CallContext::new();
    let looping = {
        let (beat, cx) = (Arc::clone(&beat), cx.clone());
        tokio::spawn(async move { beat.heartbeat_loop(&cx, &outbound).await })
    };
    settle().await;
    let before = heartbeats(&sent);
    assert_eq!(before.len(), 1, "the immediate heartbeat");
    assert_eq!(
        before[0].docker_error, "",
        "sent before the probe's first check"
    );

    beat.probe.recheck(&CallContext::new()).await;
    settle().await;
    cx.cancel();
    looping.await.expect("the loop");

    let hellos: Vec<HelloPayload> = sent
        .lock()
        .expect("lock")
        .iter()
        .filter_map(|message| {
            if let Message::Hello(hello) = message {
                Some(hello.clone())
            } else {
                None
            }
        })
        .collect();
    assert_eq!(hellos.len(), 1, "the hello re-sent on the first check");
    assert!(!hellos[0].docker_available);
    assert_eq!(hellos[0].docker_error, "connection refused");
    let after = heartbeats(&sent);
    assert_eq!(after.len(), 2, "the re-sent heartbeat, with no tick");
    assert_eq!(after[1].docker_error, "connection refused");
}

/// Go: `TestHeartbeatLoop_ASlowReporterDoesNotStopTheHeartbeat`
#[tokio::test]
async fn heartbeat_loop_a_slow_reporter_does_not_stop_the_heartbeat() {
    let (mut beat, _) = beat();
    let reporter = Reporter::new(None, true);
    beat.compose = Some(Arc::clone(&reporter) as Arc<dyn ComposeReporter>);
    let (outbound, sent) = Outbound::recording(None);
    // Not cancelled, so the deadline the reporter sees is its own budget's.
    let cx = CallContext::new();
    let looping = beat.heartbeat_loop(&cx, &outbound);
    tokio::pin!(looping);
    tokio::select! {
        () = &mut looping => panic!("the loop ended"),
        () = tokio::time::sleep(Duration::from_millis(50)) => {}
    }
    let beats = heartbeats(&sent);
    assert_eq!(beats.len(), 1, "the heartbeat goes out regardless");
    assert_eq!(beats[0].report.compose, None);
    // Its own deadline rather than the session's: a hung probe delays one report.
    let remaining = reporter.remaining.lock().expect("lock").expect("asked");
    assert!(
        remaining > Duration::ZERO && remaining <= Duration::from_secs(10),
        "{remaining:?}"
    );
    assert!(remaining < DEFAULT_HEARTBEAT_INTERVAL);
}

/// Go: `TestDeclarationsLoop_PublishesImmediatelyOnConnect`
#[tokio::test]
async fn declarations_loop_publishes_immediately_on_connect() {
    let (mut beat, _) = beat();
    beat.compose = Some(Reporter::new(None, true));
    let (outbound, sent) = Outbound::recording(None);
    beat.declarations_loop(&cancelled(), &outbound).await;
    let snapshots = declared(&sent);
    assert_eq!(snapshots.len(), 1, "exactly the immediate one");
    assert_eq!(snapshots[0].generation, 1, "the session's first");
}

/// Go: `TestDeclarationsLoop_RetriesSoonerWhileCoverageIsUnknown`, and the retry itself: an
/// incomplete set is published again after 60 s, not 5 min.
#[tokio::test(start_paused = true)]
async fn declarations_loop_retries_sooner_while_coverage_is_unknown() {
    assert!(COMPOSE_DECLARATIONS_RETRY_INTERVAL < COMPOSE_DECLARATIONS_INTERVAL);
    let (mut beat, _) = beat();
    beat.compose = Some(Reporter::new(None, false));
    let (outbound, sent) = Outbound::recording(None);
    beat.declarations_loop(&cancelled(), &outbound).await;
    let snapshots = declared(&sent);
    assert!(
        snapshots.len() == 1 && !snapshots[0].complete,
        "{snapshots:?}"
    );
    let cx = CallContext::new();
    let (outbound, sent) = Outbound::recording(None);
    let looping = beat.declarations_loop(&cx, &outbound);
    tokio::pin!(looping);
    let past_retry = COMPOSE_DECLARATIONS_RETRY_INTERVAL + Duration::from_millis(1);
    tokio::select! {
        () = &mut looping => panic!("the loop ended"),
        () = tokio::time::sleep(past_retry) => {}
    }
    let generations: Vec<i64> = declared(&sent).iter().map(|set| set.generation).collect();
    assert_eq!(generations, [1, 2]);
}

/// Go: `TestDeclarationsLoop_StopsWhenTheSessionIsGoing`: a failed send waits like an incomplete
/// set, and the loop ends with the session.
#[tokio::test(start_paused = true)]
async fn declarations_loop_stops_when_the_session_is_going() {
    let (mut beat, _) = beat();
    beat.compose = Some(Reporter::new(None, true));
    let (outbound, _) = Outbound::recording(Some(1));
    let cx = CallContext::new().with_timeout(Duration::from_millis(200));
    tokio::time::timeout(
        Duration::from_secs(2),
        beat.declarations_loop(&cx, &outbound),
    )
    .await
    .expect("the loop stops with the session");
}

/// Go: `TestDeclarationsLoop_PublishesNothingWithoutAProducer`
#[tokio::test]
async fn declarations_loop_publishes_nothing_without_a_producer() {
    let (beat, _) = beat();
    let (outbound, sent) = Outbound::recording(None);
    beat.declarations_loop(&cancelled(), &outbound).await;
    assert!(sent.lock().expect("lock").is_empty());
}

/// Answers each sample from a list, the last repeating, counting the calls.
struct Sampler {
    answers: Vec<Option<DiskTelemetry>>,
    calls: AtomicUsize,
}

impl Sampler {
    fn new(answers: Vec<Option<DiskTelemetry>>) -> Arc<Self> {
        Arc::new(Self {
            answers,
            calls: AtomicUsize::new(0),
        })
    }

    fn calls(&self) -> usize {
        self.calls.load(Ordering::SeqCst)
    }
}

impl DiskSampler for Sampler {
    fn sample<'call>(
        &'call self,
        _cx: &'call CallContext,
    ) -> BoxFuture<'call, Option<DiskTelemetry>> {
        let call = self.calls.fetch_add(1, Ordering::SeqCst);
        let answer = self.answers[call.min(self.answers.len() - 1)].clone();
        Box::pin(async move { answer })
    }
}

/// A telemetry beat whose probe has not checked yet.
fn telemetry_beat(sampler: &Arc<Sampler>, interval: Duration) -> (Beat, Arc<clock::FakeClock>) {
    telemetry_beat_on(Engine::new(host()), sampler, interval)
}

fn telemetry_beat_on(
    engine: Arc<Engine>,
    sampler: &Arc<Sampler>,
    interval: Duration,
) -> (Beat, Arc<clock::FakeClock>) {
    let (mut beat, clock) = beat_on(engine);
    beat.telemetry = Some(Telemetry {
        sampler: Arc::clone(sampler) as Arc<dyn DiskSampler>,
        interval,
    });
    (beat, clock)
}

/// A telemetry beat whose probe has already checked, so the first sample does not wait.
async fn checked_telemetry_beat(
    sampler: &Arc<Sampler>,
    interval: Duration,
) -> (Beat, Arc<clock::FakeClock>) {
    let (beat, clock) = telemetry_beat(sampler, interval);
    beat.probe.recheck(&CallContext::new()).await;
    (beat, clock)
}

fn reading(collected_at: Timestamp) -> DiskTelemetry {
    DiskTelemetry {
        available: true,
        docker_root_dir: "/var/lib/docker".to_owned(),
        total_bytes: 500,
        used_bytes: 420,
        collected_at: GoTime::utc(collected_at),
        ..DiskTelemetry::default()
    }
}

/// Go: `TestHeartbeat_CarriesNothingUntilSomethingIsSampled`
#[tokio::test]
async fn heartbeat_carries_nothing_until_something_is_sampled() {
    let sampler = Sampler::new(vec![Some(reading(now()))]);
    let (beat, _) = telemetry_beat(&sampler, Duration::from_mins(1));
    let (outbound, sent) = Outbound::recording(None);
    beat.send_heartbeat(&CallContext::new(), &outbound)
        .await
        .expect("send heartbeat");
    let beats = heartbeats(&sent);
    assert_eq!(beats.len(), 1);
    assert_eq!(beats[0].report.disk, None);
}

/// Go: `TestTelemetryLoop_SamplesImmediatelyAndTheHeartbeatCarriesIt`
#[tokio::test]
async fn telemetry_loop_samples_immediately_and_the_heartbeat_carries_it() {
    let sampler = Sampler::new(vec![Some(reading(now()))]);
    let (beat, _) = checked_telemetry_beat(&sampler, Duration::from_hours(1)).await;
    beat.telemetry_loop(&cancelled()).await;
    let (outbound, sent) = Outbound::recording(None);
    beat.send_heartbeat(&CallContext::new(), &outbound)
        .await
        .expect("send heartbeat");
    let disk = heartbeats(&sent)[0].report.disk.clone().expect("a reading");
    assert_eq!(
        (disk.used_bytes, disk.docker_root_dir.as_str()),
        (420, "/var/lib/docker")
    );
}

/// Go: `TestTelemetryLoop_AReconnectDoesNotResample`
#[tokio::test]
async fn telemetry_loop_a_reconnect_does_not_resample() {
    let sampler = Sampler::new(vec![Some(reading(now()))]);
    let (beat, _) = checked_telemetry_beat(&sampler, Duration::from_hours(1)).await;
    beat.telemetry_loop(&cancelled()).await;
    beat.telemetry_loop(&cancelled()).await;
    assert_eq!(sampler.calls(), 1, "only the first connect's");
}

/// Go: `TestTelemetryLoop_AStaleHeldSampleIsRefreshedOnConnect`
#[tokio::test]
async fn telemetry_loop_a_stale_held_sample_is_refreshed_on_connect() {
    // Already older than the interval when it is stored.
    let stale = now()
        .checked_sub(SignedDuration::from_hours(1))
        .expect("in range");
    let sampler = Sampler::new(vec![Some(reading(stale))]);
    let (beat, _) = checked_telemetry_beat(&sampler, Duration::from_mins(1)).await;
    beat.telemetry_loop(&cancelled()).await;
    beat.telemetry_loop(&cancelled()).await;
    assert_eq!(sampler.calls(), 2);
}

/// The held sample's age is read from the injected clock against its own stamp.
#[tokio::test]
async fn telemetry_loop_resamples_once_the_held_sample_ages_past_the_interval() {
    let sampler = Sampler::new(vec![Some(reading(now()))]);
    let (beat, clock) = checked_telemetry_beat(&sampler, Duration::from_mins(1)).await;
    beat.telemetry_loop(&cancelled()).await;
    clock.advance(SignedDuration::from_secs(59));
    beat.telemetry_loop(&cancelled()).await;
    assert_eq!(sampler.calls(), 1, "younger than the interval");
    clock.advance(SignedDuration::from_secs(1));
    beat.telemetry_loop(&cancelled()).await;
    assert_eq!(sampler.calls(), 2, "as old as the interval");
}

/// Go: `TestSampleDisk_AFailedSampleKeepsThePreviousReading`
#[tokio::test]
async fn sample_disk_a_failed_sample_keeps_the_previous_reading() {
    let sampler = Sampler::new(vec![Some(reading(now())), None]);
    let (beat, _) = telemetry_beat(&sampler, Duration::from_hours(1));
    let cx = CallContext::new();
    beat.sample_disk(&cx, &*sampler).await;
    beat.sample_disk(&cx, &*sampler).await;
    assert_eq!(
        beat.disk().as_ref().map(|kept| kept.used_bytes),
        Some(420),
        "the last reading that succeeded"
    );
}

/// Go: `TestTelemetryLoop_SamplesNothingWhenDisabled`
#[tokio::test]
async fn telemetry_loop_samples_nothing_when_disabled() {
    let sampler = Sampler::new(vec![Some(reading(now()))]);
    let (beat, _) = telemetry_beat(&sampler, Duration::ZERO);
    // Not cancelled: a loop that ignored the setting would tick until the timeout.
    let cx = CallContext::new().with_timeout(Duration::from_secs(1));
    tokio::time::timeout(Duration::from_secs(2), beat.telemetry_loop(&cx))
        .await
        .expect("the loop returns at once");
    assert_eq!(sampler.calls(), 0);
    assert_eq!(*beat.disk(), None);
}

/// Runs the telemetry loop beside the test until `cx` ends.
fn spawn_telemetry(beat: &Arc<Beat>, cx: &CallContext) -> tokio::task::JoinHandle<()> {
    let (beat, cx) = (Arc::clone(beat), cx.clone());
    tokio::spawn(async move { beat.telemetry_loop(&cx).await })
}

/// Lets the spawned loop run what is ready without moving the paused clock.
async fn settle() {
    for _ in 0..10 {
        tokio::task::yield_now().await;
    }
}

/// Difference 38: the first sample waits for the probe's first check, and is taken at that
/// check rather than one interval later.
#[tokio::test(start_paused = true)]
async fn telemetry_loop_first_sample_follows_the_probe_s_first_check() {
    let sampler = Sampler::new(vec![Some(reading(now()))]);
    let (beat, _) = telemetry_beat(&sampler, Duration::from_mins(10));
    let beat = Arc::new(beat);
    let cx = CallContext::new();
    let start = tokio::time::Instant::now();
    let looping = spawn_telemetry(&beat, &cx);
    tokio::time::sleep(Duration::from_millis(999)).await;
    settle().await;
    assert_eq!(sampler.calls(), 0, "nothing before the probe has checked");
    tokio::time::sleep(Duration::from_millis(1)).await;
    beat.probe.recheck(&CallContext::new()).await;
    settle().await;
    assert_eq!(sampler.calls(), 1, "sampled at the check");
    assert_eq!(start.elapsed(), Duration::from_secs(1));
    assert!(beat.disk().is_some(), "the next heartbeat carries it");
    cx.cancel();
    looping.await.expect("the loop ends");
}

/// A probe that never checks: the wait is bounded by one interval, and the sample taken at the
/// bound is the only one there, the next following one interval later.
#[tokio::test(start_paused = true)]
async fn telemetry_loop_a_probe_that_never_checks_samples_once_per_interval() {
    let interval = Duration::from_mins(10);
    let sampler = Sampler::new(vec![None]);
    let (beat, _) = telemetry_beat(&sampler, interval);
    let beat = Arc::new(beat);
    let cx = CallContext::new();
    let looping = spawn_telemetry(&beat, &cx);
    let just_before = interval.saturating_sub(Duration::from_millis(1));
    tokio::time::sleep(just_before).await;
    settle().await;
    assert_eq!(sampler.calls(), 0, "before the bound");
    tokio::time::sleep(Duration::from_millis(1)).await;
    settle().await;
    assert_eq!(sampler.calls(), 1, "one attempt at the bound, not two");
    tokio::time::sleep(just_before).await;
    settle().await;
    assert_eq!(sampler.calls(), 1, "before the next interval");
    tokio::time::sleep(Duration::from_millis(1)).await;
    settle().await;
    assert_eq!(sampler.calls(), 2, "at twice the interval");
    cx.cancel();
    looping.await.expect("the loop ends");
}

/// Docker down at the first check: that check still ends the wait, the sample is no reading,
/// and the next attempt follows one interval later.
#[tokio::test(start_paused = true)]
async fn telemetry_loop_docker_down_at_the_first_check_samples_nothing_then_ticks() {
    let interval = Duration::from_mins(10);
    let engine = Engine::new(host());
    engine.set(Err("connection refused".to_owned()));
    let sampler = Sampler::new(vec![None]);
    let (beat, _) = telemetry_beat_on(engine, &sampler, interval);
    let beat = Arc::new(beat);
    let cx = CallContext::new();
    let looping = spawn_telemetry(&beat, &cx);
    tokio::time::sleep(Duration::from_secs(1)).await;
    beat.probe.recheck(&CallContext::new()).await;
    settle().await;
    assert_eq!(sampler.calls(), 1, "the failed check ends the wait");
    assert_eq!(*beat.disk(), None);
    tokio::time::sleep(interval.saturating_sub(Duration::from_millis(1))).await;
    settle().await;
    assert_eq!(sampler.calls(), 1);
    tokio::time::sleep(Duration::from_millis(1)).await;
    settle().await;
    assert_eq!(sampler.calls(), 2, "the next tick");
    cx.cancel();
    looping.await.expect("the loop ends");
}

/// The session ending during the wait ends the loop at once, with no sample.
#[tokio::test(start_paused = true)]
async fn telemetry_loop_cancelled_during_the_wait_returns_at_once() {
    let sampler = Sampler::new(vec![Some(reading(now()))]);
    let (beat, _) = telemetry_beat(&sampler, Duration::from_mins(10));
    beat.telemetry_loop(&cancelled()).await;
    assert_eq!(sampler.calls(), 0, "already ended");
    let beat = Arc::new(beat);
    let cx = CallContext::new();
    let looping = spawn_telemetry(&beat, &cx);
    tokio::time::sleep(Duration::from_secs(1)).await;
    let cancelled_at = tokio::time::Instant::now();
    cx.cancel();
    looping.await.expect("the loop ends");
    assert_eq!(cancelled_at.elapsed(), Duration::ZERO, "at once");
    assert_eq!(sampler.calls(), 0);
    assert_eq!(*beat.disk(), None);
}

/// A reconnect holding a fresh sample takes none: it neither waits for the probe nor samples
/// when the probe then checks.
#[tokio::test(start_paused = true)]
async fn telemetry_loop_a_fresh_held_sample_neither_waits_nor_samples() {
    let sampler = Sampler::new(vec![Some(reading(now()))]);
    let (beat, _) = telemetry_beat(&sampler, Duration::from_mins(10));
    *beat.disk() = Some(reading(now()));
    let beat = Arc::new(beat);
    let cx = CallContext::new();
    let looping = spawn_telemetry(&beat, &cx);
    tokio::time::sleep(Duration::from_secs(1)).await;
    beat.probe.recheck(&CallContext::new()).await;
    settle().await;
    assert_eq!(sampler.calls(), 0);
    cx.cancel();
    looping.await.expect("the loop ends");
}

/// A reconnect holding a stale sample waits for the probe's check, then samples.
#[tokio::test(start_paused = true)]
async fn telemetry_loop_a_stale_held_sample_waits_for_the_check() {
    let stale = now()
        .checked_sub(SignedDuration::from_hours(1))
        .expect("in range");
    let sampler = Sampler::new(vec![Some(reading(now()))]);
    let (beat, _) = telemetry_beat(&sampler, Duration::from_mins(10));
    *beat.disk() = Some(reading(stale));
    let beat = Arc::new(beat);
    let cx = CallContext::new();
    let looping = spawn_telemetry(&beat, &cx);
    tokio::time::sleep(Duration::from_millis(999)).await;
    settle().await;
    assert_eq!(sampler.calls(), 0, "waiting for the check");
    tokio::time::sleep(Duration::from_millis(1)).await;
    beat.probe.recheck(&CallContext::new()).await;
    settle().await;
    assert_eq!(sampler.calls(), 1);
    cx.cancel();
    looping.await.expect("the loop ends");
}
