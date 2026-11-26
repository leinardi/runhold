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

//! The local Docker daemon's health (`internal/agent/dockerhealth`): polled every 30 s while it
//! answers and with a 2–60 s backoff while it does not, each availability transition logged and
//! broadcast to the callbacks registered before [`Probe::run`].

use std::sync::{Arc, Mutex};
use std::time::Duration;

use futures_util::future::BoxFuture;
use runhold_docker::{CallContext, Client, EngineInfo};
use tokio::sync::watch;

const POLL_INTERVAL_AVAILABLE: Duration = Duration::from_secs(30);
const BACKOFF_MIN: Duration = Duration::from_secs(2);
const BACKOFF_MAX: Duration = Duration::from_secs(60);

/// The engine's health as last observed.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct Snapshot {
    /// Whether the daemon answered.
    pub available: bool,
    /// What it said about itself, while available.
    pub info: Option<EngineInfo>,
    /// Why it did not answer, while unavailable.
    pub err_msg: String,
    /// Whether a check has completed, whatever it found: false only before the first answer.
    pub checked: bool,
}

/// The one call the probe makes, so a test can stand in for the daemon.
pub trait EngineInfoSource: Send + Sync {
    /// `GET /info`, or the error's text.
    fn info<'call>(
        &'call self,
        cx: &'call CallContext,
    ) -> BoxFuture<'call, Result<EngineInfo, String>>;
}

impl EngineInfoSource for Client {
    fn info<'call>(
        &'call self,
        cx: &'call CallContext,
    ) -> BoxFuture<'call, Result<EngineInfo, String>> {
        Box::pin(async move {
            Client::info(self, cx)
                .await
                .map_err(|error| error.to_string())
        })
    }
}

type Callback = Box<dyn Fn(&Snapshot) + Send + Sync>;

/// Watches the daemon; cheap to clone, every clone the same probe.
#[derive(Clone)]
pub struct Probe {
    shared: Arc<Shared>,
}

struct Shared {
    source: Arc<dyn EngineInfoSource>,
    snapshot: watch::Sender<Snapshot>,
    callbacks: Mutex<Vec<Callback>>,
}

impl std::fmt::Debug for Probe {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        formatter
            .debug_struct("Probe")
            .field("snapshot", &*self.shared.snapshot.borrow())
            .finish_non_exhaustive()
    }
}

impl Probe {
    /// A probe asking `source`, unavailable until its first check.
    #[must_use]
    pub fn new(source: Arc<dyn EngineInfoSource>) -> Self {
        Self {
            shared: Arc::new(Shared {
                source,
                snapshot: watch::Sender::new(Snapshot::default()),
                callbacks: Mutex::new(Vec::new()),
            }),
        }
    }

    /// Registers `callback`, run on every availability transition and on the first check's
    /// outcome, a failure included, inline in the checking task; it must not block.
    ///
    /// # Panics
    ///
    /// When a callback panicked while the list was locked.
    #[expect(clippy::expect_used, reason = "lock poisoning is fatal")]
    pub fn on_change(&self, callback: impl Fn(&Snapshot) + Send + Sync + 'static) {
        self.shared
            .callbacks
            .lock()
            .expect("probe callbacks lock poisoned")
            .push(Box::new(callback));
    }

    /// The current state, without waiting.
    #[must_use]
    pub fn snapshot(&self) -> Snapshot {
        self.shared.snapshot.borrow().clone()
    }

    /// Whether the daemon is currently reachable.
    #[must_use]
    pub fn available(&self) -> bool {
        self.shared.snapshot.borrow().available
    }

    /// Waits until the daemon is reachable, or `cx` ends (`None`).
    pub async fn wait_available(&self, cx: &CallContext) -> Option<Snapshot> {
        let mut receiver = self.shared.snapshot.subscribe();
        tokio::select! {
            found = receiver.wait_for(|snapshot| snapshot.available) => {
                found.ok().map(|snapshot| snapshot.clone())
            }
            _ = cx.done() => None,
        }
    }

    /// Waits until a check has completed, whatever it found; at once from then on. The caller
    /// bounds the wait: it is not tied to a context, since the probe's first check may never end.
    pub async fn wait_checked(&self) {
        let mut receiver = self.shared.snapshot.subscribe();
        // The sender lives in `self`, so the channel cannot close while this waits.
        drop(receiver.wait_for(|snapshot| snapshot.checked).await);
    }

    /// An out-of-band check, for a caller (the events stream breaking) that cannot wait for the
    /// next poll.
    pub async fn recheck(&self, cx: &CallContext) -> Snapshot {
        let mut throwaway = BACKOFF_MIN;
        self.check(cx, &mut throwaway).await;
        self.snapshot()
    }

    /// Polls until `cx` ends: at once, then every 30 s while available, with the backoff while
    /// not.
    pub async fn run(&self, cx: &CallContext) {
        let mut backoff = BACKOFF_MIN;
        self.check(cx, &mut backoff).await;
        loop {
            let wait = if self.available() {
                POLL_INTERVAL_AVAILABLE
            } else {
                backoff
            };
            tokio::select! {
                _ = cx.done() => return,
                () = tokio::time::sleep(wait) => {}
            }
            self.check(cx, &mut backoff).await;
        }
    }

    async fn check(&self, cx: &CallContext, backoff: &mut Duration) {
        match self.shared.source.info(cx).await {
            Err(error) => {
                if self.set_unavailable(error.clone()) {
                    tracing::warn!(err = %error, "docker engine became unavailable");
                    self.notify_all();
                }
                *backoff = (*backoff * 2).min(BACKOFF_MAX);
            }
            Ok(info) => {
                let (hostname, engine_version) =
                    (info.hostname.clone(), info.engine_version.clone());
                if self.set_available(info) {
                    tracing::info!(hostname, engine_version, "docker engine became available");
                    self.notify_all();
                    *backoff = BACKOFF_MIN;
                }
            }
        }
    }

    /// Whether the state changed; the info is refreshed either way.
    fn set_available(&self, info: EngineInfo) -> bool {
        let mut changed = false;
        self.shared.snapshot.send_modify(|snapshot| {
            changed = !snapshot.available;
            if changed {
                *snapshot = Snapshot {
                    available: true,
                    info: Some(info),
                    err_msg: String::new(),
                    checked: true,
                };
            } else {
                snapshot.info = Some(info);
            }
        });
        changed
    }

    /// Whether the state changed: it was available, or this is the first check's outcome. The
    /// first hello can go out before that check, with no Docker error, and only a change
    /// re-sends the hello and a heartbeat.
    fn set_unavailable(&self, err_msg: String) -> bool {
        let mut changed = false;
        self.shared.snapshot.send_modify(|snapshot| {
            changed = snapshot.available || !snapshot.checked;
            *snapshot = Snapshot {
                available: false,
                info: None,
                err_msg,
                checked: true,
            };
        });
        changed
    }

    #[expect(clippy::expect_used, reason = "lock poisoning is fatal")]
    fn notify_all(&self) {
        let snapshot = self.snapshot();
        let callbacks = self
            .shared
            .callbacks
            .lock()
            .expect("probe callbacks lock poisoned");
        for callback in callbacks.iter() {
            callback(&snapshot);
        }
    }
}

#[cfg(test)]
mod tests;
