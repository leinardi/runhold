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

//! What the engine lets an object be named, the premise of decision 2
//! (docs/internal/history/rust-port.md, finding 37): moby's client escapes an ID in a request path
//! and bollard does not, so `runhold-docker` refuses, before sending anything, an ID of a kind the
//! engine never lets hold such a byte, and escapes the ID of a kind it does (a network) as moby
//! does before handing it to bollard. Also the engine's own text for an ID that names nothing, per
//! kind.

use std::collections::HashMap;

use testenv_core::bollard::errors::Error as DockerError;
use testenv_core::bollard::models::{
    ConfigSpec, ContainerCreateBody, NetworkCreateRequest, SecretSpec, ServiceSpec, TaskSpec,
    TaskSpecContainerSpec, VolumeCreateRequest,
};
use testenv_core::bollard::query_parameters::{
    CreateContainerOptions, InspectContainerOptions, InspectNetworkOptions, InspectServiceOptions,
};

use crate::swarm::{CallError, NGINX_IMAGE, op, teardown_ctx};
use crate::testing::{TestHandle, TestResult, swarm};

/// The bytes moby's client escapes in a path, and `/`, which it keeps.
const NAMES: [&str; 5] = ["rh?names", "rh#names", "rh%41names", "rh names", "rh/names"];

/// An ID that names nothing.
const MISSING: &str = "nope-runhold";

/// moby's `url.URL.EscapedPath` of one path segment, for the names above.
fn escaped(name: &str) -> String {
    name.replace('%', "%25")
        .replace('?', "%3F")
        .replace('#', "%23")
        .replace(' ', "%20")
}

/// Whether the engine refused the call as the caller's fault.
fn refused<V>(result: &Result<V, CallError>) -> bool {
    matches!(
        result,
        Err(CallError::Docker(DockerError::DockerResponseServerError { status_code, .. }))
            if (400..500).contains(status_code)
    )
}

/// The engine's message for a refused call.
fn message<V>(result: Result<V, CallError>) -> String {
    match result {
        Err(CallError::Docker(DockerError::DockerResponseServerError { message, .. })) => message,
        Err(other) => format!("{other:?}"),
        Ok(_) => "answered".to_owned(),
    }
}

/// Go: `TestDocker_NamesRefuseEscapedCharacters` (new in the port: decision 2's DinD proof).
pub async fn names_refuse_escaped_characters(test: TestHandle) -> TestResult {
    test.run("kinds_that_refuse_the_names", async |sub| {
        for name in NAMES {
            for (kind, was_refused) in Box::pin(create_each_kind(sub.ctx(), name)).await {
                if !was_refused {
                    sub.error(format!("a {kind} named {name:?} was not refused"));
                }
            }
        }
        Ok(())
    })
    .await;

    test.run(
        "networks_take_the_names_and_answer_escaped_ids",
        async |sub| {
            let docker = swarm();
            for name in NAMES {
                op(
                    sub.ctx(),
                    docker.create_network(NetworkCreateRequest {
                        name: name.to_owned(),
                        labels: Some(HashMap::from([(
                            "runhold.it".to_owned(),
                            "names".to_owned(),
                        )])),
                        ..NetworkCreateRequest::default()
                    }),
                )
                .await
                .map_err(|error| sub.fatal(format!("create network {name:?}: {error:?}")))?;
                // The ID escaped as moby writes it reaches the network through bollard, which joins
                // it into the path as it is.
                let inspected = op(
                    sub.ctx(),
                    docker.inspect_network(&escaped(name), None::<InspectNetworkOptions>),
                )
                .await;
                match inspected {
                    Ok(network) if network.name.as_deref() == Some(name) => {}
                    other => sub.error(format!("inspect network {name:?} escaped: {other:?}")),
                }
                let removed = op(&teardown_ctx(), docker.remove_network(&escaped(name))).await;
                if let Err(error) = removed {
                    sub.error(format!("remove network {name:?} escaped: {error:?}"));
                }
            }
            Ok(())
        },
    )
    .await;

    test.run("the_engine_s_text_for_a_missing_id", async |sub| {
        for (kind, got, want) in missing_texts(sub.ctx()).await {
            if got != want {
                sub.error(format!("{kind}: the engine said {got:?}, want {want:?}"));
            }
        }
        Ok(())
    })
    .await;
    Ok(())
}

/// Creates a container, a volume, a config, a secret and a service named `name`, and says for
/// each whether the engine refused it.
async fn create_each_kind(
    ctx: &testenv_core::context::Context,
    name: &str,
) -> [(&'static str, bool); 5] {
    let docker = swarm();
    let container = op(
        ctx,
        docker.create_container(
            Some(CreateContainerOptions {
                name: Some(name.to_owned()),
                platform: String::new(),
            }),
            ContainerCreateBody {
                image: Some(NGINX_IMAGE.to_owned()),
                ..ContainerCreateBody::default()
            },
        ),
    )
    .await;
    let volume = op(
        ctx,
        docker.create_volume(VolumeCreateRequest {
            name: Some(name.to_owned()),
            ..VolumeCreateRequest::default()
        }),
    )
    .await;
    let config = op(
        ctx,
        docker.create_config(ConfigSpec {
            name: Some(name.to_owned()),
            data: Some("eA==".to_owned()),
            ..ConfigSpec::default()
        }),
    )
    .await;
    let secret = op(
        ctx,
        docker.create_secret(SecretSpec {
            name: Some(name.to_owned()),
            data: Some("eA==".to_owned()),
            ..SecretSpec::default()
        }),
    )
    .await;
    let service = op(
        ctx,
        docker.create_service(
            ServiceSpec {
                name: Some(name.to_owned()),
                task_template: Some(TaskSpec {
                    container_spec: Some(TaskSpecContainerSpec {
                        image: Some(NGINX_IMAGE.to_owned()),
                        ..TaskSpecContainerSpec::default()
                    }),
                    ..TaskSpec::default()
                }),
                ..ServiceSpec::default()
            },
            None,
        ),
    )
    .await;
    [
        ("container", refused(&container)),
        ("volume", refused(&volume)),
        ("config", refused(&config)),
        ("secret", refused(&secret)),
        ("service", refused(&service)),
    ]
}

/// Each kind's inspect of [`MISSING`]: what the engine said, and the text `ids::Kind::not_found`
/// answers with.
async fn missing_texts(
    ctx: &testenv_core::context::Context,
) -> [(&'static str, String, String); 8] {
    let docker = swarm();
    [
        (
            "container",
            message(
                op(
                    ctx,
                    docker.inspect_container(MISSING, None::<InspectContainerOptions>),
                )
                .await,
            ),
            format!("No such container: {MISSING}"),
        ),
        (
            "service",
            message(
                op(
                    ctx,
                    docker.inspect_service(MISSING, None::<InspectServiceOptions>),
                )
                .await,
            ),
            format!("service {MISSING} not found"),
        ),
        (
            "network",
            message(
                op(
                    ctx,
                    docker.inspect_network(MISSING, None::<InspectNetworkOptions>),
                )
                .await,
            ),
            format!("network {MISSING} not found"),
        ),
        (
            "volume",
            message(op(ctx, docker.inspect_volume(MISSING)).await),
            format!("volume {MISSING} not found"),
        ),
        (
            "config",
            message(op(ctx, docker.inspect_config(MISSING)).await),
            format!("config {MISSING} not found"),
        ),
        (
            "secret",
            message(op(ctx, docker.inspect_secret(MISSING)).await),
            format!("secret {MISSING} not found"),
        ),
        (
            "node",
            message(op(ctx, docker.inspect_node(MISSING)).await),
            format!("node {MISSING} not found"),
        ),
        (
            "task",
            message(op(ctx, docker.inspect_task(MISSING)).await),
            format!("task {MISSING} not found"),
        ),
    ]
}
