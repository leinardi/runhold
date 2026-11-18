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

//! The rate limit on `POST /api/agents/enroll` (`internal/server/enroll_limiter.go`), per client:
//! the TCP peer, or the forwarded client only when the peer is a trusted proxy, so a spoofed
//! `X-Forwarded-For` from anyone else cannot pick its own bucket; IPv6 clients count per /64.

use std::net::SocketAddr;
use std::time::Duration;

use http::HeaderMap;

use super::{Config, Limiter, UNKNOWN_CLIENT_KEY};
use crate::clientip::Resolver;

/// A burst of ten attempts, then one every 30 seconds, for at most 4096 clients at once. A host
/// that enrolls once needs one; a fleet behind one NAT or proxy gets headroom; a bootstrap-token
/// guesser gets two tries a minute.
pub const CONFIG: Config = Config {
    burst: 10,
    refill: Duration::from_secs(30),
    max_keys: 4096,
};

/// The enrollment limiter.
#[derive(Debug, Clone)]
pub struct EnrollLimiter {
    clients: Resolver,
    limiter: Limiter,
}

impl EnrollLimiter {
    /// The limiter with Go's rate ([`CONFIG`]).
    #[must_use]
    pub fn new(clients: Resolver) -> Self {
        Self::with_config(clients, CONFIG)
    }

    /// The limiter with another rate.
    #[must_use]
    pub fn with_config(clients: Resolver, config: Config) -> Self {
        Self {
            clients,
            limiter: Limiter::new(config),
        }
    }

    /// Whether the request's client may attempt an enrollment now; if so, it spends a token.
    #[must_use]
    pub fn allow_enroll(&self, peer: Option<SocketAddr>, headers: &HeaderMap) -> bool {
        let key = self
            .clients
            .limit_key(peer, headers)
            .unwrap_or_else(|| UNKNOWN_CLIENT_KEY.to_owned());
        self.limiter.allow(&key)
    }

    /// The `Retry-After` of a refused enrollment: one refill, when the bucket has the next token.
    #[must_use]
    pub fn retry_after(&self) -> Duration {
        self.limiter.retry_after()
    }
}

#[cfg(test)]
mod tests;
