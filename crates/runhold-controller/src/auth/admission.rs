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

//! The gate every credential comparison passes first (`internal/auth/admission`), so a guesser
//! is throttled however it guesses. The failed-authentication limiter
//! (`ratelimit::failed_auth`) is the gate the server builds.

use std::fmt;
use std::time::Duration;

use super::Request;
use crate::config::AuthMode;

/// Why an attempt failed or was refused. Logged; it never names the credential.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
pub enum Reason {
    /// A Basic password that did not match.
    BadPassword,
    /// A bearer token that matched no configured token.
    UnknownToken,
    /// Refused: the client spent its failure budget.
    Throttled,
    /// Refused: the process-wide bound on concurrent comparisons was full.
    Busy,
}

impl Reason {
    /// The logged value.
    #[must_use]
    pub const fn as_str(self) -> &'static str {
        match self {
            Self::BadPassword => "bad_password",
            Self::UnknownToken => "unknown_token",
            Self::Throttled => "throttled",
            Self::Busy => "busy",
        }
    }
}

impl fmt::Display for Reason {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        formatter.write_str(self.as_str())
    }
}

/// What a comparison costs the process.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
pub enum Cost {
    /// A comparison that burns CPU on purpose (bcrypt): it also takes a slot in the process-wide
    /// bound on concurrent comparisons.
    Expensive,
    /// A constant-time byte comparison: only its client's reservation is taken.
    Cheap,
}

/// An admission that was refused before anything was compared: a 429 with `Retry-After`.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct Refusal {
    /// Why.
    pub reason: Reason,
    /// How long the client should wait.
    pub retry_after: Duration,
}

/// Admits each credential comparison.
pub trait Gate: Send + Sync {
    /// Admits one comparison by the `mode` check, or refuses it.
    ///
    /// # Errors
    ///
    /// The refusal, when the comparison may not run.
    fn admit(&self, request: &Request<'_>, mode: AuthMode, cost: Cost) -> Result<Attempt, Refusal>;

    /// The key the gate counts `request` under, for a check that remembers which clients proved
    /// a credential.
    fn client(&self, request: &Request<'_>) -> String;
}

type Ending = Box<dyn FnOnce(Result<(), Reason>) + Send>;

/// One admitted comparison. It ends once: [`Attempt::succeeded`], [`Attempt::failed`], or, if
/// it is dropped before either (a comparison that panicked), failed as a bad password, as Go's
/// deferred `Failed` ends it, so a slot in the process-wide bound is never held for good.
#[must_use = "an attempt ends when it is reported or dropped"]
pub struct Attempt {
    ending: Option<Ending>,
}

impl Attempt {
    /// An attempt that runs `ending` once, with `Ok` when it succeeds and the reason when it
    /// fails.
    pub fn new(ending: impl FnOnce(Result<(), Reason>) + Send + 'static) -> Self {
        Self {
            ending: Some(Box::new(ending)),
        }
    }

    /// The credential matched.
    pub fn succeeded(mut self) {
        self.end(Ok(()));
    }

    /// The credential did not match.
    pub fn failed(mut self, reason: Reason) {
        self.end(Err(reason));
    }

    fn end(&mut self, ending: Result<(), Reason>) {
        if let Some(run) = self.ending.take() {
            run(ending);
        }
    }
}

impl Drop for Attempt {
    fn drop(&mut self) {
        self.end(Err(Reason::BadPassword));
    }
}

impl fmt::Debug for Attempt {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        formatter
            .debug_struct("Attempt")
            .field("ended", &self.ending.is_none())
            .finish()
    }
}

/// The gate of a check built without one: nothing is admitted, so nothing authenticates.
#[derive(Debug, Clone, Copy, Default)]
pub struct ClosedGate;

/// The `Retry-After` of [`ClosedGate`]'s refusal.
const CLOSED_RETRY_AFTER: Duration = Duration::from_secs(1);

impl Gate for ClosedGate {
    fn admit(&self, _: &Request<'_>, _: AuthMode, _: Cost) -> Result<Attempt, Refusal> {
        Err(Refusal {
            reason: Reason::Busy,
            retry_after: CLOSED_RETRY_AFTER,
        })
    }

    fn client(&self, _: &Request<'_>) -> String {
        String::new()
    }
}
