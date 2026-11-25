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

//! The browser event stream and the collector's start-up ordering
//! (`test/integration/stream_test.go`): an audit row is published as `audit.event`; the agent
//! forwards each daemon event as `docker.event`, which the controller republishes on
//! `/api/stream/events`, never an exec action; and a container started while the agent comes up
//! is collected.

use std::time::Duration;

use reqwest::Method;
use serde::Deserialize;
use serde_json::Value;
use testenv::api::Api;
use testenv::config::ENV_IDS;
use testenv::stream::Stream;
use testenv_core::bollard::models::{ContainerCreateBody, HealthConfig};
use testenv_core::bollard::query_parameters::StopContainerOptions;

use crate::docker::{
    ALPINE_IMAGE, CONTAINER_REGISTER_WAIT, create_container, pull_image,
    wait_controller_has_container,
};
use crate::processes::{ControllerOpts, INVENTORY_WAIT, eventually, start_agent, start_controller};
use crate::swarm::{DeployOpts, deploy_service, op};
use crate::testing::{Fatal, OrFatal as _, TestHandle, TestResult, cluster, swarm};

/// Go's `healthcheckInterval`: each probe makes the daemon emit `exec_create`, `exec_start` and
/// `exec_die`.
const HEALTHCHECK_INTERVAL: Duration = Duration::from_secs(1);
/// Go's `execNegativeWindow`: how long the stream is watched for an exec action that must never
/// arrive, a multiple of the cadence that would produce it.
const EXEC_NEGATIVE_WINDOW: Duration = Duration::from_secs(10);
/// Go's `minProbesInWindow`: the health log must hold this many results for the window to mean
/// anything (Docker keeps the last five).
const MIN_PROBES_IN_WINDOW: usize = 3;
/// The prefix of [`Stream::read_until`]'s error when its timeout elapsed with nothing picked:
/// the end of the negative window, where any other read error fails the test.
const NOTHING_PICKED: &str = "no frame picked within";

/// Go's 5 s `wsCtx` of `TestStream_InventoryEvents`: the dial, the write and the read for its
/// `audit.event`.
const AUDIT_EVENT_WAIT: Duration = Duration::from_secs(5);

/// A `docker.event` frame's payload, as Go's test reads it.
#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default, rename_all = "camelCase")]
struct DockerEvent {
    agent_id: String,
    action: String,
    actor_id: String,
}

/// The payload of `frame` when it is a `docker.event`.
fn docker_event(frame: &Value) -> Option<DockerEvent> {
    if frame["type"] != "docker.event" {
        return None;
    }
    Some(serde_json::from_value(frame["payload"].clone()).unwrap_or_default())
}

/// The ID of the agent the controller lists under the manager's hostname.
async fn manager_agent_id(test: &TestHandle, api: &Api) -> Result<String, Fatal> {
    api.agents(test.ctx())
        .await
        .or_fatal(test)?
        .into_iter()
        .find(|agent| agent.hostname == cluster().manager.hostname)
        .map(|agent| agent.agent_id)
        .ok_or_else(|| test.fatal("no agent listed under the manager's hostname"))
}

/// A controller with the debug endpoints, the agent under test on the manager, and Go's wait
/// for `/api/nodes` to list a node.
async fn controller_with_nodes(test: &TestHandle) -> Result<(Api, String), Fatal> {
    let api = start_controller(
        test,
        &ControllerOpts {
            debug_endpoints: true,
            ..ControllerOpts::default()
        },
    )
    .await?;
    start_agent(test, &api, &cluster().manager).await?;
    let agent_id = manager_agent_id(test, &api).await?;
    eventually(test, INVENTORY_WAIT, "nodes in /api/nodes", async || {
        if api.nodes(test.ctx()).await?.is_empty() {
            Err("no nodes yet".to_owned())
        } else {
            Ok(())
        }
    })
    .await?;
    Ok((api, agent_id))
}

/// Go: `TestStream_InventoryEvents`.
pub async fn inventory_events(test: TestHandle) -> TestResult {
    let api = start_controller(
        &test,
        &ControllerOpts {
            debug_endpoints: true,
            ..ControllerOpts::default()
        },
    )
    .await?;
    let ctx = test.ctx().with_timeout(AUDIT_EVENT_WAIT);
    let mut stream = Stream::events(&ctx, &api).await.or_fatal(&test)?;

    // The audit publisher puts the debug write's row on the event bus.
    let (status, body) = api
        .call(&ctx, Method::POST, "/api/_debug/audit", None)
        .await
        .or_fatal(&test)?;
    if status != 201 {
        return Err(test.fatal(format!("debug audit write: {status}, want 201: {body}")));
    }

    stream
        .read_until(&ctx, AUDIT_EVENT_WAIT, |frame| {
            (frame["type"] == "audit.event").then_some(())
        })
        .await
        .map_err(|error| {
            test.fatal(format!(
                "expected audit.event on WS stream after debug audit write: {error}"
            ))
        })
}

/// Go: `TestStream_DockerEvents`.
pub async fn docker_events(test: TestHandle) -> TestResult {
    let (api, agent_id) = controller_with_nodes(&test).await?;
    let mut stream = Stream::events(test.ctx(), &api).await.or_fatal(&test)?;

    // Deploying after the stream is open makes the daemon's events arrive live rather than race
    // the subscription.
    deploy_service(
        &test,
        "wi4-docker-events",
        ALPINE_IMAGE,
        &DeployOpts {
            cmd: vec!["sleep".to_owned(), "3600".to_owned()],
            ..DeployOpts::default()
        },
    )
    .await?;

    let observed = stream
        .read_until(test.ctx(), CONTAINER_REGISTER_WAIT, docker_event)
        .await
        .map_err(|error| {
            test.fatal(format!("expected a docker.event on the WS stream: {error}"))
        })?;
    if observed.agent_id != agent_id {
        return Err(test.fatal(format!(
            "event agentId {:?}, want the observing agent {agent_id}",
            observed.agent_id
        )));
    }
    if observed.action.is_empty() {
        return Err(test.fatal(format!("event carries no daemon action: {observed:?}")));
    }
    if observed.actor_id.is_empty() {
        return Err(test.fatal(format!("event carries no actor id: {observed:?}")));
    }
    stream.close().await;
    Ok(())
}

/// Go's `startHealthCheckedContainer`: a container whose only job is to be probed, removed when
/// the test ends.
async fn start_health_checked_container(test: &TestHandle) -> Result<String, Fatal> {
    pull_image(test, swarm(), ALPINE_IMAGE).await?;
    let interval = i64::try_from(HEALTHCHECK_INTERVAL.as_nanos()).unwrap_or(i64::MAX);
    create_container(
        test,
        swarm(),
        &ENV_IDS.resource_name(&cluster().spec.env_id, "wi4-exec-events"),
        ContainerCreateBody {
            image: Some(ALPINE_IMAGE.to_owned()),
            cmd: Some(vec!["sleep".to_owned(), "3600".to_owned()]),
            healthcheck: Some(HealthConfig {
                test: Some(vec!["CMD-SHELL".to_owned(), "true".to_owned()]),
                interval: Some(interval),
                timeout: Some(interval),
                retries: Some(1),
                ..HealthConfig::default()
            }),
            ..ContainerCreateBody::default()
        },
        true,
    )
    .await
}

/// Fails `test` when `event` is an exec action: none may reach the stream, from any actor.
fn refuse_exec(test: &TestHandle, event: &DockerEvent) -> Result<(), Fatal> {
    if event.action.contains("exec_") {
        return Err(test.fatal(format!(
            "an exec action reached the browser stream: {event:?}"
        )));
    }
    Ok(())
}

/// Go: `TestStream_ExecEventsAreNotForwarded`. Success is a positive event on the same live
/// socket after the negative window (the container's `die`), never a read that ended: a closed
/// or failed stream fails the test. Go stops the container from a timer while it keeps reading;
/// here the window is one bounded read, then the stop, then the read for the `die`, which sees
/// the same frames in the same order.
pub async fn exec_events_are_not_forwarded(test: TestHandle) -> TestResult {
    let (api, _) = controller_with_nodes(&test).await?;
    let mut stream = Stream::events(test.ctx(), &api).await.or_fatal(&test)?;
    let container_id = start_health_checked_container(&test).await?;

    // Phase one: until the daemon's own health verdict for this container arrives.
    let mut exec_seen = None;
    stream
        .read_until(test.ctx(), CONTAINER_REGISTER_WAIT, |frame| {
            let event = docker_event(frame)?;
            if event.action.contains("exec_") {
                exec_seen = Some(event);
                return Some(());
            }
            (event.actor_id == container_id && event.action == "health_status: healthy")
                .then_some(())
        })
        .await
        .map_err(|error| test.fatal(format!("read WS event stream: {error}")))?;
    if let Some(event) = &exec_seen {
        refuse_exec(&test, event)?;
    }

    // Phase two: the negative window, ended by its timeout, never by a closed stream.
    let window_start = jiff::Timestamp::now();
    let quiet = stream
        .read_until(test.ctx(), EXEC_NEGATIVE_WINDOW, |frame| {
            docker_event(frame).filter(|event| event.action.contains("exec_"))
        })
        .await;
    match quiet {
        Ok(event) => refuse_exec(&test, &event)?,
        Err(error) if error.starts_with(NOTHING_PICKED) => {}
        Err(error) => return Err(test.fatal(format!("read WS event stream: {error}"))),
    }

    op(
        test.ctx(),
        swarm().stop_container(
            &container_id,
            Some(StopContainerOptions {
                t: Some(1),
                ..StopContainerOptions::default()
            }),
        ),
    )
    .await
    .map_err(|error| test.fatal(format!("stop the health-checked container: {error}")))?;
    let mut exec_seen = None;
    stream
        .read_until(test.ctx(), Duration::from_mins(1), |frame| {
            let event = docker_event(frame)?;
            if event.action.contains("exec_") {
                exec_seen = Some(event);
                return Some(());
            }
            (event.actor_id == container_id && event.action == "die").then_some(())
        })
        .await
        .map_err(|error| test.fatal(format!("read WS event stream: {error}")))?;
    if let Some(event) = &exec_seen {
        refuse_exec(&test, event)?;
    }

    // The guard against a vacuous pass: the daemon really was probing, and so emitting exec
    // events, while the stream carried none.
    let inspected = op(test.ctx(), swarm().inspect_container(&container_id, None))
        .await
        .map_err(|error| test.fatal(format!("inspect the health-checked container: {error}")))?;
    let log = inspected
        .state
        .and_then(|state| state.health)
        .and_then(|health| health.log)
        .ok_or_else(|| test.fatal("the container must have a health state"))?;
    if log.len() < MIN_PROBES_IN_WINDOW {
        return Err(test.fatal(format!(
            "the daemon must have run health probes during the window: {} results",
            log.len()
        )));
    }
    let last_start = log
        .last()
        .and_then(|probe| probe.start.clone())
        .unwrap_or_default();
    let started: jiff::Timestamp = last_start
        .parse()
        .map_err(|error| test.fatal(format!("parse probe start {last_start:?}: {error}")))?;
    if started <= window_start {
        return Err(test.fatal(format!(
            "the newest health probe ({started}) must fall inside the negative window that \
             started at {window_start}"
        )));
    }
    stream.close().await;
    Ok(())
}

/// Go: `TestStream_ContainerStartedAtAgentStartIsCollected`. The container is created once the
/// launch has seen the agent online, which is where Go's `launchAgent` returns too; the start
/// still races the collector's first snapshot.
pub async fn container_started_at_agent_start_is_collected(test: TestHandle) -> TestResult {
    let api = start_controller(&test, &ControllerOpts::default()).await?;
    pull_image(&test, swarm(), ALPINE_IMAGE).await?;
    start_agent(&test, &api, &cluster().manager).await?;

    let container_id = create_container(
        &test,
        swarm(),
        &ENV_IDS.resource_name(&cluster().spec.env_id, "collector-order"),
        ContainerCreateBody {
            image: Some(ALPINE_IMAGE.to_owned()),
            cmd: Some(vec!["sleep".to_owned(), "3600".to_owned()]),
            ..ContainerCreateBody::default()
        },
        true,
    )
    .await?;
    // A minute: far inside the five-minute resync that used to be the only way a container
    // started in the gap was ever collected.
    wait_controller_has_container(&test, &api, &container_id).await
}
