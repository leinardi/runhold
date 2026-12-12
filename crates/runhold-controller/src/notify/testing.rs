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
 *
 */

//! The notifier's test doubles (`notify_test.go`, `release_notification_test.go`): channels and
//! recorders that keep what they are given, and the reports and configurations the tests send.

use std::collections::HashMap;
use std::sync::{Arc, Mutex, PoisonError};
use std::time::Duration;

use jiff::SignedDuration;
use runhold_protocol::go_json::GoTime;
use service_kit::tokio_util::sync::CancellationToken;
use tokio::time::Instant;

use super::{
    Channel, ChannelError, ChannelErrorClass, DispatchRecord, DispatchRecorder, EventName, Marking,
    Notification, Notifier, RecordError, Recording, ReleaseWatermarkRecorder, Sending, Severity,
};
use crate::audit::Trigger;
use crate::config::{Notifications, Route, RouteMatch};
use crate::eventbus::{Bus, Event, EventType};
use crate::maintenance::jobs::NotifyPolicy;
use crate::maintenance::model::JobType;
use crate::maintenance::report::{RunReport, RunSummary, TargetResult};

/// How long a test waits for an asynchronous delivery (`testWaitTimeout`).
pub(crate) const WAIT: Duration = Duration::from_secs(2);

/// The pause a negative assertion gives the consume loop: "nothing happened" has no positive
/// wait.
pub(crate) const SETTLE: Duration = Duration::from_millis(50);

fn lock<T>(mutex: &Mutex<T>) -> std::sync::MutexGuard<'_, T> {
    mutex.lock().unwrap_or_else(PoisonError::into_inner)
}

/// A channel keeping every notification it is sent, failing each with `error` when set
/// (`fakeChannel`, `namedChannel`).
#[derive(Debug, Default)]
pub(crate) struct FakeChannel {
    name: String,
    calls: Mutex<Vec<Notification>>,
    error: Mutex<Option<String>>,
}

impl FakeChannel {
    /// A channel called `name`.
    pub(crate) fn named(name: &str) -> Arc<Self> {
        Arc::new(Self {
            name: name.to_owned(),
            ..Self::default()
        })
    }

    /// A channel called `webhook`, as every test of `notify_test.go` registers it.
    pub(crate) fn webhook() -> Arc<Self> {
        Self::named("webhook")
    }

    /// Makes every later send fail with `text`, or succeed again for `None`.
    pub(crate) fn fail_with(&self, text: Option<&str>) {
        *lock(&self.error) = text.map(str::to_owned);
    }

    /// What it was sent.
    pub(crate) fn received(&self) -> Vec<Notification> {
        lock(&self.calls).clone()
    }

    /// Waits for its first notification (`waitForOneCall`).
    pub(crate) async fn first(&self) -> Notification {
        crate::hub::testing::wait_for(WAIT, "a call to the channel", || {
            !self.received().is_empty()
        })
        .await;
        self.received().remove(0)
    }
}

impl Channel for FakeChannel {
    fn name(&self) -> &str {
        &self.name
    }

    fn send<'a>(&'a self, _stop: &'a CancellationToken, note: &'a Notification) -> Sending<'a> {
        lock(&self.calls).push(note.clone());
        let error = lock(&self.error).clone();
        Box::pin(async move {
            error.map_or(Ok(()), |text| {
                Err(ChannelError::new(ChannelErrorClass::Other, text))
            })
        })
    }
}

/// A channel whose send ignores its stop and returns only once released (`blockingChannel`).
#[derive(Debug, Default)]
pub(crate) struct BlockingChannel {
    pub(crate) release: CancellationToken,
}

impl Channel for BlockingChannel {
    fn name(&self) -> &'static str {
        "webhook"
    }

    fn send<'a>(&'a self, _stop: &'a CancellationToken, _note: &'a Notification) -> Sending<'a> {
        Box::pin(async move {
            self.release.cancelled().await;
            Ok(())
        })
    }
}

/// A recorder keeping every record (`fakeRecorder`).
#[derive(Debug, Default)]
pub(crate) struct FakeRecorder {
    calls: Mutex<Vec<DispatchRecord>>,
}

impl FakeRecorder {
    pub(crate) fn received(&self) -> Vec<DispatchRecord> {
        lock(&self.calls).clone()
    }

    /// Waits for the first record (`waitForOneRecord`), up to `timeout`.
    pub(crate) async fn first_within(&self, timeout: Duration) -> DispatchRecord {
        crate::hub::testing::wait_for(timeout, "a dispatch record", || !self.received().is_empty())
            .await;
        self.received().remove(0)
    }

    pub(crate) async fn first(&self) -> DispatchRecord {
        self.first_within(WAIT).await
    }
}

impl DispatchRecorder for FakeRecorder {
    fn record<'a>(&'a self, record: &'a DispatchRecord) -> Recording<'a> {
        lock(&self.calls).push(record.clone());
        Box::pin(async { Ok(()) })
    }
}

/// One watermark advance (`markCall`).
#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct Mark {
    pub(crate) image_ref: String,
    pub(crate) kind: String,
    pub(crate) version: String,
}

/// A watermark store keeping every advance, failing each when `fail` is set (`fakeWatermarks`).
#[derive(Debug, Default)]
pub(crate) struct FakeWatermarks {
    calls: Mutex<Vec<Mark>>,
    pub(crate) fail: std::sync::atomic::AtomicBool,
}

impl FakeWatermarks {
    pub(crate) fn received(&self) -> Vec<Mark> {
        lock(&self.calls).clone()
    }

    /// Waits for `count` advances (`waitForMarks`).
    pub(crate) async fn at_least(&self, count: usize) -> Vec<Mark> {
        crate::hub::testing::wait_for(WAIT, "watermark advances", || {
            self.received().len() >= count
        })
        .await;
        self.received()
    }
}

impl ReleaseWatermarkRecorder for FakeWatermarks {
    fn mark_release_notified<'a>(
        &'a self,
        image_ref: &'a str,
        kind: &'a str,
        version: &'a str,
    ) -> Marking<'a> {
        lock(&self.calls).push(Mark {
            image_ref: image_ref.to_owned(),
            kind: kind.to_owned(),
            version: version.to_owned(),
        });
        let fail = self.fail.load(std::sync::atomic::Ordering::SeqCst);
        Box::pin(async move {
            if fail {
                Err(RecordError("channel unavailable".to_owned()))
            } else {
                Ok(())
            }
        })
    }
}

/// A notifications section with `routes`, every window left to the engine's default, as Go's
/// `&config.NotificationsConfig{Routes: ...}`.
pub(crate) fn config(routes: Vec<Route>) -> Notifications {
    Notifications {
        channels: crate::config::Channels::default(),
        routes,
        dedup_window: SignedDuration::ZERO,
        flap_suppression_window: SignedDuration::ZERO,
        history_retention: SignedDuration::ZERO,
        history_prune_interval: SignedDuration::ZERO,
    }
}

/// One route catching everything for `names` (`routeAllTo`).
pub(crate) fn route_all_to(names: &[&str]) -> Vec<Route> {
    vec![route("", "", "", names)]
}

/// A route matching `event`, `severity` and `resource_type` (`route`).
pub(crate) fn route(event: &str, severity: &str, resource_type: &str, send_to: &[&str]) -> Route {
    Route {
        matcher: RouteMatch {
            event: event.to_owned(),
            severity: severity.to_owned(),
            resource_type: resource_type.to_owned(),
        },
        send_to: send_to.iter().map(|name| (*name).to_owned()).collect(),
    }
}

/// Channels keyed by their names.
pub(crate) fn channels(list: &[Arc<dyn Channel>]) -> HashMap<String, Arc<dyn Channel>> {
    list.iter()
        .map(|channel| (channel.name().to_owned(), Arc::clone(channel)))
        .collect()
}

/// A started notifier and the parent lifetime it runs under (`startNotifierWithRecorder`).
pub(crate) struct Started {
    pub(crate) notifier: Notifier,
    pub(crate) parent: CancellationToken,
}

impl Started {
    /// Cancels the parent and stops the notifier within [`WAIT`], as each Go test's cleanup.
    pub(crate) async fn stop(&self) {
        self.parent.cancel();
        self.notifier.stop(Instant::now() + WAIT).await;
    }
}

/// Starts a notifier on `bus` (`startNotifier`).
pub(crate) fn start(
    bus: &Bus,
    config: &Notifications,
    channels: HashMap<String, Arc<dyn Channel>>,
    recorder: Option<Arc<dyn DispatchRecorder>>,
) -> Started {
    started(Notifier::new(
        bus.clone(),
        config,
        channels,
        recorder,
        crate::hub::testing::test_clock(),
    ))
}

/// Starts `notifier` under a fresh parent lifetime.
pub(crate) fn started(notifier: Notifier) -> Started {
    let parent = CancellationToken::new();
    notifier.start(&parent);
    Started { notifier, parent }
}

/// A finished run of `job_type` called `job_name`, with `summary` and `notify`.
pub(crate) fn report(
    job_name: &str,
    job_type: JobType,
    summary: RunSummary,
    notify: NotifyPolicy,
) -> RunReport {
    RunReport {
        run_id: "run-1".to_owned(),
        job_name: job_name.to_owned(),
        job_type,
        trigger: Trigger::Schedule,
        actor: String::new(),
        status: "completed",
        dry_run: false,
        started: GoTime::default(),
        ended: GoTime::default(),
        summary,
        targets: Vec::<TargetResult>::new(),
        notes: Vec::new(),
        skip_reason: String::new(),
        prune_policy: None,
        notify,
    }
}

/// The digest refresh that refreshed `updated` of `scanned` targets, `on_change` set.
pub(crate) fn refreshed(scanned: usize, updated: usize) -> RunReport {
    report(
        "digest-refresh",
        JobType::DigestRefresh,
        RunSummary {
            scanned,
            updated,
            ..RunSummary::default()
        },
        NotifyPolicy {
            on_change: true,
            ..NotifyPolicy::default()
        },
    )
}

/// Publishes `report` as `job.run_completed`.
pub(crate) fn publish_report(bus: &Bus, report: RunReport) {
    bus.publish(&Event::new(EventType::JobRunCompleted, report));
}

/// Publishes a string payload of `pairs` as `event_type`, as the hub does.
pub(crate) fn publish_map(bus: &Bus, event_type: EventType, pairs: &[(&'static str, &str)]) {
    let payload: std::collections::BTreeMap<&'static str, String> = pairs
        .iter()
        .map(|(key, value)| (*key, (*value).to_owned()))
        .collect();
    bus.publish(&Event::new(event_type, payload));
}

/// A notification of `event` with everything else empty, as a Go test's
/// `&notify.Notification{Event: ...}`.
pub(crate) fn note(event: EventName) -> Notification {
    Notification {
        event,
        severity: Severity::Info,
        resource_type: String::new(),
        resource_id: String::new(),
        summary: String::new(),
        link: String::new(),
        occurred_at: GoTime::default(),
    }
}
