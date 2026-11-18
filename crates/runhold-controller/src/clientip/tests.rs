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
 * Adapted from bitgauge/src/clientip/tests.rs at feaeac0f5634, originally GPL-3.0-or-later, Copyright (c) 2026 Roberto Leinardi.
 */

//! The Go clientip tests, ported; each names the Go test it maps to.

use std::net::{IpAddr, SocketAddr, SocketAddrV6};

use http::{HeaderMap, HeaderValue};

use super::*;

/// A resolver trusting `cidrs`, parsed as `clientip.ParsePrefixes` parses them.
pub(crate) fn resolver(cidrs: &[&str]) -> Resolver {
    let prefixes: Vec<IpPrefix> = cidrs
        .iter()
        .map(|cidr| IpPrefix::parse(cidr).expect("a CIDR"))
        .collect();
    Resolver::new(&prefixes)
}

/// The TCP peer Go's `RemoteAddr` names: a zone becomes a scope ID no interface has, and text that
/// is not an address with a port is an unknown peer.
pub(crate) fn peer(remote_addr: &str) -> Option<SocketAddr> {
    if let Some((zoned, port)) = remote_addr
        .strip_prefix('[')
        .and_then(|rest| rest.split_once("]:"))
        && let Some((address, _zone)) = zoned.split_once('%')
    {
        let address = address.parse().expect("an IPv6 address");
        let port = port.parse().expect("a port");
        return Some(SocketAddr::V6(SocketAddrV6::new(address, port, 0, 999_999)));
    }
    remote_addr.parse().ok()
}

/// Headers with one `X-Forwarded-For` line per entry of `lines`.
pub(crate) fn forwarded(lines: &[&str]) -> HeaderMap {
    let mut headers = HeaderMap::new();
    for line in lines {
        headers.append(
            FORWARDED_FOR,
            HeaderValue::from_str(line).expect("a header value"),
        );
    }
    headers
}

fn address(text: &str) -> IpAddr {
    text.parse().expect("an address")
}

/// Go: `TestClientAddr`
#[test]
fn client_addr() {
    let trusting = resolver(&["10.0.0.0/24", "fd00::/64"]);
    let cases: [(&str, &Resolver, &str, &[&str], &str); 12] = [
        (
            "untrusted_peer_ignores_header",
            &trusting,
            "198.51.100.7:4000",
            &["203.0.113.9"],
            "198.51.100.7",
        ),
        (
            "no_trust_configured",
            &Resolver::new(&[]),
            "10.0.0.2:4000",
            &["203.0.113.9"],
            "10.0.0.2",
        ),
        (
            "nil_resolver_trusts_nobody",
            &Resolver::default(),
            "10.0.0.2:4000",
            &["203.0.113.9"],
            "10.0.0.2",
        ),
        (
            "trusted_peer_no_header",
            &trusting,
            "10.0.0.2:4000",
            &[],
            "10.0.0.2",
        ),
        (
            "trusted_peer_one_hop",
            &trusting,
            "10.0.0.2:4000",
            &["203.0.113.9"],
            "203.0.113.9",
        ),
        (
            // The client wrote 1.2.3.4 itself; the proxy appended the address it saw.
            "spoofed_left_entries_ignored",
            &trusting,
            "10.0.0.2:4000",
            &["1.2.3.4, 203.0.113.9"],
            "203.0.113.9",
        ),
        (
            "chained_trusted_proxies",
            &trusting,
            "10.0.0.2:4000",
            &["203.0.113.9, 10.0.0.3"],
            "203.0.113.9",
        ),
        (
            "repeated_header_lines",
            &trusting,
            "10.0.0.2:4000",
            &["1.2.3.4", "203.0.113.9, 10.0.0.3"],
            "203.0.113.9",
        ),
        (
            "all_hops_trusted",
            &trusting,
            "10.0.0.2:4000",
            &["10.0.0.4, 10.0.0.3"],
            "10.0.0.4",
        ),
        (
            "unparseable_hop_stops_walk",
            &trusting,
            "10.0.0.2:4000",
            &["garbage, 10.0.0.3"],
            "10.0.0.3",
        ),
        (
            "ipv6_peer_trusted",
            &trusting,
            "[fd00::1]:4000",
            &["2001:db8::5"],
            "2001:db8::5",
        ),
        (
            "ipv4_mapped_peer",
            &trusting,
            "[::ffff:10.0.0.2]:4000",
            &["203.0.113.9"],
            "203.0.113.9",
        ),
    ];
    for (name, resolver, remote_addr, lines, want) in cases {
        let got = resolver.client_addr(peer(remote_addr), &forwarded(lines));
        assert_eq!(got, Some(address(want)), "{name}");
    }
}

/// Go: `TestClientAddr_UnparseableRemoteAddr`
#[test]
fn client_addr_unparseable_remote_addr() {
    let got =
        resolver(&["0.0.0.0/0"]).client_addr(peer("not-an-address"), &forwarded(&["203.0.113.9"]));
    assert_eq!(got, None);
}

/// Go: `TestPeerTrusted`
#[test]
fn peer_trusted() {
    let trusting = resolver(&["10.0.0.0/24"]);
    for (remote_addr, want) in [
        ("10.0.0.2:4000", true),
        ("10.0.1.2:4000", false),
        ("[::ffff:10.0.0.2]:4000", true),
        ("not-an-address", false),
    ] {
        assert_eq!(
            trusting.peer_trusted(peer(remote_addr)),
            want,
            "{remote_addr}"
        );
    }
}

/// Go: `TestParsePrefixes_RejectsBareAddress`
#[test]
fn parse_prefixes_rejects_bare_address() {
    assert!(IpPrefix::parse("10.0.0.1").is_err());
}

/// Go: `TestLimitKey`
#[test]
fn limit_key() {
    let trusting = resolver(&["10.0.0.0/24"]);
    for (name, remote_addr, forwarded_for, want) in [
        ("ipv4_peer", "198.51.100.7:4000", "", "198.51.100.7"),
        (
            "ipv4_behind_proxy",
            "10.0.0.2:4000",
            "203.0.113.9",
            "203.0.113.9",
        ),
        (
            "ipv6_widened_to_64",
            "[2001:db8:1:2:3:4:5:6]:4000",
            "",
            "2001:db8:1:2::/64",
        ),
        ("ipv6_with_zone", "[fe80::1%eth0]:4000", "", "fe80::/64"),
        (
            "ipv4_mapped_is_ipv4",
            "[::ffff:198.51.100.7]:4000",
            "",
            "198.51.100.7",
        ),
    ] {
        let lines: &[&str] = if forwarded_for.is_empty() {
            &[]
        } else {
            &[forwarded_for]
        };
        let got = trusting.limit_key(peer(remote_addr), &forwarded(lines));
        assert_eq!(got.as_deref(), Some(want), "{name}");
    }
}

/// A zoned address is never inside a trusted network, as Go's `Prefix.Contains` answers: a
/// link-local peer with a scope is not trusted even by `fe80::/10`, and a zoned hop behind a
/// trusted proxy is the client.
#[test]
fn a_zoned_address_is_never_trusted() {
    let trusting = resolver(&["fe80::/10", "10.0.0.0/24"]);
    assert!(!trusting.peer_trusted(peer("[fe80::1%eth0]:4000")));
    assert!(trusting.peer_trusted(peer("[fe80::1]:4000")));
    let got = trusting.client_addr(
        peer("10.0.0.2:4000"),
        &forwarded(&["fe80::9%eth0, fe80::7"]),
    );
    assert_eq!(got, Some(address("fe80::9")));
    // An empty zone does not parse, so the walk stops at the last hop it could vouch for.
    let got = trusting.client_addr(peer("10.0.0.2:4000"), &forwarded(&["fe80::9%, fe80::7"]));
    assert_eq!(got, Some(address("fe80::7")));
    // A scope no interface has is printed as its number, as Go's zone cache does.
    assert_eq!(
        peer_text(peer("[fe80::1%eth0]:4000").expect("a peer")),
        "fe80::1%999999"
    );
}

/// A scope is printed as its interface's name, as Go prints the zone; where sysfs does not list
/// the loopback interface, as its number.
#[test]
fn a_scope_is_printed_as_its_interface() {
    let listed = std::fs::read_to_string("/sys/class/net/lo/ifindex")
        .ok()
        .and_then(|index| index.trim().parse::<u32>().ok());
    let index = listed.unwrap_or(1);
    let peer = SocketAddr::V6(SocketAddrV6::new(
        "fe80::1".parse().expect("an IPv6 address"),
        4000,
        0,
        index,
    ));
    let want = if listed.is_some() {
        "fe80::1%lo".to_owned()
    } else {
        format!("fe80::1%{index}")
    };
    assert_eq!(peer_text(peer), want);
    assert_eq!(peer_text(SocketAddr::from(([10, 0, 0, 1], 80))), "10.0.0.1");
}

/// Blank entries, from empty lines or doubled commas, are skipped rather than stopping the walk,
/// as Go skips them.
#[test]
fn blank_hops_are_skipped() {
    let trusting = resolver(&["10.0.0.0/24"]);
    let got = trusting.client_addr(
        peer("10.0.0.2:4000"),
        &forwarded(&["203.0.113.9 ,, ", "", " 10.0.0.3"]),
    );
    assert_eq!(got, Some(address("203.0.113.9")));
}
