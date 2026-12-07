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

//! The container list through the fake engine, against Go's computed pins
//! (`computedpin_internal_test.go`).

use std::collections::BTreeMap;

use docker_client::test_util::Reply;

use crate::test_support::Engine;

const PIN_CONTAINERS: &str = include_str!("../testdata/pin-containers.json");
const DIGEST_OLD: &str = "sha256:1111111111111111111111111111111111111111111111111111111111111111";
const DIGEST_NEW: &str = "sha256:2222222222222222222222222222222222222222222222222222222222222222";
const CREATED_OLD: &str = "2026-01-01T00:00:00Z";

#[derive(Debug, Default, PartialEq, Eq)]
struct Facts {
    ports: Option<Vec<String>>,
    status: String,
    health: String,
    state_known: bool,
    restarts: i64,
    image_digest: String,
    platform_os: String,
    platform_arch: String,
    started_at: String,
    finished_at: String,
    exit_code: Option<i64>,
    oom_killed: Option<bool>,
    start_error: Option<String>,
}

/// Go: `TestComputedPin_ContainerPortsAndState`
#[tokio::test]
async fn computed_pin_container_ports_and_state() {
    let image = format!(
        r#"{{"Id": "sha256:img-used", "RepoTags": ["registry.example/shop/web:1.2"],
        "RepoDigests": ["registry.example/shop/web@{DIGEST_OLD}"],
        "Os": "linux", "Architecture": "amd64", "Size": 5000, "Config": {{}},
        "RootFS": {{"Type": "layers"}}}}"#
    );
    let running = format!(
        r#"{{"Id": "c-run", "Created": "{CREATED_OLD}", "Path": "nginx", "Args": [],
        "Name": "/shop-web-1", "RestartCount": 2,
        "State": {{"Status": "running", "Running": true, "Paused": false, "Restarting": false,
          "OOMKilled": false, "Dead": false, "Pid": 42, "ExitCode": 0, "Error": "",
          "StartedAt": "{CREATED_OLD}", "FinishedAt": "0001-01-01T00:00:00Z",
          "Health": {{"Status": "healthy", "FailingStreak": 0, "Log": []}}}},
        "Image": "sha256:img-used", "HostConfig": {{"LogConfig": {{"Type": "json-file"}}}},
        "Config": {{"Image": "registry.example/shop/web:1.2"}}, "Mounts": [],
        "NetworkSettings": {{"Networks": {{}}}}}}"#
    );
    let old = r#"{"Id": "c-old", "RestartCount": 0,
        "State": {"Status": "exited", "Running": false, "OOMKilled": true, "ExitCode": 137,
          "Error": "", "StartedAt": "2026-01-02T03:04:05.123456789Z",
          "FinishedAt": "2026-01-02T05:00:00.5+01:00"}}"#;
    // A container whose start failed: left created, the reason in Error, the runtime's exit code,
    // and zero times for a run that never happened.
    let new = r#"{"Id": "c-new", "RestartCount": 0,
        "State": {"Status": "created", "Running": false, "OOMKilled": false, "ExitCode": 127,
          "Error": "exec: \"nope\": executable file not found in $PATH",
          "StartedAt": "0001-01-01T00:00:00Z", "FinishedAt": "0001-01-01T00:00:00Z"}}"#;
    let engine = Engine::start(&[
        ("/containers/json", Reply::ok(PIN_CONTAINERS)),
        ("/images/sha256:img-used/json", Reply::ok(&image)),
        ("/containers/c-run/json", Reply::ok(&running)),
        ("/containers/c-old/json", Reply::ok(old)),
        ("/containers/c-new/json", Reply::ok(new)),
        ("/images/sha256:img-busybox/json", Reply::not_found()),
        ("/containers/c-prot/json", Reply::not_found()),
        ("/containers/c-prot-run/json", Reply::not_found()),
    ]);
    let containers = engine.client().list_containers(&engine.cx()).await.unwrap();
    let got: BTreeMap<String, Facts> = containers
        .into_iter()
        .map(|info| {
            (
                info.container_id,
                Facts {
                    ports: info.ports,
                    status: info.status,
                    health: info.health_status,
                    state_known: info.state_known,
                    restarts: info.restart_count,
                    image_digest: info.image_digest,
                    platform_os: info.platform_os,
                    platform_arch: info.platform_arch,
                    started_at: info.started_at,
                    finished_at: info.finished_at,
                    exit_code: info.exit_code,
                    oom_killed: info.oom_killed,
                    start_error: info.error,
                },
            )
        })
        .collect();
    assert_eq!(got, ports_and_state_want());
}

/// What Go's pin expects of each container.
fn ports_and_state_want() -> BTreeMap<String, Facts> {
    let web_digest = format!("registry.example/shop/web@{DIGEST_OLD}");
    let text = |value: &str| value.to_owned();
    BTreeMap::from([
        (
            text("c-run"),
            Facts {
                ports: Some(
                    ["0.0.0.0:8080->80/tcp", ":::8080->80/tcp", "443/tcp"]
                        .map(str::to_owned)
                        .to_vec(),
                ),
                status: text("running"),
                health: text("healthy"),
                state_known: true,
                restarts: 2,
                image_digest: web_digest.clone(),
                platform_os: text("linux"),
                platform_arch: text("amd64"),
                // The zero FinishedAt of a container that has never stopped is no time at all.
                started_at: text(CREATED_OLD),
                exit_code: Some(0),
                oom_killed: Some(false),
                start_error: Some(String::new()),
                ..Facts::default()
            },
        ),
        (
            text("c-old"),
            Facts {
                status: text("exited"),
                state_known: true,
                image_digest: web_digest,
                platform_os: text("linux"),
                platform_arch: text("amd64"),
                // Nanoseconds and offsets normalised to RFC 3339 UTC.
                started_at: text("2026-01-02T03:04:05Z"),
                finished_at: text("2026-01-02T04:00:00Z"),
                exit_code: Some(137),
                oom_killed: Some(true),
                start_error: Some(String::new()),
                ..Facts::default()
            },
        ),
        (
            text("c-new"),
            Facts {
                status: text("created"),
                state_known: true,
                exit_code: Some(127),
                oom_killed: Some(false),
                start_error: Some(text(r#"exec: "nope": executable file not found in $PATH"#)),
                ..Facts::default()
            },
        ),
        // Inspect answers not-found for the rest: still reported, state unknown.
        (
            text("c-prot"),
            Facts {
                status: text("exited"),
                ..Facts::default()
            },
        ),
        (
            text("c-prot-run"),
            Facts {
                status: text("running"),
                ..Facts::default()
            },
        ),
    ])
}

/// Go: `TestComputedPin_MovedTagKeepsDeclaredReference`
#[tokio::test]
async fn computed_pin_moved_tag_keeps_declared_reference() {
    const MOVED: &str = "sha256:3333333333333333333333333333333333333333333333333333333333333333";
    let summary = |id: &str, image: &str| {
        format!(
            r#"{{"Id": "{id}", "Names": ["/{id}"], "Image": "{image}", "ImageID": "{MOVED}",
            "Command": "nginx", "Created": 1700000000, "Ports": [], "Labels": {{}},
            "State": "running", "Status": "Up", "HostConfig": {{"NetworkMode": "bridge"}},
            "NetworkSettings": {{"Networks": {{}}}}, "Mounts": []}}"#
        )
    };
    let list = format!(
        "[{}, {}, {}]",
        summary("c-moved", MOVED),
        summary("c-byid", MOVED),
        summary("c-tagged", "registry.example/shop/web:1.2")
    );
    let inspect = |id: &str, config_image: &str| {
        format!(
            r#"{{"Id": "{id}", "RestartCount": 0,
            "State": {{"Status": "running", "Running": true, "ExitCode": 0, "Error": "",
              "StartedAt": "{CREATED_OLD}", "FinishedAt": "0001-01-01T00:00:00Z"}},
            "Image": "{MOVED}", "Config": {{"Image": "{config_image}"}}}}"#
        )
    };
    // The first repo digest is another repository's, so only the corrected reference picks the
    // right one.
    let image = format!(
        r#"{{"Id": "{MOVED}", "RepoTags": [],
        "RepoDigests": ["mirror.example/other@{DIGEST_NEW}", "registry.example/shop/web@{DIGEST_OLD}"],
        "Os": "linux", "Architecture": "amd64", "Size": 5000, "Config": {{}},
        "RootFS": {{"Type": "layers"}}}}"#
    );
    let image_path = format!("/images/{MOVED}/json");
    let (moved, by_id, tagged) = (
        inspect("c-moved", "registry.example/shop/web:1.2"),
        inspect("c-byid", MOVED),
        inspect("c-tagged", "registry.example/shop/web:1.1"),
    );
    let engine = Engine::start(&[
        ("/containers/json", Reply::ok(&list)),
        (&image_path, Reply::ok(&image)),
        ("/containers/c-moved/json", Reply::ok(&moved)),
        ("/containers/c-byid/json", Reply::ok(&by_id)),
        ("/containers/c-tagged/json", Reply::ok(&tagged)),
    ]);
    let got: BTreeMap<String, (String, String)> = engine
        .client()
        .list_containers(&engine.cx())
        .await
        .unwrap()
        .into_iter()
        .map(|info| (info.container_id, (info.image_ref, info.image_digest)))
        .collect();
    let pair = |reference: &str, digest: String| (reference.to_owned(), digest);
    let want = BTreeMap::from([
        (
            "c-moved".to_owned(),
            pair(
                "registry.example/shop/web:1.2",
                format!("registry.example/shop/web@{DIGEST_OLD}"),
            ),
        ),
        (
            "c-byid".to_owned(),
            pair(MOVED, format!("mirror.example/other@{DIGEST_NEW}")),
        ),
        // A summary that already names a reference keeps it: the config is consulted only for an
        // ID.
        (
            "c-tagged".to_owned(),
            pair(
                "registry.example/shop/web:1.2",
                format!("registry.example/shop/web@{DIGEST_OLD}"),
            ),
        ),
    ]);
    assert_eq!(got, want);
}

/// A list whose context ends mid-scan fails with that error at the first inspect it cut short,
/// and asks the engine nothing more: each later inspect would fail and warn the same way.
#[tokio::test]
async fn a_scan_cut_short_stops_at_its_first_failed_inspect() {
    // Held open with no body, so the first image inspect outlives the context.
    let held = Reply::Held(
        b"HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nConnection: close\r\n\r\n".to_vec(),
    );
    let engine = Engine::start(&[
        ("/containers/json", Reply::ok(PIN_CONTAINERS)),
        ("/images/sha256:img-busybox/json", held),
    ]);
    let cx = engine
        .cx()
        .with_timeout(std::time::Duration::from_millis(200));
    let error = engine.client().list_containers(&cx).await.unwrap_err();
    assert!(cx.err().is_some(), "the context ended: {error}");
    assert_eq!(
        engine.sent(),
        [
            "GET /v1.47/containers/json?all=1".to_owned(),
            "GET /v1.47/images/sha256:img-busybox/json".to_owned(),
        ],
        "an inspect after the context ended"
    );
}
