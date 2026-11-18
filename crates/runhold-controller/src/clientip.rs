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
 * Adapted from bitgauge/src/clientip.rs at feaeac0f5634, originally GPL-3.0-or-later, Copyright (c) 2026 Roberto Leinardi.
 */

//! Which peers are trusted proxies, and a request's client address from that answer
//! (`internal/clientip`). It is the one place that reads `X-Forwarded-For`: every check that
//! needs "who is this client" or "may I believe this proxy header" asks here, whatever the auth
//! mode.
//!
//! The peer is the TCP peer, `None` when it is not known, which Go reads as a `RemoteAddr` that
//! does not parse. A link-local IPv6 peer carries its scope (Go's zone): such an address is never
//! inside a trusted network, as Go's `Prefix.Contains` refuses any zoned address.

use std::net::{IpAddr, Ipv6Addr, SocketAddr};

use http::HeaderMap;
use http::header::HeaderName;

use crate::config::IpPrefix;

/// The header a trusted proxy appends the address of its own peer to. No other forwarding header
/// is read.
pub const FORWARDED_FOR: HeaderName = HeaderName::from_static("x-forwarded-for");

/// Separates the hops of one `X-Forwarded-For` line.
const HOP_SEPARATOR: u8 = b',';

/// The IPv6 prefix a rate-limit key covers: the subnet routinely handed to a single site or host.
const IPV6_LIMIT_PREFIX_BITS: u8 = 64;

/// An address as Go's `netip.Addr` holds it: an IPv4-mapped address read as IPv4, and whether an
/// IPv6 zone came with it.
#[derive(Debug, Clone, Copy)]
struct Hop {
    addr: IpAddr,
    zoned: bool,
}

impl Hop {
    /// Go's `Unmap`: an IPv4-mapped address becomes IPv4, which has no zone.
    fn unmapped(addr: IpAddr, zoned: bool) -> Self {
        let addr = addr.to_canonical();
        Self {
            addr,
            zoned: zoned && addr.is_ipv6(),
        }
    }

    /// The TCP peer: a scope ID is the zone Go prints in `RemoteAddr`.
    fn peer(peer: SocketAddr) -> Self {
        let zoned = match peer {
            SocketAddr::V4(_) => false,
            SocketAddr::V6(v6) => v6.scope_id() != 0,
        };
        Self::unmapped(peer.ip(), zoned)
    }

    /// One `X-Forwarded-For` entry, as Go's `netip.ParseAddr` reads it: an IP address, IPv6 with
    /// an optional non-empty zone; `None` for anything else.
    fn parse(text: &str) -> Option<Self> {
        match text.split_once('%') {
            Some((address, zone)) if !zone.is_empty() => {
                let v6: Ipv6Addr = address.parse().ok()?;
                Some(Self::unmapped(IpAddr::V6(v6), true))
            }
            Some(_) => None,
            None => Some(Self::unmapped(text.parse().ok()?, false)),
        }
    }
}

/// Answers peer-trust and client-address questions for a fixed set of trusted proxy networks.
/// The default trusts nobody: every request's client is its peer and no forwarded header is
/// believed.
#[derive(Debug, Clone, Default)]
pub struct Resolver {
    trusted: Vec<IpPrefix>,
}

impl Resolver {
    /// A resolver trusting peers inside any of `trusted` (`server.trusted_proxies`).
    #[must_use]
    pub fn new(trusted: &[IpPrefix]) -> Self {
        Self {
            trusted: trusted.iter().map(|prefix| prefix.masked()).collect(),
        }
    }

    /// Whether the TCP peer is a trusted proxy. An unknown peer never is.
    #[must_use]
    pub fn peer_trusted(&self, peer: Option<SocketAddr>) -> bool {
        peer.is_some_and(|peer| self.is_trusted(Hop::peer(peer)))
    }

    /// The request's client address: the peer, unless the peer is a trusted proxy. Behind a
    /// trusted peer the `X-Forwarded-For` chain is walked from the right, the end the proxy
    /// wrote, past every hop that is itself a trusted proxy; the first that is not is the client,
    /// and the hops to its left, written by that client, are never read. When every hop is
    /// trusted the leftmost is the client, and a hop that does not parse stops the walk at the
    /// last address it could vouch for. `None` only when the peer is unknown.
    #[must_use]
    pub fn client_addr(&self, peer: Option<SocketAddr>, headers: &HeaderMap) -> Option<IpAddr> {
        peer.map(|peer| self.client(peer, headers).addr)
    }

    /// The key a per-client rate limit counts the request under: the client address, an IPv6
    /// one widened to its /64, since a single IPv6 host can pick a fresh address of its /64 for
    /// every request. `None` when the client cannot be determined.
    #[must_use]
    pub fn limit_key(&self, peer: Option<SocketAddr>, headers: &HeaderMap) -> Option<String> {
        let client = self.client(peer?, headers);
        Some(match client.addr {
            IpAddr::V4(v4) => v4.to_string(),
            IpAddr::V6(_) => IpPrefix {
                addr: client.addr,
                bits: IPV6_LIMIT_PREFIX_BITS,
            }
            .masked()
            .to_string(),
        })
    }

    fn client(&self, peer: SocketAddr, headers: &HeaderMap) -> Hop {
        let mut current = Hop::peer(peer);
        if !self.is_trusted(current) {
            return current;
        }
        let hops: Vec<&[u8]> = forwarded_hops(headers).collect();
        for hop in hops.into_iter().rev() {
            let Some(hop) = std::str::from_utf8(hop).ok().and_then(Hop::parse) else {
                return current;
            };
            current = hop;
            if !self.is_trusted(current) {
                return current;
            }
        }
        current
    }

    fn is_trusted(&self, hop: Hop) -> bool {
        !hop.zoned && self.trusted.iter().any(|prefix| prefix.contains(hop.addr))
    }
}

/// The address of the TCP peer as Go's `PeerAddr` prints it: IPv4-mapped read as IPv4, and an
/// IPv6 scope as its zone, the interface's name.
///
/// A scoped peer costs blocking sysfs reads (`zone_name`), so this belongs only on a path that
/// already runs at most once a minute per client, the reverse-proxy check's rate-limited warning;
/// never call it once per request.
#[must_use]
pub fn peer_text(peer: SocketAddr) -> String {
    let hop = Hop::peer(peer);
    match (hop.addr, peer) {
        (IpAddr::V6(v6), SocketAddr::V6(socket)) if hop.zoned => {
            format!("{v6}%{}", zone_name(socket.scope_id()))
        }
        (addr, _) => addr.to_string(),
    }
}

/// The interface an IPv6 scope ID names, as Go's zone cache answers it: the name of the
/// interface with that index, else the index in decimal.
///
/// It reads `/sys/class/net` synchronously on the calling task, with no cache, so its only caller
/// is [`peer_text`] on the rate-limited warning; a per-request use would block the runtime.
fn zone_name(scope_id: u32) -> String {
    let named = std::fs::read_dir(SYSFS_NET).ok().and_then(|interfaces| {
        interfaces.flatten().find_map(|interface| {
            let index = std::fs::read_to_string(interface.path().join("ifindex")).ok()?;
            (index.trim().parse::<u32>().ok()? == scope_id)
                .then(|| interface.file_name().to_string_lossy().into_owned())
        })
    });
    named.unwrap_or_else(|| scope_id.to_string())
}

/// Where Linux lists the network interfaces, each with its `ifindex`.
const SYSFS_NET: &str = "/sys/class/net";

/// Every `X-Forwarded-For` entry in order, across repeated header lines, each trimmed of white
/// space and the empty ones dropped.
fn forwarded_hops(headers: &HeaderMap) -> impl Iterator<Item = &[u8]> {
    headers
        .get_all(FORWARDED_FOR)
        .iter()
        .flat_map(|line| line.as_bytes().split(|byte| *byte == HOP_SEPARATOR))
        .map(crate::auth::trim_space)
        .filter(|hop| !hop.is_empty())
}

#[cfg(test)]
pub(crate) mod tests;
