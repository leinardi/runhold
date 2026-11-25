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

//! The `agent.offline` delay (`flap.go`, notifications.md "Throttling and Deduplication":
//! `flap_suppression_window`): one timer per agent, so a brief reconnect never notifies.

use std::collections::HashMap;
use std::future::Future;
use std::sync::{Mutex, PoisonError};
use std::time::Duration;

use service_kit::tokio_util::sync::CancellationToken;
use service_kit::tokio_util::task::TaskTracker;

/// The pending timers (`flapTracker`). A timer cancelled before it fires never runs its
/// callback; a callback already running is never cut, and [`Flap::stop_all`] waits for it, as
/// Go's `WaitGroup` does.
#[derive(Debug)]
pub(super) struct Flap {
    window: Duration,
    timers: Mutex<HashMap<String, CancellationToken>>,
    tasks: TaskTracker,
}

impl Flap {
    pub(super) fn new(window: Duration) -> Self {
        Self {
            window,
            timers: Mutex::new(HashMap::new()),
            tasks: TaskTracker::new(),
        }
    }

    /// The window a timer waits.
    pub(super) const fn window(&self) -> Duration {
        self.window
    }

    /// (Re)starts `agent_id`'s timer (`offline`): `fire` runs once the window has passed, unless
    /// [`Flap::cancel`] comes first.
    pub(super) fn offline(&self, agent_id: &str, fire: impl Future<Output = ()> + Send + 'static) {
        let mut timers = self.timers.lock().unwrap_or_else(PoisonError::into_inner);
        if let Some(previous) = timers.remove(agent_id) {
            previous.cancel();
        }
        let stop = CancellationToken::new();
        let window = self.window;
        let pending = stop.clone();
        self.tasks.spawn(async move {
            tokio::select! {
                // A stop and an expiry seen together read as a stop in time (Go's Stop() = true).
                biased;
                () = pending.cancelled() => {}
                () = tokio::time::sleep(window) => fire.await,
            }
        });
        timers.insert(agent_id.to_owned(), stop);
    }

    /// Stops `agent_id`'s pending timer (`cancel`): the agent reconnected, or was revoked.
    pub(super) fn cancel(&self, agent_id: &str) {
        if let Some(timer) = self
            .timers
            .lock()
            .unwrap_or_else(PoisonError::into_inner)
            .remove(agent_id)
        {
            timer.cancel();
        }
    }

    /// Stops every pending timer and waits for each callback already running (`stopAll`). The
    /// wait is unbounded: the caller bounds it ([`super::Notifier::stop`]).
    pub(super) async fn stop_all(&self) {
        let timers: Vec<CancellationToken> = self
            .timers
            .lock()
            .unwrap_or_else(PoisonError::into_inner)
            .drain()
            .map(|(_, timer)| timer)
            .collect();
        for timer in timers {
            timer.cancel();
        }
        self.tasks.close();
        self.tasks.wait().await;
    }
}
