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

//! The inventory and the audit log, read through the API (`test/integration/inventory_test.go`).
//!
//! Go's `TestInventory_ContainerState` and `TestInventory_MovedTagKeepsDeclaredReference` read
//! the inventory through the agent's own Docker client (`dockerclient.ListContainers`), which a
//! black-box test cannot reach. Here they reach the same state through the API: the agent under
//! test runs on the manager and the containers are read back from `GET /api/containers`
//! (docs/rust-port.md, finding 44).

use std::collections::HashMap;
use std::time::Duration;

use bollard::models::{
    ContainerCreateBody, HealthConfig, HostConfig, RestartPolicy, RestartPolicyNameEnum,
};
use bollard::query_parameters::{
    CreateContainerOptions, CreateImageOptions, RemoveContainerOptions, RemoveImageOptions,
    StartContainerOptions, TagImageOptions,
};
use futures_util::StreamExt as _;
use reqwest::Method;
use serde::Deserialize;
use serde_json::Value;
use testenv::api::{Api, Container, List};
use testenv::config::ENV_IDS;

use crate::processes::{ControllerOpts, INVENTORY_WAIT, eventually, start_agent, start_controller};
use crate::swarm::{NGINX_IMAGE, op, teardown_ctx};
use crate::testing::{Fatal, OrFatal as _, TestHandle, TestResult, cluster, swarm};

/// Go's `composeAppImage`.
const ALPINE_IMAGE: &str = "alpine:3.21";
/// Go's `stateWait`.
const STATE_WAIT: Duration = Duration::from_secs(60);
/// A Docker healthcheck interval and timeout of one second, in nanoseconds.
const ONE_SECOND_NANOS: i64 = 1_000_000_000;

#[derive(Debug, Deserialize)]
#[serde(rename_all = "camelCase")]
struct AuditEvent {
    operation_id: String,
    actor: Option<String>,
}

#[derive(Debug, Deserialize)]
struct AuditMeta {
    total: i64,
}

#[derive(Debug, Deserialize)]
struct AuditList {
    events: Vec<AuditEvent>,
    meta: AuditMeta,
}

/// A controller with the debug endpoints and the agent under test on the manager.
async fn controller_with_manager_agent(test: &TestHandle) -> Result<Api, Fatal> {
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

/// Go: `TestInventory_NodesAndAudit`. The agent enrolls itself with the bootstrap token rather
/// than with credentials the test enrolled for it, and the launch waits until it is listed.
pub async fn nodes_and_audit(test: TestHandle) -> TestResult {
    let api = controller_with_manager_agent(&test).await?;

    test.run("nodes_populated", async |sub| {
        eventually(
            &sub,
            INVENTORY_WAIT,
            "nodes inventory populated",
            async || {
                let nodes: Vec<Value> = api.get_json(sub.ctx(), "/api/nodes").await?;
                if nodes.is_empty() {
                    return Err("no nodes yet".to_owned());
                }
                Ok(())
            },
        )
        .await
    })
    .await;

    test.run("audit_list_after_debug_event", async |sub| {
        debug_audit(&sub, &api).await?;
        let list: AuditList = api.get_json(sub.ctx(), "/api/audit").await.or_fatal(&sub)?;
        if list.meta.total <= 0 {
            sub.error(format!("audit total {}, want positive", list.meta.total));
        }
        Ok(())
    })
    .await;

    test.run("audit_get_by_operation_id", async |sub| {
        debug_audit(&sub, &api).await?;
        let list: AuditList = api.get_json(sub.ctx(), "/api/audit").await.or_fatal(&sub)?;
        let Some(first) = list.events.first() else {
            return Err(sub.fatal("the audit list is empty"));
        };
        let path = format!("/api/audit/{}", first.operation_id);
        let status = api.get_status(sub.ctx(), &path).await.or_fatal(&sub)?;
        if status != 200 {
            sub.error(format!("GET {path}: {status}, want 200"));
        }
        Ok(())
    })
    .await;

    test.run("audit_not_found_returns_404", async |sub| {
        let status = api
            .get_status(sub.ctx(), "/api/audit/nonexistent-op-id")
            .await
            .or_fatal(&sub)?;
        if status != 404 {
            sub.error(format!(
                "GET /api/audit/nonexistent-op-id: {status}, want 404"
            ));
        }
        Ok(())
    })
    .await;

    test.run("audit_filter_by_actor", async |sub| {
        let list: AuditList = api
            .get_json(sub.ctx(), "/api/audit?actor=debug")
            .await
            .or_fatal(&sub)?;
        // The debug endpoint writes actor="debug"; the filter keeps only those.
        for event in &list.events {
            if event.actor.as_deref() != Some("debug") {
                sub.error(format!(
                    "event {} has actor {:?}",
                    event.operation_id, event.actor
                ));
            }
        }
        Ok(())
    })
    .await;
    Ok(())
}

/// `POST /api/_debug/audit`, which must answer 201.
async fn debug_audit(test: &TestHandle, api: &Api) -> Result<(), Fatal> {
    let (status, body) = api
        .call(test.ctx(), Method::POST, "/api/_debug/audit", None)
        .await
        .or_fatal(test)?;
    if status != 201 {
        return Err(test.fatal(format!("debug audit write: {status}, want 201: {body}")));
    }
    Ok(())
}

/// Go: `TestInventory_Read`.
pub async fn read(test: TestHandle) -> TestResult {
    let api = start_controller(
        &test,
        &ControllerOpts {
            debug_endpoints: true,
            ..ControllerOpts::default()
        },
    )
    .await?;
    for path in [
        "/api/nodes",
        "/api/services",
        "/api/tasks",
        "/api/containers",
        "/api/networks",
        "/api/volumes",
        "/api/configs",
        "/api/secrets",
    ] {
        test.run(&format!("GET_{path}_returns_200"), async |sub| {
            let status = api.get_status(sub.ctx(), path).await.or_fatal(&sub)?;
            if status != 200 {
                sub.error(format!("GET {path}: {status}, want 200"));
            }
            Ok(())
        })
        .await;
    }
    Ok(())
}

/// Go's `pullTestImage`: `reference` on the manager, pulled only when it is missing.
async fn pull_image(test: &TestHandle, reference: &str) -> Result<(), Fatal> {
    match op(test.ctx(), swarm().inspect_image(reference)).await {
        Ok(_) => return Ok(()),
        Err(error) if !error.is_not_found() => {
            return Err(test.fatal(format!("inspect image {reference}: {error}")));
        }
        Err(_) => {}
    }
    let pull = async {
        let mut progress = swarm().create_image(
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
        Ok::<(), bollard::errors::Error>(())
    };
    test.ctx()
        .with_timeout(Duration::from_mins(5))
        .run(pull)
        .await
        .map_err(|ended| test.fatal(format!("pull image {reference}: {ended}")))?
        .map_err(|error| test.fatal(format!("pull image {reference}: {error}")))
}

/// Creates the container `name` on the manager, removed when the test ends, and starts it unless
/// `start` is false.
async fn create_container(
    test: &TestHandle,
    name: &str,
    body: ContainerCreateBody,
    start: bool,
) -> Result<String, Fatal> {
    // Boxed: bollard's create future is large enough to trip clippy::large_futures in every
    // caller.
    let created = Box::pin(op(
        test.ctx(),
        swarm().create_container(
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
    let cleanup_id = id.clone();
    test.cleanup(move || async move {
        let _ = op(
            &teardown_ctx(),
            swarm().remove_container(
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
            swarm().start_container(&id, None::<StartContainerOptions>),
        )
        .await
        .map_err(|error| test.fatal(format!("start container {name}: {error}")))?;
    }
    Ok(id)
}

/// The containers `GET /api/containers` lists, by ID.
async fn containers(api: &Api, test: &TestHandle) -> Result<HashMap<String, Container>, String> {
    let list: List<Container> = api
        .get_json(test.ctx(), "/api/containers?limit=500")
        .await?;
    Ok(list
        .items
        .into_iter()
        .map(|container| (container.container_id.clone(), container))
        .collect())
}

/// Go: `TestInventory_ContainerState`, through the API (finding 44).
pub async fn container_state(test: TestHandle) -> TestResult {
    let api = controller_with_manager_agent(&test).await?;
    pull_image(&test, NGINX_IMAGE).await?;

    let healthy = create_container(
        &test,
        "state-healthy",
        ContainerCreateBody {
            image: Some(NGINX_IMAGE.to_owned()),
            cmd: Some(vec!["sleep".to_owned(), "600".to_owned()]),
            healthcheck: Some(HealthConfig {
                test: Some(vec!["CMD-SHELL".to_owned(), "exit 0".to_owned()]),
                interval: Some(ONE_SECOND_NANOS),
                timeout: Some(ONE_SECOND_NANOS),
                retries: Some(1),
                ..HealthConfig::default()
            }),
            ..ContainerCreateBody::default()
        },
        true,
    )
    .await?;
    let restarting = create_container(
        &test,
        "state-restarting",
        ContainerCreateBody {
            image: Some(NGINX_IMAGE.to_owned()),
            cmd: Some(vec!["sh".to_owned(), "-c".to_owned(), "exit 1".to_owned()]),
            host_config: Some(HostConfig {
                restart_policy: Some(RestartPolicy {
                    name: Some(RestartPolicyNameEnum::ALWAYS),
                    ..RestartPolicy::default()
                }),
                ..HostConfig::default()
            }),
            ..ContainerCreateBody::default()
        },
        true,
    )
    .await?;

    // One poll for both: the health verdict and the first restart are independent events.
    eventually(
        &test,
        STATE_WAIT,
        "inventory reports health and restart count",
        async || {
            let listed = containers(&api, &test).await?;
            let health = listed
                .get(&healthy)
                .ok_or("the healthchecked container is not in the inventory")?;
            let restarts = listed
                .get(&restarting)
                .ok_or("the restarting container is not in the inventory")?;
            if health.health_status.as_deref() == Some("healthy") && restarts.restart_count > 0 {
                return Ok(());
            }
            Err(format!(
                "health={:?} restartCount={}",
                health.health_status, restarts.restart_count
            ))
        },
    )
    .await
}

/// Tags `source` as `target` on the manager.
async fn tag(test: &TestHandle, source: &str, target: &str) -> Result<(), Fatal> {
    let (repo, tag) = target.rsplit_once(':').unwrap_or((target, "latest"));
    op(
        test.ctx(),
        swarm().tag_image(
            source,
            Some(TagImageOptions {
                repo: Some(repo.to_owned()),
                tag: Some(tag.to_owned()),
            }),
        ),
    )
    .await
    .map_err(|error| test.fatal(format!("tag {source} as {target}: {error}")))
}

/// Go: `TestInventory_MovedTagKeepsDeclaredReference`, through the API (finding 44): once the
/// container is listed, its reference is still the moved tag it was created from, not the image
/// ID the engine's summary reports.
pub async fn moved_tag_keeps_declared_reference(test: TestHandle) -> TestResult {
    // The agent starts after the retag: one started before it could record the container while
    // the tag still named its image, and the check below would then test no moved tag at all.
    let api = start_controller(
        &test,
        &ControllerOpts {
            debug_endpoints: true,
            ..ControllerOpts::default()
        },
    )
    .await?;
    pull_image(&test, NGINX_IMAGE).await?;
    pull_image(&test, ALPINE_IMAGE).await?;

    let name = ENV_IDS.resource_name(&cluster().spec.env_id, "moved-tag");
    let moving = format!("{name}:latest");
    tag(&test, NGINX_IMAGE, &moving).await?;
    {
        let moving = moving.clone();
        test.cleanup(move || async move {
            let _ = op(
                &teardown_ctx(),
                swarm().remove_image(&moving, None::<RemoveImageOptions>, None),
            )
            .await;
        });
    }
    let id = create_container(
        &test,
        &name,
        ContainerCreateBody {
            image: Some(moving.clone()),
            cmd: Some(vec!["sleep".to_owned(), "600".to_owned()]),
            ..ContainerCreateBody::default()
        },
        false,
    )
    .await?;
    // The tag now names another image, so the container's own image is reachable only by its ID.
    tag(&test, ALPINE_IMAGE, &moving).await?;
    start_agent(&test, &api, &cluster().manager).await?;

    let mut found = None;
    eventually(
        &test,
        INVENTORY_WAIT,
        "the container is listed",
        async || {
            let listed = containers(&api, &test).await?;
            found = listed.get(&id).cloned();
            found
                .as_ref()
                .map(|_| ())
                .ok_or_else(|| format!("container {id} not listed"))
        },
    )
    .await?;
    let Some(moved) = found else {
        return Err(test.fatal("the container is not listed"));
    };
    if moved.image_ref != moving {
        test.error(format!(
            "imageRef {:?}, want the declared reference {moving:?}",
            moved.image_ref
        ));
    }
    if moved.image_id.as_deref() == Some(moved.image_ref.as_str()) {
        test.error(format!("imageId equals imageRef: {:?}", moved.image_ref));
    }
    Ok(())
}
