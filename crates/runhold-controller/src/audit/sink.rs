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
//! The external sinks (`sink.go`): each configured sink gets one worker task with a queue of 256
//! events; a full queue drops the event and counts it, since the row is already in SQLite and a
//! sink is a best-effort export (security.md §5.7). [`SinkAuditor::close`] follows decision 8 of
//! the M4 plan: the workers stop taking queued events at once, the delivery in flight is
//! interrupted at the close's deadline, and the backlog is abandoned.

use std::fmt;
use std::future::Future;
use std::path::Path;
use std::pin::Pin;
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{Arc, Mutex, PoisonError, RwLock};
use std::time::Duration;

use clock::Clock;
use jiff::Timestamp;
use service_kit::tokio_util::sync::CancellationToken;
use service_kit::tokio_util::task::TaskTracker;
use tokio::sync::mpsc;
use tokio::time::Instant;

use super::Event;
use crate::config::{Audit, AuditSinkKind};
use crate::http::client::ClientError;

mod syslog;
mod webhook;

#[cfg(test)]
mod tests;

pub use syslog::{SyslogSink, parse_syslog_address};
pub(crate) use webhook::error_text;
pub use webhook::{WebhookSink, redact_url};

/// Each sink's queue (`sinkQueueSize`).
pub const QUEUE_SIZE: usize = 256;

/// How long one delivery may take (`sinkDeliveryTimeout`).
pub const DELIVERY_TIMEOUT: Duration = Duration::from_secs(10);

/// What the status says when an event did not fit the queue.
const QUEUE_FULL: &str = "delivery queue full \u{2014} event dropped";

/// A delivery's future.
pub type Delivery<'a> = Pin<Box<dyn Future<Output = Result<(), DeliveryError>> + Send + 'a>>;

/// One external destination (`audit.Sink`).
pub trait Sink: Send + Sync + fmt::Debug + 'static {
    /// The sink type, as `/readyz` names it.
    fn name(&self) -> &'static str;
    /// Where it delivers, with any credential stripped: safe for `/readyz` and the logs.
    fn target(&self) -> &str;
    /// Delivers one event. Dropping the future abandons the delivery.
    fn deliver<'a>(&'a self, event: &'a Event) -> Delivery<'a>;
    /// The failure a delivery cut at [`DELIVERY_TIMEOUT`] reports.
    fn timed_out(&self) -> DeliveryError;
}

/// Why a delivery failed; its text is the status's `lastError`.
#[derive(Debug, Clone, PartialEq, Eq, thiserror::Error)]
#[error("{0}")]
pub struct DeliveryError(pub String);

/// A sink's delivery state (`audit.SinkStatus`).
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct SinkStatus {
    /// The sink type.
    pub kind: String,
    /// Its redacted target.
    pub target: String,
    /// Whether the last attempt succeeded and nothing was dropped since.
    pub healthy: bool,
    /// The last failure's text.
    pub last_error: String,
    /// When the last attempt or drop happened.
    pub last_attempt: Option<Timestamp>,
    /// Events dropped on a full queue.
    pub dropped: i64,
}

/// Why [`SinkAuditor::close`] did not finish cleanly.
#[derive(Debug, Clone, PartialEq, Eq, thiserror::Error)]
#[error(
    "audit sink delivery interrupted at close ({interrupted} sinks): context deadline exceeded"
)]
pub struct CloseError {
    /// The sinks whose delivery was cut at the deadline.
    pub interrupted: usize,
}

/// Why the configured sinks could not be built.
#[derive(Debug, thiserror::Error)]
pub enum SinkConfigError {
    /// A syslog address is not `udp://host:port` or `tcp://host:port`.
    #[error(transparent)]
    Syslog(#[from] syslog::AddressError),
    /// A webhook's token file could not be read.
    #[error("audit webhook sink: read audit sink token file {path:?}: {source}")]
    TokenFile {
        /// The file.
        path: String,
        /// Why.
        #[source]
        source: std::io::Error,
    },
    /// The HTTP client could not be built.
    #[error("audit webhook sink: build the HTTP client: {0}")]
    Client(#[source] ClientError),
}

/// The configured sinks (`SinksFromConfig`); empty when none is configured.
///
/// # Errors
///
/// [`SinkConfigError`] naming the first sink that cannot be built.
pub fn sinks_from_config(
    config: &Audit,
    clock: &Arc<dyn Clock>,
) -> Result<Vec<Arc<dyn Sink>>, SinkConfigError> {
    config
        .sinks
        .iter()
        .map(|sink| -> Result<Arc<dyn Sink>, SinkConfigError> {
            match sink.kind {
                AuditSinkKind::Webhook => {
                    let token = read_sink_token(&sink.token_file)?;
                    Ok(Arc::new(WebhookSink::new(&sink.url, token)?))
                }
                AuditSinkKind::Syslog => {
                    Ok(Arc::new(SyslogSink::new(&sink.address, Arc::clone(clock))?))
                }
            }
        })
        .collect()
}

/// The bearer token in `path`, trailing white space trimmed (`readSinkToken`); none for no path.
fn read_sink_token(path: &Path) -> Result<Option<String>, SinkConfigError> {
    if path.as_os_str().is_empty() {
        return Ok(None);
    }
    let data = std::fs::read(path).map_err(|source| SinkConfigError::TokenFile {
        path: path.display().to_string(),
        source,
    })?;
    let text = String::from_utf8_lossy(&data);
    Ok(Some(
        text.trim_end_matches([' ', '\t', '\r', '\n']).to_owned(),
    ))
}

/// One sink's worker state.
struct Worker {
    sink: Arc<dyn Sink>,
    queue: mpsc::Sender<Event>,
    status: Mutex<SinkStatus>,
    /// Set while a delivery is in flight, so a close cut at its deadline can count it.
    busy: AtomicBool,
    clock: Arc<dyn Clock>,
}

impl fmt::Debug for Worker {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        formatter
            .debug_struct("Worker")
            .field("sink", &self.sink)
            .finish_non_exhaustive()
    }
}

impl Worker {
    fn status(&self) -> std::sync::MutexGuard<'_, SinkStatus> {
        self.status.lock().unwrap_or_else(PoisonError::into_inner)
    }

    /// Queues a copy of `event`, or drops and counts it when the queue is full (`enqueue`).
    fn enqueue(&self, event: &Event) {
        match self.queue.try_send(event.clone()) {
            // A closed queue is a worker that already stopped: the close abandons what is left.
            Ok(()) | Err(mpsc::error::TrySendError::Closed(_)) => {}
            Err(mpsc::error::TrySendError::Full(_)) => {
                {
                    let mut status = self.status();
                    status.dropped += 1;
                    status.healthy = false;
                    QUEUE_FULL.clone_into(&mut status.last_error);
                    status.last_attempt = Some(self.clock.now());
                }
                tracing::warn!(
                    sink = self.sink.name(),
                    target = self.sink.target(),
                    "audit sink queue full \u{2014} event dropped"
                );
            }
        }
    }

    /// Delivers `event` within [`DELIVERY_TIMEOUT`], cut when `abort` fires (`deliver`).
    async fn deliver(&self, abort: &CancellationToken, event: &Event) {
        self.busy.store(true, Ordering::SeqCst);
        let delivered = tokio::select! {
            biased;
            () = abort.cancelled() => Err(DeliveryError(format!(
                "audit sink delivery to {} interrupted at close: context canceled",
                self.sink.target()
            ))),
            delivered = tokio::time::timeout(DELIVERY_TIMEOUT, self.sink.deliver(event)) => {
                delivered.unwrap_or_else(|_| Err(self.sink.timed_out()))
            }
        };
        self.busy.store(false, Ordering::SeqCst);
        {
            let mut status = self.status();
            status.last_attempt = Some(self.clock.now());
            match &delivered {
                Ok(()) => {
                    status.healthy = true;
                    status.last_error.clear();
                }
                Err(error) => {
                    status.healthy = false;
                    status.last_error = error.to_string();
                }
            }
        }
        if let Err(error) = delivered {
            tracing::warn!(
                sink = self.sink.name(),
                target = self.sink.target(),
                err = %error,
                "audit sink delivery failed"
            );
        }
    }
}

/// The sink workers (`audit.SinkAuditor`, without the inner auditor, which is
/// [`super::Auditor`]'s).
#[derive(Debug)]
pub struct SinkAuditor {
    workers: Vec<Arc<Worker>>,
    tracker: TaskTracker,
    /// Fired by the close: the workers stop taking queued events.
    stop: CancellationToken,
    /// Fired at the close's deadline: the delivery in flight is cut.
    abort: CancellationToken,
    closed: RwLock<bool>,
}

impl SinkAuditor {
    /// One worker per sink, started now (`NewSinkAuditor`). Needs a runtime.
    #[must_use]
    pub fn new(sinks: Vec<Arc<dyn Sink>>, clock: &Arc<dyn Clock>) -> Self {
        Self::start(sinks, clock, None)
    }

    /// [`Self::new`], calling `on_exit` as each worker task ends (`newSinkAuditor`'s hook).
    #[cfg(test)]
    pub(crate) fn with_exit_hook(
        sinks: Vec<Arc<dyn Sink>>,
        clock: &Arc<dyn Clock>,
        on_exit: &Arc<dyn Fn() + Send + Sync>,
    ) -> Self {
        Self::start(sinks, clock, Some(on_exit))
    }

    fn start(
        sinks: Vec<Arc<dyn Sink>>,
        clock: &Arc<dyn Clock>,
        on_exit: Option<&Arc<dyn Fn() + Send + Sync>>,
    ) -> Self {
        let tracker = TaskTracker::new();
        let stop = CancellationToken::new();
        let abort = CancellationToken::new();
        let workers = sinks
            .into_iter()
            .map(|sink| {
                let (queue, receiver) = mpsc::channel(QUEUE_SIZE);
                let worker = Arc::new(Worker {
                    status: Mutex::new(SinkStatus {
                        kind: sink.name().to_owned(),
                        target: sink.target().to_owned(),
                        healthy: true,
                        last_error: String::new(),
                        last_attempt: None,
                        dropped: 0,
                    }),
                    sink,
                    queue,
                    busy: AtomicBool::new(false),
                    clock: Arc::clone(clock),
                });
                tracker.spawn(run(
                    Arc::clone(&worker),
                    receiver,
                    stop.clone(),
                    abort.clone(),
                    on_exit.cloned(),
                ));
                worker
            })
            .collect();
        tracker.close();
        Self {
            workers,
            tracker,
            stop,
            abort,
            closed: RwLock::new(false),
        }
    }

    /// Hands `event` to every sink's queue, never waiting (`Fanout`); nothing after the close.
    pub fn fan_out(&self, event: &Event) {
        let closed = self.closed.read().unwrap_or_else(PoisonError::into_inner);
        if *closed {
            return;
        }
        for worker in &self.workers {
            worker.enqueue(event);
        }
    }

    /// Each sink's delivery state, in configuration order (`SinkStatus`).
    #[must_use]
    pub fn status(&self) -> Vec<SinkStatus> {
        self.workers
            .iter()
            .map(|worker| worker.status().clone())
            .collect()
    }

    /// Stops the workers (`Close`): none takes another queued event, and a delivery still in
    /// flight at `deadline` is cut there. Returns once every worker task has ended. A second close
    /// does nothing.
    ///
    /// # Errors
    ///
    /// [`CloseError`] when a delivery was cut at the deadline; it stays in `audit_events`.
    pub async fn close(&self, deadline: Instant) -> Result<(), CloseError> {
        {
            let mut closed = self.closed.write().unwrap_or_else(PoisonError::into_inner);
            if *closed {
                return Ok(());
            }
            *closed = true;
        }
        self.stop.cancel();
        // Fired however the close ends, so a caller that stops waiting still cuts the workers.
        let _abort = self.abort.clone().drop_guard();
        let mut interrupted = 0;
        tokio::select! {
            () = self.tracker.wait() => {}
            () = tokio::time::sleep_until(deadline) => {
                interrupted = self
                    .workers
                    .iter()
                    .filter(|worker| worker.busy.load(Ordering::SeqCst))
                    .count();
                self.abort.cancel();
                // A cut delivery's future is dropped at the worker's next poll, so this is short.
                self.tracker.wait().await;
            }
        }
        if interrupted == 0 {
            Ok(())
        } else {
            Err(CloseError { interrupted })
        }
    }
}

/// One worker's loop (`sinkWorker.run`): the stop is checked before each event, so a close
/// abandons the backlog rather than draining it.
async fn run(
    worker: Arc<Worker>,
    mut queue: mpsc::Receiver<Event>,
    stop: CancellationToken,
    abort: CancellationToken,
    on_exit: Option<Arc<dyn Fn() + Send + Sync>>,
) {
    loop {
        if stop.is_cancelled() {
            break;
        }
        let event = tokio::select! {
            biased;
            () = stop.cancelled() => break,
            event = queue.recv() => match event {
                Some(event) => event,
                None => break,
            },
        };
        worker.deliver(&abort, &event).await;
    }
    if let Some(on_exit) = on_exit {
        on_exit();
    }
}
