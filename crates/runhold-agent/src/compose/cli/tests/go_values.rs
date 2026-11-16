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

//! The values a Go run of `internal/composecli` printed (`.arl/portgen-phase6/composecli/`,
//! `zz_portgen_test.go` and `zz_portgen_internal_test.go`), compared with the port: refusal
//! texts, the classification, the argv, and the wire results of whole refreshes.

use std::time::Duration;

use runhold_docker::{CallContext, NetworkInfo, VolumeInfo};
use runhold_protocol::labels::compose;
use runhold_protocol::wire::{ComposeRefreshRequest, ComposeRefreshResult};

use super::super::exec::classify;
use super::super::invoke::sorted_unique;
use super::super::refusal::safe_name;
use super::super::{
    Escalation, Execution, FailureKind, Gate, Quiescence, Target, Termination, decide, execute,
    refresh, refresh_args, terminal_state_of_result,
};
use super::refresh::{DIGEST_NEW, Setup};
use super::{COMPOSE_FILE, OTHER_HASH, THE_HASH, World, labels, spawning};
use crate::config::ComposeProject;

/// Go: `safeName` (portgen `SAFENAME`; Go's `x\xffy` has no Rust string form)
#[test]
fn safe_name_matches_go() {
    let long_a = "a".repeat(65);
    let accents = "é".repeat(40);
    let mixed = format!("{}日本", "a".repeat(63));
    for (input, want) in [
        ("", ""),
        ("web", "web"),
        ("a\u{1}b\tc\nd", "a?b?c?d"),
        (&"a".repeat(64), &"a".repeat(64)),
        (&long_a, &format!("{}…", "a".repeat(64))),
        (&accents, &format!("{}…", "é".repeat(32))),
        ("\u{ad}\u{200b}", "??"),
        ("日本語", "日本語"),
        (&mixed, &format!("{}日…", "a".repeat(63))),
        ("a b", "a b"),
        ("\u{a0}", "?"),
        ("😀", "😀"),
    ] {
        assert_eq!(safe_name(input), want, "{input:?}");
    }
}

/// Go: `classify` (portgen `CLASSIFY`)
#[test]
fn classify_matches_go() {
    for (stderr, want) in [
        ("", FailureKind::Unclassified),
        (
            "Error response from daemon: unauthorized",
            FailureKind::RegistryAuth,
        ),
        ("UNAUTHORIZED", FailureKind::RegistryAuth),
        ("manifest unknown", FailureKind::ImageNotFound),
        ("dial tcp: no such host", FailureKind::RegistryUnreachable),
        ("no such service: web", FailureKind::ServiceNotFound),
        (
            "Cannot connect to the Docker daemon",
            FailureKind::DaemonUnreachable,
        ),
        (
            "error during connect: dial unix /var/run/docker.sock: connect: connection refused",
            FailureKind::DaemonUnreachable,
        ),
        ("something nobody has vetted", FailureKind::Unclassified),
        (
            "pull access denied ... denied: requested access to the resource",
            FailureKind::RegistryAuth,
        ),
        (
            "İs the docker daemon running",
            FailureKind::DaemonUnreachable,
        ),
        (
            "service \"x\" is not defined in project",
            FailureKind::ServiceNotFound,
        ),
    ] {
        assert_eq!(classify(1, stderr.as_bytes()), want, "{stderr:?}");
        assert_eq!(
            classify(0, stderr.as_bytes()),
            FailureKind::None,
            "{stderr:?}"
        );
    }
}

/// Go: `sortedUnique` (portgen `SORTED`)
#[test]
fn sorted_unique_matches_go() {
    let values = [" b ", "a", "", "b", "\ta"].map(str::to_owned).to_vec();

    assert_eq!(sorted_unique(values), ["a", "b"]);
    assert!(sorted_unique(Vec::new()).is_empty());
}

/// Go: `RefreshArgs` (portgen `ARGS`)
#[test]
fn refresh_args_match_go() {
    let project = ComposeProject {
        project_name: "media".to_owned(),
        working_dir: "/srv/media/".into(),
        config_files: ["compose.yaml", "../other/./x.yaml", "/abs/y.yaml"]
            .map(str::to_owned)
            .to_vec(),
        env_files: [".env", ""].map(str::to_owned).to_vec(),
        profiles: ["gpu", ""].map(str::to_owned).to_vec(),
    };

    let args = refresh_args(&project, "web", 3).expect("the argv");

    assert_eq!(
        args,
        [
            "--project-name",
            "media",
            "--project-directory",
            "/srv/media/",
            "--file",
            "/srv/media/compose.yaml",
            "--file",
            "/srv/other/x.yaml",
            "--file",
            "/srv/media/abs/y.yaml",
            "--env-file",
            "/srv/media/.env",
            "--env-file",
            "/srv/media",
            "--profile",
            "gpu",
            "--profile",
            "",
            "up",
            "--detach",
            "--pull",
            "always",
            "--no-deps",
            "--no-build",
            "--scale",
            "web=3",
            "web",
        ]
    );
}

/// Go: the refusals of `Execute`, `Bind` and `Gate.Acquire` (portgen `ENDPOINT`, `SERVICE`,
/// `SCALE`, `RELATIVE`, `BIND`, `GATE`)
#[tokio::test]
async fn invocation_refusals_match_go() {
    let dir = tempfile::tempdir().expect("a temporary directory");
    let invocation =
        |service: &str, scale: usize, host: &str, plugin: &str| super::super::Invocation {
            plugin: plugin.to_owned(),
            project: ComposeProject {
                project_name: "media".to_owned(),
                working_dir: dir.path().to_path_buf(),
                ..ComposeProject::default()
            },
            service: service.to_owned(),
            scale,
            docker_host: host.to_owned(),
            docker_config_dir: String::new(),
            escalation: Escalation::default(),
        };
    let socket = "unix:///var/run/docker.sock";
    let endpoint = "compose refresh preflight refused: daemon-endpoint-unsupported: this agent's \
                    Docker endpoint cannot be reproduced for a child process";
    let cases = [
        (
            invocation("web", 1, "", "/nonexistent"),
            endpoint.to_owned(),
        ),
        (
            invocation("web", 1, "  ", "/nonexistent"),
            endpoint.to_owned(),
        ),
        (
            invocation("web", 1, "unix://", "/nonexistent"),
            endpoint.to_owned(),
        ),
        (
            invocation("web", 1, " unix:// ", "/nonexistent"),
            endpoint.to_owned(),
        ),
        (
            invocation(" ", 1, socket, "/nonexistent"),
            "compose refresh preflight refused: no-target-service: the invocation names no \
             Compose service"
                .to_owned(),
        ),
        (
            invocation("web\u{1}", 1, socket, "/nonexistent"),
            "compose refresh preflight refused: no-target-service: \"web?\" is not a Compose \
             service name"
                .to_owned(),
        ),
        (
            invocation("_web", 1, socket, "/nonexistent"),
            "compose refresh preflight refused: no-target-service: \"_web\" is not a Compose \
             service name"
                .to_owned(),
        ),
        (
            invocation("web", 0, socket, "/nonexistent"),
            "compose refresh preflight refused: compose-cli-failed: the invocation carries no \
             frozen instance count for \"web\""
                .to_owned(),
        ),
        (
            invocation("web", 1, socket, "docker-compose"),
            "compose refresh preflight refused: compose-cli-unavailable: the Compose plugin must \
             be named by an absolute path"
                .to_owned(),
        ),
    ];
    for (run, want) in cases {
        let refusal = execute(&CallContext::new(), &run).await.expect_err(&want);
        assert_eq!(refusal.to_string(), want);
    }
    assert!(refresh_args(&ComposeProject::default(), "Web.1-x_y", 1).is_ok());
}

/// Go: the refusals of `Bind` and `Gate.Acquire` (portgen `BIND`, `GATE`)
#[test]
fn bind_and_gate_refusals_match_go() {
    for (version, shown) in [(0, "0"), (-3, "-3"), (2, "2")] {
        let request = ComposeRefreshRequest {
            version,
            ..ComposeRefreshRequest::default()
        };
        let refusal = super::super::bind(Some(&request)).expect_err(shown);
        assert_eq!(
            refusal.to_string(),
            format!(
                "compose refresh preflight refused: binding-mismatch: the Compose refresh binding \
                 is schema version {shown}, which this agent does not understand"
            )
        );
    }
    assert_eq!(
        super::super::bind(None).expect_err("absent").to_string(),
        "compose refresh preflight refused: binding-mismatch: the dispatched action carries no \
         Compose refresh binding"
    );

    let gate = Gate::new();
    let target = Target {
        project: "media".to_owned(),
        service: "web".to_owned(),
    };
    let _claim = gate.acquire(&target).expect("the first claim");
    assert_eq!(
        gate.acquire(&target).expect_err("a duplicate").to_string(),
        "compose refresh preflight refused: refresh-in-flight: a refresh of \"media\"/\"web\" is \
         already running on this node"
    );
}

type Mutation = fn(&mut World);

/// The preflight's refusal texts (portgen `PREFLIGHT`), the whole error as Go printed it.
const PREFLIGHT_TEXTS: &[(Mutation, &str)] = &[
    (
        |world| world.target.project = "sh\u{1}op".to_owned(),
        "project-not-configured: no configured Compose project named \"sh?op\" on this node",
    ),
    (
        |world| world.target.service = "é".repeat(70),
        "no-instances: no container on this node carries the Compose labels for \
         \"media\"/\"éééééééééééééééééééééééééééééééé…\"",
    ),
    (
        |world| {
            world.container_mut(0).container_id = "0123456789abcdef0123".to_owned();
            *world.label_mut(0, compose::ONE_OFF) = "TRUE".to_owned();
        },
        "one-off-container: container 0123456789ab is a one-off `compose run` invocation, not a \
         service instance",
    ),
    (
        |world| world.container_mut(0).status = "we\"ird\n".to_owned(),
        "instances-not-all-running: container container-1 is \"we\\\"ird\\n\"; every instance \
         must be running, and `up` would start a stopped one rather than refresh it",
    ),
    (
        |world| world.add_instance("container-2", "nginx:1", THE_HASH, "1"),
        "ambiguous-container-numbering: two instances share Compose container number 1",
    ),
    (
        |world| *world.label_mut(0, compose::CONTAINER_NUMBER) = "0".to_owned(),
        "ambiguous-container-numbering: container container-1 carries no usable Compose \
         container number",
    ),
    (
        |world| world.container_mut(0).platform_arch.clear(),
        "binding-mismatch: container container-1 reports no architecture",
    ),
    (
        |world| world.container_mut(0).image_ref.clear(),
        "image-reference-mismatch: container container-1 reports no image reference",
    ),
    (
        |world| world.add_instance("container-2", "nginx:2", THE_HASH, "2"),
        "instances-run-different-images: the instances do not agree on a image reference",
    ),
    (
        |world| world.add_instance("container-2", "nginx:1", OTHER_HASH, "2"),
        "config-hash-drift: the instances do not agree on a Compose config hash",
    ),
    (
        |world| world.binding.image_ref = "UPPER:case".to_owned(),
        "binding-mismatch: the dispatch binding's image reference is unparseable",
    ),
    (
        |world| {
            world.container_mut(0).image_ref =
                "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
                    .to_owned();
        },
        "image-reference-mismatch: the instances run \
         docker.io/library/sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef, \
         not the docker.io/library/nginx:1 Runhold checked",
    ),
    (
        |world| world.binding.image_ref = "ghcr.io/acme/nginx:1".to_owned(),
        "image-reference-mismatch: the instances run docker.io/library/nginx:1, not the \
         ghcr.io/acme/nginx:1 Runhold checked",
    ),
    (
        |world| world.binding.platform_arch = "arm64".to_owned(),
        "binding-mismatch: the instances run linux/amd64, not the linux/arm64 Runhold checked",
    ),
    (
        |world| world.binding.registry_host = "ghcr.io".to_owned(),
        "binding-mismatch: the instances pull from index.docker.io, not the ghcr.io the \
         credential decision was made against",
    ),
    (
        |world| world.binding.registry_host = "not a host".to_owned(),
        "binding-mismatch: the dispatch binding names no usable registry host",
    ),
    (
        |world| world.binding.anonymously_resolved = false,
        "no-registry-credential: no usable Docker config on this node, and docker.io was not \
         resolved anonymously",
    ),
    (
        |world| {
            world
                .canned
                .runs
                .insert("version --short".to_owned(), "not a version".to_owned());
        },
        "compose-cli-unavailable: the Compose plugin did not report a usable version",
    ),
    (
        |world| world.write_compose("services:\n  db:\n    image: postgres:16\n"),
        "project-shape-unsupported: service \"web\" does not resolve to exactly one image",
    ),
    (
        |world| {
            world
                .canned
                .runs
                .insert("config --services".to_owned(), "db\n".to_owned());
        },
        "service-not-declared: project \"media\" no longer declares service \"web\"",
    ),
    (
        |world| {
            world
                .canned
                .errors
                .insert("config --services".to_owned(), super::cli_failed());
        },
        "compose-cli-failed: `compose config --services` did not answer for project \"media\"",
    ),
    (
        |world| {
            world.canned.runs.insert(
                "config --services".to_owned(),
                format!("web\n{}\n", "a".repeat(257)),
            );
        },
        "compose-cli-failed: `compose config --services` listed a name past the length this \
         contract allows",
    ),
    (
        |world| {
            let listed: String = (0..256)
                .map(|index| format!("s{index}\n"))
                .collect::<Vec<_>>()
                .concat();
            world
                .canned
                .runs
                .insert("config --services".to_owned(), format!("web\n{listed}"));
        },
        "compose-cli-failed: `compose config --services` listed more than 256 entries",
    ),
    (
        |world| {
            world
                .canned
                .runs
                .insert("config --hash web".to_owned(), THE_HASH.to_uppercase());
        },
        "compose-cli-failed: `compose config --hash` did not report a hash for service \"web\"",
    ),
    (
        |world| {
            world.canned.runs.insert(
                "config --hash web".to_owned(),
                format!("web {}", THE_HASH.to_uppercase()),
            );
        },
        "compose-cli-failed: `compose config --hash` reported a value for \"web\" that is not a \
         config hash",
    ),
    (
        |world| {
            world.canned.runs.insert(
                "config --hash web".to_owned(),
                format!("web {THE_HASH}\nweb {THE_HASH}"),
            );
        },
        "compose-cli-failed: `compose config --hash` did not report exactly one hash for service \
         \"web\"",
    ),
    (
        |world| {
            world
                .canned
                .runs
                .insert("config --hash web".to_owned(), format!("db {THE_HASH}"));
        },
        "compose-cli-failed: `compose config --hash` did not report a hash for service \"web\"",
    ),
    (
        |world| {
            world
                .canned
                .runs
                .insert("config --hash web".to_owned(), format!("web {OTHER_HASH}"));
        },
        "config-hash-drift: the declaration for \"web\" has changed since its instances were \
         created",
    ),
    (
        |world| {
            let listed: String = (0..129)
                .map(|index| format!("n{index}\n"))
                .collect::<Vec<_>>()
                .concat();
            world
                .canned
                .runs
                .insert("config --networks".to_owned(), listed);
        },
        "compose-cli-failed: `compose config --networks` listed more than 128 entries",
    ),
    (
        |world| world.facts.networks.clear(),
        "declared-resource-missing: project \"media\" declares network \"default\", and no \
         network on this node carries this project's Compose labels for it; a refresh would \
         create it",
    ),
    (
        |world| {
            world.write_compose(&format!(
                "{COMPOSE_FILE}networks:\n  shared:\n    external: true\n    name: proxy\n"
            ));
            world.canned.runs.insert(
                "config --networks".to_owned(),
                "default\nshared\n".to_owned(),
            );
        },
        "declared-resource-missing: project \"media\" declares external network \"proxy\", which \
         names no network on this node",
    ),
    (
        |world| {
            world.write_compose(&format!(
                "{COMPOSE_FILE}networks:\n  shared:\n    external: true\n    name: proxy\n"
            ));
            world.canned.runs.insert(
                "config --networks".to_owned(),
                "default\nshared\n".to_owned(),
            );
            world.facts.networks.push(NetworkInfo {
                name: "proxy".to_owned(),
                ..NetworkInfo::default()
            });
        },
        "resource-identity-unprovable: network \"proxy\" reports nothing that would tell it \
         apart from a replacement under the same name, so a refresh could not prove it survived",
    ),
    (
        |world| {
            world
                .canned
                .runs
                .insert("config --volumes".to_owned(), "data\n".to_owned());
        },
        "declared-resource-missing: project \"media\" declares volume \"data\", and no volume on \
         this node carries this project's Compose labels for it; a refresh would create it",
    ),
    (
        |world| {
            world.facts.volumes = vec![VolumeInfo {
                volume_name: "media_x\u{1}y".to_owned(),
                driver: "local".to_owned(),
                labels: Some(labels(&[(compose::PROJECT, "media")])),
                ..VolumeInfo::default()
            }];
        },
        "resource-identity-unprovable: volume \"media_x?y\" reports nothing that would tell it \
         apart from a replacement under the same name, so a refresh could not prove it survived",
    ),
];

/// Go: the preflight's refusal texts (portgen `PREFLIGHT`)
#[tokio::test]
async fn preflight_texts_match_go() {
    for (apply, want) in PREFLIGHT_TEXTS {
        let mut world = World::new();
        apply(&mut world);

        let error = world.preflight().await.expect_err(want);

        assert_eq!(
            error.to_string(),
            format!("compose refresh preflight refused: {want}")
        );
    }
}

/// Go: the preflight's interruptions (portgen `services canceled`, `services deadline`, `hash
/// canceled`): the context ends while the invocation runs, and the runner's error is wrapped,
/// never turned into a reason.
#[tokio::test]
async fn preflight_interruptions_match_go() {
    for (key, want) in [
        (
            "config --services",
            "compose config --services: context canceled",
        ),
        (
            "config --hash web",
            "compose config --hash: context canceled",
        ),
    ] {
        let mut world = World::new();
        world.canned.cancel_on = Some(key.to_owned());

        let error = world.preflight().await.expect_err(key);

        assert_eq!(error.reason(), None, "{key}");
        assert_eq!(error.to_string(), want);
    }
}

/// The wire result of a refresh, as Go's `json.Marshal` wrote it.
fn json(result: &ComposeRefreshResult) -> String {
    serde_json::to_string(result).expect("the result encodes")
}

/// One way of changing a refresh's world.
type Arrange = fn(&mut Setup);

const OLD: &str = "nginx@sha256:1111111111111111111111111111111111111111111111111111111111111111";

/// Go: whole refreshes' wire results (portgen `REFRESH`)
#[tokio::test]
async fn refresh_results_match_go() {
    let _spawning = spawning().await;
    let new_instance = |extra: &str| {
        format!(
            r#"{{"containerId":"container-2","number":1,"imageRef":"nginx:1","digest":"{DIGEST_NEW}","refreshed":true{extra}}}"#
        )
    };
    let cases: [(Arrange, i32, String); 8] = [
        (
            |setup| setup.replace_instance("container-2", DIGEST_NEW),
            0,
            format!(
                r#"{{"version":1,"determination":"refreshed","exitCode":0,"failure":"none","digest":"{DIGEST_NEW}","instances":[{}]}}"#,
                new_instance(r#","settled":true"#)
            ),
        ),
        (
            |_| {},
            1,
            format!(
                r#"{{"version":1,"determination":"unchanged","exitCode":1,"failure":"unclassified","digest":"{OLD}","instances":[{{"containerId":"container-1","number":1,"imageRef":"nginx:1","digest":"{OLD}","settled":true}}]}}"#
            ),
        ),
        (
            |setup| setup.replace_instance("container-2", DIGEST_NEW),
            1,
            format!(
                r#"{{"version":1,"determination":"refreshed","cliWarning":true,"exitCode":1,"failure":"unclassified","digest":"{DIGEST_NEW}","instances":[{}]}}"#,
                new_instance(r#","settled":true"#)
            ),
        ),
        (
            |setup| {
                setup.replace_instance("container-2", DIGEST_NEW);
                if let Some(cont) = setup.after.containers.first_mut() {
                    cont.status = "exited".to_owned();
                }
            },
            0,
            format!(
                r#"{{"version":1,"determination":"mixed","cause":"instances-differ","exitCode":0,"failure":"none","digest":"{DIGEST_NEW}","instances":[{}]}}"#,
                new_instance("")
            ),
        ),
        (
            |setup| setup.after.containers.clear(),
            0,
            r#"{"version":1,"determination":"unevaluated","cause":"instances-missing","quarantine":true,"exitCode":0,"failure":"none"}"#
                .to_owned(),
        ),
        (
            |setup| {
                setup.replace_instance("container-2", DIGEST_NEW);
                setup.after.volumes.clear();
            },
            0,
            r#"{"version":1,"determination":"unauthorized-change","cause":"project-volume-changed","quarantine":true,"exitCode":0,"failure":"none"}"#
                .to_owned(),
        ),
        (
            |setup| setup.world.container_mut(0).image_digest.clear(),
            0,
            r#"{"version":1,"determination":"refused","cause":"preflight-refused","refusal":"image-digest-unreadable","detail":"container container-1 reports no image digest, so a refresh could not tell whether its digest moved","exitCode":-1,"failure":"none"}"#
                .to_owned(),
        ),
        (
            |setup| {
                setup.before_command = Some(|facts| {
                    if let Some(cont) = facts.containers.first_mut() {
                        cont.container_id = "container-9".to_owned();
                    }
                });
            },
            0,
            r#"{"version":1,"determination":"refused","cause":"preflight-refused","refusal":"instances-changed","detail":"the instances backing \"media\"/\"web\" changed between the preflight and the command","exitCode":-1,"failure":"none"}"#
                .to_owned(),
        ),
    ];
    for (arrange, exit_code, want) in cases {
        let mut setup = Setup::new(World::new());
        setup.exit_code = exit_code;
        arrange(&mut setup);
        let (request, _probe) = setup.request();

        let outcome = refresh(&CallContext::new(), request)
            .await
            .expect("an outcome");

        assert_eq!(json(&outcome.wire_result()), want);
    }
}

/// Go: a force-killed refresh's wire result (portgen `REFRESH forced`)
#[tokio::test]
async fn forced_refresh_result_matches_go() {
    let _spawning = spawning().await;
    let mut setup = Setup::new(World::new());
    setup.script = Some("#!/bin/sh\nsleep 30\n".to_owned());
    let (mut request, _probe) = setup.request();
    request.timings.escalation = Escalation {
        budget: Duration::from_millis(150),
        grace: Duration::from_millis(20),
        reap: Duration::from_millis(20),
    };
    request.quiescence = Quiescence {
        window: Duration::from_millis(50),
        interval: Duration::from_millis(10),
        stable: 3,
    };
    let outcome = refresh(&CallContext::new(), request)
        .await
        .expect("an outcome");
    assert_eq!(
        json(&outcome.wire_result()),
        r#"{"version":1,"determination":"unknown","cause":"forced-termination","quarantine":true,"exitCode":-1,"failure":"timeout"}"#
    );
}

/// Go: `TerminalStateOfResult` and `Decide` with no observation (portgen `TERMINAL`, `DECIDE`)
#[test]
fn terminal_states_match_go() {
    for (determination, exit_code, want) in [
        (
            "refreshed",
            1,
            Some(("success", "success", "applied", "updated", true, false)),
        ),
        (
            "unchanged",
            0,
            Some(("success", "success", "skipped", "skipped", true, false)),
        ),
        (
            "unchanged",
            1,
            Some(("failure", "failure", "failed", "failed", true, false)),
        ),
        (
            "mixed",
            1,
            Some(("partial", "partial", "partial", "failed", true, false)),
        ),
        (
            "unevaluated",
            0,
            Some(("partial", "indeterminate", "timeout", "failed", true, true)),
        ),
        (
            "unauthorized-change",
            1,
            Some(("partial", "indeterminate", "timeout", "failed", true, true)),
        ),
        (
            "unknown",
            0,
            Some(("partial", "indeterminate", "timeout", "failed", true, true)),
        ),
        (
            "refused",
            1,
            Some(("failure", "failure", "skipped", "skipped", false, false)),
        ),
        ("bogus", 0, None),
    ] {
        let state = terminal_state_of_result(&ComposeRefreshResult {
            determination: determination.to_owned(),
            exit_code,
            ..ComposeRefreshResult::default()
        });

        let got = state.map(|state| {
            (
                state.status.as_str().to_owned(),
                state.audit.as_str(),
                state.history.as_str(),
                state.count.as_str(),
                state.notify,
                state.quarantine,
            )
        });
        let want = want.map(|(status, audit, history, count, notify, quarantine)| {
            (status.to_owned(), audit, history, count, notify, quarantine)
        });
        assert_eq!(got, want, "{determination} {exit_code}");
    }

    let outcome = decide(
        &Execution {
            exit_code: 2,
            termination: Termination::Completed,
            failure: FailureKind::RegistryAuth,
        },
        None,
    );
    assert_eq!(
        json(&outcome.wire_result()),
        r#"{"version":1,"determination":"unevaluated","cause":"node-unobservable","quarantine":true,"exitCode":2,"failure":"registry-auth"}"#
    );
}
