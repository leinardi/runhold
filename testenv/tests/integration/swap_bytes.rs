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

//! A service's swap settings across a restart and a digest refresh
//! (`test/integration/swap_bytes_test.go`). The engine API is spoken raw, at a pinned version, as
//! Go's `engineRequest` does: bollard negotiates its own version and its models are the
//! question, not the answer.
//!
//! Go skips the test on an engine older than API 1.52; the harness's `docker:27.5-dind` speaks
//! 1.47, so it skips there, and the skip is kept.

use std::collections::HashMap;

use reqwest::Method;
use serde::Deserialize;
use serde::de::DeserializeOwned;
use serde_json::{Value, json};
use testenv::api::{Api, error_chain};
use testenv::config::ENV_IDS;
use testenv::registry::Registry;

use crate::processes::{ControllerOpts, INVENTORY_WAIT, eventually, start_agent, start_controller};
use crate::swarm::{op, teardown_ctx};
use crate::testing::{Fatal, OrFatal as _, TestHandle, TestResult, cluster, swarm};

/// Go's `swapAPIVersion`: the first engine API that carries a service's swap settings. A daemon
/// clears both on an update sent at an older version.
const SWAP_API_VERSION: &str = "v1.52";
/// Go's `swapMemoryLimit`.
const SWAP_MEMORY_LIMIT: i64 = 64 << 20;
/// Go's `swapBytes`.
const SWAP_BYTES: i64 = 128 << 20;
/// Go's `swapSwappiness`.
const SWAP_SWAPPINESS: i64 = 10;

/// Go's `engineRequest`: `method path` on the manager's engine, the status and, below 300, the
/// body decoded as `T`.
async fn engine_request<T: DeserializeOwned>(
    test: &TestHandle,
    method: Method,
    path: &str,
    body: Option<&Value>,
) -> Result<(u16, Option<T>), Fatal> {
    let base = format!(
        "http://{}",
        cluster().manager.docker_host.trim_start_matches("tcp://")
    );
    let client = reqwest::Client::builder()
        .no_proxy()
        .build()
        .map_err(|error| test.fatal(format!("engine client: {}", error_chain(&error))))?;
    let mut request = client
        .request(method.clone(), format!("{base}{path}"))
        .header("Content-Type", "application/json");
    if let Some(body) = body {
        request = request.body(body.to_string());
    }
    let what = format!("{method} {path}");
    let response = test
        .ctx()
        .run(request.send())
        .await
        .map_err(|ended| test.fatal(format!("{what}: {ended}")))?
        .map_err(|error| test.fatal(format!("{what}: {}", error_chain(&error))))?;
    let status = response.status().as_u16();
    let answer = test
        .ctx()
        .run(response.text())
        .await
        .map_err(|ended| test.fatal(format!("{what}: {ended}")))?
        .map_err(|error| test.fatal(format!("{what}: read body: {}", error_chain(&error))))?;
    if status >= 300 {
        return Ok((status, None));
    }
    let decoded = serde_json::from_str(&answer)
        .map_err(|error| test.fatal(format!("decode {what} {answer:?}: {error}")))?;
    Ok((status, Some(decoded)))
}

/// Go's `apiVersionAtLeast`: two `major.minor` engine API versions, a part that does not parse
/// read as 0.
fn api_version_at_least(have: &str, want: &str) -> bool {
    let split = |version: &str| {
        let (major, minor) = version.split_once('.').unwrap_or((version, ""));
        (
            major.parse::<i64>().unwrap_or(0),
            minor.parse::<i64>().unwrap_or(0),
        )
    };
    split(have) >= split(want)
}

/// Go's `engineAPIAtLeast`: the manager's engine speaks `version` or newer.
async fn engine_api_at_least(test: &TestHandle, version: &str) -> Result<bool, Fatal> {
    #[derive(Deserialize)]
    struct Version {
        #[serde(rename = "ApiVersion")]
        api_version: String,
    }
    let (status, engine) = engine_request::<Version>(test, Method::GET, "/version", None).await?;
    let engine = engine.ok_or_else(|| test.fatal(format!("engine version: {status}")))?;
    Ok(api_version_at_least(
        &engine.api_version,
        version.trim_start_matches('v'),
    ))
}

/// Go's `createSwapService`: the service, created at [`SWAP_API_VERSION`], the first version
/// that stores its swap settings.
async fn create_swap_service(test: &TestHandle, image: &str) -> Result<String, Fatal> {
    let env_id = &cluster().spec.env_id;
    let spec = json!({
        "Name": ENV_IDS.resource_name(env_id, "swap-svc"),
        "Labels": {ENV_IDS.label: env_id},
        "TaskTemplate": {
            "ContainerSpec": {"Image": image},
            "Resources": {
                "Limits": {"MemoryBytes": SWAP_MEMORY_LIMIT},
                "SwapBytes": SWAP_BYTES,
                "MemorySwappiness": SWAP_SWAPPINESS,
            },
        },
        "Mode": {"Replicated": {"Replicas": 1}},
    });
    let (status, created) = engine_request::<HashMap<String, Value>>(
        test,
        Method::POST,
        &format!("/{SWAP_API_VERSION}/services/create"),
        Some(&spec),
    )
    .await?;
    if status != 201 {
        return Err(test.fatal(format!("create the service: {status}")));
    }
    let id = created
        .and_then(|created| created.get("ID").and_then(Value::as_str).map(str::to_owned))
        .filter(|id| !id.is_empty())
        .ok_or_else(|| test.fatal("the created service has no ID"))?;
    // Go's removeServiceAtCleanup.
    let cleanup_t = test.clone();
    let cleanup_id = id.clone();
    test.cleanup(move || async move {
        if let Err(error) = op(&teardown_ctx(), swarm().delete_service(&cleanup_id)).await
            && !error.is_not_found()
        {
            cleanup_t.log(format!("cleanup: remove service {cleanup_id}: {error}"));
        }
    });
    Ok(id)
}

/// Go's `swapFacts`: what the daemon holds for the service now.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
struct SwapFacts {
    force_update: i64,
    image: String,
    swap_bytes: Option<i64>,
    memory_swappiness: Option<i64>,
}

/// Go's `swapSpec`, inspected at [`SWAP_API_VERSION`].
async fn swap_spec(test: &TestHandle, service_id: &str) -> Result<SwapFacts, Fatal> {
    let (status, service) = engine_request::<Value>(
        test,
        Method::GET,
        &format!("/{SWAP_API_VERSION}/services/{service_id}"),
        None,
    )
    .await?;
    let service = service.ok_or_else(|| test.fatal(format!("inspect the service: {status}")))?;
    let template = &service["Spec"]["TaskTemplate"];
    Ok(SwapFacts {
        force_update: template["ForceUpdate"].as_i64().unwrap_or(0),
        image: template["ContainerSpec"]["Image"]
            .as_str()
            .unwrap_or_default()
            .to_owned(),
        swap_bytes: template["Resources"]["SwapBytes"].as_i64(),
        memory_swappiness: template["Resources"]["MemorySwappiness"].as_i64(),
    })
}

/// Go's `requireSwapKept`.
async fn require_swap_kept(
    test: &TestHandle,
    service_id: &str,
    force_update: i64,
) -> Result<(), Fatal> {
    let facts = swap_spec(test, service_id).await?;
    if facts.force_update != force_update {
        return Err(test.fatal(format!(
            "the updates that reached the daemon: ForceUpdate {}, want {force_update}",
            facts.force_update
        )));
    }
    match facts.swap_bytes {
        None => test.error("SwapBytes was cleared"),
        Some(bytes) if bytes != SWAP_BYTES => {
            test.error(format!("SwapBytes {bytes}, want {SWAP_BYTES}"));
        }
        Some(_) => {}
    }
    match facts.memory_swappiness {
        None => test.error("MemorySwappiness was cleared"),
        Some(value) if value != SWAP_SWAPPINESS => {
            test.error(format!("MemorySwappiness {value}, want {SWAP_SWAPPINESS}"));
        }
        Some(_) => {}
    }
    Ok(())
}

#[derive(Debug, Deserialize)]
#[serde(rename_all = "camelCase")]
struct ListedService {
    service_id: String,
}

#[derive(Debug, Deserialize)]
struct Services {
    items: Vec<ListedService>,
}

/// Go: `TestSwapBytes_SurviveRestartAndRefresh`.
pub async fn survive_restart_and_refresh(test: TestHandle) -> TestResult {
    // Go's requireEngineAPI.
    if !engine_api_at_least(&test, SWAP_API_VERSION).await? {
        return Err(test.skip(format!("the engine's API is older than {SWAP_API_VERSION}")));
    }

    let registry = Registry::start().await.or_fatal(&test)?;
    let image = registry.reference("test/swap", "v1");
    registry
        .push("test/swap", "v1", "swap=1\n")
        .or_fatal(&test)?;
    let service_id = create_swap_service(&test, &image).await?;
    require_swap_kept(&test, &service_id, 0).await?;

    let api = start_controller(
        &test,
        &ControllerOpts {
            debug_endpoints: true,
            ..ControllerOpts::default()
        },
    )
    .await?;
    start_agent(&test, &api, &cluster().manager).await?;
    eventually(
        &test,
        INVENTORY_WAIT,
        "the service in /api/services",
        async || {
            let services: Services = api.get_json(test.ctx(), "/api/services").await?;
            if services
                .items
                .iter()
                .any(|item| item.service_id == service_id)
            {
                Ok(())
            } else {
                Err("not yet".to_owned())
            }
        },
    )
    .await?;

    test.run("restart", async |sub| {
        Box::pin(restart(&sub, &api, &service_id)).await
    })
    .await;
    test.run("refresh", async |sub| {
        Box::pin(refresh(&sub, &api, &registry, &service_id)).await
    })
    .await;
    Ok(())
}

/// `TestSwapBytes_SurviveRestartAndRefresh/restart`.
async fn restart(sub: &TestHandle, api: &Api, service_id: &str) -> TestResult {
    api.call(
        sub.ctx(),
        Method::POST,
        &format!("/api/services/{service_id}/restart"),
        None,
    )
    .await
    .and_then(|(status, body)| {
        (status == 202)
            .then_some(())
            .ok_or(format!("restart: {status} {body}, want 202"))
    })
    .or_fatal(sub)?;
    let mut force_update = 0;
    eventually(
        sub,
        INVENTORY_WAIT,
        "the restart reaches the daemon",
        async || {
            force_update = swap_spec(sub, service_id)
                .await
                .map_err(|_| "inspect failed".to_owned())?
                .force_update;
            (force_update == 1)
                .then_some(())
                .ok_or(format!("ForceUpdate {force_update}"))
        },
    )
    .await?;
    require_swap_kept(sub, service_id, 1).await
}

/// `TestSwapBytes_SurviveRestartAndRefresh/refresh`.
async fn refresh(sub: &TestHandle, api: &Api, registry: &Registry, service_id: &str) -> TestResult {
    let digest = registry.push("test/swap", "v1", "swap=2\n").or_fatal(sub)?;
    let check = format!("/api/services/{service_id}/check");
    eventually(
        sub,
        INVENTORY_WAIT,
        "the bumped digest makes the service refreshable",
        async || {
            let (status, body) = api.call(sub.ctx(), Method::POST, &check, None).await?;
            let state = serde_json::from_str::<Value>(&body)
                .ok()
                .and_then(|check| check["updateState"].as_str().map(str::to_owned));
            if status == 200 && state.as_deref() == Some("update-available") {
                Ok(())
            } else {
                Err(format!("{status} {body}"))
            }
        },
    )
    .await?;
    api.call(
        sub.ctx(),
        Method::POST,
        &format!("/api/services/{service_id}/refresh-digest"),
        None,
    )
    .await
    .and_then(|(status, body)| {
        (status == 202)
            .then_some(())
            .ok_or(format!("refresh-digest: {status} {body}, want 202"))
    })
    .or_fatal(sub)?;
    let suffix = format!("@{digest}");
    eventually(
        sub,
        INVENTORY_WAIT,
        "the refresh reaches the daemon",
        async || {
            let image = swap_spec(sub, service_id)
                .await
                .map_err(|_| "inspect failed".to_owned())?
                .image;
            image
                .ends_with(&suffix)
                .then_some(())
                .ok_or(format!("image {image}"))
        },
    )
    .await?;
    require_swap_kept(sub, service_id, 1).await
}
