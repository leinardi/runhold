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

//! The service list through the fake engine (`servicelist_internal_test.go`).

use std::collections::BTreeMap;

use docker_client::test_util::Reply;

use crate::refs::ObjectRef;
use crate::test_support::Engine;

/// Go's `rawServiceListBody`: one service on the current networks field, one on the deprecated
/// top-level one, one mid-rollout whose previous spec named a network the current one does not.
const SERVICE_LIST: &str = include_str!("../testdata/service-list.json");

fn by_target(target: &str) -> ObjectRef {
    ObjectRef {
        target: target.to_owned(),
        ..ObjectRef::default()
    }
}

/// Go: `TestListServices_OneRequestAfterNegotiation`
///
/// Go: `TestListServices_SocketHost`, as moby's `Host` and `User-Agent` on every request.
#[tokio::test]
async fn list_services_one_request_after_negotiation() {
    let engine = Engine::start(&[("/services", Reply::ok(SERVICE_LIST))]);
    for _ in 0..3 {
        engine.client().list_services(&engine.cx()).await.unwrap();
    }
    assert_eq!(engine.sent(), ["GET /v1.47/services?status=true"; 3]);
    // moby's HEAD ping answered 200 needs no GET.
    let pings: Vec<String> = engine
        .requests()
        .into_iter()
        .filter(|request| request.path() == "/_ping")
        .map(|request| format!("{} {}", request.method, request.raw_path()))
        .collect();
    assert_eq!(pings, ["HEAD /_ping"]);
    // moby's Host over a unix socket, and its User-Agent, on every request.
    for request in engine.requests() {
        assert_eq!(request.header("host"), Some("api.moby.localhost"));
        assert_eq!(
            request.header("user-agent"),
            Some(format!("moby-client/v0.6.2 linux/{}", go_arch()).as_str())
        );
    }
}

/// Go: `TestListServices_LegacyNetworksByRolloutState`
#[tokio::test]
async fn list_services_legacy_networks_by_rollout_state() {
    for (state, with_previous) in [
        (Some("updating"), true),
        (Some("paused"), true),
        (Some("rollback_started"), true),
        (Some("rollback_paused"), true),
        (Some("completed"), false),
        (Some("rollback_completed"), false),
        (None, false),
    ] {
        let mut service = serde_json::json!({
            "ID": "svc",
            "Spec": {"Name": "svc", "Networks": [{"Target": "net-current"}]},
            "PreviousSpec": {"Name": "svc", "Networks": [{"Target": "net-previous"}]},
        });
        if let Some(state) = state {
            service["UpdateStatus"] = serde_json::json!({"State": state});
        }
        let body = serde_json::json!([service]).to_string();
        let engine = Engine::start(&[("/services", Reply::ok(&body))]);
        let services = engine.client().list_services(&engine.cx()).await.unwrap();
        let mut want = vec![by_target("net-current")];
        if with_previous {
            want.push(by_target("net-previous"));
        }
        assert_eq!(services.len(), 1);
        assert_eq!(services[0].network_refs, want, "{state:?}");
    }
}

/// Go: `TestListServices_LegacyNetworksInTheList`
#[tokio::test]
async fn list_services_legacy_networks_in_the_list() {
    let engine = Engine::start(&[("/services", Reply::ok(SERVICE_LIST))]);
    let services = engine.client().list_services(&engine.cx()).await.unwrap();
    let got: BTreeMap<String, Vec<ObjectRef>> = services
        .into_iter()
        .map(|service| (service.service_id, service.network_refs))
        .collect();
    let want = BTreeMap::from([
        (
            "svc-current".to_owned(),
            vec![ObjectRef {
                id: "net-current".to_owned(),
                ..ObjectRef::default()
            }],
        ),
        ("svc-legacy".to_owned(), vec![by_target("net-legacy")]),
        ("svc-rolling".to_owned(), vec![by_target("net-previous")]),
    ]);
    assert_eq!(got, want);
}

/// Go: `TestListServices_ErrorClassMatchesTheSDK`, as the class the agent reads (not found and
/// conflict, the only ones it asks) and the text Go's run gave for each answer.
#[tokio::test]
async fn list_services_error_class_matches_the_sdk() {
    let text_plain = |status: &str, body: &str| {
        Reply::Raw(
            format!(
                "HTTP/1.1 {status}\r\nContent-Type: text/plain\r\nConnection: close\r\n\
                 Content-Length: {}\r\n\r\n{body}",
                body.len()
            )
            .into_bytes(),
        )
    };
    let cases = [
        (
            "not a swarm manager",
            Reply::error(503, "This node is not a swarm manager."),
            crate::ErrorKind::Other,
            "Error response from daemon: This node is not a swarm manager.",
        ),
        (
            "not found",
            Reply::error(404, "no such"),
            crate::ErrorKind::NotFound,
            "Error response from daemon: no such",
        ),
        (
            "bad request",
            Reply::error(400, "bad filter"),
            crate::ErrorKind::Other,
            "Error response from daemon: bad filter",
        ),
        (
            "conflict",
            Reply::error(409, "busy"),
            crate::ErrorKind::Conflict,
            "Error response from daemon: busy",
        ),
        (
            "a 4xx errhttp does not name",
            Reply::error(418, "teapot"),
            crate::ErrorKind::Other,
            "Error response from daemon: teapot",
        ),
        (
            "a plain-text body",
            text_plain("502 Bad Gateway", "proxy down\n"),
            crate::ErrorKind::Other,
            "Error response from daemon: proxy down",
        ),
        (
            "no body at all",
            text_plain("503 Service Unavailable", ""),
            crate::ErrorKind::Other,
            "request returned 503 Service Unavailable; check if the server supports the requested \
             API version",
        ),
        (
            "JSON without a message",
            Reply::json_status(500, "{}"),
            crate::ErrorKind::Other,
            "Error response from daemon: API returned a 500 (Internal Server Error) but provided \
             no error-message",
        ),
    ];
    for (name, reply, kind, text) in cases {
        let engine = Engine::start(&[("/services", reply)]);
        let error = engine
            .client()
            .list_services(&engine.cx())
            .await
            .unwrap_err();
        assert_eq!(error.kind(), kind, "{name}: {error}");
        assert_eq!(error.to_string(), format!("service list: {text}"), "{name}");
    }
}

/// Go: `TestListServices_GlobalDesiredComesFromTheDaemon`
#[tokio::test]
async fn list_services_global_desired_comes_from_the_daemon() {
    let body = r#"[{
        "ID": "svc-global", "Version": {"Index": 3},
        "Spec": {"Name": "agent", "TaskTemplate": {"ContainerSpec": {"Image": "agent:1"}},
            "Mode": {"Global": {}}},
        "Endpoint": {},
        "ServiceStatus": {"RunningTasks": 2, "DesiredTasks": 3, "CompletedTasks": 0}
    }]"#;
    let engine = Engine::start(&[("/services", Reply::ok(body))]);
    let services = engine.client().list_services(&engine.cx()).await.unwrap();
    assert_eq!(services.len(), 1);
    assert_eq!(
        (services[0].replicas_desired, services[0].replicas_running),
        (3, 2)
    );
}

/// Go's `GOARCH` for this build.
fn go_arch() -> &'static str {
    match std::env::consts::ARCH {
        "x86_64" => "amd64",
        "aarch64" => "arm64",
        other => other,
    }
}
