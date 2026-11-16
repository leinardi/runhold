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

//! The preflight (`composecli_test.go`).

use runhold_docker::{CallContext, ContextError};
use runhold_protocol::labels::compose;
use runhold_protocol::wire::{
    COMPOSE_REFRESH_REQUEST_VERSION, ComposeRefreshBinding, ComposeRefreshRequest,
};

use super::super::{Binding, Reason, Target, bind, check_declared_resources, preflight};
use super::{COMPOSE_FILE, OTHER_HASH, THE_HASH, World, cli_failed, load_docker_config};
use crate::compose::probe::{Environment, ProbeError};

/// Go: `TestPreflightPasses`
#[tokio::test]
async fn preflight_passes() {
    let world = World::new();

    let admission = world.preflight().await.expect("the preflight passes");

    assert_eq!(admission.container_ids, ["container-1"]);
    // Compose's own service hash excludes scale, so `up` must be told what it was.
    assert_eq!(admission.scale, 1);
    assert_eq!(admission.config_hash, THE_HASH);
    assert_eq!(admission.image_ref, "nginx:1");
    assert_eq!(admission.declared_networks, ["default"]);
}

type Mutation = fn(&mut World);

/// The cases of `TestPreflightRefusals`, each a single change to the passing world.
const REFUSALS: &[(&str, Mutation, Reason)] = &[
    (
        "project not configured on this node",
        |world| world.target.project = "shop".to_owned(),
        Reason::ProjectNotConfigured,
    ),
    (
        "the operation names no service",
        |world| world.target.service.clear(),
        Reason::NoTargetService,
    ),
    (
        "no container carries the service's labels",
        |world| *world.label_mut(0, compose::SERVICE) = "db".to_owned(),
        Reason::NoInstances,
    ),
    (
        "swarm task container is not an instance",
        |world| world.container_mut(0).swarm_task_id = "task-1".to_owned(),
        Reason::NoInstances,
    ),
    (
        "one-off `compose run` container",
        |world| *world.label_mut(0, compose::ONE_OFF) = "True".to_owned(),
        Reason::OneOff,
    ),
    (
        "an instance is stopped",
        |world| world.container_mut(0).status = "exited".to_owned(),
        Reason::NotAllRunning,
    ),
    (
        "two instances share a container number",
        |world| world.add_instance("container-2", "nginx:1", THE_HASH, "1"),
        Reason::AmbiguousInstances,
    ),
    (
        "an instance has no container number",
        |world| world.remove_label(0, compose::CONTAINER_NUMBER),
        Reason::AmbiguousInstances,
    ),
    (
        "one instance's platform is unknown, the other's is not",
        |world| {
            world.container_mut(0).platform_os.clear();
            world.add_instance("container-2", "nginx:1", THE_HASH, "2");
        },
        Reason::BindingMismatch,
    ),
    (
        "one instance carries no config hash",
        |world| {
            world.remove_label(0, compose::CONFIG_HASH);
            world.add_instance("container-2", "nginx:1", THE_HASH, "2");
        },
        Reason::ConfigHashDrift,
    ),
    (
        "the instances run different images",
        |world| world.add_instance("container-2", "nginx:2", THE_HASH, "2"),
        Reason::MixedImages,
    ),
    (
        "the instances were created from different declarations",
        |world| world.add_instance("container-2", "nginx:1", OTHER_HASH, "2"),
        Reason::ConfigHashDrift,
    ),
    (
        "the running tag is not the one Runhold checked",
        |world| world.binding.image_ref = "nginx:2".to_owned(),
        Reason::ImageMismatch,
    ),
    (
        "the running platform is not the one Runhold checked",
        |world| world.binding.platform_arch = "arm64".to_owned(),
        Reason::BindingMismatch,
    ),
    (
        "Docker reports no platform for the instances",
        |world| world.container_mut(0).platform_os.clear(),
        Reason::BindingMismatch,
    ),
    (
        "the credential decision was made against another registry",
        |world| world.binding.registry_host = "ghcr.io".to_owned(),
        Reason::BindingMismatch,
    ),
    (
        "the binding names no platform",
        |world| world.binding.platform_os.clear(),
        Reason::BindingMismatch,
    ),
    (
        "no credential for the bound registry",
        |world| world.binding.anonymously_resolved = false,
        Reason::NoCredential,
    ),
    (
        "the plugin cannot be invoked",
        |world| {
            world
                .canned
                .errors
                .insert("version --short".to_owned(), cli_failed());
        },
        Reason::CliUnavailable,
    ),
    (
        "the plugin does not report a version",
        |world| {
            world
                .canned
                .runs
                .insert("version --short".to_owned(), "not a version".to_owned());
        },
        Reason::CliUnavailable,
    ),
    (
        "path identity cannot be proven",
        |world| {
            world.environment = Environment {
                containerized: true,
                ..Environment::default()
            };
        },
        Reason::PathIdentityUnproven,
    ),
    (
        "the environment could not be established",
        |world| {
            world.environment = Environment {
                undetermined: "cannot read /proc/self/mountinfo".to_owned(),
                ..Environment::default()
            };
        },
        Reason::PathIdentityUnproven,
    ),
    (
        // In practice the scan refuses first: it cannot read a file under a directory that is not
        // there.
        "the working directory is gone",
        |world| world.project.working_dir = world.path("moved-away"),
        Reason::ProjectUnsupported,
    ),
    (
        "the project's files are a shape this refresh cannot account for",
        |world| world.write_compose("services:\n  web:\n    image: nginx:1\n    build: .\n"),
        Reason::ProjectUnsupported,
    ),
    (
        "the project no longer declares the service",
        |world| {
            world
                .canned
                .runs
                .insert("config --services".to_owned(), "db\n".to_owned());
        },
        Reason::ServiceNotDeclared,
    ),
    (
        "the declaration changed since the instances were created",
        |world| {
            world
                .canned
                .runs
                .insert("config --hash web".to_owned(), format!("web {OTHER_HASH}"));
        },
        Reason::ConfigHashDrift,
    ),
    (
        "the CLI reports something that is not a hash",
        |world| {
            world
                .canned
                .runs
                .insert("config --hash web".to_owned(), "web not-a-hash".to_owned());
        },
        Reason::CliFailed,
    ),
    (
        "an enumeration did not answer",
        |world| {
            world
                .canned
                .errors
                .insert("config --networks".to_owned(), cli_failed());
        },
        Reason::CliFailed,
    ),
    (
        "a declared network does not exist",
        |world| world.facts.networks.clear(),
        Reason::DeclaredResourceMissing,
    ),
    (
        "a network exists but carries another project's Compose labels",
        |world| {
            if let Some(labels) = world
                .facts
                .networks
                .first_mut()
                .and_then(|network| network.labels.as_mut())
            {
                labels.insert(compose::PROJECT.to_owned(), "shop".to_owned());
            }
        },
        Reason::DeclaredResourceMissing,
    ),
    (
        "a declared external network does not exist",
        |world| {
            world.write_compose(&format!(
                "{COMPOSE_FILE}networks:\n  shared:\n    external: true\n    name: proxy\n"
            ));
            world.canned.runs.insert(
                "config --networks".to_owned(),
                "default\nshared\n".to_owned(),
            );
        },
        Reason::DeclaredResourceMissing,
    ),
    (
        "a declared volume does not exist",
        |world| {
            world
                .canned
                .runs
                .insert("config --volumes".to_owned(), "data\n".to_owned());
        },
        Reason::DeclaredResourceMissing,
    ),
];

/// Go: `TestPreflightRefusals` (its subtests are the rows of [`REFUSALS`])
#[tokio::test]
async fn preflight_refusals() {
    for (name, apply, want) in REFUSALS {
        let mut world = World::new();
        apply(&mut world);

        let error = world
            .preflight()
            .await
            .expect_err(&format!("{name}: the preflight passed"));

        assert_eq!(error.reason(), Some(*want), "{name}: {error}");
        assert!(
            error
                .to_string()
                .starts_with("compose refresh preflight refused: "),
            "{name}: {error} is not a refusal"
        );
    }
}

/// Go: `TestPreflightCredentialBranch` (its two subtests are the two hosts)
#[tokio::test]
async fn preflight_credential_branch() {
    for (host, want) in [("docker.io", None), ("ghcr.io", Some(Reason::NoCredential))] {
        let mut world = World::new();
        // Not resolved anonymously, so the config decides it.
        world.binding.anonymously_resolved = false;
        let (_dir, config) = load_docker_config(host);
        world.docker_config = Some(config);

        let answer = world.preflight().await;

        assert_eq!(
            answer.err().and_then(|error| error.reason()),
            want,
            "{host}"
        );
    }
}

/// Go: `TestPreflightDoesNotTurnAnInterruptionIntoAVerdict`
#[tokio::test]
async fn preflight_does_not_turn_an_interruption_into_a_verdict() {
    let world = World::new();
    let cx = CallContext::new();
    cx.cancel();

    let error = preflight(
        &cx,
        &world.options(),
        &world.target,
        &world.binding,
        &world.facts,
    )
    .await
    .expect_err("the preflight passed on a cancelled context");

    assert_eq!(error.reason(), None, "{error}");
    assert_eq!(
        error.to_string(),
        "scan the Compose project: compose scan interrupted: context canceled"
    );
}

/// Go: `TestPreflightCLIInterruptionIsNotAVerdict`
#[tokio::test]
async fn preflight_cli_interruption_is_not_a_verdict() {
    let mut world = World::new();
    world.canned.errors.insert(
        "config --services".to_owned(),
        ProbeError::Interrupted(ContextError::Canceled),
    );

    let error = world
        .preflight()
        .await
        .expect_err("the preflight passed on an interrupted invocation");

    assert_eq!(error.reason(), None, "{error}");
}

/// Go: `TestCheckDeclaredResourcesReRuns`
#[tokio::test]
async fn check_declared_resources_re_runs() {
    let mut world = World::new();
    let cx = CallContext::new();

    let snapshot = check_declared_resources(&cx, &world.options(), &world.target, &world.facts)
        .await
        .expect("the declared resources are there");
    // The before-image the postcondition is judged against: a pass hands back identities.
    assert!(
        !snapshot.networks.is_empty(),
        "no network identities to compare against"
    );

    world.facts.networks.clear();
    let error = check_declared_resources(&cx, &world.options(), &world.target, &world.facts)
        .await
        .expect_err("a missing network passed");

    assert_eq!(error.reason(), Some(Reason::DeclaredResourceMissing));
}

/// Go: `TestBindRefusesWhatItCannotUnderstand` (its three subtests are the rows)
#[test]
fn bind_refuses_what_it_cannot_understand() {
    let unversioned = ComposeRefreshRequest::default();
    let newer = ComposeRefreshRequest {
        version: COMPOSE_REFRESH_REQUEST_VERSION + 1,
        ..ComposeRefreshRequest::default()
    };
    for (name, request) in [
        ("absent", None),
        ("unversioned", Some(&unversioned)),
        ("from a newer controller", Some(&newer)),
    ] {
        let refusal = bind(request).expect_err(name);

        assert_eq!(refusal.reason(), Reason::BindingMismatch, "{name}");
    }
}

/// Go: `TestBindCarriesTheControllersFacts`
#[test]
fn bind_carries_the_controllers_facts() {
    let (target, binding) = bind(Some(&ComposeRefreshRequest {
        version: COMPOSE_REFRESH_REQUEST_VERSION,
        project: "media".to_owned(),
        service: "web".to_owned(),
        binding: ComposeRefreshBinding {
            image_ref: "nginx:1".to_owned(),
            platform_os: "linux".to_owned(),
            platform_arch: "amd64".to_owned(),
            registry_host: "docker.io".to_owned(),
            anonymously_resolved: true,
        },
    }))
    .expect("the binding");

    assert_eq!(
        target,
        Target {
            project: "media".to_owned(),
            service: "web".to_owned(),
        }
    );
    assert_eq!(
        binding,
        Binding {
            image_ref: "nginx:1".to_owned(),
            platform_os: "linux".to_owned(),
            platform_arch: "amd64".to_owned(),
            registry_host: "docker.io".to_owned(),
            anonymously_resolved: true,
        }
    );
}
