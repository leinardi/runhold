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

//! The Go reverseproxy tests, ported on the check's decision.

use super::*;
use crate::auth::tests::{TestRequest, capture_logs};
use crate::clientip::tests::resolver;

fn role_map(entries: &[(&str, &str)]) -> BTreeMap<String, String> {
    entries
        .iter()
        .map(|(actor, role)| ((*actor).to_owned(), (*role).to_owned()))
        .collect()
}

const UNAUTHENTICATED: Denial = Denial::Unauthenticated { challenge: None };

/// Go: `TestMiddleware_UntrustedPeerIsRejected`
#[test]
fn untrusted_peer_is_rejected() {
    for (name, peers) in [
        ("peer_outside_trusted_network", resolver(&["10.0.0.0/8"])),
        ("no_trusted_proxies", Resolver::new(&[])),
        ("nil_resolver", Resolver::default()),
    ] {
        let check = ReverseProxy::new("", role_map(&[("alice", "admin")]), peers);
        let request = TestRequest::from("198.51.100.7:4000").header("x-forwarded-user", "alice");
        assert_eq!(
            check.authenticate(&request.view()),
            Err(UNAUTHENTICATED),
            "{name}"
        );
    }
}

/// Go: `TestMiddleware`
#[test]
fn authenticates_the_trusted_header() {
    let check = ReverseProxy::new(
        "",
        role_map(&[("alice", "admin"), ("bob", "viewer")]),
        resolver(&["192.0.2.0/24"]),
    );
    let identity = |actor: &str, role| {
        Ok(Identity {
            actor: actor.to_owned(),
            role,
            source: Source::ReverseProxy,
        })
    };
    let cases: [(&str, &[&str], Result<Identity, Denial>); 9] = [
        ("no_header_401", &[], Err(UNAUTHENTICATED)),
        ("empty_header_401", &[""], Err(UNAUTHENTICATED)),
        (
            "alice_gets_admin",
            &["alice"],
            identity("alice", Role::Admin),
        ),
        ("bob_gets_viewer", &["bob"], identity("bob", Role::Viewer)),
        (
            "unknown_gets_viewer",
            &["charlie"],
            identity("charlie", Role::Viewer),
        ),
        // A proxy that appends leaves the client's value beside its own; neither is believed,
        // whichever comes first.
        (
            "repeated_header_401",
            &["alice", "bob"],
            Err(UNAUTHENTICATED),
        ),
        (
            "repeated_same_value_401",
            &["bob", "bob"],
            Err(UNAUTHENTICATED),
        ),
        ("comma_value_401", &["alice, bob"], Err(UNAUTHENTICATED)),
        ("comma_only_401", &[","], Err(UNAUTHENTICATED)),
    ];
    for (name, values, want) in cases {
        let request = values
            .iter()
            .fold(TestRequest::from("192.0.2.1:1234"), |request, value| {
                request.header("x-forwarded-user", value)
            });
        assert_eq!(check.authenticate(&request.view()), want, "{name}");
    }
    assert_eq!(Source::ReverseProxy.as_str(), "reverse_proxy");
}

/// Go: `TestMiddleware_CustomHeader`
#[test]
fn custom_header() {
    let check = ReverseProxy::new(
        "X-Remote-User",
        BTreeMap::new(),
        resolver(&["192.0.2.0/24"]),
    );
    let request = TestRequest::from("192.0.2.1:1234").header("x-remote-user", "dave");
    let got = check.authenticate(&request.view());
    assert_eq!(got.map(|identity| identity.actor), Ok("dave".to_owned()));
    let default = TestRequest::from("192.0.2.1:1234").header("x-forwarded-user", "dave");
    assert_eq!(check.authenticate(&default.view()), Err(UNAUTHENTICATED));
}

/// Go: `TestMiddleware_UntrustedPeerIsLogged`
#[test]
fn untrusted_peer_is_logged() {
    let (logs, _guard) = capture_logs();
    let check = ReverseProxy::new("", BTreeMap::new(), resolver(&["10.0.0.0/8"]));
    let send = |peer: &str| {
        let request = TestRequest::from(peer).header("x-forwarded-user", "alice");
        let _ = check.authenticate(&request.view());
    };
    for _ in 0..5 {
        send("[::1]:4000");
    }
    // A host rotating addresses within its /64 is still one peer.
    send("[2001:db8:1:2::1]:4000");
    send("[2001:db8:1:2::ffff]:4000");
    send("198.51.100.7:4000");
    let text = logs.text();
    let lines: Vec<&str> = text.lines().collect();
    assert_eq!(lines.len(), 3, "want one line per peer: {lines:?}");
    for (line, peer) in lines
        .iter()
        .zip(["peer=::1", "peer=2001:db8:1:2::1", "peer=198.51.100.7"])
    {
        assert!(
            line.contains(peer) && line.contains("header=X-Forwarded-User"),
            "{line:?} does not name {peer} and the header"
        );
        assert!(line.contains(UNTRUSTED_PEER_MESSAGE), "{line:?}");
        assert!(!line.contains("alice"), "{line:?} names the user");
    }
}

/// Go: `TestMiddleware_AmbiguousHeaderIsLogged`
#[test]
fn ambiguous_header_is_logged() {
    let (logs, _guard) = capture_logs();
    let check = ReverseProxy::new("", BTreeMap::new(), resolver(&["192.0.2.0/24"]));
    let request = TestRequest::from("192.0.2.1:1234")
        .header("x-forwarded-user", "mallory")
        .header("x-forwarded-user", "alice");
    assert_eq!(check.authenticate(&request.view()), Err(UNAUTHENTICATED));
    let text = logs.text();
    let lines: Vec<&str> = text.lines().collect();
    assert_eq!(lines.len(), 1, "{lines:?}");
    assert!(
        lines[0].contains("peer=192.0.2.1")
            && lines[0].contains("header=X-Forwarded-User")
            && lines[0].contains("repeated or merged"),
        "{:?}",
        lines[0]
    );
    assert!(
        !lines[0].contains("alice") && !lines[0].contains("mallory"),
        "{:?}",
        lines[0]
    );
}

/// A header name that cannot be one is carried by no request, so nobody authenticates.
#[test]
fn an_invalid_header_name_authenticates_nobody() {
    let check = ReverseProxy::new("X User", BTreeMap::new(), resolver(&["192.0.2.0/24"]));
    let request = TestRequest::from("192.0.2.1:1234").header("x-forwarded-user", "alice");
    assert_eq!(check.authenticate(&request.view()), Err(UNAUTHENTICATED));
}

/// A user name that is not UTF-8 authenticates nobody, where Go took its bytes as the actor
/// (difference 21): two such names must never become one actor.
#[test]
fn a_non_utf8_user_authenticates_nobody() {
    let check = ReverseProxy::new("", BTreeMap::new(), resolver(&["192.0.2.0/24"]));
    let request =
        TestRequest::from("192.0.2.1:1234").header_bytes("x-forwarded-user", b"al\xe2\x82ice");
    assert_eq!(check.authenticate(&request.view()), Err(UNAUTHENTICATED));
}
