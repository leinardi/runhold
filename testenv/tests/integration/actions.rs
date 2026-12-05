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

//! Container and service actions through the API, each checked on the Docker side
//! (`test/integration/container_actions_test.go`, and the action-coverage rows of
//! docs/internal/history/rust-port.md).
//!
//! Go's `TestActions_ProtectLabel` seeded a service and a container straight into the database,
//! under agents it enrolled without running them. A black-box test has no database to write: here
//! a real service carries the label and a real Swarm task is the container, reported by the agent
//! under test (fixed fallback 1).

use std::collections::{HashMap, HashSet};
use std::time::Duration;

use reqwest::Method;
use serde::Deserialize;
use testenv::api::{Accepted, Api, AuditEvent, AuditResult, List};
use testenv::config::ENV_IDS;
use testenv::wait::poll_until;
use testenv_core::bollard::models::{
    ContainerCreateBody, ServiceSpec, ServiceSpecMode, ServiceSpecModeReplicated, TaskSpec,
    TaskSpecContainerSpec, TaskState,
};
use testenv_core::bollard::query_parameters::ListTasksOptions;

use crate::docker::{ALPINE_IMAGE, create_container, pull_image, wait_controller_has_container};
use crate::processes::{ControllerOpts, INVENTORY_WAIT, eventually, start_agent, start_controller};
use crate::swarm::{
    DeployOpts, Mode, deploy_nginx, deploy_service, op, teardown_ctx, wait_container_id,
};
use crate::testing::{Fatal, OrFatal as _, TestHandle, TestResult, cluster, swarm};

/// Go's `labels.KeyPruneProtect`.
pub const PROTECT_LABEL: &str = "runhold.prune.protect";
/// How long a restarted service gets to replace every task: one at a time, as Swarm's default
/// update parallelism, each stopping within its one-second grace.
const TASK_REPLACE_WAIT: Duration = Duration::from_secs(90);
/// The nginx replicas `deploy_nginx` runs in replicated mode.
const NGINX_REPLICAS: usize = 3;

#[derive(Debug, Deserialize)]
#[serde(rename_all = "camelCase")]
struct ListedService {
    service_id: String,
}

#[derive(Debug, Deserialize)]
struct ContainerDetail {
    status: String,
}

/// A controller with the debug endpoints and the agent under test on the manager.
pub async fn controller_with_manager_agent(test: &TestHandle) -> Result<Api, Fatal> {
    let api = start_controller(
        test,
        &ControllerOpts {
            debug_endpoints: true,
            ..ControllerOpts::default()
        },
    )
    .await?;
    start_agent(test, &api, &cluster().manager).await?;
    Ok(api)
}

/// Waits until `GET /api/services` lists every one of `service_ids`.
pub async fn wait_services_listed(
    test: &TestHandle,
    api: &Api,
    service_ids: &[&str],
) -> Result<(), Fatal> {
    eventually(
        test,
        INVENTORY_WAIT,
        &format!("services {service_ids:?} in /api/services"),
        async || {
            let list: List<ListedService> =
                api.get_json(test.ctx(), "/api/services?limit=500").await?;
            let listed: HashSet<&str> = list
                .items
                .iter()
                .map(|item| item.service_id.as_str())
                .collect();
            match service_ids.iter().find(|id| !listed.contains(**id)) {
                None => Ok(()),
                Some(missing) => Err(format!("{missing} not listed yet")),
            }
        },
    )
    .await
}

/// Waits until `GET /api/nodes` binds the manager to an agent, and returns its node ID: the
/// manager's agent reports every Swarm node but binds only its own.
pub async fn wait_manager_bound(test: &TestHandle, api: &Api) -> Result<String, Fatal> {
    let node_id = cluster().manager.swarm_node_id.clone();
    eventually(
        test,
        INVENTORY_WAIT,
        "the manager node bound to its agent",
        async || {
            let nodes = api.nodes(test.ctx()).await?;
            if nodes
                .iter()
                .any(|node| node.node_id == node_id && node.agent_id.is_some())
            {
                Ok(())
            } else {
                Err("not bound yet".to_owned())
            }
        },
    )
    .await?;
    Ok(node_id)
}

/// The ID of the agent `GET /api/agents` lists under the manager's hostname.
pub async fn manager_agent_id(test: &TestHandle, api: &Api) -> Result<String, Fatal> {
    let hostname = &cluster().manager.hostname;
    api.agents(test.ctx())
        .await
        .or_fatal(test)?
        .into_iter()
        .find(|agent| &agent.hostname == hostname)
        .map(|agent| agent.agent_id)
        .ok_or_else(|| test.fatal(format!("no agent listed for the manager {hostname}")))
}

/// Waits until `GET path` answers `want`.
pub async fn wait_status(
    test: &TestHandle,
    api: &Api,
    path: &str,
    want: u16,
    timeout: Duration,
) -> Result<(), Fatal> {
    eventually(
        test,
        timeout,
        &format!("GET {path} answers {want}"),
        async || {
            let status = api.get_status(test.ctx(), path).await?;
            if status == want {
                Ok(())
            } else {
                Err(format!("answered {status}"))
            }
        },
    )
    .await
}

/// Sends `method path`, which must answer 202, and reads the action's audit row, which must be
/// `action` and a success: the controller writes it before the 202.
pub async fn act(
    test: &TestHandle,
    api: &Api,
    method: Method,
    path: &str,
    action: &str,
) -> Result<AuditEvent, Fatal> {
    let (status, body) = api
        .call(test.ctx(), method.clone(), path, None)
        .await
        .or_fatal(test)?;
    if status != 202 {
        return Err(test.fatal(format!("{method} {path}: {status}, want 202: {body}")));
    }
    let accepted: Accepted = serde_json::from_str(&body)
        .map_err(|error| test.fatal(format!("{method} {path}: decode {body:?}: {error}")))?;
    if accepted.operation_id.is_empty() || accepted.status != "accepted" {
        test.error(format!(
            "{method} {path}: {accepted:?}, want an accepted operation"
        ));
    }
    let event = api
        .audit_outcome(test.ctx(), &accepted.operation_id)
        .await
        .or_fatal(test)?;
    if event.action != action || event.result != AuditResult::Success {
        test.error(format!(
            "audit of {method} {path}: {} {:?}, want {action} success: {}",
            event.action, event.result, event.raw
        ));
    }
    Ok(event)
}

/// The IDs of `service_id`'s tasks in the running state.
async fn running_task_ids(test: &TestHandle, service_id: &str) -> Result<HashSet<String>, String> {
    let tasks = op(
        test.ctx(),
        swarm().list_tasks(Some(ListTasksOptions {
            filters: Some(HashMap::from([(
                "service".to_owned(),
                vec![service_id.to_owned()],
            )])),
        })),
    )
    .await
    .map_err(|error| format!("list tasks of {service_id}: {error}"))?;
    Ok(tasks
        .into_iter()
        .filter(|task| {
            task.status.as_ref().and_then(|status| status.state) == Some(TaskState::RUNNING)
        })
        .filter_map(|task| task.id)
        .collect())
}

/// The tasks a service still leaves, from the list of every task: once the service is gone, the
/// manager refuses a task filter that names it.
async fn tasks_left(test: &TestHandle, service_id: &str) -> Result<usize, String> {
    let tasks = op(test.ctx(), swarm().list_tasks(None::<ListTasksOptions>))
        .await
        .map_err(|error| format!("list tasks: {error}"))?;
    Ok(tasks
        .iter()
        .filter(|task| task.service_id.as_deref() == Some(service_id))
        .count())
}

async fn force_update(test: &TestHandle, service_id: &str) -> Result<u64, Fatal> {
    let service = op(test.ctx(), swarm().inspect_service(service_id, None))
        .await
        .map_err(|error| test.fatal(format!("inspect service {service_id}: {error}")))?;
    Ok(service
        .spec
        .and_then(|spec| spec.task_template)
        .and_then(|task| task.force_update)
        .unwrap_or_default())
}

/// Go: `TestActions_RestartRemove`, extended to the effects of both actions: a restart bumps the
/// spec's `ForceUpdate` and replaces every task, and a removal takes the service and its tasks
/// away, on the daemon and then in the inventory.
pub async fn restart_remove(test: TestHandle) -> TestResult {
    let api = start_controller(
        &test,
        &ControllerOpts {
            debug_endpoints: true,
            ..ControllerOpts::default()
        },
    )
    .await?;
    let service_id = deploy_nginx(&test, "actions-nginx", Mode::Replicated, NGINX_REPLICAS).await?;
    start_agent(&test, &api, &cluster().manager).await?;
    wait_services_listed(&test, &api, &[&service_id]).await?;

    test.run("service_restart", async |sub| {
        let before = force_update(&sub, &service_id).await?;
        let old_tasks = running_task_ids(&sub, &service_id).await.or_fatal(&sub)?;
        if old_tasks.is_empty() {
            return Err(sub.fatal("no running task before the restart"));
        }
        act(
            &sub,
            &api,
            Method::POST,
            &format!("/api/services/{service_id}/restart"),
            "service.restart",
        )
        .await?;
        let after = force_update(&sub, &service_id).await?;
        if after != before + 1 {
            sub.error(format!("ForceUpdate {after}, want {}", before + 1));
        }
        poll_until(
            sub.ctx(),
            TASK_REPLACE_WAIT,
            &format!("service {service_id}: every task replaced"),
            async || {
                let running = running_task_ids(&sub, &service_id).await?;
                let kept = running.intersection(&old_tasks).count();
                if running.len() >= NGINX_REPLICAS && kept == 0 {
                    Ok(())
                } else {
                    Err(format!(
                        "{} running, {kept} of them from before the restart",
                        running.len()
                    ))
                }
            },
        )
        .await
        .or_fatal(&sub)
    })
    .await;

    test.run("service_remove", async |sub| {
        act(
            &sub,
            &api,
            Method::DELETE,
            &format!("/api/services/{service_id}"),
            "service.remove",
        )
        .await?;
        match op(sub.ctx(), swarm().inspect_service(&service_id, None)).await {
            Err(error) if error.is_not_found() => {}
            Err(error) => sub.error(format!("inspect the removed service: {error}")),
            Ok(_) => sub.error("the service is still on the daemon after its removal"),
        }
        poll_until(
            sub.ctx(),
            TASK_REPLACE_WAIT,
            &format!("removed service {service_id}: tasks reaped"),
            async || match tasks_left(&sub, &service_id).await? {
                0 => Ok(()),
                left => Err(format!("{left} tasks left")),
            },
        )
        .await
        .or_fatal(&sub)?;
        wait_status(
            &sub,
            &api,
            &format!("/api/services/{service_id}"),
            404,
            INVENTORY_WAIT,
        )
        .await
    })
    .await;
    Ok(())
}

/// A service on alpine that runs no task, with `labels` beside the run's envid; removed when the
/// test ends. It needs only to be listed: the refusal happens before anything is dispatched.
async fn create_labelled_service(
    test: &TestHandle,
    base: &str,
    labels: HashMap<String, String>,
) -> Result<String, Fatal> {
    let mut all_labels = HashMap::from([(ENV_IDS.label.to_owned(), cluster().spec.env_id.clone())]);
    all_labels.extend(labels);
    let name = ENV_IDS.resource_name(&cluster().spec.env_id, base);
    let spec = ServiceSpec {
        name: Some(name.clone()),
        labels: Some(all_labels),
        task_template: Some(TaskSpec {
            container_spec: Some(TaskSpecContainerSpec {
                image: Some(ALPINE_IMAGE.to_owned()),
                command: Some(vec!["sleep".to_owned(), "3600".to_owned()]),
                ..TaskSpecContainerSpec::default()
            }),
            ..TaskSpec::default()
        }),
        mode: Some(ServiceSpecMode {
            replicated: Some(ServiceSpecModeReplicated { replicas: Some(0) }),
            ..ServiceSpecMode::default()
        }),
        ..ServiceSpec::default()
    };
    let created = op(test.ctx(), swarm().create_service(spec, None))
        .await
        .map_err(|error| test.fatal(format!("create service {name}: {error}")))?;
    let id = created.id.unwrap_or_default();
    let (cleanup_t, cleanup_id) = (test.clone(), id.clone());
    test.cleanup(move || async move {
        if let Err(error) = op(&teardown_ctx(), swarm().delete_service(&cleanup_id)).await
            && !error.is_not_found()
        {
            cleanup_t.log(format!("cleanup: remove service {cleanup_id}: {error}"));
        }
    });
    Ok(id)
}

/// Go: `TestActions_ProtectLabel`. The service and the Swarm-managed container are real and
/// reported by the agent under test (fixed fallback 1), and each refusal leaves its object on the
/// daemon as it was.
pub async fn protect_label(test: TestHandle) -> TestResult {
    let api = controller_with_manager_agent(&test).await?;

    test.run("service_remove_blocked_by_protect_label", async |sub| {
        let service_id = create_labelled_service(
            &sub,
            "protect-svc",
            HashMap::from([(PROTECT_LABEL.to_owned(), "true".to_owned())]),
        )
        .await?;
        wait_services_listed(&sub, &api, &[&service_id]).await?;
        let path = format!("/api/services/{service_id}");
        let (status, body) = api
            .call(sub.ctx(), Method::DELETE, &path, None)
            .await
            .or_fatal(&sub)?;
        if status != 409 {
            sub.error(format!(
                "DELETE protected service: {status}, want 409: {body}"
            ));
        }
        if let Err(error) = op(sub.ctx(), swarm().inspect_service(&service_id, None)).await {
            sub.error(format!("the protected service must survive: {error}"));
        }
        Ok(())
    })
    .await;

    test.run("swarm_managed_container_stop_returns_409", async |sub| {
        pull_image(&sub, swarm(), ALPINE_IMAGE).await?;
        let service_id = deploy_service(
            &sub,
            "protect-ctr",
            ALPINE_IMAGE,
            &DeployOpts {
                cmd: vec!["sleep".to_owned(), "3600".to_owned()],
                ..DeployOpts::default()
            },
        )
        .await?;
        let container_id = wait_container_id(&sub, &service_id).await?;
        wait_controller_has_container(&sub, &api, &container_id).await?;
        let path = format!("/api/containers/{container_id}/stop");
        let (status, body) = api
            .call(sub.ctx(), Method::POST, &path, None)
            .await
            .or_fatal(&sub)?;
        if status != 409 {
            sub.error(format!(
                "POST swarm container stop: {status}, want 409: {body}"
            ));
        }
        let running = op(sub.ctx(), swarm().inspect_container(&container_id, None))
            .await
            .or_fatal(&sub)?
            .state
            .and_then(|state| state.running);
        if running != Some(true) {
            sub.error(format!(
                "the refused container must keep running: {running:?}"
            ));
        }
        Ok(())
    })
    .await;
    Ok(())
}

/// `State.StartedAt` and `State.Running` of `container_id` on the manager.
async fn container_state(
    test: &TestHandle,
    container_id: &str,
) -> Result<(Option<String>, Option<bool>), Fatal> {
    let state = op(test.ctx(), swarm().inspect_container(container_id, None))
        .await
        .map_err(|error| test.fatal(format!("inspect container {container_id}: {error}")))?
        .state
        .unwrap_or_default();
    Ok((state.started_at, state.running))
}

/// No Go test: the action-coverage rows `container.restart`, `container.stop` and
/// `container.remove`, one standalone container taken through all three, each a 202 with a
/// successful audit row and its effect on the daemon and in the inventory.
pub async fn container_lifecycle(test: TestHandle) -> TestResult {
    let api = controller_with_manager_agent(&test).await?;
    pull_image(&test, swarm(), ALPINE_IMAGE).await?;
    let container_id = create_container(
        &test,
        swarm(),
        &ENV_IDS.resource_name(&cluster().spec.env_id, "lifecycle"),
        ContainerCreateBody {
            image: Some(ALPINE_IMAGE.to_owned()),
            cmd: Some(vec!["sleep".to_owned(), "3600".to_owned()]),
            // sleep as PID 1 ignores SIGTERM: a one-second stop keeps each step short.
            stop_timeout: Some(1),
            labels: Some(HashMap::from([(
                ENV_IDS.label.to_owned(),
                cluster().spec.env_id.clone(),
            )])),
            ..ContainerCreateBody::default()
        },
        true,
    )
    .await?;
    wait_controller_has_container(&test, &api, &container_id).await?;
    let detail_path = format!("/api/containers/{container_id}");

    test.run("restart", async |sub| {
        let (started_before, _) = container_state(&sub, &container_id).await?;
        act(
            &sub,
            &api,
            Method::POST,
            &format!("{detail_path}/restart"),
            "container.restart",
        )
        .await?;
        let (started_after, running) = container_state(&sub, &container_id).await?;
        if started_after == started_before {
            sub.error(format!("StartedAt did not move: {started_after:?}"));
        }
        if running != Some(true) {
            sub.error(format!("Running {running:?} after the restart, want true"));
        }
        Ok(())
    })
    .await;

    test.run("stop", async |sub| {
        act(
            &sub,
            &api,
            Method::POST,
            &format!("{detail_path}/stop"),
            "container.stop",
        )
        .await?;
        let (_, running) = container_state(&sub, &container_id).await?;
        if running != Some(false) {
            sub.error(format!("Running {running:?} after the stop, want false"));
        }
        eventually(
            &sub,
            INVENTORY_WAIT,
            &format!("GET {detail_path} reads exited"),
            async || {
                let detail: ContainerDetail = api.get_json(sub.ctx(), &detail_path).await?;
                if detail.status == "exited" {
                    Ok(())
                } else {
                    Err(format!("status {}", detail.status))
                }
            },
        )
        .await
    })
    .await;

    test.run("remove", async |sub| {
        act(&sub, &api, Method::DELETE, &detail_path, "container.remove").await?;
        match op(sub.ctx(), swarm().inspect_container(&container_id, None)).await {
            Err(error) if error.is_not_found() => {}
            Err(error) => sub.error(format!("inspect the removed container: {error}")),
            Ok(_) => sub.error("the container is still on the daemon after its removal"),
        }
        wait_status(&sub, &api, &detail_path, 404, INVENTORY_WAIT).await
    })
    .await;
    Ok(())
}
