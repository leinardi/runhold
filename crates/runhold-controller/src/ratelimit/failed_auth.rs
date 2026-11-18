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

//! The admission gate in front of the local-admin and API-token checks
//! (`internal/server/failed_auth_limiter.go`). Its client is the TCP peer, or the forwarded
//! client only when the peer is a trusted proxy; IPv6 clients count per /64.

use std::sync::Arc;
use std::time::Duration;

use tokio::sync::Semaphore;

use super::{Config, Limiter, UNKNOWN_CLIENT_KEY};
use crate::auth::Request;
use crate::auth::admission::{Attempt, Cost, Gate, Reason, Refusal};
use crate::clientip::Resolver;
use crate::config::AuthMode;

/// Failures per client: a burst of ten, then one every six seconds, so a password guesser gets
/// ten tries a minute and an operator who mistypes a few times is never held up. A success gives
/// its reservation back, so only failures spend. At most 4096 clients are tracked at once.
pub const CONFIG: Config = Config {
    burst: 10,
    refill: Duration::from_secs(6),
    max_keys: 4096,
};

/// Concurrent expensive comparisons across every client. A guesser spraying source addresses
/// gets a fresh bucket per address, so the per-client limit alone does not bound the CPU bcrypt
/// can be made to burn; this does.
pub const MAX_IN_FLIGHT: usize = 4;

/// The `Retry-After` of a comparison refused because the bound was full.
pub const BUSY_RETRY_AFTER: Duration = Duration::from_secs(1);

/// Failure logging per client: three lines, then one a minute. A guesser cannot flood the log,
/// and an operator still sees that it is happening and from where.
const LOG_BURST: u32 = 3;
const LOG_REFILL: Duration = Duration::from_secs(60);

/// The failed-authentication gate.
#[derive(Debug, Clone)]
pub struct FailedAuthLimiter {
    clients: Resolver,
    limiter: Limiter,
    logs: Limiter,
    in_flight: Arc<Semaphore>,
}

impl FailedAuthLimiter {
    /// The gate with Go's limits ([`CONFIG`], [`MAX_IN_FLIGHT`]).
    #[must_use]
    pub fn new(clients: Resolver) -> Self {
        Self::with_config(clients, CONFIG, MAX_IN_FLIGHT)
    }

    /// The gate with other limits.
    #[must_use]
    pub fn with_config(clients: Resolver, config: Config, max_in_flight: usize) -> Self {
        Self {
            clients,
            limiter: Limiter::new(config),
            logs: Limiter::new(Config {
                burst: LOG_BURST,
                refill: LOG_REFILL,
                max_keys: config.max_keys,
            }),
            in_flight: Arc::new(Semaphore::new(max_in_flight)),
        }
    }

    /// How many clients the failure limit tracks.
    #[must_use]
    pub fn tracked_clients(&self) -> usize {
        self.limiter.len()
    }
}

/// Where a failure happened, for its log line.
#[derive(Debug, Clone)]
struct Failure {
    logs: Limiter,
    mode: AuthMode,
    client: String,
    method: String,
    path: String,
}

impl Failure {
    /// The failure's warning, at most [`LOG_BURST`] a minute per client. It names the client,
    /// the route and why, and nothing about the credential.
    fn log(&self, reason: Reason) {
        if !self.logs.allow(&self.client) {
            return;
        }
        tracing::warn!(
            mode = %self.mode.as_str(),
            client = %self.client,
            method = %self.method,
            path = %self.path,
            reason = %reason,
            "authentication failed"
        );
    }
}

impl Gate for FailedAuthLimiter {
    /// The client's token is taken before anything is compared, so concurrent attempts from one
    /// client admit at most the burst however they interleave; an expensive one then needs a
    /// free slot in the global bound, and gives its token back when there is none, since it was
    /// refused for the process's sake rather than its own.
    fn admit(&self, request: &Request<'_>, mode: AuthMode, cost: Cost) -> Result<Attempt, Refusal> {
        let failure = Failure {
            logs: self.logs.clone(),
            mode,
            client: self.client(request),
            method: request.method.as_str().to_owned(),
            path: request.path.to_owned(),
        };
        let Some(reservation) = self.limiter.reserve(&failure.client) else {
            failure.log(Reason::Throttled);
            return Err(Refusal {
                reason: Reason::Throttled,
                retry_after: self.limiter.retry_after(),
            });
        };
        let slot = match cost {
            Cost::Cheap => None,
            Cost::Expensive => {
                let Ok(slot) = Arc::clone(&self.in_flight).try_acquire_owned() else {
                    reservation.refund();
                    failure.log(Reason::Busy);
                    return Err(Refusal {
                        reason: Reason::Busy,
                        retry_after: BUSY_RETRY_AFTER,
                    });
                };
                Some(slot)
            }
        };
        Ok(Attempt::new(move |ending| {
            drop(slot);
            match ending {
                Ok(()) => reservation.refund(),
                Err(reason) => failure.log(reason),
            }
        }))
    }

    fn client(&self, request: &Request<'_>) -> String {
        self.clients
            .limit_key(request.peer, request.headers)
            .unwrap_or_else(|| UNKNOWN_CLIENT_KEY.to_owned())
    }
}

#[cfg(test)]
mod tests;
