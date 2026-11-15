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
 * Adapted from swarm-scheduler-exporter/testenv/tests/integration/swarm.rs at 2b6846a0f521, originally MIT, Copyright (c) 2026 Roberto Leinardi.
 */

//! Services and tasks on the test Swarm, through the manager, as Go's `test/integration/fixtures`
//! deploys them: nginx from the registry (Go loads no workload image), labelled with the run's
//! envid, waited for until their tasks run, and removed (their tasks reaped) when the test ends.

use std::collections::HashMap;
use std::future::Future;
use std::time::Duration;

use bollard::errors::Error as DockerError;
use bollard::models::{
    EndpointPortConfig, EndpointPortConfigProtocolEnum, EndpointPortConfigPublishModeEnum,
    EndpointSpec, ServiceSpec, ServiceSpecMode, ServiceSpecModeReplicated, TaskSpec,
    TaskSpecContainerSpec, TaskState,
};
use bollard::query_parameters::ListTasksOptions;
use testenv::config::ENV_IDS;
use testenv::wait::{go_duration, poll_until};
use testenv_core::context::{Context, Ended};

use crate::testing::{Fatal, TestHandle, cluster, swarm};

/// Bounds a single Docker call made by a test.
pub const DOCKER_OP_TIMEOUT: Duration = Duration::from_secs(30);
/// Bounds every teardown step, which runs on a context of its own so it still runs after the
/// test's or the suite's has ended.
pub const TEARDOWN_TIMEOUT: Duration = Duration::from_mins(2);
/// Go's `serviceReadyWait`: how long a deployed service's tasks get to run.
const SERVICE_READY_WAIT: Duration = Duration::from_secs(90);
/// Bounds the wait for a removed service's tasks to disappear.
const TASK_REAP_TIMEOUT: Duration = Duration::from_secs(60);

/// Go's `nginxImage`.
pub const NGINX_IMAGE: &str = "nginx:1.27-alpine";
/// Go's `nginxReplicaNum`.
const NGINX_REPLICAS: i64 = 3;
/// Go's `nginxPort`.
const NGINX_PORT: i64 = 80;

/// Go's `teardownCtx()`: a context for cleanup work that derives from neither the test's nor
/// the suite's, since those are done when cleanup runs.
pub fn teardown_ctx() -> Context {
    Context::background().with_timeout(TEARDOWN_TIMEOUT)
}

/// A Docker call that failed, or whose context ended first.
#[derive(Debug)]
pub enum CallError {
    Docker(DockerError),
    Ended(Ended),
}

impl CallError {
    /// The daemon answered 404.
    pub fn is_not_found(&self) -> bool {
        matches!(
            self,
            Self::Docker(DockerError::DockerResponseServerError {
                status_code: 404,
                ..
            })
        )
    }
}

impl std::fmt::Display for CallError {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        match self {
            Self::Docker(error) => error.fmt(formatter),
            Self::Ended(ended) => ended.fmt(formatter),
        }
    }
}

/// One Docker call made by a test, under [`DOCKER_OP_TIMEOUT`] and `ctx`.
pub async fn op<V>(
    ctx: &Context,
    call: impl Future<Output = Result<V, DockerError>>,
) -> Result<V, CallError> {
    ctx.with_timeout(DOCKER_OP_TIMEOUT)
        .run(call)
        .await
        .map_err(CallError::Ended)?
        .map_err(CallError::Docker)
}

/// How a service is scheduled.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Mode {
    /// Go's `DeployNginxReplicated`: three replicas behind an ingress port.
    Replicated,
    /// Go's `DeployNginxGlobal`: one task per node.
    Global,
}

/// Go's `serviceName`: `<envid>-<base>`.
fn service_name(base: &str) -> String {
    format!("{}-{base}", cluster().spec.env_id)
}

#[expect(
    clippy::zero_sized_map_values,
    reason = "bollard types Swarm's global mode as a HashMap<(), ()>: the empty object the API takes"
)]
fn nginx_spec(name: &str, mode: Mode) -> ServiceSpec {
    let (mode, endpoint_spec) = match mode {
        Mode::Replicated => (
            ServiceSpecMode {
                replicated: Some(ServiceSpecModeReplicated {
                    replicas: Some(NGINX_REPLICAS),
                }),
                ..ServiceSpecMode::default()
            },
            Some(EndpointSpec {
                ports: Some(vec![EndpointPortConfig {
                    protocol: Some(EndpointPortConfigProtocolEnum::TCP),
                    target_port: Some(NGINX_PORT),
                    publish_mode: Some(EndpointPortConfigPublishModeEnum::INGRESS),
                    ..EndpointPortConfig::default()
                }]),
                ..EndpointSpec::default()
            }),
        ),
        Mode::Global => (
            ServiceSpecMode {
                global: Some(HashMap::default()),
                ..ServiceSpecMode::default()
            },
            None,
        ),
    };
    ServiceSpec {
        name: Some(name.to_owned()),
        // Go's serviceLabel: the envid, so the service is the run's.
        labels: Some(HashMap::from([(
            ENV_IDS.label.to_owned(),
            cluster().spec.env_id.clone(),
        )])),
        task_template: Some(TaskSpec {
            container_spec: Some(TaskSpecContainerSpec {
                image: Some(NGINX_IMAGE.to_owned()),
                ..TaskSpecContainerSpec::default()
            }),
            ..TaskSpec::default()
        }),
        mode: Some(mode),
        endpoint_spec,
        ..ServiceSpec::default()
    }
}

/// Go's `DeployNginxReplicated` and `DeployNginxGlobal`: creates the nginx service `base` in
/// `mode`, removes it when the test ends, and waits until `want_running` of its tasks run.
pub async fn deploy_nginx(
    test: &TestHandle,
    base: &str,
    mode: Mode,
    want_running: usize,
) -> Result<String, Fatal> {
    let name = service_name(base);
    let created = op(
        test.ctx(),
        swarm().create_service(nginx_spec(&name, mode), None),
    )
    .await
    .map_err(|error| test.fatal(format!("create {base} service: {error}")))?;
    let id = created.id.unwrap_or_default();

    let cleanup_t = test.clone();
    let cleanup_id = id.clone();
    test.cleanup(move || async move {
        if let Err(error) = remove_service_and_wait(&teardown_ctx(), &cleanup_id).await {
            cleanup_t.log(format!("cleanup: {error}"));
        }
    });

    wait_for_running(test, &id, want_running).await?;
    Ok(id)
}

/// Go's `waitForRunning`: `want_running` tasks of `service_id` in the running state.
async fn wait_for_running(
    test: &TestHandle,
    service_id: &str,
    want_running: usize,
) -> Result<(), Fatal> {
    let ctx = test.ctx();
    poll_until(
        ctx,
        SERVICE_READY_WAIT,
        &format!("service {service_id}: {want_running} tasks running"),
        async || {
            let running = list_service_tasks(ctx, service_id)
                .await?
                .iter()
                .filter(|task| {
                    task.status.as_ref().and_then(|status| status.state) == Some(TaskState::RUNNING)
                })
                .count();
            if running >= want_running {
                return Ok(());
            }
            Err(format!(
                "only {running}/{want_running} tasks running after {}",
                go_duration(SERVICE_READY_WAIT)
            ))
        },
    )
    .await
    .map_err(|error| test.fatal(error))
}

async fn list_service_tasks(
    ctx: &Context,
    service_id: &str,
) -> Result<Vec<bollard::models::Task>, String> {
    op(
        ctx,
        swarm().list_tasks(Some(ListTasksOptions {
            filters: Some(HashMap::from([(
                "service".to_owned(),
                vec![service_id.to_owned()],
            )])),
        })),
    )
    .await
    .map_err(|error| format!("list tasks for service {service_id}: {error}"))
}

async fn remove_service_and_wait(ctx: &Context, service_id: &str) -> Result<(), String> {
    match op(ctx, swarm().delete_service(service_id)).await {
        Err(error) if !error.is_not_found() => {
            return Err(format!("remove service {service_id}: {error}"));
        }
        Ok(()) | Err(_) => {}
    }
    poll_until(
        ctx,
        TASK_REAP_TIMEOUT,
        &format!("removed service {service_id} reaped"),
        async || {
            let left = count_orphan_tasks(ctx, service_id).await?;
            if left > 0 {
                return Err(format!("{left} tasks left"));
            }
            Ok(())
        },
    )
    .await
}

/// The tasks a service still leaves. It lists every task: once the service is gone, the manager
/// refuses a task filter that names it.
async fn count_orphan_tasks(ctx: &Context, service_id: &str) -> Result<usize, String> {
    let listed = op(ctx, swarm().list_tasks(None::<ListTasksOptions>))
        .await
        .map_err(|error| format!("list tasks: {error}"))?;
    Ok(listed
        .iter()
        .filter(|task| task.service_id.as_deref() == Some(service_id))
        .count())
}
