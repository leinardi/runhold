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

//! The notifier (`notifier.go`): it subscribes to the event bus and delivers batched,
//! deduplicated notifications to the configured channels.
//!
//! Its lifetime has three tasks: the consume loop, the flap timers, and the recorder worker that
//! persists each delivery attempt apart from the loop, so a slow database never delays a
//! notification. [`Notifier::stop`] tears them down once, in the background, and each caller waits
//! for that teardown up to its own deadline.

use std::collections::{BTreeMap, HashMap};
use std::future::Future;
use std::pin::Pin;
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{Arc, Mutex, PoisonError};
use std::time::Duration;

use clock::Clock;
use jiff::tz::TimeZone;
use runhold_protocol::go_json::GoTime;
use service_kit::tokio_util::sync::CancellationToken;
use tokio::sync::mpsc;
use tokio::task::JoinHandle;
use tokio::time::Instant;

use super::channel::{CHANNEL_UI_ONLY, Channel, ChannelError, ChannelErrorClass};
use super::dedup::Dedup;
use super::flap::Flap;
use super::history::{
    DispatchOutcome, DispatchRecord, DispatchRecorder, RecordError, classify_delivery_error,
};
use super::route::resolve_channels;
use super::{EventName, Notification};
use crate::config::{Notifications, Route};
use crate::eventbus::{Bus, Event, EventType, Subscription};
use crate::metrics;

mod budget;
mod handlers;

use budget::UiPublishBudget;

/// The windows a zero configuration leaves to the engine (`defaultDedupWindow`,
/// `defaultFlapSuppressionWindow`).
const DEFAULT_DEDUP_WINDOW: Duration = Duration::from_mins(15);
const DEFAULT_FLAP_SUPPRESSION_WINDOW: Duration = Duration::from_mins(5);

/// The dispatch-record queue between the loop and the recorder worker (`recordQueueSize`): a
/// burst past it drops records rather than ever blocking the loop.
const RECORD_QUEUE_SIZE: usize = 128;

/// One persistence attempt's bound (`recordWriteTimeout`), so a wedged database cannot stall the
/// worker or, at shutdown, the drain.
const RECORD_WRITE_TIMEOUT: Duration = Duration::from_secs(5);

/// The string-keyed payloads the hub publishes and the toast this notifier publishes, as Go's
/// `map[string]string`.
pub(super) type StringPayload = BTreeMap<&'static str, String>;

/// What [`ReleaseWatermarkRecorder::mark_release_notified`] returns.
pub type Marking<'a> = Pin<Box<dyn Future<Output = Result<(), RecordError>> + Send + 'a>>;

/// Remembers that a release notification was delivered (`ReleaseWatermarkRecorder`), so the same
/// release is not announced on every scan. The notifier owns what a delivery means, the controller
/// where it is written.
pub trait ReleaseWatermarkRecorder: Send + Sync + std::fmt::Debug {
    /// Records `version` as delivered for `image_ref` and `kind` (`major` or `minor_patch`).
    fn mark_release_notified<'a>(
        &'a self,
        image_ref: &'a str,
        kind: &'a str,
        version: &'a str,
    ) -> Marking<'a>;
}

/// What every task of a running notifier shares.
struct Inner {
    bus: Bus,
    routes: Vec<Route>,
    channels: HashMap<String, Arc<dyn Channel>>,
    watermarks: Option<Arc<dyn ReleaseWatermarkRecorder>>,
    dedup: Dedup,
    flap: Flap,
    /// The recorder worker's queue; taken at teardown, which ends the worker once it is drained.
    records: Mutex<Option<mpsc::Sender<DispatchRecord>>>,
    metrics: Arc<dyn metrics::Recorder>,
    clock: Arc<dyn Clock>,
}

impl std::fmt::Debug for Inner {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        formatter
            .debug_struct("Inner")
            .field("routes", &self.routes)
            .field("channels", &self.channels)
            .finish_non_exhaustive()
    }
}

/// What [`Notifier::start`] began.
#[derive(Debug, Default)]
struct Running {
    run: Option<CancellationToken>,
    consume: Option<JoinHandle<()>>,
    recorder: Option<JoinHandle<()>>,
    queue: Option<mpsc::Receiver<DispatchRecord>>,
    dispatch_recorder: Option<Arc<dyn DispatchRecorder>>,
}

/// The notification engine (`Notifier`). It holds no database state: deduplication and flap
/// suppression are in memory, as one controller needs.
#[derive(Debug)]
pub struct Notifier {
    inner: Arc<Inner>,
    running: Mutex<Running>,
    teardown_started: AtomicBool,
    teardown_done: CancellationToken,
}

impl Notifier {
    /// A notifier over `bus` routing by `config` to `channels` (`NewNotifier`), each attempt
    /// handed to `recorder` when there is one. A route naming a channel absent from `channels`
    /// (disabled, or misspelled) is warned about at delivery time, not refused here.
    #[must_use]
    pub fn new(
        bus: Bus,
        config: &Notifications,
        channels: HashMap<String, Arc<dyn Channel>>,
        recorder: Option<Arc<dyn DispatchRecorder>>,
        clock: Arc<dyn Clock>,
    ) -> Self {
        let window = |configured: jiff::SignedDuration, default: Duration| {
            Duration::try_from(configured)
                .ok()
                .filter(|window| !window.is_zero())
                .unwrap_or(default)
        };
        let (sender, queue) = match recorder {
            Some(_) => {
                let (sender, queue) = mpsc::channel(RECORD_QUEUE_SIZE);
                (Some(sender), Some(queue))
            }
            None => (None, None),
        };
        Self {
            inner: Arc::new(Inner {
                bus,
                routes: config.routes.clone(),
                channels,
                watermarks: None,
                dedup: Dedup::new(window(config.dedup_window, DEFAULT_DEDUP_WINDOW)),
                flap: Flap::new(window(
                    config.flap_suppression_window,
                    DEFAULT_FLAP_SUPPRESSION_WINDOW,
                )),
                records: Mutex::new(sender),
                metrics: Arc::new(metrics::Noop),
                clock,
            }),
            running: Mutex::new(Running {
                queue,
                dispatch_recorder: recorder,
                ..Running::default()
            }),
            teardown_started: AtomicBool::new(false),
            teardown_done: CancellationToken::new(),
        }
    }

    /// The seam that remembers a delivered release (`SetReleaseWatermarkRecorder`), set while
    /// wiring, before [`Notifier::start`].
    #[must_use]
    pub fn with_release_watermarks(
        mut self,
        watermarks: Arc<dyn ReleaseWatermarkRecorder>,
    ) -> Self {
        if let Some(inner) = Arc::get_mut(&mut self.inner) {
            inner.watermarks = Some(watermarks);
        }
        self
    }

    /// The recorder a detected rollback is counted on; [`metrics::Noop`] until set.
    #[must_use]
    pub fn with_metrics(mut self, recorder: Arc<dyn metrics::Recorder>) -> Self {
        if let Some(inner) = Arc::get_mut(&mut self.inner) {
            inner.metrics = recorder;
        }
        self
    }

    /// Subscribes to the bus and starts the consume loop and the recorder worker (`Start`). The
    /// notifier's lifetime is a child of `parent`: cancelling either ends the loop, and the same
    /// lifetime bounds a flap timer's delivery minutes later. A second call does nothing.
    pub fn start(&self, parent: &CancellationToken) {
        let mut running = self.running.lock().unwrap_or_else(PoisonError::into_inner);
        if running.run.is_some() {
            return;
        }
        let run = parent.child_token();
        let subscription = self.inner.bus.subscribe();
        running.consume = Some(tokio::spawn(consume(
            Arc::clone(&self.inner),
            subscription,
            run.clone(),
        )));
        if let (Some(queue), Some(recorder)) =
            (running.queue.take(), running.dispatch_recorder.clone())
        {
            // Not under the run's token: the queue is drained after the loop ends, and a
            // cancelled lifetime would fail every write attempted during shutdown.
            running.recorder = Some(tokio::spawn(run_recorder(
                Arc::clone(&self.inner),
                queue,
                recorder,
            )));
        }
        running.run = Some(run);
    }

    /// Unsubscribes and winds down the flap timers and the record queue (`Stop`). The teardown
    /// runs once, in the background and to its end, because a channel may ignore its stop; this
    /// call waits for it until `deadline`, and a later call with a later deadline still sees it
    /// finish. Safe to call more than once and concurrently.
    pub async fn stop(&self, deadline: Instant) {
        if !self.teardown_started.swap(true, Ordering::SeqCst) {
            let running =
                std::mem::take(&mut *self.running.lock().unwrap_or_else(PoisonError::into_inner));
            tokio::spawn(teardown(
                Arc::clone(&self.inner),
                running,
                self.teardown_done.clone(),
            ));
        }
        tokio::select! {
            () = self.teardown_done.cancelled() => {}
            () = tokio::time::sleep_until(deadline) => {
                tracing::warn!(
                    "notifier stop: shutdown deadline hit before teardown finished; teardown \
                     continues in the background"
                );
            }
        }
    }
}

/// The teardown, once (`teardown`): the loop ends first, then every flap timer and any callback
/// already running, and only then is the record queue closed, since a firing timer still
/// enqueues.
async fn teardown(inner: Arc<Inner>, running: Running, done: CancellationToken) {
    if let Some(run) = &running.run {
        run.cancel();
    }
    if let Some(consume) = running.consume {
        let _ = consume.await;
    }
    inner.flap.stop_all().await;
    drop(
        inner
            .records
            .lock()
            .unwrap_or_else(PoisonError::into_inner)
            .take(),
    );
    if let Some(recorder) = running.recorder {
        let _ = recorder.await;
    }
    done.cancel();
}

/// The consume loop (`consume`); the subscription goes with it, which unsubscribes.
async fn consume(inner: Arc<Inner>, mut subscription: Subscription, run: CancellationToken) {
    loop {
        let event = tokio::select! {
            () = run.cancelled() => return,
            event = subscription.recv() => event,
        };
        let Some(event) = event else {
            return;
        };
        handlers::handle(&inner, &run, &subscription, &event).await;
    }
}

/// Persists each queued record until the queue closes and drains (`runRecorder`).
async fn run_recorder(
    inner: Arc<Inner>,
    mut queue: mpsc::Receiver<DispatchRecord>,
    recorder: Arc<dyn DispatchRecorder>,
) {
    while let Some(record) = queue.recv().await {
        persist_dispatch(&inner, recorder.as_ref(), &record).await;
    }
}

/// Writes one record on its own bound (`persistDispatch`), then tells the service timeline's
/// notify lane: only once persisted, or a browser refetch could race the write and see nothing.
async fn persist_dispatch(inner: &Inner, recorder: &dyn DispatchRecorder, record: &DispatchRecord) {
    let written = tokio::time::timeout(RECORD_WRITE_TIMEOUT, recorder.record(record))
        .await
        .unwrap_or_else(|_| {
            Err(RecordError(
                "record notification dispatch: context deadline exceeded".to_owned(),
            ))
        });
    if let Err(error) = written {
        tracing::warn!(
            channel = %record.channel,
            event = %record.event,
            err = %error,
            "record notification dispatch"
        );
        return;
    }
    if record.target_type == handlers::RESOURCE_TYPE_SERVICE {
        let payload: StringPayload = BTreeMap::from([("serviceId", record.target_id.clone())]);
        inner
            .bus
            .publish(&Event::new(EventType::NotificationDispatched, payload));
    }
}

impl Inner {
    /// Now, in the zone Go's `time.Now()` reads: the system's.
    fn occurred_now(&self) -> GoTime {
        let now = self.clock.now();
        GoTime::with_offset(now, TimeZone::system().to_offset(now))
    }

    /// Routing, then deduplication, then every resolved channel (`dispatch`): an unrouted
    /// notification never takes a deduplication slot.
    async fn dispatch(
        &self,
        run: &CancellationToken,
        except: Option<&Subscription>,
        note: &Notification,
    ) {
        let _ = self
            .deliver(run, except, &mut UiPublishBudget::single(), note)
            .await;
    }

    /// [`Inner::dispatch`] with an answer: whether every channel the route named accepted it
    /// (`deliver`). One failing channel of two is not a delivery, so a caller that remembers
    /// deliveries offers it again; a route naming none, or a suppressed repeat, delivers nothing.
    /// `budget` is the toast-publishing time left, shared across a batch.
    async fn deliver(
        &self,
        run: &CancellationToken,
        except: Option<&Subscription>,
        budget: &mut UiPublishBudget,
        note: &Notification,
    ) -> bool {
        let Some(send_to) = resolve_channels(&self.routes, note) else {
            return false;
        };
        if !self.dedup.allow(note.event, &note.resource_id) {
            return false;
        }
        if send_to.is_empty() {
            return false;
        }
        let mut delivered = true;
        for name in send_to {
            if !self.deliver_one(run, except, budget, note, name).await {
                delivered = false;
            }
        }
        delivered
    }

    /// One channel (`deliverOne`). A name with no built channel is a failure, not a skip: the
    /// route asks for a delivery that reached nobody.
    async fn deliver_one(
        &self,
        run: &CancellationToken,
        except: Option<&Subscription>,
        budget: &mut UiPublishBudget,
        note: &Notification,
        name: &str,
    ) -> bool {
        if name == CHANNEL_UI_ONLY {
            return self.deliver_ui_only(except, budget, note).await;
        }
        let Some(channel) = self.channels.get(name) else {
            tracing::warn!(
                channel = name,
                event = %note.event,
                "notification route references unknown channel"
            );
            return false;
        };
        let result = channel.send(run, note).await;
        if let Err(error) = &result {
            tracing::warn!(
                channel = name,
                event = %note.event,
                err = %error,
                "send notification"
            );
        }
        self.enqueue_dispatch_record(note, name, result.as_ref().err());
        result.is_ok()
    }

    /// A route that asked for no external delivery (`deliverUIOnly`): a documented no-op for most
    /// events, which the browser already sees, but a release becomes a toast, since nothing else on
    /// the stream says a newer version exists. The publish waits for room, so a momentarily full
    /// subscriber does not lose the toast, and leaves out the notifier's own subscription, which
    /// the loop making this call drains. With no browser connected, the toast is delivered to
    /// nobody, trivially.
    async fn deliver_ui_only(
        &self,
        except: Option<&Subscription>,
        budget: &mut UiPublishBudget,
        note: &Notification,
    ) -> bool {
        if !matches!(
            note.event,
            EventName::ReleaseMajorAvailable | EventName::ReleaseMinorPatchAvailable
        ) {
            return true;
        }
        let payload: StringPayload = BTreeMap::from([
            ("event", note.event.as_str().to_owned()),
            ("summary", note.summary.clone()),
            ("link", note.link.clone()),
            ("imageRef", note.resource_id.clone()),
        ]);
        let per_subscriber = budget.next();
        let start = Instant::now();
        let delivered = self
            .bus
            .publish_blocking_except(
                &Event::new(EventType::NotificationUi, payload),
                per_subscriber,
                start + per_subscriber,
                except,
            )
            .await;
        budget.spend(start.elapsed());
        if !delivered {
            tracing::warn!(
                event = %note.event,
                "ui-only notification may not have reached every subscriber"
            );
        }
        let error = (!delivered).then(|| {
            ChannelError::new(
                ChannelErrorClass::Other,
                "ui-only notification was not accepted by the event bus",
            )
        });
        self.enqueue_dispatch_record(note, CHANNEL_UI_ONLY, error.as_ref());
        delivered
    }

    /// Queues one attempt for the recorder worker (`enqueueDispatchRecord`), never waiting: a full
    /// queue drops the record with a warning.
    fn enqueue_dispatch_record(
        &self,
        note: &Notification,
        channel: &str,
        error: Option<&ChannelError>,
    ) {
        let records = self.records.lock().unwrap_or_else(PoisonError::into_inner);
        let Some(sender) = records.as_ref() else {
            return;
        };
        let record = DispatchRecord {
            event: note.event,
            severity: note.severity,
            target_type: note.resource_type.clone(),
            target_id: note.resource_id.clone(),
            channel: channel.to_owned(),
            outcome: if error.is_some() {
                DispatchOutcome::Failure
            } else {
                DispatchOutcome::Success
            },
            error_class: classify_delivery_error(error),
            summary: note.summary.clone(),
            at: self.clock.now(),
        };
        if let Err(mpsc::error::TrySendError::Full(_)) = sender.try_send(record) {
            tracing::warn!(
                channel,
                event = %note.event,
                "notification dispatch history queue full; dropping record"
            );
        }
    }
}

#[cfg(test)]
mod tests;
