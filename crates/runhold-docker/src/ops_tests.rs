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

//! The mutations' requests on the wire, against Go's pins (`wirepin_internal_test.go`,
//! `legacynetworks_internal_test.go`, `specroundtrip_internal_test.go`).
//!
//! Go's pins were recorded from moby's v28 SDK; moby v0.6.2, whose requests Rust sends, differs
//! where Go's `wireAllowances` forgive it: its service inspect sends no `insertDefaults=false`
//! (finding 35). The paths carry the negotiated version prefix, `/v1.47`.

use docker_client::test_util::{Reply, Request};
use serde_json::Value;

use crate::error::{ErrorKind, Landed};
use crate::ops::{ExpectedImage, RolloutKind, Written};
use crate::test_support::Engine;

const CONTAINER: &str = "c1c1c1c1c1c1";
const SERVICE: &str = "svc1";
const DIGEST_OLD: &str = "sha256:1111111111111111111111111111111111111111111111111111111111111111";
const DIGEST_NEW: &str = "sha256:2222222222222222222222222222222222222222222222222222222222222222";

/// Go's `pinServiceInspect`: an API 1.47 service inspect, the shape `docker service inspect`
/// returns for a stack service.
fn pin_service_inspect() -> String {
    format!(
        r#"{{
  "ID": "svc1",
  "Version": {{"Index": 42}},
  "CreatedAt": "2026-01-01T00:00:00Z",
  "UpdatedAt": "2026-01-02T00:00:00Z",
  "Spec": {{
    "Name": "shop_web",
    "Labels": {{"com.docker.stack.namespace": "shop"}},
    "TaskTemplate": {{
      "ContainerSpec": {{
        "Image": "registry.example/shop/web:1.2@{DIGEST_OLD}",
        "Labels": {{"tier": "front"}},
        "Env": ["A=1"],
        "Mounts": [{{"Type": "volume", "Source": "shop_data", "Target": "/data"}}],
        "Isolation": "default"
      }},
      "Resources": {{"Limits": {{"MemoryBytes": 268435456}}, "Reservations": {{}}}},
      "RestartPolicy": {{"Condition": "any", "MaxAttempts": 0}},
      "Placement": {{
        "Constraints": ["node.role==worker"],
        "Platforms": [{{"Architecture": "amd64", "OS": "linux"}}]
      }},
      "Networks": [{{"Target": "netshop", "Aliases": ["web"]}}],
      "ForceUpdate": 3,
      "Runtime": "container"
    }},
    "Mode": {{"Replicated": {{"Replicas": 2}}}},
    "UpdateConfig": {{
      "Parallelism": 1, "FailureAction": "pause", "Monitor": 5000000000,
      "MaxFailureRatio": 0, "Order": "stop-first"
    }},
    "RollbackConfig": {{
      "Parallelism": 1, "FailureAction": "pause", "Monitor": 5000000000,
      "MaxFailureRatio": 0, "Order": "stop-first"
    }},
    "EndpointSpec": {{
      "Mode": "vip",
      "Ports": [{{"Protocol": "tcp", "TargetPort": 80, "PublishedPort": 8080, "PublishMode": "ingress"}}]
    }}
  }},
  "Endpoint": {{"Spec": {{"Mode": "vip"}}}}
}}"#
    )
}

/// Go's `pinLegacyServiceInspect`: a network attached at the spec's top level.
fn pin_legacy_service_inspect() -> String {
    format!(
        r#"{{
  "ID": "svc1",
  "Version": {{"Index": 7}},
  "Spec": {{
    "Name": "legacy",
    "TaskTemplate": {{
      "ContainerSpec": {{"Image": "registry.example/legacy:1@{DIGEST_OLD}"}},
      "ForceUpdate": 0, "Runtime": "container"
    }},
    "Mode": {{"Replicated": {{"Replicas": 1}}}},
    "Networks": [{{"Target": "secret-backend-net", "Aliases": ["legacy"]}}]
  }}
}}"#
    )
}

const KITCHEN_SINK: &str =
    include_str!("../../../testenv/fixtures/service-spec/service-container-kitchen-sink.json");
const PLUGIN_RUNTIME: &str =
    include_str!("../../../testenv/fixtures/service-spec/service-plugin-runtime.json");

/// The engine of a service test: `inspect` for the service, an update accepted.
fn service_engine(id: &str, inspect: &str) -> Engine {
    Engine::start(&[
        (&format!("/services/{id}"), Reply::ok(inspect)),
        (
            &format!("/services/{id}/update"),
            Reply::ok(r#"{"Warnings":null}"#),
        ),
    ])
}

/// `inspect`'s `Spec` after `change`, as a JSON value to compare a body with.
fn spec_after(inspect: &str, change: impl FnOnce(&mut Value)) -> Value {
    let mut service: Value = serde_json::from_str(inspect).unwrap();
    let mut spec = service["Spec"].take();
    change(&mut spec);
    spec
}

/// The update the engine received: its target and its body.
fn update_of(engine: &Engine) -> (String, Value) {
    let requests: Vec<Request> = engine
        .requests()
        .into_iter()
        .filter(|request| request.method == "POST")
        .collect();
    assert_eq!(requests.len(), 1, "{:?}", engine.sent());
    let body = serde_json::from_slice(&requests[0].body).unwrap();
    (requests[0].raw_path().to_owned(), body)
}

/// Go: `TestWirePin_ContainerActions`
#[tokio::test]
async fn wire_pin_container_actions() {
    let routes = [
        (
            format!("/containers/{CONTAINER}/restart"),
            Reply::status(204),
        ),
        (format!("/containers/{CONTAINER}/stop"), Reply::status(204)),
        (format!("/containers/{CONTAINER}"), Reply::status(204)),
    ];
    let routes: Vec<(&str, Reply)> = routes
        .iter()
        .map(|(path, reply)| (path.as_str(), reply.clone()))
        .collect();
    for (name, want) in [
        // No t and no signal: the engine applies the container's own stop timeout and signal.
        (
            "restart",
            format!("POST /v1.47/containers/{CONTAINER}/restart"),
        ),
        ("stop", format!("POST /v1.47/containers/{CONTAINER}/stop")),
        // force, and never v=1: a container's volumes are not removed with it.
        (
            "remove",
            format!("DELETE /v1.47/containers/{CONTAINER}?force=1"),
        ),
    ] {
        let engine = Engine::start(&routes);
        let client = engine.client();
        let cx = engine.cx();
        match name {
            "restart" => client.restart_container(&cx, CONTAINER).await,
            "stop" => client.stop_container(&cx, CONTAINER).await,
            _ => client.remove_container(&cx, CONTAINER).await,
        }
        .unwrap();
        assert_eq!(engine.sent(), [want], "{name}");
        let request = engine.requests().pop().unwrap();
        assert!(request.body.is_empty(), "{name}");
        assert_eq!(request.header("content-type"), None, "{name}");
    }
}

/// A container already stopped answers `304`, which moby's client reads as success.
#[tokio::test]
async fn stopping_a_stopped_container_succeeds() {
    let engine = Engine::start(&[(&format!("/containers/{CONTAINER}/stop"), Reply::status(304))]);
    engine
        .client()
        .stop_container(&engine.cx(), CONTAINER)
        .await
        .unwrap();
}

/// A refusal carries Go's prefix, the ID quoted, and the engine's kind and message.
#[tokio::test]
async fn a_refused_mutation_says_what_failed() {
    let engine = Engine::start(&[(
        &format!("/containers/{CONTAINER}"),
        Reply::error(409, "cannot remove container: in use"),
    )]);
    let error = engine
        .client()
        .remove_container(&engine.cx(), CONTAINER)
        .await
        .unwrap_err();
    assert_eq!(error.kind(), ErrorKind::Conflict);
    assert_eq!(
        error.to_string(),
        format!(
            "remove container \"{CONTAINER}\": Error response from daemon: cannot remove \
             container: in use"
        )
    );
}

/// An empty ID is refused before anything is sent, as moby's `trimID` refuses it.
#[tokio::test]
async fn an_empty_id_sends_nothing() {
    let engine = Engine::start(&[]);
    let error = engine
        .client()
        .restart_container(&engine.cx(), "  ")
        .await
        .unwrap_err();
    assert_eq!(
        error.to_string(),
        "restart container \"  \": invalid container name or ID: value is empty"
    );
    assert!(engine.sent().is_empty());
}

/// An ID goes into the path escaped as moby escapes it.
#[tokio::test]
async fn an_id_is_escaped_into_the_path() {
    let engine = Engine::start(&[("/secrets/a%3Fb", Reply::status(204))]);
    engine
        .client()
        .remove_secret(&engine.cx(), "a?b")
        .await
        .unwrap();
    assert_eq!(engine.sent(), ["DELETE /v1.47/secrets/a%3Fb"]);
}

/// Go: `TestWirePin_ServiceRestart`
#[tokio::test]
async fn wire_pin_service_restart() {
    let inspect = pin_service_inspect();
    let engine = service_engine(SERVICE, &inspect);
    engine
        .client()
        .restart_service(&engine.cx(), SERVICE)
        .await
        .unwrap();
    assert_eq!(
        engine.sent(),
        [
            format!("GET /v1.47/services/{SERVICE}"),
            format!("POST /v1.47/services/{SERVICE}/update?version=42"),
        ]
    );
    let want = spec_after(&inspect, |spec| {
        spec["TaskTemplate"]["ForceUpdate"] = Value::from(4);
    });
    assert_eq!(update_of(&engine).1, want);
}

/// Go: `TestWirePin_ServiceRefresh`
#[tokio::test]
async fn wire_pin_service_refresh() {
    let inspect = pin_service_inspect();
    let engine = service_engine(SERVICE, &inspect);
    let written = engine
        .client()
        .refresh_service_image_digest(&engine.cx(), SERVICE, DIGEST_NEW, None)
        .await
        .unwrap();
    let want = spec_after(&inspect, |spec| {
        spec["TaskTemplate"]["ContainerSpec"]["Image"] =
            Value::from(format!("registry.example/shop/web:1.2@{DIGEST_NEW}"));
    });
    let (target, body) = update_of(&engine);
    assert_eq!(
        target,
        format!("/v1.47/services/{SERVICE}/update?version=42")
    );
    assert_eq!(body, want);
    assert_eq!(
        written,
        Written {
            at_version: 42,
            old_image: format!("registry.example/shop/web:1.2@{DIGEST_OLD}"),
            new_image: format!("registry.example/shop/web:1.2@{DIGEST_NEW}"),
            rollout: RolloutKind::Rolling,
        }
    );
}

/// What rolls out is read from the inspected spec's mode: a service scaled to zero and a job
/// replace no running task; any other mode, an unknown one included, is a rolling update.
#[tokio::test]
async fn a_refresh_reports_the_rollout_of_the_live_spec() {
    for (mode, wanted) in [
        (r#"{"Replicated": {"Replicas": 0}}"#, RolloutKind::None),
        (
            r#"{"ReplicatedJob": {"MaxConcurrent": 1}}"#,
            RolloutKind::None,
        ),
        (r#"{"GlobalJob": {}}"#, RolloutKind::None),
        (r#"{"Replicated": {"Replicas": 2}}"#, RolloutKind::Rolling),
        (r#"{"Global": {}}"#, RolloutKind::Rolling),
        (r#"{"Replicated": {}}"#, RolloutKind::Rolling),
    ] {
        let inspect = format!(
            r#"{{"ID": "svc1", "Version": {{"Index": 5}},
                "Spec": {{"Mode": {mode},
                          "TaskTemplate": {{"ContainerSpec": {{"Image": "app:1"}}}}}}}}"#
        );
        let engine = service_engine(SERVICE, &inspect);
        let written = engine
            .client()
            .refresh_service_image_digest(&engine.cx(), SERVICE, DIGEST_NEW, None)
            .await
            .unwrap();
        assert_eq!(written.rollout, wanted, "{mode}");
        assert_eq!(written.at_version, 5, "{mode}");
        assert_eq!(written.old_image, "app:1", "{mode}");
    }
}

/// A failed refresh says whether the update may have landed: everything refused before the
/// update is sent, and the engine's own refusal of it, did not; an answer lost after it was sent,
/// or a server error, may have.
#[tokio::test]
async fn a_failed_refresh_says_whether_it_may_have_landed() {
    let inspect = pin_service_inspect();
    for (name, reply, wanted) in [
        (
            "conflict",
            Reply::error(409, "update out of sequence"),
            Landed::No,
        ),
        (
            "not found",
            Reply::error(404, "service not found"),
            Landed::No,
        ),
        ("bad request", Reply::error(400, "invalid spec"), Landed::No),
        ("server error", Reply::error(500, "boom"), Landed::Unknown),
        ("lost answer", Reply::Raw(Vec::new()), Landed::Unknown),
        ("garbled answer", Reply::ok("not json"), Landed::Unknown),
        ("no answer", Reply::Silent, Landed::Unknown),
    ] {
        let engine = Engine::start(&[
            (&format!("/services/{SERVICE}"), Reply::ok(&inspect)),
            (&format!("/services/{SERVICE}/update"), reply),
        ]);
        let cx = engine
            .cx()
            .with_timeout(std::time::Duration::from_millis(500));
        let error = engine
            .client()
            .refresh_service_image_digest(&cx, SERVICE, DIGEST_NEW, None)
            .await
            .unwrap_err();
        assert_eq!(error.landed(), wanted, "{name}: {error}");
    }

    let refused = Engine::start(&[(
        &format!("/services/{SERVICE}"),
        Reply::error(404, "no such service"),
    )]);
    let error = refused
        .client()
        .refresh_service_image_digest(&refused.cx(), SERVICE, DIGEST_NEW, None)
        .await
        .unwrap_err();
    assert_eq!(error.landed(), Landed::No, "a failed inspect: {error}");
}

/// A pinned refresh of the spec its caller checked re-pins it exactly as an unpinned one does.
#[tokio::test]
async fn a_pinned_refresh_of_the_checked_spec_re_pins_it() {
    let inspect = pin_service_inspect();
    let engine = service_engine(SERVICE, &inspect);
    let expected = ExpectedImage {
        reference: "registry.example/shop/web:1.2",
        digest: DIGEST_OLD,
    };
    engine
        .client()
        .refresh_service_image_digest(&engine.cx(), SERVICE, DIGEST_NEW, Some(expected))
        .await
        .unwrap();
    let want = spec_after(&inspect, |spec| {
        spec["TaskTemplate"]["ContainerSpec"]["Image"] =
            Value::from(format!("registry.example/shop/web:1.2@{DIGEST_NEW}"));
    });
    assert_eq!(update_of(&engine).1, want);
}

/// A spec redeployed since the check, under another tag or another digest, is refused before any
/// update is sent.
#[tokio::test]
async fn a_pinned_refresh_of_a_changed_spec_sends_nothing() {
    let other_digest = "sha256:3333333333333333333333333333333333333333333333333333333333333333";
    for expected in [
        ExpectedImage {
            reference: "registry.example/shop/web:1.3",
            digest: DIGEST_OLD,
        },
        ExpectedImage {
            reference: "registry.example/shop/web:1.2",
            digest: other_digest,
        },
        ExpectedImage {
            reference: "registry.example/shop/web:1.2",
            digest: "",
        },
    ] {
        let engine = service_engine(SERVICE, &pin_service_inspect());
        let error = engine
            .client()
            .refresh_service_image_digest(&engine.cx(), SERVICE, DIGEST_NEW, Some(expected))
            .await
            .unwrap_err();
        assert_eq!(
            error.kind(),
            ErrorKind::SpecChanged,
            "{expected:?}: {error}"
        );
        assert_eq!(error.landed(), Landed::No, "{expected:?}");
        assert_eq!(
            engine.sent(),
            [format!("GET /v1.47/services/{SERVICE}")],
            "{expected:?}"
        );
    }
}

/// A spec redeployed as a digest-only pin since the check is a change, not a refused shape: the
/// caller skips it as changed rather than failing it.
#[tokio::test]
async fn a_pinned_refresh_of_a_spec_now_digest_only_reads_as_changed() {
    let inspect = format!(
        r#"{{"ID": "svc1", "Version": {{"Index": 1}},
            "Spec": {{"TaskTemplate": {{"ContainerSpec": {{"Image": "registry.example/shop/web@{DIGEST_NEW}"}}}}}}}}"#
    );
    let engine = service_engine(SERVICE, &inspect);
    let error = engine
        .client()
        .refresh_service_image_digest(
            &engine.cx(),
            SERVICE,
            DIGEST_NEW,
            Some(ExpectedImage {
                reference: "registry.example/shop/web:1.2",
                digest: DIGEST_OLD,
            }),
        )
        .await
        .unwrap_err();
    assert_eq!(error.kind(), ErrorKind::SpecChanged, "{error}");
    assert_eq!(engine.sent(), [format!("GET /v1.47/services/{SERVICE}")]);
}

/// Go: `TestWirePin_ResourceRemovals`
#[tokio::test]
async fn wire_pin_resource_removals() {
    let network = r#"{"Name": "scratch", "Id": "net1", "Created": "2026-01-01T00:00:00Z",
        "Scope": "local", "Driver": "bridge", "EnableIPv6": false,
        "IPAM": {"Driver": "default", "Options": null, "Config": []},
        "Internal": false, "Attachable": false, "Ingress": false, "ConfigFrom": {"Network": ""},
        "ConfigOnly": false, "Containers": {}, "Options": {}, "Labels": {}}"#;
    let volume = r#"{"CreatedAt": "2026-01-01T00:00:00Z", "Driver": "local",
        "Labels": null, "Mountpoint": "/var/lib/docker/volumes/vol1/_data", "Name": "vol1",
        "Options": null, "Scope": "local"}"#;
    for (name, want) in [
        ("service", vec![format!("DELETE /v1.47/services/{SERVICE}")]),
        (
            "network",
            vec![
                "GET /v1.47/networks/net1".to_owned(),
                "DELETE /v1.47/networks/net1".to_owned(),
            ],
        ),
        (
            // Never force: see remove_volume.
            "volume",
            vec![
                "GET /v1.47/volumes/vol1".to_owned(),
                "DELETE /v1.47/volumes/vol1".to_owned(),
            ],
        ),
        ("config", vec!["DELETE /v1.47/configs/cfg1".to_owned()]),
        ("secret", vec!["DELETE /v1.47/secrets/sec1".to_owned()]),
    ] {
        // The fake engine routes by path, and a GET and a DELETE share theirs: the inspect is
        // answered with the object, the removal with the same 200.
        let engine = Engine::start(&[
            (&format!("/services/{SERVICE}"), Reply::status(200)),
            ("/networks/net1", Reply::ok(network)),
            ("/volumes/vol1", Reply::ok(volume)),
            ("/configs/cfg1", Reply::status(204)),
            ("/secrets/sec1", Reply::status(204)),
        ]);
        let (client, cx) = (engine.client(), engine.cx());
        match name {
            "service" => client.remove_service(&cx, SERVICE).await,
            "network" => client.remove_network(&cx, "net1").await,
            "volume" => client.remove_volume(&cx, "vol1").await,
            "config" => client.remove_config(&cx, "cfg1").await,
            _ => client.remove_secret(&cx, "sec1").await,
        }
        .unwrap();
        assert_eq!(engine.sent(), want, "{name}");
    }
}

/// A network or a volume Runhold does not support removing is refused on its live facts, with
/// the verdict's reason, and nothing is removed.
#[tokio::test]
async fn a_blocked_removal_removes_nothing() {
    let engine = Engine::start(&[
        (
            "/networks/n1",
            Reply::ok(r#"{"Name": "weave0", "Driver": "weaveworks/net-plugin", "Scope": "local"}"#),
        ),
        (
            "/volumes/v1",
            Reply::ok(r#"{"Name": "v1", "Driver": "rexray/ebs", "Scope": "local"}"#),
        ),
    ]);
    let (client, cx) = (engine.client(), engine.cx());
    let network = client.remove_network(&cx, "n1").await.unwrap_err();
    assert_eq!(network.kind(), ErrorKind::RemovalUnsupported);
    assert_eq!(
        network.to_string(),
        "removal is not supported for this resource: Network driver \"weaveworks/net-plugin\" \
         is not one Runhold supports removing (bridge, overlay, macvlan, ipvlan)"
    );
    let volume = client.remove_volume(&cx, "v1").await.unwrap_err();
    assert_eq!(volume.kind(), ErrorKind::RemovalUnsupported);
    assert_eq!(
        engine.sent(),
        ["GET /v1.47/networks/n1", "GET /v1.47/volumes/v1"]
    );
}

/// Go: `TestResources_Removal` (`test/integration/resource_removal_test.go`), on a fake engine:
/// the outcomes it pins are this crate's decisions over the engine's answers. A supported unused
/// object is removed, a predefined network is refused before anything is sent, and the engine's own
/// refusal of an object in use stands, under Go's prefix and not as a removal Runhold refused.
#[tokio::test]
async fn resources_removal() {
    let bridge = |name: &str| {
        Reply::ok(&format!(
            r#"{{"Name": "{name}", "Id": "{name}-id", "Driver": "bridge", "Scope": "local"}}"#
        ))
    };
    let local_volume = |name: &str| {
        Reply::ok(&format!(
            r#"{{"Name": "{name}", "Driver": "local", "Scope": "local"}}"#
        ))
    };
    let engine = Engine::start(&[
        ("/networks/unused", bridge("unused")),
        ("/networks/bridge", bridge("bridge")),
        (
            "DELETE /networks/in-use",
            Reply::error(
                409,
                "error while removing network: network in-use has active endpoints",
            ),
        ),
        ("/networks/in-use", bridge("in-use")),
        ("/volumes/unused", local_volume("unused")),
        (
            "DELETE /volumes/in-use",
            Reply::error(409, "remove in-use: volume is in use - [c1]"),
        ),
        ("/volumes/in-use", local_volume("in-use")),
        ("/configs/cfg1", Reply::status(204)),
        ("/secrets/sec1", Reply::status(204)),
    ]);
    let (client, cx) = (engine.client(), engine.cx());

    // network
    client.remove_network(&cx, "unused").await.unwrap();
    let predefined = client.remove_network(&cx, "bridge").await.unwrap_err();
    assert_eq!(
        predefined.kind(),
        ErrorKind::RemovalUnsupported,
        "{predefined}"
    );
    assert_eq!(
        predefined.to_string(),
        "removal is not supported for this resource: \"bridge\" is one of Docker's predefined \
         networks and cannot be removed"
    );
    let in_use = client.remove_network(&cx, "in-use").await.unwrap_err();
    assert_ne!(in_use.kind(), ErrorKind::RemovalUnsupported, "{in_use}");
    assert_eq!(
        in_use.to_string(),
        "remove network \"in-use\": Error response from daemon: error while removing network: \
         network in-use has active endpoints"
    );

    // volume
    client.remove_volume(&cx, "unused").await.unwrap();
    let in_use = client.remove_volume(&cx, "in-use").await.unwrap_err();
    assert_ne!(in_use.kind(), ErrorKind::RemovalUnsupported, "{in_use}");
    assert_eq!(
        in_use.to_string(),
        "remove volume \"in-use\": Error response from daemon: remove in-use: volume is in use - \
         [c1]"
    );

    // swarm objects
    client.remove_config(&cx, "cfg1").await.unwrap();
    client.remove_secret(&cx, "sec1").await.unwrap();

    assert_eq!(
        engine.sent(),
        [
            "GET /v1.47/networks/unused",
            "DELETE /v1.47/networks/unused",
            // Refused before anything is attempted.
            "GET /v1.47/networks/bridge",
            "GET /v1.47/networks/in-use",
            "DELETE /v1.47/networks/in-use",
            "GET /v1.47/volumes/unused",
            "DELETE /v1.47/volumes/unused",
            "GET /v1.47/volumes/in-use",
            "DELETE /v1.47/volumes/in-use",
            "DELETE /v1.47/configs/cfg1",
            "DELETE /v1.47/secrets/sec1",
        ]
    );
}

/// Go: `TestRefuseLegacyNetworks`
#[test]
fn refuse_legacy_networks() {
    let unsupported = Some(ErrorKind::ServiceUpdateUnsupported);
    for (name, raw, refused) in [
        (
            "top-level networks",
            pin_legacy_service_inspect(),
            unsupported,
        ),
        ("task template networks only", pin_service_inspect(), None),
        (
            "empty top-level list",
            r#"{"Spec": {"Networks": []}}"#.to_owned(),
            None,
        ),
        (
            "null top-level list",
            r#"{"Spec": {"Networks": null}}"#.to_owned(),
            None,
        ),
        (
            "no spec networks at all",
            r#"{"Spec": {"Name": "x"}}"#.to_owned(),
            None,
        ),
        (
            "a null entry counts, as Go's zero element does",
            r#"{"Spec": {"Networks": [null]}}"#.to_owned(),
            unsupported,
        ),
        (
            "a shape Go cannot decode fails closed",
            r#"{"Spec": {"Networks": {"Target": "x"}}}"#.to_owned(),
            Some(ErrorKind::Other),
        ),
        (
            "a previous spec Go cannot decode fails closed",
            r#"{"Spec": {}, "PreviousSpec": {"Networks": "x"}}"#.to_owned(),
            Some(ErrorKind::Other),
        ),
    ] {
        let service: Value = serde_json::from_str(&raw).unwrap();
        let result = crate::ops::refuse_legacy_networks(&service);
        assert_eq!(
            result.as_ref().err().map(crate::Error::kind),
            refused,
            "{name}: {result:?}"
        );
        if refused == Some(ErrorKind::Other) {
            let text = result.unwrap_err().to_string();
            assert!(
                text.starts_with("decode service networks: "),
                "{name}: {text}"
            );
        }
    }
}

/// Go: `TestLegacyNetworks_UpdateIsNeverSent`
#[tokio::test]
async fn legacy_networks_update_is_never_sent() {
    for name in ["restart", "refresh"] {
        let engine = service_engine(SERVICE, &pin_legacy_service_inspect());
        let (client, cx) = (engine.client(), engine.cx());
        let error = match name {
            "restart" => client.restart_service(&cx, SERVICE).await,
            _ => client
                .refresh_service_image_digest(&cx, SERVICE, DIGEST_NEW, None)
                .await
                .map(drop),
        }
        .unwrap_err();
        assert_eq!(error.landed(), Landed::No, "{name}");
        assert_eq!(error.kind(), ErrorKind::ServiceUpdateUnsupported, "{name}");
        let text = error.to_string();
        assert!(text.contains("redeploy"), "{name}: {text}");
        assert!(!text.contains("secret-backend-net"), "{name}: {text}");
        assert!(
            text.starts_with(&format!(
                "{name} service \"svc1\": service update is not supported for this service: "
            )),
            "{name}: {text}"
        );
        assert_eq!(engine.sent(), [format!("GET /v1.47/services/{SERVICE}")]);
    }
}

/// Go: `TestRefreshServiceImageDigest_DigestOnlyPinGuard`, driven through the refresh: a
/// digest-only pin is refused before the update, a tag with or without a digest goes through.
#[tokio::test]
async fn refresh_digest_only_pin_guard() {
    let digest = format!("sha256:{}", "a".repeat(64));
    for (name, image, refused) in [
        (
            "floating tag",
            "docker.io/library/nginx:latest".to_owned(),
            false,
        ),
        (
            "swarm-resolved tag@sha256:old",
            format!("docker.io/library/nginx:latest@{digest}"),
            false,
        ),
        (
            "digest-only pin",
            format!("docker.io/library/nginx@{digest}"),
            true,
        ),
    ] {
        let inspect = format!(
            r#"{{"ID": "svc1", "Version": {{"Index": 1}},
                "Spec": {{"TaskTemplate": {{"ContainerSpec": {{"Image": "{image}"}}}}}}}}"#
        );
        let engine = service_engine(SERVICE, &inspect);
        let result = engine
            .client()
            .refresh_service_image_digest(&engine.cx(), SERVICE, DIGEST_NEW, None)
            .await;
        assert_eq!(result.is_err(), refused, "{name}: {result:?}");
        if refused {
            assert_eq!(
                result.unwrap_err().to_string(),
                format!(
                    "spec image is a digest-only pin \"{digest}\"; refusing same-reference digest \
                     refresh"
                )
            );
            assert_eq!(engine.sent().len(), 1, "{name}");
        } else {
            // moby's familiar form: Docker Hub's library images by their short name.
            assert_eq!(
                update_of(&engine).1["TaskTemplate"]["ContainerSpec"]["Image"],
                Value::from(format!("nginx:latest@{DIGEST_NEW}")),
                "{name}"
            );
        }
    }
}

/// moby's `ServiceUpdate` gives an image with neither a tag nor a digest `:latest`, and writes a
/// Docker Hub one in its familiar form (finding 35).
#[tokio::test]
async fn an_update_sends_the_image_in_moby_s_familiar_form() {
    for (image, want) in [
        ("nginx", "nginx:latest"),
        ("docker.io/library/nginx:1", "nginx:1"),
        ("registry.example/app", "registry.example/app:latest"),
        ("not a reference!", "not a reference!"),
    ] {
        let inspect = format!(
            r#"{{"ID": "svc1", "Version": {{"Index": 5}},
                "Spec": {{"TaskTemplate": {{"ContainerSpec": {{"Image": "{image}"}}}}}}}}"#
        );
        let engine = service_engine(SERVICE, &inspect);
        engine
            .client()
            .restart_service(&engine.cx(), SERVICE)
            .await
            .unwrap();
        let (_, body) = update_of(&engine);
        assert_eq!(
            body["TaskTemplate"]["ContainerSpec"]["Image"],
            Value::from(want),
            "{image}"
        );
        assert_eq!(
            body["TaskTemplate"]["ForceUpdate"],
            Value::from(1),
            "{image}"
        );
    }
}

/// moby's `validateServiceSpec` refuses a spec it would not send, before anything is sent.
#[tokio::test]
async fn an_inconsistent_spec_is_refused_before_the_update() {
    for (template, want) in [
        (
            r#"{"ContainerSpec": {"Image": "a"}, "PluginSpec": {"name": "p"}, "Runtime": "plugin"}"#,
            "must not specify both a container spec and a plugin spec in the task template",
        ),
        (
            r#"{"PluginSpec": {"name": "p"}, "Runtime": "container"}"#,
            "mismatched runtime with plugin spec",
        ),
        (
            r#"{"ContainerSpec": {"Image": "a"}, "Runtime": "plugin"}"#,
            "mismatched runtime with container spec",
        ),
    ] {
        let inspect = format!(
            r#"{{"ID": "svc1", "Version": {{"Index": 5}}, "Spec": {{"TaskTemplate": {template}}}}}"#
        );
        let engine = service_engine(SERVICE, &inspect);
        let error = engine
            .client()
            .restart_service(&engine.cx(), SERVICE)
            .await
            .unwrap_err();
        assert_eq!(
            error.to_string(),
            format!("update service \"svc1\": {want}")
        );
        assert_eq!(engine.sent().len(), 1, "{want}");
    }
}

/// Go: `TestServiceSpecRoundTrip_ContainerRestart`
#[tokio::test]
async fn service_spec_round_trip_container_restart() {
    let engine = service_engine("svc1", KITCHEN_SINK);
    engine
        .client()
        .restart_service(&engine.cx(), "svc1")
        .await
        .unwrap();
    let want = spec_after(KITCHEN_SINK, |spec| {
        spec["TaskTemplate"]["ForceUpdate"] = Value::from(1);
    });
    let (target, body) = update_of(&engine);
    assert_eq!(target, "/v1.47/services/svc1/update?version=22");
    assert_eq!(body, want);
}

/// Go: `TestServiceSpecRoundTrip_ContainerRefresh`
#[tokio::test]
async fn service_spec_round_trip_container_refresh() {
    let engine = service_engine("svc1", KITCHEN_SINK);
    engine
        .client()
        .refresh_service_image_digest(&engine.cx(), "svc1", DIGEST_NEW, None)
        .await
        .unwrap();
    let want = spec_after(KITCHEN_SINK, |spec| {
        spec["TaskTemplate"]["ContainerSpec"]["Image"] =
            Value::from(format!("registry.example/kitchen/sink:1.0@{DIGEST_NEW}"));
    });
    let (target, body) = update_of(&engine);
    assert_eq!(target, "/v1.47/services/svc1/update?version=22");
    assert_eq!(body, want);
}

/// Go: `TestServiceSpecRoundTrip_PluginRestart`
#[tokio::test]
async fn service_spec_round_trip_plugin_restart() {
    let engine = service_engine("svc2", PLUGIN_RUNTIME);
    engine
        .client()
        .restart_service(&engine.cx(), "svc2")
        .await
        .unwrap();
    let want = spec_after(PLUGIN_RUNTIME, |spec| {
        spec["TaskTemplate"]["ForceUpdate"] = Value::from(3);
    });
    let (target, body) = update_of(&engine);
    assert_eq!(target, "/v1.47/services/svc2/update?version=11");
    assert_eq!(body, want);
}

/// Go: `TestServiceSpecRoundTrip_KitchenSinkSetsEveryField`
#[test]
fn service_spec_round_trip_kitchen_sink_sets_every_field() {
    let service: Value = serde_json::from_str(KITCHEN_SINK).unwrap();
    for path in KITCHEN_SINK_FIELDS {
        let segments: Vec<&str> = path.split('.').collect();
        assert!(
            field_is_set(&service["Spec"], &segments),
            "Spec.{path} is not set in the kitchen-sink fixture"
        );
    }
}

/// Go's `kitchenSinkFields`: the v1.56 swagger's `ServiceSpec` leaves for a container-runtime
/// service; a segment ending in `[]` means "in some element of that array".
const KITCHEN_SINK_FIELDS: &[&str] = &[
    "Name",
    "Labels",
    "TaskTemplate.ContainerSpec.Image",
    "TaskTemplate.ContainerSpec.Labels",
    "TaskTemplate.ContainerSpec.Command",
    "TaskTemplate.ContainerSpec.Args",
    "TaskTemplate.ContainerSpec.Hostname",
    "TaskTemplate.ContainerSpec.Env",
    "TaskTemplate.ContainerSpec.Dir",
    "TaskTemplate.ContainerSpec.User",
    "TaskTemplate.ContainerSpec.Groups",
    "TaskTemplate.ContainerSpec.Privileges.CredentialSpec.Config",
    "TaskTemplate.ContainerSpec.Privileges.SELinuxContext.User",
    "TaskTemplate.ContainerSpec.Privileges.SELinuxContext.Role",
    "TaskTemplate.ContainerSpec.Privileges.SELinuxContext.Type",
    "TaskTemplate.ContainerSpec.Privileges.SELinuxContext.Level",
    "TaskTemplate.ContainerSpec.Privileges.Seccomp.Mode",
    "TaskTemplate.ContainerSpec.Privileges.Seccomp.Profile",
    "TaskTemplate.ContainerSpec.Privileges.AppArmor.Mode",
    "TaskTemplate.ContainerSpec.Privileges.NoNewPrivileges",
    "TaskTemplate.ContainerSpec.TTY",
    "TaskTemplate.ContainerSpec.OpenStdin",
    "TaskTemplate.ContainerSpec.ReadOnly",
    "TaskTemplate.ContainerSpec.Mounts[].Target",
    "TaskTemplate.ContainerSpec.Mounts[].Source",
    "TaskTemplate.ContainerSpec.Mounts[].Type",
    "TaskTemplate.ContainerSpec.Mounts[].ReadOnly",
    "TaskTemplate.ContainerSpec.Mounts[].BindOptions.Propagation",
    "TaskTemplate.ContainerSpec.Mounts[].BindOptions.NonRecursive",
    "TaskTemplate.ContainerSpec.Mounts[].VolumeOptions.NoCopy",
    "TaskTemplate.ContainerSpec.Mounts[].VolumeOptions.Labels",
    "TaskTemplate.ContainerSpec.Mounts[].VolumeOptions.DriverConfig.Name",
    "TaskTemplate.ContainerSpec.Mounts[].VolumeOptions.DriverConfig.Options",
    "TaskTemplate.ContainerSpec.Mounts[].VolumeOptions.Subpath",
    "TaskTemplate.ContainerSpec.Mounts[].TmpfsOptions.SizeBytes",
    "TaskTemplate.ContainerSpec.Mounts[].TmpfsOptions.Mode",
    "TaskTemplate.ContainerSpec.Mounts[].TmpfsOptions.Options",
    "TaskTemplate.ContainerSpec.StopSignal",
    "TaskTemplate.ContainerSpec.StopGracePeriod",
    "TaskTemplate.ContainerSpec.Healthcheck.Test",
    "TaskTemplate.ContainerSpec.Healthcheck.Interval",
    "TaskTemplate.ContainerSpec.Healthcheck.Timeout",
    "TaskTemplate.ContainerSpec.Healthcheck.Retries",
    "TaskTemplate.ContainerSpec.Healthcheck.StartPeriod",
    "TaskTemplate.ContainerSpec.Healthcheck.StartInterval",
    "TaskTemplate.ContainerSpec.Hosts",
    "TaskTemplate.ContainerSpec.DNSConfig.Nameservers",
    "TaskTemplate.ContainerSpec.DNSConfig.Search",
    "TaskTemplate.ContainerSpec.DNSConfig.Options",
    "TaskTemplate.ContainerSpec.Secrets[].File.Name",
    "TaskTemplate.ContainerSpec.Secrets[].File.UID",
    "TaskTemplate.ContainerSpec.Secrets[].File.GID",
    "TaskTemplate.ContainerSpec.Secrets[].File.Mode",
    "TaskTemplate.ContainerSpec.Secrets[].SecretID",
    "TaskTemplate.ContainerSpec.Secrets[].SecretName",
    "TaskTemplate.ContainerSpec.OomScoreAdj",
    "TaskTemplate.ContainerSpec.Configs[].File.Name",
    "TaskTemplate.ContainerSpec.Configs[].File.UID",
    "TaskTemplate.ContainerSpec.Configs[].File.GID",
    "TaskTemplate.ContainerSpec.Configs[].File.Mode",
    "TaskTemplate.ContainerSpec.Configs[].Runtime",
    "TaskTemplate.ContainerSpec.Configs[].ConfigID",
    "TaskTemplate.ContainerSpec.Configs[].ConfigName",
    "TaskTemplate.ContainerSpec.Isolation",
    "TaskTemplate.ContainerSpec.Init",
    "TaskTemplate.ContainerSpec.Sysctls",
    "TaskTemplate.ContainerSpec.CapabilityAdd",
    "TaskTemplate.ContainerSpec.CapabilityDrop",
    "TaskTemplate.ContainerSpec.Ulimits[].Name",
    "TaskTemplate.ContainerSpec.Ulimits[].Soft",
    "TaskTemplate.ContainerSpec.Ulimits[].Hard",
    "TaskTemplate.Resources.Limits.NanoCPUs",
    "TaskTemplate.Resources.Limits.MemoryBytes",
    "TaskTemplate.Resources.Limits.Pids",
    "TaskTemplate.Resources.Reservations.NanoCPUs",
    "TaskTemplate.Resources.Reservations.MemoryBytes",
    "TaskTemplate.Resources.Reservations.GenericResources[].NamedResourceSpec.Kind",
    "TaskTemplate.Resources.Reservations.GenericResources[].NamedResourceSpec.Value",
    "TaskTemplate.Resources.Reservations.GenericResources[].DiscreteResourceSpec.Kind",
    "TaskTemplate.Resources.Reservations.GenericResources[].DiscreteResourceSpec.Value",
    "TaskTemplate.Resources.SwapBytes",
    "TaskTemplate.Resources.MemorySwappiness",
    "TaskTemplate.RestartPolicy.Condition",
    "TaskTemplate.RestartPolicy.Delay",
    "TaskTemplate.RestartPolicy.MaxAttempts",
    "TaskTemplate.RestartPolicy.Window",
    "TaskTemplate.Placement.Constraints",
    "TaskTemplate.Placement.Preferences[].Spread.SpreadDescriptor",
    "TaskTemplate.Placement.MaxReplicas",
    "TaskTemplate.Placement.Platforms[].Architecture",
    "TaskTemplate.Placement.Platforms[].OS",
    "TaskTemplate.Runtime",
    "TaskTemplate.Networks[].Target",
    "TaskTemplate.Networks[].Aliases",
    "TaskTemplate.Networks[].DriverOpts",
    "TaskTemplate.LogDriver.Name",
    "TaskTemplate.LogDriver.Options",
    "Mode.Replicated.Replicas",
    "UpdateConfig.Parallelism",
    "UpdateConfig.Delay",
    "UpdateConfig.FailureAction",
    "UpdateConfig.Monitor",
    "UpdateConfig.MaxFailureRatio",
    "UpdateConfig.Order",
    "RollbackConfig.Parallelism",
    "RollbackConfig.Delay",
    "RollbackConfig.FailureAction",
    "RollbackConfig.Monitor",
    "RollbackConfig.MaxFailureRatio",
    "RollbackConfig.Order",
    "EndpointSpec.Mode",
    "EndpointSpec.Ports[].Name",
    "EndpointSpec.Ports[].Protocol",
    "EndpointSpec.Ports[].TargetPort",
    "EndpointSpec.Ports[].PublishedPort",
    "EndpointSpec.Ports[].PublishMode",
];

/// Go's `fieldIsSet`: whether `path` names a non-zero value under `node`, an array segment set
/// when any element has the rest set. An empty object counts as set (`Configs[].Runtime` is one
/// by design).
fn field_is_set(node: &Value, path: &[&str]) -> bool {
    let Some((first, rest)) = path.split_first() else {
        return is_non_zero(node);
    };
    let Some(object) = node.as_object() else {
        return false;
    };
    let (key, is_array) = first
        .strip_suffix("[]")
        .map_or((*first, false), |key| (key, true));
    let Some(child) = object.get(key) else {
        return false;
    };
    if !is_array {
        return field_is_set(child, rest);
    }
    child
        .as_array()
        .is_some_and(|elements| elements.iter().any(|element| field_is_set(element, rest)))
}

fn is_non_zero(value: &Value) -> bool {
    match value {
        Value::Null => false,
        Value::Bool(set) => *set,
        Value::Number(number) => number.as_f64().is_some_and(|number| number != 0.0),
        Value::String(text) => !text.is_empty(),
        Value::Array(items) => !items.is_empty(),
        Value::Object(_) => true,
    }
}

/// Finding 98 (decision 7 of the M4 plan): `runhold-protocol` turns on `serde_json`'s
/// `arbitrary_precision` for every crate in the graph, bollard's models included. An engine
/// integer past 2^53 and a fraction with no exact binary form still decode to their values and
/// are written back with Go's digits, as the inspected spec is sent back in the update.
#[tokio::test]
async fn engine_numbers_keep_their_value_under_arbitrary_precision() {
    let inspect = pin_service_inspect()
        .replace(
            r#""MemoryBytes": 268435456"#,
            r#""MemoryBytes": 9007199254740993"#,
        )
        .replacen(r#""MaxFailureRatio": 0"#, r#""MaxFailureRatio": 0.1"#, 1);
    assert!(inspect.contains("9007199254740993") && inspect.contains("0.1,"));
    let engine = service_engine("svc1", &inspect);
    engine
        .client()
        .restart_service(&engine.cx(), "svc1")
        .await
        .unwrap();
    let update = engine
        .requests()
        .into_iter()
        .find(|request| request.method == "POST")
        .expect("the update");
    let body = String::from_utf8(update.body.clone()).unwrap();
    assert!(body.contains(r#""MemoryBytes":9007199254740993"#), "{body}");
    assert!(body.contains(r#""MaxFailureRatio":0.1"#), "{body}");
}
