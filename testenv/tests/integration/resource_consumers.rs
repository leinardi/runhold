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

//! Go's `resource_consumers_test.go`: the consumer inventory of a network and a volume on the
//! manager's real daemon, read through the API while their consumers come and go.

use std::cell::Cell;
use std::collections::HashMap;
use std::path::Path;

use runhold_agent::compose::probe::{detect_containerized, require_plugin};
use serde::Deserialize;
use testenv::api::{Api, List};
use testenv::config::ENV_IDS;
use testenv::launcher::AgentEnv;
use testenv_core::bollard::models::{
    ContainerCreateBody, EndpointSettings, HostConfig, Mount, MountType, NetworkingConfig,
};

use crate::compose_fixture::{COMPOSE_APP_IMAGE, unix_proxy};
use crate::compose_refresh::compose_command;
use crate::docker::{create_container, pull_image};
use crate::processes::{
    AgentOpts, AgentTarget, ControllerOpts, INVENTORY_WAIT, eventually, start_agent,
    start_agent_on, start_controller,
};
use crate::resource_removal::{Kind, create_resource};
use crate::swarm::{NGINX_IMAGE, teardown_ctx};
use crate::testing::{Fatal, OrFatal as _, TestHandle, TestResult, cluster, swarm};

/// Go's `resourceConsumerJSON`.
#[derive(Debug, Deserialize)]
struct Consumer {
    #[serde(rename = "type")]
    kind: String,
    id: String,
    name: String,
}

/// An item of `GET /api/networks` (Go's `networkListJSON`).
#[derive(Debug, Deserialize)]
#[serde(rename_all = "camelCase")]
struct Network {
    name: String,
    used_by: Vec<Consumer>,
    safe_to_remove: String,
    unknown_reason: Option<String>,
}

/// An item of `GET /api/volumes` (Go's `volumeListJSON`).
#[derive(Debug, Deserialize)]
#[serde(rename_all = "camelCase")]
struct Volume {
    #[serde(rename = "volumeName")]
    name: String,
    used_by: Vec<Consumer>,
    safe_to_remove: String,
    reclaim_candidate: bool,
}

async fn networks(test: &TestHandle, api: &Api) -> Result<Vec<Network>, String> {
    let list: List<Network> = api.get_json(test.ctx(), "/api/networks").await?;
    Ok(list.items)
}

async fn volumes(test: &TestHandle, api: &Api) -> Result<Vec<Volume>, String> {
    let list: List<Volume> = api.get_json(test.ctx(), "/api/volumes").await?;
    Ok(list.items)
}

/// Go: `TestResources_ConsumerInventory`
///
/// A running container attached to a network and mounting a named volume makes both `in-use`,
/// naming the container; once its agent stops, both read `unknown`, never `safe`.
pub async fn consumer_inventory(test: TestHandle) -> TestResult {
    let api = start_controller(
        &test,
        &ControllerOpts {
            debug_endpoints: true,
            ..ControllerOpts::default()
        },
    )
    .await?;
    let (_, net_name) = create_resource(&test, Kind::Network, "consumer-net").await?;
    let (vol_name, _) = create_resource(&test, Kind::Volume, "consumer-vol").await?;
    let ctr_name = ENV_IDS.resource_name(&cluster().spec.env_id, "consumer-ctr");
    let ctr_id = create_attached_container(&test, &ctr_name, &net_name, &vol_name).await?;
    let agent = start_agent(&test, &api, &cluster().manager).await?;
    wait_in_use(&test, &api, (&net_name, &vol_name), &ctr_id).await?;
    agent.stop(&teardown_ctx()).await.or_fatal(&test)?;
    wait_unknown(&test, &api, (&net_name, &vol_name)).await
}

/// Both resources become in-use, naming the container.
async fn wait_in_use(
    test: &TestHandle,
    api: &Api,
    (net_name, vol_name): (&str, &str),
    ctr_id: &str,
) -> TestResult {
    let consumer = Cell::new(None);
    eventually(
        test,
        INVENTORY_WAIT,
        "the attached network reads in-use",
        async || {
            let items = networks(test, api).await?;
            let found = items
                .into_iter()
                .find(|item| item.name == net_name && item.safe_to_remove == "in-use");
            let Some(item) = found else {
                return Err("not in-use yet".to_owned());
            };
            consumer.set(Some(item.used_by.into_iter().next()));
            Ok(())
        },
    )
    .await?;
    match consumer.take().flatten() {
        None => return Err(test.fatal("in-use must name the container using the network")),
        Some(first) => {
            if first.kind != "container" {
                test.error(format!("usedBy[0].type {:?}, want container", first.kind));
            }
            if first.id != ctr_id {
                test.error(format!(
                    "usedBy must identify the real container {ctr_id}, not {:?}",
                    first.id
                ));
            }
        }
    }
    eventually(
        test,
        INVENTORY_WAIT,
        "the mounted volume reads in-use",
        async || {
            let items = volumes(test, api).await?;
            let Some(item) = items
                .iter()
                .find(|item| item.name == vol_name && item.safe_to_remove == "in-use")
            else {
                return Err("not in-use yet".to_owned());
            };
            // A mounted volume can never be a reclaim candidate, whatever its age.
            if item.reclaim_candidate {
                test.error("an in-use volume must never be offered for reclaim");
            }
            Ok(())
        },
    )
    .await?;

    Ok(())
}

/// The agent stopped: both flip to unknown, never to safe.
async fn wait_unknown(
    test: &TestHandle,
    api: &Api,
    (net_name, vol_name): (&str, &str),
) -> TestResult {
    let safe = Cell::new(false);
    eventually(
        test,
        INVENTORY_WAIT,
        "the network reads unknown once its agent stopped",
        async || {
            let items = networks(test, api).await?;
            let Some(item) = items.iter().find(|item| item.name == net_name) else {
                return Err("not listed".to_owned());
            };
            match item.safe_to_remove.as_str() {
                // A projection that simply stopped finding consumers would answer this.
                "safe" => safe.set(true),
                "unknown" => {
                    if item.unknown_reason.is_none() {
                        test.error("unknown must carry a reason");
                    }
                }
                other => return Err(format!("safeToRemove {other}")),
            }
            Ok(())
        },
    )
    .await?;
    if safe.get() {
        return Err(
            test.fatal("a network must never read as safe once its agent's inventory is unusable")
        );
    }
    eventually(
        test,
        INVENTORY_WAIT,
        "the volume reads unknown once its agent stopped",
        async || {
            let items = volumes(test, api).await?;
            let Some(item) = items.iter().find(|item| item.name == vol_name) else {
                return Err("not listed".to_owned());
            };
            match item.safe_to_remove.as_str() {
                "safe" => safe.set(true),
                "unknown" => {
                    if item.reclaim_candidate {
                        test.error("unknown is never a reclaim candidate");
                    }
                }
                other => return Err(format!("safeToRemove {other}")),
            }
            Ok(())
        },
    )
    .await?;
    if safe.get() {
        return Err(
            test.fatal("a volume must never read as safe once its agent's inventory is unusable")
        );
    }
    Ok(())
}

/// Go's `createAttachedContainer`: a started container joined to `net_name` and mounting
/// `vol_name`, so the agent's snapshot carries an attachment and a mount for it.
async fn create_attached_container(
    test: &TestHandle,
    name: &str,
    net_name: &str,
    vol_name: &str,
) -> Result<String, Fatal> {
    pull_image(test, swarm(), NGINX_IMAGE).await?;
    create_container(
        test,
        swarm(),
        name,
        ContainerCreateBody {
            image: Some(NGINX_IMAGE.to_owned()),
            host_config: Some(HostConfig {
                mounts: Some(vec![Mount {
                    typ: Some(MountType::VOLUME),
                    source: Some(vol_name.to_owned()),
                    target: Some("/data".to_owned()),
                    ..Mount::default()
                }]),
                ..HostConfig::default()
            }),
            networking_config: Some(NetworkingConfig {
                endpoints_config: Some(HashMap::from([(
                    net_name.to_owned(),
                    EndpointSettings::default(),
                )])),
            }),
            ..ContainerCreateBody::default()
        },
        true,
    )
    .await
}

/// Go's `consumerProject`: a network and a volume, the two resources a Compose project holds on
/// its own once its containers are gone.
fn consumer_project() -> String {
    format!(
        "services:
  web:
    image: {COMPOSE_APP_IMAGE}
    command: [\"sleep\", \"600\"]
    volumes: [\"data:/data\"]
volumes:
  data: {{}}
"
    )
}

/// Go: `TestResources_ComposeProjectCountedOnce`
///
/// With its containers removed, a configured Compose project holds its network and volume as a
/// `compose-project` consumer; brought back up, its container is the one consumer of each.
pub async fn compose_project_counted_once(test: TestHandle) -> TestResult {
    // The agent reads the project's files off this host, as in the refresh case.
    if detect_containerized(Path::new("/")) {
        return Err(test.skip(
            "the test process is containerized; a native agent must read the Compose files",
        ));
    }
    let plugin = match require_plugin("") {
        Ok(plugin) => plugin,
        Err(error) => return Err(test.skip(format!("no Compose plugin on this host: {error}"))),
    };
    let docker_host = format!(
        "unix://{}",
        unix_proxy(&test, &cluster().manager.docker_host)?.display()
    );
    pull_image(&test, swarm(), COMPOSE_APP_IMAGE).await?;
    let project = ENV_IDS.resource_name(&cluster().spec.env_id, "consumers");
    let workdir = test.temp_dir()?;
    // Go passes no Docker config: an empty directory reads as none.
    let docker_config = test.temp_dir()?;
    std::fs::write(workdir.join("compose.yaml"), consumer_project()).or_fatal(&test)?;
    let compose = async |args: &[&str]| {
        compose_command(
            &plugin,
            &project,
            &workdir,
            &docker_host,
            &docker_config,
            args,
        )
        .await
    };
    compose(&["up", "--detach", "--pull", "never", "--no-build"])
        .await
        .map_err(|error| test.fatal(format!("compose up: {error}")))?;
    {
        let (cleanup_t, plugin, project, workdir, docker_host, docker_config) = (
            test.clone(),
            plugin.clone(),
            project.clone(),
            workdir.clone(),
            docker_host.clone(),
            docker_config.clone(),
        );
        test.cleanup(move || async move {
            let args = ["down", "--volumes", "--remove-orphans", "--timeout", "1"];
            if let Err(error) = compose_command(
                &plugin,
                &project,
                &workdir,
                &docker_host,
                &docker_config,
                &args,
            )
            .await
            {
                cleanup_t.log(format!("compose {args:?} during teardown: {error}"));
            }
        });
    }
    // Removed, not stopped: a stopped container still holds its attachment and its mount.
    compose(&["rm", "--stop", "--force"])
        .await
        .map_err(|error| test.fatal(format!("compose rm: {error}")))?;

    let api = start_project_agent(&test, &docker_host, &project, &workdir, &docker_config).await?;
    let net_name = format!("{project}_default");
    let vol_name = format!("{project}_data");
    // No container left: the project holds both, under its own name.
    wait_for_consumers(
        &test,
        &api,
        (&net_name, &vol_name),
        "with its containers removed, the project the one consumer of its network and volume",
        |consumers| {
            matches!(consumers, [only] if only.kind == "compose-project" && only.name == project)
        },
    )
    .await?;
    // Running again: the container is the one consumer, and the project is not counted beside it.
    compose(&["up", "--detach", "--pull", "never", "--no-build"])
        .await
        .map_err(|error| test.fatal(format!("compose up: {error}")))?;
    wait_for_consumers(
        &test,
        &api,
        (&net_name, &vol_name),
        "a running project's network and volume listing its container alone",
        |consumers| matches!(consumers, [only] if only.kind == "container"),
    )
    .await
}

/// A controller, and the agent under test on the manager behind the Unix socket, configured for
/// `project` (Go's `launchComposeAgent`).
async fn start_project_agent(
    test: &TestHandle,
    docker_host: &str,
    project: &str,
    workdir: &Path,
    docker_config: &Path,
) -> Result<Api, Fatal> {
    let api = start_controller(
        test,
        &ControllerOpts {
            debug_endpoints: true,
            ..ControllerOpts::default()
        },
    )
    .await?;
    let extra_config = format!(
        "compose_projects:\n  {name}:\n    project_name: {name}\n    working_dir: {dir}\n    \
         config_files: [compose.yaml]\n",
        name = serde_json::to_string(project).or_fatal(test)?,
        dir = serde_json::to_string(&workdir.to_string_lossy()).or_fatal(test)?,
    );
    start_agent_on(
        test,
        &api,
        &AgentTarget {
            docker_host: docker_host.to_owned(),
            hostname: cluster().manager.hostname.clone(),
        },
        &AgentOpts {
            env: AgentEnv::Compose {
                docker_config: docker_config.to_path_buf(),
            },
            extra_config,
            ..AgentOpts::default()
        },
    )
    .await?;

    Ok(api)
}

/// Go's `waitForConsumers`: until both the network and the volume list consumers `want` takes.
async fn wait_for_consumers(
    test: &TestHandle,
    api: &Api,
    (net_name, vol_name): (&str, &str),
    what: &str,
    want: impl Fn(&[Consumer]) -> bool,
) -> TestResult {
    eventually(test, INVENTORY_WAIT, what, async || {
        let net_ok = networks(test, api)
            .await?
            .iter()
            .any(|item| item.name == net_name && want(&item.used_by));
        let vol_ok = volumes(test, api)
            .await?
            .iter()
            .any(|item| item.name == vol_name && want(&item.used_by));
        if net_ok && vol_ok {
            Ok(())
        } else {
            Err(format!("network matches {net_ok}, volume matches {vol_ok}"))
        }
    })
    .await
}
