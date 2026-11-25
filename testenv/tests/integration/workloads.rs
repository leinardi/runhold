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

//! The workload projection against a real daemon (`test/integration/workloads_test.go`):
//! Compose-labelled containers grouped into one workload, and a Swarm service's creation time
//! carried from the engine to the API.
//!
//! Go's `TestWorkloads_SwarmServiceCreatedAt` also reads the stored row through the
//! controller's queries; a black-box test reads only what the API serves, which is that row
//! (fallback 1).

use std::collections::HashMap;
use std::time::Duration;

use reqwest::Method;
use serde::Deserialize;
use serde_json::Value;
use testenv::api::Api;
use testenv::config::ENV_IDS;
use testenv::stream::{Route, Stream, decode_bytes};
use testenv_core::bollard::models::{ContainerCreateBody, HostConfig};

use crate::docker::{create_container, pull_image};
use crate::processes::{
    AgentOpts, AgentTarget, ControllerOpts, INVENTORY_WAIT, eventually, start_agent,
    start_agent_on, start_controller,
};
use crate::swarm::{DeployOpts, NGINX_IMAGE, deploy_service, op, teardown_ctx};
use crate::testing::{Fatal, OrFatal as _, TestHandle, TestResult, cluster, swarm};

/// Go's `terminalWait`: the exec round trip, from the dial to the exit.
const TERMINAL_WAIT: Duration = Duration::from_secs(30);
/// Go's `composelabels.Project`.
const COMPOSE_PROJECT_LABEL: &str = "com.docker.compose.project";
/// Go's `composelabels.Service`.
const COMPOSE_SERVICE_LABEL: &str = "com.docker.compose.service";
/// The terminal section of Go's `TestWorkloads_ComposeProjection` controller: a Compose
/// instance's terminal is the container exec path, which a disabled terminal would not reach.
const TERMINAL_CONFIG: &str = "terminal:
  enabled: true
  default_shells: [/bin/sh]
  max_session_lifetime: 2m
  max_sessions: 8
  max_sessions_per_owner: 8
  max_sessions_per_agent: 8";

/// Go's `workloadJSON`.
#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default, rename_all = "camelCase")]
struct Workload {
    id: String,
    #[serde(rename = "type")]
    kind: String,
    name: String,
    project: Option<String>,
    replicas_running: Option<i64>,
    nodes: Option<Vec<String>>,
    stale: bool,
}

/// Go's `workloadListJSON`.
#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
struct Workloads {
    items: Vec<Workload>,
    projects: Option<Vec<String>>,
}

async fn workloads(test: &TestHandle, api: &Api) -> Result<Workloads, String> {
    api.get_json(test.ctx(), "/api/workloads?limit=200").await
}

/// Go's `createComposeContainer`: a running container wearing Compose's labels; an empty
/// `service` leaves only the project label, a container anything could have labelled.
async fn create_compose_container(
    test: &TestHandle,
    name: &str,
    project: &str,
    service: &str,
    image: &str,
) -> Result<String, Fatal> {
    let mut labels = HashMap::from([(COMPOSE_PROJECT_LABEL.to_owned(), project.to_owned())]);
    if !service.is_empty() {
        labels.insert(COMPOSE_SERVICE_LABEL.to_owned(), service.to_owned());
    }
    create_container(
        test,
        swarm(),
        name,
        ContainerCreateBody {
            image: Some(image.to_owned()),
            labels: Some(labels),
            host_config: Some(HostConfig::default()),
            ..ContainerCreateBody::default()
        },
        true,
    )
    .await
}

/// Go's `drainTerminalSession`: every frame until `exit` or `error`, and the output their `data`
/// carried.
async fn drain_terminal_session(
    test: &TestHandle,
    stream: &mut Stream,
) -> Result<(Vec<Value>, String), Fatal> {
    let mut frames = Vec::new();
    let mut output = Vec::new();
    stream
        .read_until(test.ctx(), TERMINAL_WAIT, |frame| {
            frames.push(frame.clone());
            if let Some(data) = frame["data"].as_str() {
                match decode_bytes(data) {
                    Ok(bytes) => output.extend(bytes),
                    Err(error) => return Some(Err(error)),
                }
            }
            matches!(frame["type"].as_str(), Some("exit" | "error")).then_some(Ok(()))
        })
        .await
        .map_err(|error| test.fatal(format!("read terminal frame: {error}")))?
        .map_err(|error| test.fatal(error))?;
    Ok((frames, String::from_utf8_lossy(&output).into_owned()))
}

/// Go: `TestWorkloads_ComposeProjection`.
pub async fn compose_projection(test: TestHandle) -> TestResult {
    let api = start_controller(
        &test,
        &ControllerOpts {
            extra_config: TERMINAL_CONFIG.to_owned(),
            ..ControllerOpts::default()
        },
    )
    .await?;

    let env_id = &cluster().spec.env_id;
    let project = ENV_IDS.resource_name(env_id, "media");
    // Two instances of one Compose service, plus a container with only the project label: a
    // project label alone does not mean Compose owns the container, so it must stay standalone.
    pull_image(&test, swarm(), NGINX_IMAGE).await?;
    let first_id = create_compose_container(
        &test,
        &ENV_IDS.resource_name(env_id, "media-web-1"),
        &project,
        "web",
        NGINX_IMAGE,
    )
    .await?;
    create_compose_container(
        &test,
        &ENV_IDS.resource_name(env_id, "media-web-2"),
        &project,
        "web",
        NGINX_IMAGE,
    )
    .await?;
    let orphan_name = ENV_IDS.resource_name(env_id, "media-orphan");
    create_compose_container(&test, &orphan_name, &project, "", NGINX_IMAGE).await?;

    let agent = start_agent_on(
        &test,
        &api,
        &AgentTarget::node(&cluster().manager),
        &AgentOpts::default(),
    )
    .await?;

    // The two labelled containers become one workload with two instances.
    let mut compose = Workload::default();
    eventually(
        &test,
        INVENTORY_WAIT,
        "the two labelled containers projected as one Compose workload",
        async || {
            let list = workloads(&test, &api).await?;
            list.items
                .into_iter()
                .find(|item| {
                    item.kind == "compose"
                        && item.project.as_deref() == Some(project.as_str())
                        && item.replicas_running == Some(2)
                })
                .map(|item| compose = item)
                .ok_or_else(|| "not yet".to_owned())
        },
    )
    .await?;
    if compose.name != "web" {
        test.error(format!(
            "a Compose workload is named by its service, not by a container: {:?}",
            compose.name
        ));
    }
    if compose.stale {
        test.error("an online agent's workload must not read as stale");
    }
    if compose.nodes.as_ref().is_none_or(Vec::is_empty) {
        test.error("the projection resolves the node it runs on");
    }

    projection_rules(&test, &api, &compose, &project, &orphan_name).await?;
    Box::pin(instance_paths(&test, &api, &first_id)).await?;

    // The agent goes away: the workload stays listed and reads as stale.
    agent.stop(&teardown_ctx()).await.or_fatal(&test)?;
    eventually(
        &test,
        INVENTORY_WAIT,
        "the gone agent's workload listed and stale",
        async || {
            let after = workloads(&test, &api).await?;
            match after.items.iter().find(|item| item.id == compose.id) {
                Some(item) if item.stale => Ok(()),
                Some(_) => Err("listed, not stale yet".to_owned()),
                None => Err("no longer listed".to_owned()),
            }
        },
    )
    .await
}

/// The id the list hands out resolves on the detail route, and a project label alone is not
/// Compose ownership.
async fn projection_rules(
    test: &TestHandle,
    api: &Api,
    compose: &Workload,
    project: &str,
    orphan_name: &str,
) -> TestResult {
    // The id the list hands out is the id the detail route takes.
    let path = format!("/api/workloads/{}", compose.id);
    let fetched: Workload = api.get_json(test.ctx(), &path).await.or_fatal(test)?;
    if fetched.id != compose.id {
        test.error(format!("{path} answered id {:?}", fetched.id));
    }

    // A project label alone is not Compose ownership.
    let list = workloads(test, api).await.or_fatal(test)?;
    let orphan = list
        .items
        .iter()
        .find(|item| item.name == orphan_name)
        .ok_or_else(|| test.fatal(format!("workload {orphan_name:?} is not in the projection")))?;
    if orphan.kind != "standalone" {
        test.error(format!(
            "a container carrying only a project label is not a Compose service: {:?}",
            orphan.kind
        ));
    }
    if orphan.project.is_some() {
        test.error(format!(
            "a standalone container reports no Compose project: {:?}",
            orphan.project
        ));
    }
    let compose_names: Vec<&str> = list
        .items
        .iter()
        .filter(|item| item.kind == "compose" && item.project.as_deref() == Some(project))
        .map(|item| item.name.as_str())
        .collect();
    if compose_names != ["web"] {
        test.error(format!(
            "the project must project exactly one Compose service: {compose_names:?}"
        ));
    }
    if !list
        .projects
        .as_ref()
        .is_some_and(|projects| projects.iter().any(|listed| listed == project))
    {
        test.error(format!(
            "the envelope's project list must offer {project}: {:?}",
            list.projects
        ));
    }
    Ok(())
}

/// Instance actions, logs and the terminal run against the container endpoints of one
/// instance.
async fn instance_paths(test: &TestHandle, api: &Api, first_id: &str) -> TestResult {
    // Instance actions run against the container endpoints.
    let (status, body) = api
        .call(
            test.ctx(),
            Method::POST,
            &format!("/api/containers/{first_id}/restart"),
            None,
        )
        .await
        .or_fatal(test)?;
    if status != 202 {
        return Err(test.fatal(format!(
            "restarting one instance must be accepted: {status} {body}"
        )));
    }

    // Logs stream from the instance: the container log stream of a Compose-labelled container.
    let started: Started = api
        .post_json(
            test.ctx(),
            &format!("/api/containers/{first_id}/logs"),
            None,
            &[],
            200,
        )
        .await
        .or_fatal(test)?;
    if started.stream_id.is_empty() {
        return Err(test.fatal("a Compose instance's logs must open a stream"));
    }

    // The terminal attaches to the instance.
    let mut terminal = Stream::open(
        &test.ctx().with_timeout(TERMINAL_WAIT),
        api,
        &Route::Terminal {
            container_id: first_id.to_owned(),
        },
        &[("cmd", "/bin/echo hello")],
    )
    .await
    .map_err(|error| {
        test.fatal(format!(
            "dial the terminal WS for a Compose instance: {error}"
        ))
    })?;
    let (frames, output) = drain_terminal_session(test, &mut terminal).await?;
    if !output.contains("hello") {
        test.error(format!(
            "the exec's stdout must reach the browser: {output:?}"
        ));
    }
    let final_type = frames.last().map(|frame| frame["type"].clone());
    if final_type.as_ref().and_then(Value::as_str) != Some("exit") {
        test.error(format!(
            "the session must end with an exit frame, not {final_type:?}"
        ));
    }
    terminal.close().await;
    Ok(())
}

/// What a log stream start answers.
#[derive(Deserialize)]
#[serde(rename_all = "camelCase")]
struct Started {
    stream_id: String,
}

/// A service as `GET /api/services/{id}` serves it.
#[derive(Debug, Deserialize)]
#[serde(rename_all = "camelCase")]
struct Service {
    created_at: Option<String>,
}

/// Go: `TestWorkloads_SwarmServiceCreatedAt`. Go waits for the stored row through the
/// controller's queries, then reads the API; here the API is polled until it serves a creation
/// time, and that is compared.
pub async fn swarm_service_created_at(test: TestHandle) -> TestResult {
    let api = start_controller(&test, &ControllerOpts::default()).await?;
    // Go's DeployNginxReplicatedBare: three nginx replicas, no wait for them to run.
    let service_id = deploy_service(
        &test,
        "nginx-replicated-bare",
        NGINX_IMAGE,
        &DeployOpts {
            bare: true,
            replicas: 3,
            ..DeployOpts::default()
        },
    )
    .await?;
    let inspected = op(test.ctx(), swarm().inspect_service(&service_id, None))
        .await
        .map_err(|error| test.fatal(format!("inspect service {service_id}: {error}")))?;
    let created = inspected.created_at.unwrap_or_default();
    // Go's CreatedAt.UTC().Format(time.RFC3339): whole seconds, truncated, with a Z.
    let want = created
        .parse::<jiff::Timestamp>()
        .map_err(|error| test.fatal(format!("parse CreatedAt {created:?}: {error}")))?
        .strftime("%Y-%m-%dT%H:%M:%SZ")
        .to_string();

    start_agent(&test, &api, &cluster().manager).await?;
    let path = format!("/api/services/{service_id}");
    let mut served = None;
    eventually(
        &test,
        INVENTORY_WAIT,
        &format!("service {service_id} served with a creation time"),
        async || {
            let (status, body) = api.call(test.ctx(), Method::GET, &path, None).await?;
            if status != 200 {
                return Err(format!("GET {path}: {status}"));
            }
            let service: Service =
                serde_json::from_str(&body).map_err(|error| format!("decode {body:?}: {error}"))?;
            served = service.created_at;
            served
                .as_ref()
                .map(|_| ())
                .ok_or_else(|| "no createdAt yet".to_owned())
        },
    )
    .await?;
    if served.as_deref() != Some(want.as_str()) {
        test.error(format!(
            "served createdAt {served:?}, want the engine's Meta.CreatedAt {want}"
        ));
    }
    Ok(())
}
