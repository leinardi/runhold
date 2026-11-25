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

//! On-demand CPU and memory readings through the API (`test/integration/stats_test.go`).

use serde::Deserialize;
use testenv::api::List;
use testenv_core::bollard::models::ContainerCreateBody;

use crate::actions::controller_with_manager_agent;
use crate::docker::{ALPINE_IMAGE, CONTAINER_REGISTER_WAIT, create_container, pull_image};
use crate::inspect::{audit_total, wait_running_container};
use crate::nocgroup::{self, StartError};
use crate::processes::{
    AgentOpts, AgentTarget, ControllerOpts, eventually, start_agent_on, start_controller,
};
use crate::swarm::{DeployOpts, deploy_service};
use crate::testing::{OrFatal as _, TestHandle, TestResult, cluster, swarm};

/// Go's `envRequireNoCgroup`: makes the cgroup-driver-none fixture mandatory, so a host that
/// cannot run it fails instead of skipping.
const ENV_REQUIRE_NOCGROUP: &str = "RUNHOLD_TEST_REQUIRE_NOCGROUP";

/// Go's `containerStatsBody`.
#[derive(Debug, Deserialize)]
#[serde(rename_all = "camelCase")]
struct ContainerStats {
    container_id: String,
    cpu_percent: Option<f64>,
    memory_bytes: Option<u64>,
    sampled_at: Option<String>,
    error: Option<String>,
    accounting_warning: Option<String>,
}

#[derive(Debug, Deserialize)]
#[serde(rename_all = "camelCase")]
struct ServiceStats {
    service_id: String,
    memory_bytes: Option<u64>,
    containers: i64,
    sampled: i64,
    unconfirmed: i64,
}

/// Go: `TestStats_OnDemand`. A running replica's reading, and its service's aggregate, are read
/// live from the agent, and sampling writes no audit event.
pub async fn on_demand(test: TestHandle) -> TestResult {
    let api = controller_with_manager_agent(&test).await?;
    pull_image(&test, swarm(), ALPINE_IMAGE).await?;
    let service_id = deploy_service(
        &test,
        "wi6-stats",
        ALPINE_IMAGE,
        &DeployOpts {
            cmd: vec!["sleep".to_owned(), "3600".to_owned()],
            ..DeployOpts::default()
        },
    )
    .await?;
    // The container has to be running before it can report CPU: a task still being scheduled has
    // no cgroup to read.
    let container_id = wait_running_container(&test, &api, &service_id).await?;

    let audit_before = audit_total(&test, &api).await?;

    let stats: ContainerStats = api
        .get_json(test.ctx(), &format!("/api/containers/{container_id}/stats"))
        .await
        .or_fatal(&test)?;
    if stats
        .error
        .as_deref()
        .is_some_and(|error| !error.is_empty())
    {
        return Err(test.fatal(format!("the container sample reports an error: {stats:?}")));
    }
    // The figures are only this container's own when the engine confirmed it: a daemon without
    // per-container cgroups would report the whole engine and still pass every check below.
    if stats
        .accounting_warning
        .as_deref()
        .is_some_and(|warning| !warning.is_empty())
    {
        return Err(test.fatal(format!(
            "node {} must confirm per-container cgroup accounting for this test to measure \
             anything: {stats:?}",
            cluster().manager.name
        )));
    }
    if stats.container_id != container_id {
        test.error(format!(
            "containerId {}, want {container_id}",
            stats.container_id
        ));
    }
    if stats.cpu_percent.is_none() {
        test.error("a running container must report a CPU reading");
    }
    if stats.memory_bytes.is_none_or(|bytes| bytes == 0) {
        test.error(format!(
            "memoryBytes {:?}: a running container uses some memory",
            stats.memory_bytes
        ));
    }
    if stats.sampled_at.as_deref().is_none_or(str::is_empty) {
        test.error("the sample must be timestamped");
    }

    let aggregate: ServiceStats = api
        .get_json(test.ctx(), &format!("/api/services/{service_id}/stats"))
        .await
        .or_fatal(&test)?;
    if aggregate.service_id != service_id
        || aggregate.containers != 1
        || aggregate.sampled != 1
        || aggregate.unconfirmed != 0
        || aggregate.memory_bytes.is_none_or(|bytes| bytes == 0)
    {
        test.error(format!(
            "service stats {aggregate:?}: want {service_id}, its one replica counted, sampled \
             and confirmed, and its memory"
        ));
    }

    let audit_after = audit_total(&test, &api).await?;
    if audit_after != audit_before {
        test.error(format!(
            "audit events {audit_before} before sampling, {audit_after} after: stats sampling is \
             a read and must not write audit events"
        ));
    }
    Ok(())
}
/// A container as `GET /api/containers` lists it, by ID and status.
#[derive(Debug, Deserialize)]
#[serde(rename_all = "camelCase")]
struct Listed {
    container_id: String,
    status: String,
}

/// Go: `TestStats_NoCgroupAccounting`. An engine that reports `CgroupDriver: none`, through a
/// real agent: the reading keeps its figures and carries the cause, so the console can say they
/// may cover the whole engine (edge-cases.md §15.17). The engine is a dedicated fixture rather
/// than a cluster node, because the agents sample the `DinD` nodes' inner daemons, which have
/// cgroups whatever the outer daemon is.
///
/// The aggregate side (an unconfirmed replica counted in `unconfirmed`) is the handler tests':
/// `services/{id}/stats` is Swarm-only, and this engine is a standalone one.
pub async fn no_cgroup_accounting(test: TestHandle) -> TestResult {
    let engine = match nocgroup::start(&test).await {
        Ok(engine) => engine,
        Err(StartError::Unavailable(reason)) => {
            if std::env::var(ENV_REQUIRE_NOCGROUP).as_deref() == Ok("1") {
                return Err(test.fatal(format!(
                    "{ENV_REQUIRE_NOCGROUP}=1 and the fixture cannot run here: {reason}"
                )));
            }
            return Err(test.skip(format!("cgroup-driver-none engine unavailable: {reason}")));
        }
        Err(StartError::Failed(error)) => {
            return Err(test.fatal(format!("start the cgroup-driver-none engine: {error}")));
        }
    };
    pull_image(&test, &engine.docker, ALPINE_IMAGE).await?;
    let container_id = create_container(
        &test,
        &engine.docker,
        "runhold-nocgroup-stats",
        ContainerCreateBody {
            image: Some(ALPINE_IMAGE.to_owned()),
            cmd: Some(vec!["sleep".to_owned(), "3600".to_owned()]),
            ..ContainerCreateBody::default()
        },
        true,
    )
    .await?;

    let api = start_controller(
        &test,
        &ControllerOpts {
            debug_endpoints: true,
            ..ControllerOpts::default()
        },
    )
    .await?;
    start_agent_on(
        &test,
        &api,
        &AgentTarget {
            docker_host: engine.docker_host.clone(),
            hostname: engine.hostname.clone(),
        },
        &AgentOpts::default(),
    )
    .await?;
    eventually(
        &test,
        CONTAINER_REGISTER_WAIT,
        &format!("container {container_id} running in /api/containers"),
        async || {
            let list: List<Listed> = api
                .get_json(test.ctx(), "/api/containers?limit=500")
                .await?;
            if list
                .items
                .iter()
                .any(|item| item.container_id == container_id && item.status == "running")
            {
                Ok(())
            } else {
                Err(format!(
                    "{} containers listed, not it running",
                    list.items.len()
                ))
            }
        },
    )
    .await?;

    let stats: ContainerStats = api
        .get_json(test.ctx(), &format!("/api/containers/{container_id}/stats"))
        .await
        .or_fatal(&test)?;
    if stats
        .error
        .as_deref()
        .is_some_and(|error| !error.is_empty())
    {
        test.error(format!("the sample itself must succeed: {stats:?}"));
    }
    if stats.cpu_percent.is_none() {
        test.error("an unconfirmed reading keeps its CPU figure");
    }
    if stats.memory_bytes.is_none() {
        test.error("an unconfirmed reading keeps its memory figure");
    }
    if stats.accounting_warning.as_deref() != Some("cgroup_driver_none") {
        test.error(format!(
            "accountingWarning {:?}, want cgroup_driver_none: the reading must say why its \
             figures may cover the whole engine",
            stats.accounting_warning
        ));
    }
    Ok(())
}
