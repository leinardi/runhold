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

use super::*;

fn encode_raw(payload: &str) -> String {
    RAW_URL.encode(payload)
}

/// What comes back out is what went in: the identity is carried entirely by the ID.
/// Go: `TestRoundTrip`
#[test]
fn round_trip() {
    assert_eq!(
        parse(&compose("agent-1", "media", "web")),
        Ok(WorkloadId::Compose {
            agent_id: "agent-1".to_owned(),
            project: "media".to_owned(),
            service: "web".to_owned(),
        })
    );
    assert_eq!(
        parse(&standalone("agent-1", "ctr-abc")),
        Ok(WorkloadId::Standalone {
            agent_id: "agent-1".to_owned(),
            container_id: "ctr-abc".to_owned(),
        })
    );
}

/// Every deep link shipped before v0.6 points at a bare service ID.
/// Go: `TestSwarmIDsStayBare`
#[test]
fn swarm_ids_stay_bare() {
    let service_id = "abc123def456";
    assert_eq!(swarm(service_id), service_id);
    assert_eq!(
        parse(service_id),
        Ok(WorkloadId::Swarm {
            service_id: service_id.to_owned(),
        })
    );
}

/// An ID with a separator in it is one no detail route can address.
/// Go: `TestIDsSurviveAURLPathSegment`
#[test]
fn ids_survive_a_url_path_segment() {
    for id in [
        compose("agent-1", "media/with-slash", "web?weird"),
        standalone("agent-1", "ctr/with-slash"),
    ] {
        assert!(
            !id.contains(['/', '?', '#', '%']),
            "{id:?} carries a character a path segment cannot"
        );
    }
}

/// A service ID that happens to look like a payload is still a service ID.
/// Go: `TestKindComesFromThePrefixNotTheShape`
#[test]
fn kind_comes_from_the_prefix_not_the_shape() {
    assert!(matches!(parse("eyJ2IjoxfQ"), Ok(WorkloadId::Swarm { .. })));
}

/// An ID this module could not have produced is an error, never a half-decoded identity.
/// Go: `TestMalformedIDsAreRefused`
#[test]
fn malformed_ids_are_refused() {
    let cases = [
        ("empty", String::new()),
        ("not base64", "cmp_!!!!".to_owned()),
        (
            "not an object",
            format!("cmp_{}", encode_raw(r#""just a string""#)),
        ),
        (
            "unknown version",
            format!(
                "cmp_{}",
                encode_raw(r#"{"v":99,"project":"p","service":"s"}"#)
            ),
        ),
        (
            "missing service",
            format!("cmp_{}", encode_raw(r#"{"v":1,"project":"p"}"#)),
        ),
        (
            "missing container",
            format!("ctr_{}", encode_raw(r#"{"v":1,"agentId":"a"}"#)),
        ),
        (
            "empty compose parts",
            format!("cmp_{}", encode_raw(r#"{"v":1}"#)),
        ),
    ];
    for (name, id) in cases {
        assert!(parse(&id).is_err(), "{name}: {id:?}");
    }
}

/// The wire form the console's encoder produces; HTML escaping must not creep in.
/// Go: `TestEncodingMatchesTheBrowser`
#[test]
fn encoding_matches_the_browser() {
    assert_eq!(
        compose("agent-1", "media", "web"),
        "cmp_eyJ2IjoxLCJhZ2VudElkIjoiYWdlbnQtMSIsInByb2plY3QiOiJtZWRpYSIsInNlcnZpY2UiOiJ3ZWIifQ"
    );
    assert_eq!(
        compose("agent-1", "black&white", "web<1>"),
        "cmp_eyJ2IjoxLCJhZ2VudElkIjoiYWdlbnQtMSIsInByb2plY3QiOiJibGFjayZ3aGl0ZSIsInNlcnZpY2UiOiJ3ZWI8MT4ifQ"
    );
}

/// Keys are matched in document order, the last of a key's spellings winning, as Go's
/// `json.Unmarshal` fills the payload; `ſ` folds to `s`, and a duplicate `v` is decided by its
/// last spelling too. The answers are Go's (`target/portgen-phase-m5-4/workload_id_order.txt`).
#[test]
fn keys_decode_in_document_order() {
    let cases = [
        (
            r#"{"v":1,"agentId":"n","Project":"a","project":"b","service":"s"}"#,
            Some(("b", "s")),
        ),
        (
            r#"{"v":1,"agentId":"n","project":"b","Project":"a","service":"s"}"#,
            Some(("a", "s")),
        ),
        (
            r#"{"v":1,"agentId":"n","PROJECT":"a","project":"b","proJect":"c","service":"s"}"#,
            Some(("c", "s")),
        ),
        (
            r#"{"v":1,"agentId":"n","project":"a","ſervice":"long-s","service":"s"}"#,
            Some(("a", "s")),
        ),
        (
            r#"{"v":1,"agentId":"n","project":"a","service":"s","ſervice":"long-s"}"#,
            Some(("a", "long-s")),
        ),
        (
            r#"{"v":1,"agentId":"n","project":"a","service":"s","ſervice":"long-s","SERVICE":"upper"}"#,
            Some(("a", "upper")),
        ),
        (
            r#"{"v":1,"agentId":"n","project":"a","service":"s","project":null}"#,
            Some(("a", "s")),
        ),
        (
            r#"{"V":1,"AGENTID":"n","project":"a","service":"s"}"#,
            Some(("a", "s")),
        ),
        (
            r#"{"v":1,"v":2,"agentId":"n","project":"a","service":"s"}"#,
            None,
        ),
        (
            r#"{"v":2,"v":1,"agentId":"n","project":"a","service":"s"}"#,
            Some(("a", "s")),
        ),
    ];
    for (payload, want) in cases {
        let got = parse(&format!("{COMPOSE_PREFIX}{}", encode_raw(payload)));
        match want {
            Some((project, service)) => assert_eq!(
                got,
                Ok(WorkloadId::Compose {
                    agent_id: "n".to_owned(),
                    project: project.to_owned(),
                    service: service.to_owned(),
                }),
                "{payload}"
            ),
            None => assert_eq!(
                got,
                Err(Malformed("unsupported identity version 2".to_owned())),
                "{payload}"
            ),
        }
    }
}
