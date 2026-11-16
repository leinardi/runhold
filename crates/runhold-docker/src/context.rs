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
 * Adapted from swarm-device-access/src/docker/context.rs at 9b3e2a885c13, originally Apache-2.0, Copyright (c) 2026 Roberto Leinardi.
 */

//! Go's `context.Context` as the program hands it to a Docker call: a cancellation and an optional
//! deadline, the earliest of every parent's.
//!
//! Every call of this crate takes one, as every Go `dockerclient` method takes its `ctx`: the
//! cancellation ends the call at once, and the deadline bounds the whole of it, the body included.
//! A context with no deadline waits as long as the engine takes, as Go's `context.Background()`
//! does.

use std::sync::{Arc, OnceLock};
use std::time::Duration;

use docker_client::CancellationToken;
use tokio::time::Instant;

/// Why a context is done: Go's `context.Canceled` or `context.DeadlineExceeded`.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum ContextError {
    /// Go's `context.Canceled`.
    Canceled,
    /// Go's `context.DeadlineExceeded`.
    DeadlineExceeded,
}

impl ContextError {
    /// Go's text of the error.
    #[must_use]
    pub const fn text(self) -> &'static str {
        match self {
            Self::Canceled => "context canceled",
            Self::DeadlineExceeded => "context deadline exceeded",
        }
    }
}

impl std::fmt::Display for ContextError {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        formatter.write_str(self.text())
    }
}

impl std::error::Error for ContextError {}

/// A cancellation and an optional deadline. Cloning shares the context; [`CallContext::with_timeout`]
/// and [`CallContext::with_deadline`] derive a child, which its parent's cancellation reaches and
/// whose own cancellation does not reach the parent.
#[derive(Debug, Clone, Default)]
pub struct CallContext {
    token: CancellationToken,
    /// The earliest deadline of the context and its ancestors.
    deadline: Option<Instant>,
    /// When [`CallContext::cancel`] was called on this context, the first time.
    cancelled_at: Arc<OnceLock<Instant>>,
    parent: Option<Arc<CallContext>>,
}

impl CallContext {
    /// A root context, done only when cancelled: Go's `context.WithCancel(context.Background())`.
    #[must_use]
    pub fn new() -> Self {
        Self::default()
    }

    /// A child with a deadline `timeout` from now, or its parent's when that is earlier: Go's
    /// `context.WithTimeout`.
    #[must_use]
    pub fn with_timeout(&self, timeout: Duration) -> Self {
        self.with_deadline(Instant::now() + timeout)
    }

    /// A child with `deadline`, or its parent's when that is earlier: Go's
    /// `context.WithDeadline`.
    #[must_use]
    pub fn with_deadline(&self, deadline: Instant) -> Self {
        Self {
            token: self.token.child_token(),
            deadline: Some(self.deadline.map_or(deadline, |own| own.min(deadline))),
            cancelled_at: Arc::default(),
            parent: Some(Arc::new(self.clone())),
        }
    }

    /// Cancels the context and its children: Go's `cancel()`. A context whose deadline passed
    /// first stays done with `DeadlineExceeded`.
    pub fn cancel(&self) {
        let _ = self.cancelled_at.set(Instant::now());
        self.token.cancel();
    }

    /// A token cancelled with the context (not when its deadline passes), for a task that takes
    /// a `CancellationToken`. Cancelling the token does not cancel the context.
    #[must_use]
    pub fn cancellation(&self) -> CancellationToken {
        self.token.child_token()
    }

    /// Go's `ctx.Err()`: why the context is done, if it is, by what happened first.
    #[must_use]
    pub fn err(&self) -> Option<ContextError> {
        self.done_at().map(|(_, why)| why)
    }

    /// When and why the context became done: the earliest of its passed deadline, its own
    /// cancellation and its parent's.
    fn done_at(&self) -> Option<(Instant, ContextError)> {
        let deadline = self
            .deadline
            .filter(|deadline| *deadline <= Instant::now())
            .map(|deadline| (deadline, ContextError::DeadlineExceeded));
        let cancelled = self
            .cancelled_at
            .get()
            .map(|at| (*at, ContextError::Canceled));
        let inherited = self.parent.as_ref().and_then(|parent| parent.done_at());
        [deadline, cancelled, inherited]
            .into_iter()
            .flatten()
            .min_by_key(|(at, _)| *at)
    }

    /// Resolves once the context is done, with why.
    pub async fn done(&self) -> ContextError {
        if let Some(deadline) = self.deadline {
            tokio::select! {
                biased;
                () = self.token.cancelled() => {}
                () = tokio::time::sleep_until(deadline) => {}
            }
        } else {
            self.token.cancelled().await;
        }
        self.err().unwrap_or(ContextError::Canceled)
    }

    /// A child done when its parent is or when it is cancelled itself, with the parent's deadline:
    /// Go's `context.WithCancel`.
    #[must_use]
    pub fn with_cancel(&self) -> Self {
        Self {
            token: self.token.child_token(),
            deadline: self.deadline,
            cancelled_at: Arc::default(),
            parent: Some(Arc::new(self.clone())),
        }
    }

    /// A token cancelled once the context is done, its deadline passing included, for a stream
    /// that must end with the context as Go's body does. The watcher of the deadline lives at most
    /// until it passes or the token is cancelled, so a caller whose stream can end first cancels
    /// the token then (a `drop_guard`).
    #[must_use]
    pub(crate) fn cancellation_at_deadline(&self) -> CancellationToken {
        let token = self.cancellation();
        if self.deadline.is_some() {
            let watched = self.clone();
            let fired = token.clone();
            tokio::spawn(async move {
                tokio::select! {
                    _ = watched.done() => fired.cancel(),
                    () = fired.cancelled() => {}
                }
            });
        }
        token
    }

    /// What is left of the deadline, `Duration::MAX` without one: the bound of a call made now.
    #[must_use]
    pub fn remaining(&self) -> Duration {
        self.deadline.map_or(Duration::MAX, |deadline| {
            deadline.saturating_duration_since(Instant::now())
        })
    }
}
