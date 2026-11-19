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

//! Every deadline a session's actor waits on (`timers.go`), each `None` while unset, so the
//! actor's select reads as a list of events.

use std::sync::Arc;
use std::time::Duration;

use jiff::SignedDuration;
use tokio::time::Instant;

use super::attachment::AttachmentState;

/// How long a superseded or slow attachment's writer has to deliver its last frame before its
/// socket is torn out from under it (`abortGrace`).
const ABORT_GRACE: Duration = Duration::from_secs(1);

/// How long a forced close waits for an aborted writer to return (`forcedCloseWait`); with the
/// ending wait it stays inside the orderly share of the close budget.
pub(super) const FORCED_CLOSE_WAIT: Duration = Duration::from_secs(1);

/// A configured bound: `None` for zero (or less), which disables it.
pub(super) fn bound(configured: SignedDuration) -> Option<Duration> {
    Duration::try_from(configured)
        .ok()
        .filter(|bound| !bound.is_zero())
}

/// The actor's deadlines (`sessionTimers`).
#[derive(Debug)]
pub(super) struct Timers {
    pub(super) max_idle: Option<Duration>,
    max_lifetime: Option<Duration>,
    startup_for: Duration,
    ending_for: Duration,
    pub(super) startup: Option<Instant>,
    pub(super) lifetime: Option<Instant>,
    pub(super) idle: Option<Instant>,
    pub(super) ending: Option<Instant>,
    pub(super) forced: Option<Instant>,
    pub(super) grace: Option<Instant>,
    /// The attachment the grace is for: by the time it fires, the current one is usually its
    /// replacement, which must not be aborted.
    pub(super) grace_attachment: Option<Arc<AttachmentState>>,
}

impl Timers {
    pub(super) const fn new(
        max_idle: Option<Duration>,
        max_lifetime: Option<Duration>,
        startup_for: Duration,
        ending_for: Duration,
    ) -> Self {
        Self {
            max_idle,
            max_lifetime,
            startup_for,
            ending_for,
            startup: None,
            lifetime: None,
            idle: None,
            ending: None,
            forced: None,
            grace: None,
            grace_attachment: None,
        }
    }

    pub(super) fn start_startup(&mut self) {
        self.startup = Some(Instant::now() + self.startup_for);
    }

    pub(super) const fn stop_startup(&mut self) {
        self.startup = None;
    }

    pub(super) fn start_lifetime(&mut self) {
        self.lifetime = self.max_lifetime.map(|bound| Instant::now() + bound);
    }

    pub(super) fn reset_idle(&mut self) {
        if let Some(bound) = self.max_idle {
            self.reset_idle_to(bound);
        }
    }

    pub(super) fn reset_idle_to(&mut self, after: Duration) {
        if self.max_idle.is_some() {
            self.idle = Some(Instant::now() + after);
        }
    }

    pub(super) const fn stop_idle(&mut self) {
        self.idle = None;
    }

    pub(super) fn start_ending(&mut self) {
        self.ending = Some(Instant::now() + self.ending_for);
    }

    pub(super) fn start_forced_wait(&mut self) {
        self.forced = Some(Instant::now() + FORCED_CLOSE_WAIT);
    }

    /// Starts the grace for `attachment`. Only one is tracked: a second retirement inside the
    /// window aborts the first at once rather than forgetting it, which would leave a writer
    /// without its backstop.
    pub(super) fn start_grace(&mut self, attachment: Arc<AttachmentState>) {
        if let Some(previous) = self.grace_attachment.take()
            && !Arc::ptr_eq(&previous, &attachment)
        {
            previous.abort_now();
        }
        self.grace_attachment = Some(attachment);
        self.grace = Some(Instant::now() + ABORT_GRACE);
    }

    pub(super) fn stop_grace(&mut self) {
        self.grace = None;
        self.grace_attachment = None;
    }
}

/// Resolves at `deadline`; never when there is none.
pub(super) async fn at(deadline: Option<Instant>) {
    match deadline {
        Some(deadline) => tokio::time::sleep_until(deadline).await,
        None => std::future::pending().await,
    }
}
