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

//! The `reverse_proxy` mode (`internal/auth/reverseproxy`): a header set by the proxy names the
//! user. The header is proof of identity only when the proxy wrote it, so it is believed only
//! when the TCP peer is inside `server.trusted_proxies`. This does not help against a client that
//! reaches the controller directly from inside a trusted network (security.md).

use std::collections::BTreeMap;
use std::time::Duration;

use http::header::HeaderName;

use super::identity::{Identity, Role, Source};
use super::{Denial, Request};
use crate::clientip::{self, Resolver};
use crate::ratelimit::{Config, Limiter, UNKNOWN_CLIENT_KEY};

/// The user header when none is configured.
pub const DEFAULT_TRUSTED_HEADER: &str = "X-Forwarded-User";

/// Untrusted-peer warnings per peer: one, then one a minute, for at most 1024 peers at once. The
/// line is for the operator whose proxy is not in `server.trusted_proxies` (localhost arriving
/// over `::1` is the usual one); a client writing the header itself must not flood it.
const WARNINGS: Config = Config {
    burst: 1,
    refill: Duration::from_secs(60),
    max_keys: 1024,
};

const UNTRUSTED_PEER_MESSAGE: &str = "reverse_proxy user header from an untrusted peer ignored";
const AMBIGUOUS_HEADER_MESSAGE: &str =
    "reverse_proxy user header repeated or merged by the proxy; request refused";

/// The `reverse_proxy` check.
#[derive(Debug, Clone)]
pub struct ReverseProxy {
    /// The header as configured, for the warnings.
    header_text: String,
    /// `None` when the configured name is not a valid header name: no request carries it.
    header: Option<HeaderName>,
    role_map: BTreeMap<String, String>,
    peers: Resolver,
    warnings: Limiter,
}

impl ReverseProxy {
    /// The check reading `trusted_header_user` (empty is [`DEFAULT_TRUSTED_HEADER`]) from peers
    /// `peers` trusts, with `role_map` naming the admins; anyone else is a viewer.
    #[must_use]
    pub fn new(
        trusted_header_user: &str,
        role_map: BTreeMap<String, String>,
        peers: Resolver,
    ) -> Self {
        let header_text = if trusted_header_user.is_empty() {
            DEFAULT_TRUSTED_HEADER
        } else {
            trusted_header_user
        };
        Self {
            header_text: header_text.to_owned(),
            header: HeaderName::from_bytes(header_text.as_bytes()).ok(),
            role_map,
            peers,
            warnings: Limiter::new(WARNINGS),
        }
    }

    /// Authenticates a request by its user header.
    ///
    /// # Errors
    ///
    /// Unauthenticated, without a challenge, when the header is absent, comes from an untrusted
    /// peer, is repeated or holds a comma, is empty, or is not UTF-8.
    pub fn authenticate(&self, request: &Request<'_>) -> Result<Identity, Denial> {
        let unauthenticated = Denial::Unauthenticated { challenge: None };
        let values: Vec<&[u8]> = self
            .header
            .as_ref()
            .map(|header| {
                request
                    .headers
                    .get_all(header)
                    .iter()
                    .map(http::HeaderValue::as_bytes)
                    .collect()
            })
            .unwrap_or_default();
        let Some(first) = values.first() else {
            return Err(unauthenticated);
        };
        if !self.peers.peer_trusted(request.peer) {
            self.warn(request, UNTRUSTED_PEER_MESSAGE);
            return Err(unauthenticated);
        }
        // A proxy that appends rather than replaces leaves the client's value beside its own, as
        // a second line or merged into one with a comma. Which is the proxy's cannot be told
        // here, so neither is believed.
        if values.len() > 1 || first.contains(&b',') {
            self.warn(request, AMBIGUOUS_HEADER_MESSAGE);
            return Err(unauthenticated);
        }
        if first.is_empty() {
            return Err(unauthenticated);
        }
        // A name that is not UTF-8 authenticates nobody (difference 21): replacing its invalid
        // bytes would let two different names become one actor in the audit log.
        let Ok(actor) = std::str::from_utf8(first).map(str::to_owned) else {
            return Err(unauthenticated);
        };
        let role = if self.role_map.get(&actor).map(String::as_str) == Some(Role::Admin.as_str()) {
            Role::Admin
        } else {
            Role::Viewer
        };
        Ok(Identity {
            actor,
            role,
            source: Source::ReverseProxy,
        })
    }

    /// Says why a user header was not believed, naming the peer and the header but never its
    /// values, at most once a minute per peer (IPv6 per /64).
    fn warn(&self, request: &Request<'_>, message: &'static str) {
        let key = self
            .peers
            .limit_key(request.peer, request.headers)
            .unwrap_or_else(|| UNKNOWN_CLIENT_KEY.to_owned());
        if !self.warnings.allow(&key) {
            return;
        }
        let peer = request
            .peer
            .map_or_else(|| UNKNOWN_CLIENT_KEY.to_owned(), clientip::peer_text);
        tracing::warn!(peer = %peer, header = %self.header_text, "{message}");
    }
}

#[cfg(test)]
mod tests;
