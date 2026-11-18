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

//! A CIDR network as `clientip.ParsePrefixes` reads one: the text trimmed, then Go's
//! `netip.ParsePrefix` rules (a `/`, decimal bits without a sign or a leading zero, no IPv6
//! zone). The address itself is `std::net`'s, which, like Go's, refuses an IPv4 octet with a
//! leading zero.

use std::net::{IpAddr, Ipv6Addr};

/// A network address and its prefix length; the address may have host bits set (`10.0.0.1/24`),
/// as Go's `netip.Prefix` keeps them.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
pub struct IpPrefix {
    /// The address as written.
    pub addr: IpAddr,
    /// The prefix length: at most 32 for IPv4, 128 for IPv6.
    pub bits: u8,
}

impl IpPrefix {
    /// Parses `text` (trimmed of white space first) as Go's `netip.ParsePrefix` does.
    ///
    /// # Errors
    ///
    /// Go's reason, prefixed as Go's error is: `netip.ParsePrefix("10.0.0.1"): no '/'`.
    pub fn parse(text: &str) -> Result<Self, String> {
        let trimmed = text.trim();
        let failed = |reason: &str| format!("netip.ParsePrefix({trimmed:?}): {reason}");
        let Some((address, bits)) = trimmed.rsplit_once('/') else {
            return Err(failed("no '/'"));
        };
        let addr = match address.split_once('%') {
            Some((ip, zone)) => {
                return Err(if ip.parse::<Ipv6Addr>().is_ok() && !zone.is_empty() {
                    failed("IPv6 zones cannot be present in a prefix")
                } else {
                    failed(&format!("ParseAddr({address:?}): unable to parse IP"))
                });
            }
            None => address
                .parse::<IpAddr>()
                .map_err(|_| failed(&format!("ParseAddr({address:?}): unable to parse IP")))?,
        };
        let bad_bits = || failed(&format!("bad bits after slash: {bits:?}"));
        if bits.is_empty()
            || !bits.bytes().all(|byte| byte.is_ascii_digit())
            || (bits.len() > 1 && bits.starts_with('0'))
        {
            return Err(bad_bits());
        }
        let max = if addr.is_ipv4() { 32 } else { 128 };
        match bits.parse::<u8>() {
            Ok(bits) if bits <= max => Ok(Self { addr, bits }),
            Ok(_) | Err(_) => Err(failed("prefix length out of range")),
        }
    }
}
