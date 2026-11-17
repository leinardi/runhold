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

//! The agent's health as the controller sees it (`test/integration/agent_health_test.go`).
//!
//! Go wires an in-process agent by hand; here the binary under test runs. The Docker-unavailable
//! agent enrolls itself, under this host's name since its Docker never answers, and its first
//! hello carries the error its own probe recorded, as Go's test arranges by hand. The ping-pong
//! agent advertises its own protocol version, which is what Go's `launchAgentAtProtocol` passes.

use std::time::Duration;

use serde::Deserialize;
use testenv::api::{Agent, AgentStatus, Api};
use tokio::time::Instant;

use crate::processes::{
    AgentOpts, AgentTarget, ControllerOpts, INVENTORY_WAIT, UNAVAILABLE_DOCKER_HOST, eventually,
    start_agent, start_agent_on, start_controller,
};
use crate::testing::{Fatal, OrFatal as _, TestHandle, TestResult, cluster};
use testenv::launcher::Ping;

/// Go's `degradedWait`.
const DEGRADED_WAIT: Duration = Duration::from_secs(10);

/// One row of `GET /api/problems`.
#[derive(Debug, Deserialize)]
#[serde(rename_all = "camelCase")]
struct Problem {
    kind: String,
    target_type: String,
    target_id: String,
    detail: String,
    #[serde(default)]
    node_id: Option<String>,
}

#[derive(Debug, Deserialize)]
struct Problems {
    items: Vec<Problem>,
}

#[derive(Debug, Deserialize)]
struct Total {
    total: i64,
}

/// The agent listed under `hostname`.
async fn agent_on(test: &TestHandle, api: &Api, hostname: &str) -> Result<Agent, Fatal> {
    let agents = api.agents(test.ctx()).await.or_fatal(test)?;
    agents
        .into_iter()
        .find(|agent| agent.hostname == hostname)
        .ok_or_else(|| test.fatal(format!("no agent listed under {hostname}")))
}

/// Go: `TestAgent_DockerUnavailableAtStartup`.
pub async fn docker_unavailable_at_startup(test: TestHandle) -> TestResult {
    let api = start_controller(&test, &ControllerOpts::default()).await?;
    let target = AgentTarget::docker_unavailable();
    // The launch is ready once the controller lists the agent degraded, within Go's bound.
    start_agent_on(
        &test,
        &api,
        &target,
        &AgentOpts {
            ready_status: AgentStatus::Degraded,
            ready_timeout: DEGRADED_WAIT,
            ..AgentOpts::default()
        },
    )
    .await?;
    let agent_id = agent_on(&test, &api, &target.hostname).await?.agent_id;

    let mut found = None;
    eventually(
        &test,
        DEGRADED_WAIT,
        "an agent_degraded problem for the agent",
        async || {
            let problems: Problems = api.get_json(test.ctx(), "/api/problems").await?;
            found = problems
                .items
                .into_iter()
                .find(|item| item.kind == "agent_degraded" && item.target_id == agent_id);
            found
                .as_ref()
                .map(|_| ())
                .ok_or_else(|| "not yet".to_owned())
        },
    )
    .await?;
    let problem = found.ok_or_else(|| test.fatal("the problem vanished after it was found"))?;
    if problem.target_type != "agent" {
        test.error(format!("targetType {:?}, want agent", problem.target_type));
    }
    // The hello's error comes from the agent's own probe, so it names the unreachable daemon.
    let want = format!("Cannot connect to the Docker daemon at {UNAVAILABLE_DOCKER_HOST}");
    if !problem.detail.contains(&want) {
        test.error(format!(
            "detail {:?} does not contain {want:?}",
            problem.detail
        ));
    }
    if problem.node_id.as_deref().is_some_and(|id| !id.is_empty()) {
        test.error(format!(
            "a cold-start degraded agent has no node binding, got nodeId {:?}",
            problem.node_id
        ));
    }

    let containers: Total = api
        .get_json(test.ctx(), "/api/containers")
        .await
        .or_fatal(&test)?;
    if containers.total != 0 {
        test.error(format!(
            "a degraded agent sent {} containers, want none",
            containers.total
        ));
    }
    Ok(())
}

/// Go: `TestAgent_PingPongKeepsSessionOnline`.
pub async fn ping_pong_keeps_session_online(test: TestHandle) -> TestResult {
    // Go sets 2s on the in-process server; the config loader a binary goes through refuses an
    // interval under 5s (`minAgentPingInterval`), so the probe runs at that floor.
    const PING_INTERVAL: Duration = Duration::from_secs(5);
    const PING_TIMEOUT: Duration = Duration::from_secs(1);
    // Five probe cycles, as in Go, well past the two it takes to close a session.
    const OBSERVE_FOR: Duration = Duration::from_secs(25);
    const SAMPLE_EVERY: Duration = Duration::from_millis(200);

    let api = start_controller(
        &test,
        &ControllerOpts {
            debug_endpoints: true,
            ping: Some(Ping {
                interval: PING_INTERVAL,
                timeout: PING_TIMEOUT,
            }),
            ..ControllerOpts::default()
        },
    )
    .await?;
    let manager = &cluster().manager;
    start_agent(&test, &api, manager).await?;
    let agent_id = agent_on(&test, &api, &manager.hostname).await?.agent_id;

    let status = async || -> Result<Option<AgentStatus>, String> {
        Ok(api
            .agents(test.ctx())
            .await?
            .into_iter()
            .find(|agent| agent.agent_id == agent_id)
            .map(|agent| agent.status))
    };
    eventually(
        &test,
        INVENTORY_WAIT,
        "the agent online",
        async || match status().await? {
            Some(AgentStatus::Online) => Ok(()),
            other => Err(format!("status {other:?}")),
        },
    )
    .await?;

    // Sampled throughout, not only at the end: a closed and redialed session is offline for about
    // a backoff second before it comes back.
    let deadline = Instant::now() + OBSERVE_FOR;
    while Instant::now() < deadline {
        let seen = status().await.or_fatal(&test)?;
        if seen != Some(AgentStatus::Online) {
            return Err(test.fatal(format!(
                "the agent left online during the probe window ({seen:?}), so its session was \
                 closed and redialed"
            )));
        }
        tokio::time::sleep(SAMPLE_EVERY).await;
    }
    Ok(())
}
