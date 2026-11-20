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

//! The validator against Go's own answers (`testenv/fixtures/http/`), its negative controls, one
//! test per exception, and the contract's `nullable` rule.

// clippy's test allowance covers `#[test]` functions only, not the helpers beside them.
#![expect(
    clippy::expect_used,
    reason = "a fixture or header that does not parse fails the test"
)]

use contract::{
    Contract, DebugEndpoints, IMAGE_WILDCARD, Options, Request, Response, Rule, SpaAnswer,
};
use http::{HeaderMap, HeaderName, HeaderValue};
use serde_json::Value;

fn repository_file(relative: &str) -> std::path::PathBuf {
    std::path::Path::new(env!("CARGO_MANIFEST_DIR"))
        .join("..")
        .join(relative)
}

fn fixture(name: &str) -> Value {
    let path = repository_file("testenv/fixtures/http").join(name);
    let text = std::fs::read_to_string(&path).expect("the fixture is readable");
    serde_json::from_str(&text).expect("the fixture is JSON")
}

fn headers(pairs: &[(&str, &str)]) -> HeaderMap {
    let mut map = HeaderMap::new();
    for (name, value) in pairs {
        if !value.is_empty() {
            map.insert(
                HeaderName::from_bytes(name.as_bytes()).expect("a header name"),
                HeaderValue::from_str(value).expect("a header value"),
            );
        }
    }
    map
}

/// One exchange to validate.
struct Exchange {
    method: String,
    path: String,
    status: u16,
    headers: HeaderMap,
    body: Vec<u8>,
}

impl Exchange {
    fn new(method: &str, path: &str, status: u16, pairs: &[(&str, &str)], body: &str) -> Self {
        Self {
            method: method.to_owned(),
            path: path.to_owned(),
            status,
            headers: headers(pairs),
            body: body.as_bytes().to_vec(),
        }
    }

    fn validate(&self, options: &Options<'_>) -> Result<Rule, contract::Violation> {
        let request_headers = HeaderMap::new();
        Contract::repository().validate(
            &Request {
                method: &self.method,
                path: &self.path,
                headers: &request_headers,
            },
            &Response {
                status: self.status,
                headers: &self.headers,
                body: &self.body,
            },
            options,
        )
    }
}

fn text<'value>(row: &'value Value, key: &str) -> &'value str {
    row[key].as_str().expect("a text field")
}

/// A routing fixture row as the exchange Go recorded.
fn routing_exchange(row: &Value) -> Exchange {
    let status = u16::try_from(row["status"].as_u64().expect("a status")).expect("a status");
    Exchange::new(
        text(row, "method"),
        text(row, "path"),
        status,
        &[
            ("content-type", text(row, "contentType")),
            ("allow", text(row, "allow")),
            ("cache-control", text(row, "cacheControl")),
        ],
        text(row, "body"),
    )
}

/// Every answer of Go's router (`testenv/fixtures/http/routing.json`) is accepted, with its
/// recorded headers.
#[test]
fn every_routing_answer_of_go_is_accepted() {
    let fixture = fixture("routing.json");
    let rows = fixture["rows"].as_array().expect("rows");
    assert_eq!(rows.len(), 52);
    for row in rows {
        let exchange = routing_exchange(row);
        if let Err(violation) = exchange.validate(&Options::default()) {
            panic!("{violation}");
        }
    }
}

/// The mutations of a 405 or `HEAD` row the validator must refuse.
fn mutations(exchange: &Exchange) -> Vec<(&'static str, Exchange)> {
    let copy = |name: &'static str, change: &dyn Fn(&mut Exchange)| {
        let mut mutated = Exchange {
            method: exchange.method.clone(),
            path: exchange.path.clone(),
            status: exchange.status,
            headers: exchange.headers.clone(),
            body: exchange.body.clone(),
        };
        change(&mut mutated);
        (name, mutated)
    };
    let mut found = Vec::new();
    if exchange.headers.contains_key("allow") {
        found.push(copy("Allow dropped", &|mutated| {
            mutated.headers.remove("allow");
        }));
    }
    found.push(copy("Allow changed", &|mutated| {
        let allow = mutated
            .headers
            .get("allow")
            .map_or_else(String::new, |value| {
                format!("{}, ", value.to_str().expect("text"))
            });
        mutated.headers.insert(
            "allow",
            HeaderValue::from_str(&format!("{allow}TRACE")).expect("a header value"),
        );
    }));
    found.push(copy("Content-Type changed", &|mutated| {
        let other = if mutated.headers.contains_key("content-type") {
            "text/plain; charset=utf-8"
        } else {
            "application/json"
        };
        mutated
            .headers
            .insert("content-type", HeaderValue::from_static(other));
    }));
    if exchange.method == "HEAD" {
        found.push(copy("a body added to a HEAD", &|mutated| {
            mutated.body = br#"{"code":"x","message":"y"}"#.to_vec();
        }));
    }
    found
}

/// A mutated copy of each 405 and `HEAD` row is refused: `Allow` dropped or changed,
/// `Content-Type` changed, or a body added to a `HEAD`.
#[test]
fn a_mutated_405_or_head_answer_is_refused() {
    let fixture = fixture("routing.json");
    let mut checked = 0;
    for row in fixture["rows"].as_array().expect("rows") {
        let exchange = routing_exchange(row);
        if exchange.status != 405 && exchange.method != "HEAD" {
            continue;
        }
        for (name, mutated) in mutations(&exchange) {
            assert!(
                mutated.validate(&Options::default()).is_err(),
                "{} {}: {name} was accepted",
                exchange.method,
                exchange.path
            );
            checked += 1;
        }
    }
    assert!(checked > 60, "{checked} mutations");
}

/// The operation `GetOrHistory` served, read from Go's answer.
fn served(path: &str, body: &str) -> &'static str {
    if path == "/api/images/refresh-history/failed" {
        "/api/images/refresh-history/failed"
    } else if body.starts_with(r#"{"items""#) {
        IMAGE_WILDCARD.history
    } else {
        IMAGE_WILDCARD.image
    }
}

/// The image path table (`testenv/fixtures/http/image-paths.json`): each raw path resolves to
/// the operation Go's `GetOrHistory` served, and Go's answer is valid for it. M5 phase 8 replays
/// the same table against the axum router.
#[test]
fn image_paths_resolve_as_get_or_history_does() {
    let fixture = fixture("image-paths.json");
    let rows = fixture["rows"].as_array().expect("rows");
    assert!(rows.len() >= 16, "{} rows", rows.len());
    for row in rows {
        let (path, body) = (text(row, "path"), text(row, "body"));
        let status = u16::try_from(row["status"].as_u64().expect("a status")).expect("a status");
        let exchange = Exchange::new(
            "GET",
            path,
            status,
            &[("content-type", text(row, "contentType"))],
            body,
        );
        let rule = exchange
            .validate(&Options::default())
            .unwrap_or_else(|violation| panic!("{violation}"));
        assert_eq!(
            rule,
            Rule::Operation {
                method: "GET".to_owned(),
                path: served(path, body).to_owned(),
                status,
            },
            "{path}"
        );
    }
}

const JSON: (&str, &str) = ("content-type", "application/json");
const NO_STORE: (&str, &str) = ("cache-control", "no-store");
const ME: &str = r#"{"subject":"anon","displayName":"Anonymous","role":"admin","source":"none"}"#;

/// The negative controls, one per failure kind: an unknown path answered 200, an undocumented
/// status, a body the schema refuses, and a content type the operation does not list.
#[test]
fn each_kind_of_failure_is_refused() {
    let options = Options::default();
    assert!(
        Exchange::new("GET", "/api/me", 200, &[JSON, NO_STORE], ME)
            .validate(&options)
            .is_ok(),
        "the control itself"
    );
    let agent = |enrolled_at: &str| {
        format!(
            r#"[{{"agentId":"11111111-1111-4111-8111-111111111111","hostname":"h","displayName":"h","os":"linux","arch":"amd64","engineVersion":"27.0.0","status":"online","enrolledAt":"{enrolled_at}"}}]"#
        )
    };
    assert_eq!(
        Exchange::new(
            "GET",
            "/api/agents",
            200,
            &[JSON, NO_STORE],
            &agent("2026-11-20T10:00:00Z")
        )
        .validate(&options)
        .map(|_rule| ())
        .map_err(|violation| violation.to_string()),
        Ok(()),
        "the timestamp control"
    );
    for (name, exchange) in [
        (
            "unknown path",
            Exchange::new("GET", "/api/no-such-route", 200, &[JSON, NO_STORE], ME),
        ),
        (
            "undocumented status",
            Exchange::new("GET", "/api/me", 418, &[JSON, NO_STORE], ME),
        ),
        (
            "schema violation",
            Exchange::new(
                "GET",
                "/api/me",
                200,
                &[JSON, NO_STORE],
                r#"{"subject":1,"displayName":"Anonymous","role":"admin","source":"none"}"#,
            ),
        ),
        (
            "wrong content type",
            Exchange::new(
                "GET",
                "/api/me",
                200,
                &[("content-type", "text/plain"), NO_STORE],
                ME,
            ),
        ),
        (
            "a timestamp that is not RFC 3339",
            Exchange::new(
                "GET",
                "/api/agents",
                200,
                &[JSON, NO_STORE],
                &agent("2026-11-20 10:00:00"),
            ),
        ),
        (
            "not JSON",
            Exchange::new("GET", "/api/me", 200, &[JSON, NO_STORE], "{"),
        ),
        (
            "a body where none is documented",
            Exchange::new("POST", "/api/agents/a-1/revoke", 204, &[], "{}"),
        ),
    ] {
        assert!(exchange.validate(&options).is_err(), "{name} was accepted");
    }
}

/// The debug route is the test-only rule only when the caller says it is mounted; otherwise its
/// path must answer the JSON 404.
#[test]
fn the_debug_route_needs_the_flag() {
    let created = Exchange::new(
        "POST",
        "/api/_debug/audit",
        201,
        &[JSON, NO_STORE],
        r#"{"status":"ok"}"#,
    );
    let on = Options {
        debug_endpoints: DebugEndpoints::On,
        ..Options::default()
    };
    assert_eq!(created.validate(&on), Ok(Rule::TestOnly { status: 201 }));
    assert!(created.validate(&Options::default()).is_err());
    let absent = Exchange::new(
        "POST",
        "/api/_debug/audit",
        404,
        &[JSON, NO_STORE],
        r#"{"code":"not_found","message":"resource not found"}"#,
    );
    assert_eq!(absent.validate(&Options::default()), Ok(Rule::NotFound));
    let wrong = Exchange::new(
        "POST",
        "/api/_debug/audit",
        201,
        &[JSON, NO_STORE],
        r#"{"status":"ok","extra":1}"#,
    );
    assert!(wrong.validate(&on).is_err(), "the local schema is closed");
}

/// A 501 is accepted only for a route on the pending list.
#[test]
fn a_501_needs_the_pending_list() {
    let pending = Exchange::new(
        "GET",
        "/api/services",
        501,
        &[JSON, NO_STORE],
        r#"{"code":"not_implemented","message":"not implemented yet"}"#,
    );
    assert!(pending.validate(&Options::default()).is_err());
    let listed = [("GET", "/api/services")];
    let options = Options {
        pending: &listed,
        ..Options::default()
    };
    assert_eq!(
        pending.validate(&options),
        Ok(Rule::Pending {
            method: "GET".to_owned(),
            pattern: "/api/services".to_owned(),
        })
    );
    // The SPA catch-all, pending as `* /*`.
    let spa = Exchange::new(
        "GET",
        "/",
        501,
        &[JSON],
        r#"{"code":"not_implemented","message":"not implemented yet"}"#,
    );
    assert!(spa.validate(&Options::default()).is_err());
    let catch_all = [("*", "/*")];
    assert!(
        spa.validate(&Options {
            pending: &catch_all,
            ..Options::default()
        })
        .is_ok()
    );
}

/// A JSON 405 without its `Allow` is refused.
#[test]
fn a_405_without_allow_is_refused() {
    let body = r#"{"code":"method_not_allowed","message":"method not allowed for this resource"}"#;
    let with = Exchange::new(
        "PUT",
        "/api/me",
        405,
        &[JSON, NO_STORE, ("allow", "GET, HEAD")],
        body,
    );
    assert_eq!(
        with.validate(&Options::default()),
        Ok(Rule::MethodNotAllowed {
            allow: "GET, HEAD".to_owned()
        })
    );
    let without = Exchange::new("PUT", "/api/me", 405, &[JSON, NO_STORE], body);
    assert!(without.validate(&Options::default()).is_err());
}

/// hyper's 400 and 431 (difference 7) are accepted only from a call that opts out by name.
#[test]
fn a_hyper_level_answer_needs_an_opt_out() {
    let exchange = Exchange::new("GET", "/api/me", 431, &[], "");
    assert!(exchange.validate(&Options::default()).is_err());
    assert_eq!(
        exchange.validate(&Options {
            opt_out: Some("oversized head"),
            ..Options::default()
        }),
        Ok(Rule::OptedOut {
            call: "oversized head".to_owned()
        })
    );
}

/// `/metrics` is the spec's operation where the caller mounts it, and the SPA's otherwise.
#[test]
fn metrics_answer_where_they_are_mounted() {
    let scrape = Exchange::new(
        "GET",
        "/internal/metrics",
        200,
        &[("content-type", "text/plain; version=0.0.4; charset=utf-8")],
        "# HELP x\n",
    );
    assert!(scrape.validate(&Options::default()).is_err());
    assert!(
        scrape
            .validate(&Options {
                metrics_path: Some("/internal/metrics"),
                ..Options::default()
            })
            .is_ok()
    );
    let index = Exchange::new(
        "GET",
        "/metrics",
        200,
        &[
            ("content-type", "text/html; charset=utf-8"),
            ("cache-control", "no-cache"),
        ],
        "<html></html>",
    );
    assert_eq!(
        index.validate(&Options::default()),
        Ok(Rule::Spa(SpaAnswer::Index))
    );
}

/// The keys walk names a key the schema does not declare, and leaves a map's keys alone.
#[test]
fn an_undeclared_key_is_named() {
    let request_headers = HeaderMap::new();
    let response_headers = headers(&[JSON, NO_STORE]);
    let request = Request {
        method: "GET",
        path: "/api/me",
        headers: &request_headers,
    };
    let body =
        br#"{"subject":"anon","displayName":"Anonymous","role":"admin","source":"none","extra":1}"#;
    let keys = Contract::repository()
        .undeclared_keys(
            &request,
            &Response {
                status: 200,
                headers: &response_headers,
                body,
            },
            &Options::default(),
        )
        .expect("an operation");
    assert_eq!(keys, ["$.extra"]);
}

/// The `nullable` keyword, which a 3.1 document's JSON Schema 2020-12 ignores, appears in no
/// schema position; a property named `nullable` is a key of `properties`, not the keyword.
fn nullable_paths(value: &Value, path: &str, found: &mut Vec<String>) {
    match value {
        Value::Object(object) => {
            for (key, child) in object {
                let at = format!("{path}/{key}");
                if key == "nullable" {
                    found.push(at.clone());
                }
                if key == "properties"
                    && let Some(properties) = child.as_object()
                {
                    for (name, property) in properties {
                        nullable_paths(property, &format!("{at}/{name}"), found);
                    }
                    continue;
                }
                nullable_paths(child, &at, found);
            }
        }
        Value::Array(items) => {
            for (index, item) in items.iter().enumerate() {
                nullable_paths(item, &format!("{path}/{index}"), found);
            }
        }
        Value::Null | Value::Bool(_) | Value::Number(_) | Value::String(_) => {}
    }
}

/// Go: `TestOpenAPIDeclaresNullWithTypesNotNullable`
#[test]
fn the_contract_declares_null_with_types_not_nullable() {
    let mut found = Vec::new();
    nullable_paths(Contract::repository().document(), "", &mut found);
    assert!(
        found.is_empty(),
        "declare the null in `type` (or a oneOf branch) instead: {found:?}"
    );
    let mut control = Vec::new();
    nullable_paths(
        &serde_json::json!({"a": {"nullable": true}, "properties": {"nullable": {"type": "string"}}}),
        "",
        &mut control,
    );
    assert_eq!(control, ["/a/nullable"]);
}

/// A contract without the two image paths the wildcard stands for does not load.
#[test]
fn a_contract_without_the_image_paths_does_not_load() {
    let mut spec = Contract::repository().document().clone();
    spec["paths"]
        .as_object_mut()
        .expect("paths")
        .remove(IMAGE_WILDCARD.history);
    let error = Contract::from_value(spec).expect_err("refused");
    assert!(error.to_string().contains("image wildcard"), "{error}");
}
