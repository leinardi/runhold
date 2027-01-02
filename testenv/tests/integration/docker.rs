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

//! Containers and images on a `DinD` node, as Go's `test/integration/helpers_docker_test.go`
//! reaches them: pull an image only when it is missing, create a container (removed when the
//! test ends), leave one stopped, run a command in one, and wait for the controller to list one.
//! Each takes the node's client: [`crate::testing::swarm`] for the manager, `Node::client` for
//! another node.

use std::collections::HashMap;
use std::time::Duration;

use futures_util::StreamExt as _;
use testenv::api::{Api, List};
use testenv::config::ENV_IDS;
use testenv_core::bollard::Docker;
use testenv_core::bollard::exec::{CreateExecOptions, StartExecOptions, StartExecResults};
use testenv_core::bollard::models::ContainerCreateBody;
use testenv_core::bollard::query_parameters::{
    CreateContainerOptions, CreateImageOptions, InspectImageOptions, RemoveContainerOptions,
    StartContainerOptions, StopContainerOptions,
};
use testenv_core::context::Context;

use crate::processes::eventually;
use crate::swarm::{NGINX_IMAGE, op, teardown_ctx};
use crate::testing::{Fatal, TestHandle, cluster};

/// Go's `alpineImage`.
pub const ALPINE_IMAGE: &str = "alpine:3.19";

/// Go's `containerRegisterWait`: how long a fresh agent's snapshot takes to list a container,
/// longer than `INVENTORY_WAIT` under Swarm churn.
pub const CONTAINER_REGISTER_WAIT: Duration = Duration::from_mins(1);
/// Bounds an image pull.
const PULL_TIMEOUT: Duration = Duration::from_mins(5);

/// Go's `pullTestImage`: `reference` on `docker`'s node, pulled only when it is missing.
pub async fn pull_image(test: &TestHandle, docker: &Docker, reference: &str) -> Result<(), Fatal> {
    match op(
        test.ctx(),
        docker.inspect_image(reference, None::<InspectImageOptions>),
    )
    .await
    {
        Ok(_) => return Ok(()),
        Err(error) if !error.is_not_found() => {
            return Err(test.fatal(format!("inspect image {reference}: {error}")));
        }
        Err(_) => {}
    }
    let pull = async {
        let mut progress = docker.create_image(
            Some(CreateImageOptions {
                from_image: Some(reference.to_owned()),
                ..CreateImageOptions::default()
            }),
            None,
            None,
        );
        while let Some(message) = progress.next().await {
            message?;
        }
        Ok::<(), testenv_core::bollard::errors::Error>(())
    };
    test.ctx()
        .with_timeout(PULL_TIMEOUT)
        .run(pull)
        .await
        .map_err(|ended| test.fatal(format!("pull image {reference}: {ended}")))?
        .map_err(|error| test.fatal(format!("pull image {reference}: {error}")))
}

/// Creates the container `name` on `docker`'s node, force-removed when the test ends, and starts
/// it unless `start` is false.
pub async fn create_container(
    test: &TestHandle,
    docker: &Docker,
    name: &str,
    body: ContainerCreateBody,
    start: bool,
) -> Result<String, Fatal> {
    // Boxed: bollard's create future is large enough to trip clippy::large_futures in every
    // caller.
    let created = Box::pin(op(
        test.ctx(),
        docker.create_container(
            Some(CreateContainerOptions {
                name: Some(name.to_owned()),
                ..CreateContainerOptions::default()
            }),
            body,
        ),
    ))
    .await
    .map_err(|error| test.fatal(format!("create container {name}: {error}")))?;
    let id = created.id;
    let (cleanup_docker, cleanup_id) = (docker.clone(), id.clone());
    test.cleanup(move || async move {
        let _ = op(
            &teardown_ctx(),
            cleanup_docker.remove_container(
                &cleanup_id,
                Some(RemoveContainerOptions {
                    force: true,
                    ..RemoveContainerOptions::default()
                }),
            ),
        )
        .await;
    });
    if start {
        op(
            test.ctx(),
            docker.start_container(&id, None::<StartContainerOptions>),
        )
        .await
        .map_err(|error| test.fatal(format!("start container {name}: {error}")))?;
    }
    Ok(id)
}

/// Go's `createStoppedContainer`: an nginx container named `<envid>-<base>` with `labels`,
/// started and stopped, so it sits `exited` (a prune candidate unless a label protects it), and
/// removed when the test ends.
pub async fn create_stopped_container(
    test: &TestHandle,
    docker: &Docker,
    base: &str,
    labels: HashMap<String, String>,
) -> Result<String, Fatal> {
    pull_image(test, docker, NGINX_IMAGE).await?;
    let name = ENV_IDS.resource_name(&cluster().spec.env_id, base);
    let id = create_container(
        test,
        docker,
        &name,
        ContainerCreateBody {
            image: Some(NGINX_IMAGE.to_owned()),
            labels: Some(labels),
            ..ContainerCreateBody::default()
        },
        true,
    )
    .await?;
    op(
        test.ctx(),
        docker.stop_container(
            &id,
            Some(StopContainerOptions {
                t: Some(1),
                ..StopContainerOptions::default()
            }),
        ),
    )
    .await
    .map_err(|error| test.fatal(format!("stop container {name}: {error}")))?;
    Ok(id)
}

/// What a command run in a container left: its exit code and its stdout and stderr together.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Exec {
    /// The exit code; `None` when the engine did not report one.
    pub exit_code: Option<i64>,
    /// Stdout and stderr, in the order they arrived.
    pub output: String,
}

/// Runs `cmd` in `container_id` on `docker`'s node (`docker exec`, no TTY) and waits for it to
/// end, within the Docker call timeout.
///
/// # Errors
///
/// The exec could not be created, started or inspected, or `ctx` ended.
pub async fn exec(
    ctx: &Context,
    docker: &Docker,
    container_id: &str,
    cmd: &[&str],
) -> Result<Exec, String> {
    let what = format!("exec {cmd:?} in {container_id}");
    let created = op(
        ctx,
        docker.create_exec(
            container_id,
            CreateExecOptions {
                attach_stdout: Some(true),
                attach_stderr: Some(true),
                cmd: Some(cmd.iter().map(|arg| (*arg).to_owned()).collect()),
                ..CreateExecOptions::default()
            },
        ),
    )
    .await
    .map_err(|error| format!("{what}: create: {error}"))?;
    let started = op(
        ctx,
        docker.start_exec(&created.id, None::<StartExecOptions>),
    )
    .await
    .map_err(|error| format!("{what}: start: {error}"))?;
    let mut output = String::new();
    if let StartExecResults::Attached {
        output: mut stream, ..
    } = started
    {
        let drain = async {
            while let Some(chunk) = stream.next().await {
                let chunk = chunk.map_err(|error| format!("{what}: read: {error}"))?;
                output.push_str(&String::from_utf8_lossy(&chunk.into_bytes()));
            }
            Ok::<(), String>(())
        };
        ctx.with_timeout(crate::swarm::DOCKER_OP_TIMEOUT)
            .run(drain)
            .await
            .map_err(|ended| format!("{what}: read: {ended}"))??;
    }
    let inspected = op(ctx, docker.inspect_exec(&created.id))
        .await
        .map_err(|error| format!("{what}: inspect: {error}"))?;
    Ok(Exec {
        exit_code: inspected.exit_code,
        output,
    })
}

/// A container as `GET /api/containers` lists it, by ID alone.
#[derive(Debug, serde::Deserialize)]
#[serde(rename_all = "camelCase")]
struct Listed {
    container_id: String,
}

/// Go's `waitControllerHasContainer`: `api` lists `container_id` within
/// [`CONTAINER_REGISTER_WAIT`].
pub async fn wait_controller_has_container(
    test: &TestHandle,
    api: &Api,
    container_id: &str,
) -> Result<(), Fatal> {
    eventually(
        test,
        CONTAINER_REGISTER_WAIT,
        &format!("container {container_id} in /api/containers"),
        async || {
            let list: List<Listed> = api
                .get_json(test.ctx(), "/api/containers?limit=500")
                .await?;
            if list
                .items
                .iter()
                .any(|item| item.container_id == container_id)
            {
                Ok(())
            } else {
                Err(format!("{} containers listed, not it", list.items.len()))
            }
        },
    )
    .await
}
