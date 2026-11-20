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

//! The router on the route table: Go's routing answers replayed (`testenv/fixtures/http/`), the
//! route table against `api/openapi.yaml` both ways, the pending list, and `internal/server`'s
//! routing and probe tests; and the helpers the other HTTP tests drive the router with.

use std::collections::BTreeSet;
use std::io::Write as _;
use std::net::SocketAddr;

use axum::body::Body;
use bytes::Bytes;
use http::{HeaderMap, Method, Request, StatusCode};
use http_body_util::BodyExt as _;
use serde_json::Value;
use service_kit::http::Peer;
use tower_service::Service as _;

use super::*;
use crate::http::auth::Authenticator;
use crate::http::body;

/// The repository's root.
pub(crate) fn repo_root() -> std::path::PathBuf {
    std::path::Path::new(env!("CARGO_MANIFEST_DIR")).join("../..")
}

/// A fixture of `testenv/fixtures/http/`, parsed.
pub(crate) fn fixture(name: &str) -> Value {
    let path = repo_root().join("testenv/fixtures/http").join(name);
    let text = std::fs::read_to_string(&path).expect("the fixture is readable");
    serde_json::from_str(&text).expect("the fixture is JSON")
}

/// The router over `options`' table, authenticating with `checks`.
pub(crate) fn router(options: &TableOptions, checks: Authenticator) -> axum::Router {
    checked(App::new(route_table(options), checks, Services::detached()))
}

/// What the contract checks a router's answers with: its debug route, where its `/metrics`
/// mounts, and its pending routes (the `PENDING` list, which the table is held to).
#[derive(Debug, Clone)]
pub(crate) struct Expected {
    debug_endpoints: contract::DebugEndpoints,
    metrics_path: Option<String>,
    pending: Vec<(String, String)>,
}

impl Expected {
    /// What `app`'s table mounts.
    pub(crate) fn of(app: &App) -> Self {
        let routes: Vec<&Route> = app.api.routes.iter().chain(&app.top.routes).collect();
        let debug = routes
            .iter()
            .any(|route| matches!(route.handler, Handler::DebugAudit));
        let metrics_path = app
            .top
            .routes
            .iter()
            .find(|route| {
                matches!(route.methods, Methods::One(_))
                    && !["/healthz", "/readyz"].contains(&route.pattern.as_str())
            })
            .map(|route| route.pattern.clone());
        let pending = routes
            .iter()
            .filter(|route| matches!(route.handler, Handler::Pending(_)))
            .map(|route| {
                let method = match &route.methods {
                    Methods::One(method) => method.as_str().to_owned(),
                    Methods::Any => "*".to_owned(),
                };
                (method, route.pattern.clone())
            })
            .collect();
        Self {
            debug_endpoints: if debug {
                contract::DebugEndpoints::On
            } else {
                contract::DebugEndpoints::Off
            },
            metrics_path,
            pending,
        }
    }

    /// Calls `check` with the contract's options for this router.
    pub(crate) fn with_options<T>(&self, check: impl FnOnce(&contract::Options<'_>) -> T) -> T {
        let pending: Vec<(&str, &str)> = self
            .pending
            .iter()
            .map(|(method, pattern)| (method.as_str(), pattern.as_str()))
            .collect();
        check(&contract::Options {
            debug_endpoints: self.debug_endpoints,
            metrics_path: self.metrics_path.as_deref(),
            pending: &pending,
            opt_out: None,
        })
    }
}

/// `app`'s router, every answer checked against `api/openapi.yaml` before the test reads it:
/// a violation fails the test that received it. A `HEAD` answer is checked without its body,
/// which the server drops on the wire.
pub(crate) fn checked(app: App) -> axum::Router {
    let expected = Expected::of(&app);
    let inner = app.into_router();
    axum::Router::new().fallback(move |request: Request<Body>| {
        let (mut inner, expected) = (inner.clone(), expected.clone());
        async move {
            let method = request.method().as_str().to_owned();
            let target = request.uri().path_and_query().map_or_else(
                || request.uri().path().to_owned(),
                |target| target.as_str().to_owned(),
            );
            let request_headers = request.headers().clone();
            let response = inner.call(request).await.expect("the router is infallible");
            let (head, body) = response.into_parts();
            let bytes = body.collect().await.expect("a body").to_bytes();
            let wire: &[u8] = if method == "HEAD" { &[] } else { &bytes };
            let verdict = expected.with_options(|options| {
                contract::Contract::repository().validate(
                    &contract::Request {
                        method: &method,
                        path: &target,
                        headers: &request_headers,
                    },
                    &contract::Response {
                        status: head.status.as_u16(),
                        headers: &head.headers,
                        body: wire,
                    },
                    options,
                )
            });
            if let Err(violation) = verdict {
                panic!("the contract refuses the answer: {violation}");
            }
            http::Response::from_parts(head, Body::from(bytes))
        }
    })
}

/// The router of `auth.mode: none`, the debug route and `/metrics` as `options` say.
pub(crate) fn open_router(options: &TableOptions) -> axum::Router {
    router(options, Authenticator::None)
}

/// A request from a loopback peer.
pub(crate) fn request(method: &str, path: &str) -> http::request::Builder {
    Request::builder()
        .method(method)
        .uri(path)
        .extension(Peer(SocketAddr::from(([127, 0, 0, 1], 40_000))))
}

/// What the router answered: the status, the headers and the body as text.
#[derive(Debug)]
pub(crate) struct Answer {
    pub(crate) status: StatusCode,
    pub(crate) headers: HeaderMap,
    pub(crate) body: String,
}

impl Answer {
    pub(crate) fn header(&self, name: &str) -> &str {
        self.headers
            .get(name)
            .map_or("", |value| value.to_str().expect("a text header"))
    }

    pub(crate) fn code(&self) -> String {
        serde_json::from_str::<Value>(&self.body)
            .ok()
            .and_then(|value| value["code"].as_str().map(str::to_owned))
            .unwrap_or_default()
    }
}

/// Sends `request` through `router` as the server does.
pub(crate) async fn send(router: &axum::Router, request: Request<Body>) -> Answer {
    let mut service = router.clone();
    let response = service
        .call(request)
        .await
        .expect("the router is infallible");
    let (head, body) = response.into_parts();
    let bytes = body.collect().await.expect("a body").to_bytes();
    Answer {
        status: head.status,
        headers: head.headers,
        body: String::from_utf8(bytes.to_vec()).expect("UTF-8"),
    }
}

/// `method path` with no body.
pub(crate) async fn call(router: &axum::Router, method: &str, path: &str) -> Answer {
    send(
        router,
        request(method, path)
            .body(Body::empty())
            .expect("a request"),
    )
    .await
}

fn text<'value>(row: &'value Value, key: &str) -> &'value str {
    row[key].as_str().expect("a text field")
}

/// What Go's router answers, unknown paths, wrong methods and `HEAD` included
/// (`testenv/fixtures/http/routing.json`), the router answers alike. A row the SPA catch-all
/// answered in Go is the pending catch-all here: 501, still with the security headers.
#[tokio::test]
async fn the_router_answers_as_gos_does() {
    let fixture = fixture("routing.json");
    let router = open_router(&TableOptions::default());
    for row in fixture["rows"].as_array().expect("rows") {
        let (method, path) = (text(row, "method"), text(row, "path"));
        let answer = call(&router, method, path).await;
        let context = format!("{method} {path}: {answer:?}");
        assert_eq!(
            answer.header("x-content-type-options"),
            "nosniff",
            "{context}"
        );
        if text(row, "contentType").starts_with("text/html") {
            assert_eq!(answer.status, StatusCode::NOT_IMPLEMENTED, "{context}");
            if method != "HEAD" {
                assert_eq!(answer.code(), "not_implemented", "{context}");
            }
            assert_eq!(answer.header("cache-control"), "", "{context}");
            continue;
        }
        let status = u16::try_from(row["status"].as_u64().expect("a status")).expect("a status");
        assert_eq!(answer.status.as_u16(), status, "{context}");
        for (key, header) in [
            ("contentType", "content-type"),
            ("allow", "allow"),
            ("cacheControl", "cache-control"),
        ] {
            assert_eq!(answer.header(header), text(row, key), "{context}: {header}");
        }
        // The server drops a HEAD answer's body on the wire, as net/http does.
        if method != "HEAD" {
            assert_eq!(answer.body, text(row, "body"), "{context}");
        }
    }
}

/// The options of Go's `newOpenAPIRouteTestHandler`: `/metrics` at its default path, and here
/// the debug route too, which the parity exclusions must then cover.
fn spec_options() -> TableOptions {
    TableOptions {
        debug_endpoints: true,
        metrics_path: Some("/metrics".to_owned()),
    }
}

/// Go: `TestAPIRouting_HeadAndMethodNotAllowed`
#[tokio::test]
async fn head_answers_as_get_and_a_wrong_method_names_the_allowed_ones() {
    let router = open_router(&spec_options());
    let get = call(&router, "GET", "/api/me").await;
    let head = call(&router, "HEAD", "/api/me").await;
    assert_eq!((head.status, get.status), (StatusCode::OK, StatusCode::OK));
    assert_eq!(head.header("content-type"), get.header("content-type"));

    let not_allowed = call(&router, "PUT", "/api/me").await;
    assert_eq!(not_allowed.status, StatusCode::METHOD_NOT_ALLOWED);
    assert_eq!(not_allowed.header("allow"), "GET, HEAD");

    // A pending route still routes.
    let multi = call(&router, "PUT", "/api/services/svc-1").await;
    assert_eq!(multi.header("allow"), "GET, HEAD, DELETE");
}

/// The contract, parsed.
fn openapi() -> Value {
    let text = std::fs::read_to_string(repo_root().join("api/openapi.yaml"))
        .expect("api/openapi.yaml is readable");
    serde_saphyr::from_str(&text).expect("the contract parses")
}

/// Go: `TestAPIRoutingErrorsUseTheErrorEnvelope`
#[tokio::test]
async fn routing_errors_use_the_error_envelope() {
    let spec = openapi();
    let schema = &spec["components"]["schemas"]["Error"];
    let required: Vec<&str> = schema["required"]
        .as_array()
        .expect("required")
        .iter()
        .map(|field| field.as_str().expect("a field"))
        .collect();
    let router = open_router(&spec_options());
    for (method, path, status, code) in [
        (
            "GET",
            "/api/no-such-route",
            StatusCode::NOT_FOUND,
            "not_found",
        ),
        (
            "DELETE",
            "/api/me",
            StatusCode::METHOD_NOT_ALLOWED,
            "method_not_allowed",
        ),
    ] {
        let answer = call(&router, method, path).await;
        assert_eq!(answer.status, status, "{method} {path}");
        let body: Value = serde_json::from_str(&answer.body).expect("a JSON body");
        let object = body.as_object().expect("an object");
        for field in &required {
            assert!(object.contains_key(*field), "{method} {path}: no {field}");
        }
        for (field, value) in object {
            let declared = &schema["properties"][field];
            assert_eq!(declared["type"], "string", "{method} {path}: {field}");
            assert!(value.is_string(), "{method} {path}: {field} = {value}");
        }
        assert_eq!(answer.code(), code, "{method} {path}");
    }
}

/// The operation keys of a path item.
const OPERATIONS: [&str; 8] = [
    "get", "put", "post", "delete", "options", "head", "patch", "trace",
];

/// A route the parity check leaves out, as Go's `shouldSkipImplementationRoute` does.
#[derive(Debug)]
enum Exclusion {
    /// Every route with this pattern.
    Pattern(&'static str),
    /// Every route answering every method.
    AnyMethod,
}

impl Exclusion {
    fn excludes(&self, route: &Route) -> bool {
        match self {
            Self::Pattern(pattern) => route.pattern == *pattern,
            Self::AnyMethod => matches!(route.methods, Methods::Any),
        }
    }
}

/// The exclusions the parity check applies and prints: the undocumented debug route, the SPA
/// catch-all, and any route answering every method.
const PARITY_EXCLUSIONS: [Exclusion; 3] = [
    Exclusion::Pattern("/api/_debug/audit"),
    Exclusion::Pattern("/*"),
    Exclusion::AnyMethod,
];

/// A route as `METHOD path`, each `{param}` and a trailing `*` written `{}`
/// (`normalizeRoutePath`).
fn key(method: &str, path: &str) -> String {
    let path: Vec<&str> = path
        .split('/')
        .map(|segment| {
            if segment == "*" || (segment.starts_with('{') && segment.ends_with('}')) {
                "{}"
            } else {
                segment
            }
        })
        .collect();
    format!("{} {}", method.to_ascii_uppercase(), path.join("/"))
}

fn documented(spec: &Value) -> BTreeSet<String> {
    let paths = spec["paths"].as_object().expect("paths");
    assert!(!paths.is_empty(), "the contract documents no path");
    paths
        .iter()
        .flat_map(|(path, item)| {
            let item = item.as_object().expect("a path item");
            OPERATIONS
                .iter()
                .filter(|operation| item.contains_key(**operation))
                .map(move |operation| key(operation, path))
        })
        .collect()
}

fn implemented() -> BTreeSet<String> {
    route_table(&spec_options())
        .into_iter()
        .filter(|route| {
            !PARITY_EXCLUSIONS
                .iter()
                .any(|exclusion| exclusion.excludes(route))
        })
        .filter_map(|route| match route.methods {
            Methods::One(method) => Some(key(method.as_str(), &route.pattern)),
            Methods::Any => None,
        })
        .collect()
}

fn parity_problems(spec: &Value) -> Vec<String> {
    let (documented, implemented) = (documented(spec), implemented());
    let mut problems = Vec::new();
    let undocumented: Vec<&String> = implemented.difference(&documented).collect();
    if !undocumented.is_empty() {
        problems.push(format!(
            "undocumented implementation routes: {undocumented:?}"
        ));
    }
    let unimplemented: Vec<&String> = documented.difference(&implemented).collect();
    if !unimplemented.is_empty() {
        problems.push(format!(
            "documented but unimplemented routes: {unimplemented:?}"
        ));
    }
    problems
}

/// Go: `TestOpenAPIRouteParity`
#[test]
fn the_route_table_matches_the_contract_both_ways() {
    let _ = writeln!(
        std::io::stdout(),
        "excluded from the parity check: {PARITY_EXCLUSIONS:?}"
    );
    let problems = parity_problems(&openapi());
    assert!(problems.is_empty(), "{problems:#?}");
}

/// The control: a path the contract gains without a route, and a route it loses, both fail.
#[test]
fn a_drift_either_way_is_reported() {
    let mut phantom = openapi();
    phantom["paths"]["/api/phantom/{id}"] = serde_json::json!({"get": {}});
    assert_eq!(
        parity_problems(&phantom),
        ["documented but unimplemented routes: [\"GET /api/phantom/{}\"]"]
    );

    let mut lost = openapi();
    lost["paths"]["/api/me"]
        .as_object_mut()
        .expect("/api/me")
        .remove("get");
    assert_eq!(
        parity_problems(&lost),
        ["undocumented implementation routes: [\"GET /api/me\"]"]
    );
}

/// Every operation's responses, each with its status code.
fn responses(spec: &Value) -> Vec<(String, String, &Value)> {
    let paths = spec["paths"].as_object().expect("paths");
    let mut found = Vec::new();
    for (path, item) in paths {
        for operation in OPERATIONS {
            let Some(responses) = item[operation]["responses"].as_object() else {
                continue;
            };
            for (code, response) in responses {
                found.push((
                    format!("{} {path}", operation.to_ascii_uppercase()),
                    code.clone(),
                    response,
                ));
            }
        }
    }
    found
}

/// A response with its `$ref` to `components/responses` resolved.
fn resolved<'spec>(spec: &'spec Value, response: &'spec Value) -> &'spec Value {
    match response["$ref"]
        .as_str()
        .and_then(|reference| reference.strip_prefix("#/components/responses/"))
    {
        Some(name) => &spec["components"]["responses"][name],
        None => response,
    }
}

fn json_schema_ref<'spec>(spec: &'spec Value, response: &'spec Value) -> Option<&'spec str> {
    resolved(spec, response)["content"]["application/json"]["schema"]["$ref"].as_str()
}

/// Go: `TestOpenAPIErrorResponsesUseErrorSchema`
#[test]
fn every_failure_response_answers_with_the_error_schema() {
    let spec = openapi();
    let mut wrong = Vec::new();
    for (route, code, response) in responses(&spec) {
        if code.parse::<u16>().is_ok_and(|status| status >= 400)
            && json_schema_ref(&spec, response) != Some("#/components/schemas/Error")
        {
            wrong.push(format!("{route} {code}"));
        }
    }
    assert!(
        wrong.is_empty(),
        "failure responses without the Error schema: {wrong:?}"
    );
}

/// Go: `TestOpenAPIIncompleteRecordIsTheOneException`
#[test]
fn the_incomplete_record_is_the_one_exception() {
    let spec = openapi();
    let mut found = 0;
    for (route, code, response) in responses(&spec) {
        if code != "207" {
            continue;
        }
        found += 1;
        assert_eq!(
            json_schema_ref(&spec, response),
            Some("#/components/schemas/IncompleteRecord"),
            "{route}"
        );
    }
    assert!(
        found > 0,
        "no 207 response describes the IncompleteRecord contract"
    );
    let required: Vec<&str> = spec["components"]["schemas"]["IncompleteRecord"]["required"]
        .as_array()
        .expect("IncompleteRecord.required")
        .iter()
        .map(|field| field.as_str().expect("a field"))
        .collect();
    for field in ["mutationPerformed", "operationId", "code", "message"] {
        assert!(
            required.contains(&field),
            "IncompleteRecord must require {field}"
        );
    }
}

/// The routes still pending, by the phase that ports each. A phase that ports a route removes
/// its line here; nothing may be added, and M5 ends with the list empty (decision 5).
const PENDING: &[(&str, &str, Phase)] = &[
    ("GET", "/metrics", Phase::M5),
    ("GET", "/api/controller/status", Phase::M5),
    ("GET", "/api/services", Phase::M5),
    ("GET", "/api/services/{id}", Phase::M5),
    ("GET", "/api/tasks", Phase::M5),
    ("GET", "/api/tasks/{id}", Phase::M5),
    ("GET", "/api/workloads", Phase::M5),
    ("GET", "/api/workloads/{id}", Phase::M5),
    ("GET", "/api/networks", Phase::M5),
    ("GET", "/api/networks/{id}", Phase::M5),
    ("GET", "/api/volumes", Phase::M5),
    ("GET", "/api/volumes/{name}", Phase::M5),
    ("GET", "/api/configs", Phase::M5),
    ("GET", "/api/configs/{id}", Phase::M5),
    ("GET", "/api/secrets", Phase::M5),
    ("GET", "/api/secrets/{id}", Phase::M5),
    ("GET", "/api/services/{id}/inspect", Phase::M5),
    ("GET", "/api/nodes/{id}/inspect", Phase::M5),
    ("GET", "/api/networks/{id}/inspect", Phase::M5),
    ("GET", "/api/volumes/{name}/inspect", Phase::M5),
    ("GET", "/api/configs/{id}/inspect", Phase::M5),
    ("GET", "/api/secrets/{id}/inspect", Phase::M5),
    ("GET", "/api/containers/{id}/stats", Phase::M5),
    ("GET", "/api/services/{id}/stats", Phase::M5),
    ("POST", "/api/containers/{id}/logs", Phase::M5),
    ("POST", "/api/services/{id}/logs", Phase::M5),
    ("POST", "/api/agents/{agentId}/logs", Phase::M5),
    ("DELETE", "/api/streams/{streamId}", Phase::M5),
    ("POST", "/api/streams/{streamId}/keepalive", Phase::M5),
    ("GET", "/api/images", Phase::M5),
    ("GET", "/api/images/*", Phase::M5),
    ("GET", "/api/images/{imageRef}/refresh-history", Phase::M5),
    ("GET", "/api/services/{id}/refresh-history", Phase::M5),
    ("GET", "/api/services/{id}/timeline", Phase::M5),
    ("GET", "/api/images/refresh-history/failed", Phase::M5),
    ("GET", "/api/problems", Phase::M5),
    ("GET", "/api/jobs", Phase::M5),
    ("GET", "/api/maintenance/runs", Phase::M5),
    ("GET", "/api/maintenance/runs/{runId}", Phase::M5),
    ("GET", "/api/server/info", Phase::M5),
    ("POST", "/api/services/{id}/restart", Phase::M5),
    ("POST", "/api/services/{id}/refresh-digest", Phase::M5),
    ("POST", "/api/workloads/{id}/refresh-digest", Phase::M5),
    ("DELETE", "/api/services/{id}", Phase::M5),
    ("POST", "/api/containers/{id}/restart", Phase::M5),
    ("POST", "/api/containers/{id}/stop", Phase::M5),
    ("DELETE", "/api/containers/{id}", Phase::M5),
    ("DELETE", "/api/networks/{id}", Phase::M5),
    ("DELETE", "/api/volumes/{name}", Phase::M5),
    ("DELETE", "/api/configs/{id}", Phase::M5),
    ("DELETE", "/api/secrets/{id}", Phase::M5),
    ("POST", "/api/images/check", Phase::M5),
    ("POST", "/api/services/{id}/check", Phase::M5),
    ("POST", "/api/jobs/{jobName}/run", Phase::M5),
    ("POST", "/api/nodes/{id}/prune/plan", Phase::M5),
    ("POST", "/api/nodes/{id}/prune", Phase::M5),
    ("*", "/*", Phase::M5),
];

/// The pending routes are exactly [`PENDING`], so the list can only shrink as phases port them.
#[test]
fn the_pending_routes_are_the_listed_ones() {
    let pending: Vec<(String, String, Phase)> = route_table(&spec_options())
        .into_iter()
        .filter_map(|route| match route.handler {
            Handler::Pending(phase) => {
                let method = match &route.methods {
                    Methods::One(method) => method.as_str().to_owned(),
                    Methods::Any => "*".to_owned(),
                };
                Some((method, route.pattern, phase))
            }
            Handler::Healthz
            | Handler::Readyz
            | Handler::Me
            | Handler::AgentsEnroll
            | Handler::AgentsConnect
            | Handler::StreamEvents
            | Handler::AgentsList
            | Handler::NodesList
            | Handler::NodesGet
            | Handler::ContainersList
            | Handler::ContainersGet
            | Handler::ContainersInspect
            | Handler::StreamTickets
            | Handler::AgentsRevoke
            | Handler::AuditList
            | Handler::AuditExport
            | Handler::AuditGet
            | Handler::QuarantinesList
            | Handler::QuarantinesAcknowledge
            | Handler::TerminalStream
            | Handler::TerminalSessions
            | Handler::TerminalEnd
            | Handler::DebugAudit => None,
        })
        .collect();
    let listed: Vec<(String, String, Phase)> = PENDING
        .iter()
        .map(|(method, pattern, phase)| ((*method).to_owned(), (*pattern).to_owned(), *phase))
        .collect();
    // Printed for the phase's survey log, which classifies a failure on one of these routes as
    // a pending route rather than a parity defect.
    for (method, pattern, phase) in &pending {
        let _ = writeln!(std::io::stdout(), "pending: {method} {pattern} ({phase})");
    }
    assert_eq!(pending, listed);
}

/// A pending route answers 501 `not_implemented`, but only after its group's checks: an admin
/// route refuses a viewer first.
#[tokio::test]
async fn a_pending_route_answers_501_after_its_group() {
    let router = open_router(&TableOptions::default());
    let answer = call(&router, "POST", "/api/services/svc-1/restart").await;
    assert_eq!(answer.status, StatusCode::NOT_IMPLEMENTED);
    assert_eq!(answer.code(), "not_implemented");
    assert_eq!(answer.header("cache-control"), "no-store");

    let closed = router_closed();
    let answer = call(&closed, "POST", "/api/services/svc-1/restart").await;
    assert_eq!(answer.status, StatusCode::UNAUTHORIZED);
}

fn router_closed() -> axum::Router {
    router(&TableOptions::default(), Authenticator::Closed)
}

/// The oversized body the fixture names by its length.
fn padded(length: usize) -> String {
    format!("{{\"pad\":\"{}\"}}", "a".repeat(length))
}

/// `body` framed as `framing` says: chunked in 1000-byte pieces, or with its length.
fn framed(builder: http::request::Builder, framing: &str, body: String) -> Request<Body> {
    if framing == "chunked" {
        let chunks: Vec<Result<Bytes, std::io::Error>> = body
            .into_bytes()
            .chunks(1000)
            .map(|chunk| Ok(Bytes::copy_from_slice(chunk)))
            .collect();
        builder
            .header("transfer-encoding", "chunked")
            .body(Body::from_stream(futures_util::stream::iter(chunks)))
            .expect("a request")
    } else {
        builder
            .header("content-length", body.len())
            .body(Body::from(body))
            .expect("a request")
    }
}

/// Decision 3's body policy (`testenv/fixtures/http/bodies.json`): a route that reads no body
/// answers the same whatever it is sent, and enrollment and the tickets answer Go's status and
/// code for each capped, trailing, empty and unknown-field body. Every row is replayed: each
/// route the fixture covers is served since M4 phase 8.
#[tokio::test]
async fn bodies_are_ignored_as_go_ignores_them() {
    let fixture = fixture("bodies.json");
    let authorization = text(&fixture, "authorization").to_owned();
    let options = TableOptions {
        debug_endpoints: true,
        metrics_path: None,
    };
    let services = Services::for_tests(crate::db::testing::memory().await, body::DEADLINE);
    let router = checked(App::new(
        route_table(&options),
        Authenticator::None,
        services,
    ));
    let mut replayed = 0;
    for row in fixture["rows"].as_array().expect("rows") {
        let (method, path, case) = (text(row, "method"), text(row, "path"), text(row, "case"));
        let body = row["padBytes"].as_u64().map_or_else(
            || row["body"].as_str().unwrap_or_default().to_owned(),
            |length| padded(usize::try_from(length).expect("a length")),
        );
        let builder = request(method, path)
            .header("authorization", authorization.as_str())
            .header("content-type", "application/json");
        let answer = send(&router, framed(builder, text(row, "framing"), body)).await;
        let status = u16::try_from(row["status"].as_u64().expect("a status")).expect("a status");
        assert_eq!(answer.status.as_u16(), status, "{method} {path} {case}");
        assert_eq!(answer.code(), text(row, "code"), "{method} {path} {case}");
        replayed += 1;
    }
    assert_eq!(
        replayed, 108,
        "every row: /healthz, /readyz, /api/me, enrollment, the agent connect, the event \
         stream, the agents list, the node and container reads, the container inspect, the \
         tickets, the revocation, the debug audit write and the terminal routes"
    );
}

/// Go: `TestHealthz`
#[tokio::test]
async fn healthz_answers_ok_with_the_security_headers() {
    let answer = call(&open_router(&TableOptions::default()), "GET", "/healthz").await;
    assert_eq!(answer.status, StatusCode::OK);
    assert_eq!(answer.body, r#"{"status":"ok"}"#);
    assert_security_headers("/healthz", &answer);
}

/// The headers every answer carries (`assertSecurityHeaders`).
pub(crate) fn assert_security_headers(path: &str, answer: &Answer) {
    for (name, want) in [
        ("x-content-type-options", "nosniff"),
        ("referrer-policy", "same-origin"),
        ("x-frame-options", "DENY"),
    ] {
        assert_eq!(answer.header(name), want, "{path}: {name}");
    }
}

/// Go: `TestSecurityHeaders_EverySurface`
#[tokio::test]
async fn every_surface_carries_the_security_headers() {
    let router = open_router(&TableOptions::default());
    for path in ["/readyz", "/api/me", "/api/no-such-route", "/"] {
        let answer = call(&router, "GET", path).await;
        assert_security_headers(path, &answer);
        let api = path.starts_with("/api/");
        if api {
            assert_eq!(answer.header("cache-control"), "no-store", "{path}");
            assert_eq!(answer.header("content-security-policy"), "", "{path}");
        }
    }
}

/// Go: `TestReadyz`
#[tokio::test]
async fn readyz_answers_ready() {
    let answer = call(&open_router(&TableOptions::default()), "GET", "/readyz").await;
    assert_eq!(answer.status, StatusCode::OK);
    assert_eq!(answer.body, "{\"status\":\"ready\"}\n");
    assert_eq!(answer.header("content-type"), "application/json");
}

/// Go: `TestDebugAudit_DisabledByDefault`
#[tokio::test]
async fn the_debug_audit_route_is_absent_by_default() {
    let answer = call(
        &open_router(&TableOptions::default()),
        "POST",
        "/api/_debug/audit",
    )
    .await;
    assert_eq!(answer.status, StatusCode::NOT_FOUND);
}

/// Go: `TestDebugAudit`
#[tokio::test]
async fn the_debug_audit_route_records_one_event() {
    let db = crate::db::testing::memory().await;
    let options = TableOptions {
        debug_endpoints: true,
        metrics_path: None,
    };
    let services = Services::for_tests(db.clone(), body::DEADLINE);
    let enabled = checked(App::new(
        route_table(&options),
        Authenticator::None,
        services,
    ));
    let answer = call(&enabled, "POST", "/api/_debug/audit").await;
    assert_eq!(answer.status, StatusCode::CREATED);
    assert_eq!(answer.body, r#"{"status":"ok"}"#);
    assert_eq!(answer.header("content-type"), "application/json");
    let rows = crate::db::repo::audit_events::list_audit_events(&db, 10, 0)
        .await
        .expect("the log reads");
    assert_eq!(rows.len(), 1, "one row");
    assert_eq!(rows[0].action, "debug_write");
    assert_eq!(rows[0].actor, "debug");
    assert_eq!(rows[0].target_type, "service");
    assert_eq!(rows[0].target_id, "debug-target");
    assert_eq!(rows[0].result, "success");
    assert_eq!(rows[0].ended_at, Some(rows[0].started_at));
}

/// The `/metrics` row of `options`, if any.
fn metrics_rows(options: &TableOptions) -> Vec<String> {
    route_table(options)
        .into_iter()
        .filter(|route| route.pattern.contains("metrics"))
        .map(|route| route.pattern)
        .collect()
}

fn config_with_metrics(enabled: bool, path: &str) -> TableOptions {
    let mut config = ControllerConfig::default();
    config.metrics.prometheus.enabled = enabled;
    path.clone_into(&mut config.metrics.prometheus.path);
    TableOptions::new(&config, false)
}

/// Go: `TestMetricsDisabledByDefault` (the route, not the exposition, which is M5's: the row is
/// pending until M5 phase 6).
#[tokio::test]
async fn metrics_are_not_mounted_by_default() {
    let options = TableOptions::new(&ControllerConfig::default(), false);
    assert!(metrics_rows(&options).is_empty());
    let answer = call(&open_router(&options), "GET", "/metrics").await;
    assert_eq!(answer.code(), "not_implemented", "the SPA catch-all");
}

/// Go: `TestMetricsEnabled`
#[test]
fn metrics_mount_at_their_path_when_enabled() {
    assert_eq!(
        metrics_rows(&config_with_metrics(true, "/metrics")),
        ["/metrics"]
    );
}

/// Go: `TestMetricsCustomPath`
#[test]
fn metrics_mount_at_a_custom_path_only() {
    assert_eq!(
        metrics_rows(&config_with_metrics(true, "/internal/metrics")),
        ["/internal/metrics"]
    );
}

/// Go: `TestMetricsEmptyPathFallsBackToDefault`
#[test]
fn metrics_without_a_path_mount_at_the_default() {
    assert_eq!(metrics_rows(&config_with_metrics(true, "")), ["/metrics"]);
}

/// A method chi does not know is its bare 405, before any route: no body, no `Allow`, no
/// `no-store`, under `/api` too.
#[tokio::test]
async fn an_unknown_method_is_chis_bare_405() {
    let router = open_router(&TableOptions::default());
    for path in ["/api/me", "/healthz", "/api/no-such-route"] {
        let answer = call(&router, "PROPFIND", path).await;
        assert_eq!(answer.status, StatusCode::METHOD_NOT_ALLOWED, "{path}");
        assert!(answer.body.is_empty(), "{path}");
        assert_eq!(answer.header("allow"), "", "{path}");
        assert_eq!(answer.header("cache-control"), "", "{path}");
        assert_security_headers(path, &answer);
    }
}

/// chi's priority: a static segment before a parameter before a wildcard, and the first
/// matching pattern that has the method wins (`GET /api/images/check` reaches the wildcard).
#[tokio::test]
async fn patterns_match_in_chis_order() {
    let app = App::new(
        route_table(&spec_options()),
        Authenticator::Closed,
        Services::detached(),
    );
    let find = |method: Method, path: &str| {
        app.api
            .find(&method, path)
            .map(|route| route.pattern.clone())
    };
    assert_eq!(
        find(Method::POST, "/api/images/check").as_deref(),
        Some("/api/images/check")
    );
    assert_eq!(
        find(Method::GET, "/api/images/check").as_deref(),
        Some("/api/images/*")
    );
    assert_eq!(
        find(Method::GET, "/api/images/refresh-history/failed").as_deref(),
        Some("/api/images/refresh-history/failed")
    );
    assert_eq!(
        find(Method::GET, "/api/images/nginx/refresh-history").as_deref(),
        Some("/api/images/{imageRef}/refresh-history")
    );
    assert_eq!(
        find(Method::GET, "/api/images/library/nginx/refresh-history").as_deref(),
        Some("/api/images/*")
    );
    assert_eq!(
        find(Method::GET, "/api/images/").as_deref(),
        Some("/api/images/*")
    );
    assert_eq!(find(Method::GET, "/api/nodes/").as_deref(), None);
    assert_eq!(
        find(Method::POST, "/api/agents//revoke").as_deref(),
        Some("/api/agents/{agentId}/revoke")
    );
    assert!(is_api_path("/api") && is_api_path("/api/x") && !is_api_path("/apix"));
}

mod actions;
mod agent_flow;
mod agent_revocation;
mod audit_coverage;
mod openapi;
mod terminal_stream;
