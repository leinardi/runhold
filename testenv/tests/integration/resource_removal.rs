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

//! The black-box form of Go's `TestResources_Removal` (`test/integration/resource_removal_test.go`,
//! a phase 3 crate test): a network, a volume, a config and a secret removed through the API once
//! the controller reads each as safe to remove, and gone from the daemon and the inventory.
//!
//! Every node runs an agent: a resource's verdict is only `safe` once every Swarm member that
//! could hold a consumer has reported.

use std::collections::HashMap;

use reqwest::Method;
use serde::Deserialize;
use testenv::api::Api;
use testenv::config::ENV_IDS;
use testenv_core::bollard::models::{
    ConfigSpec, NetworkCreateRequest, SecretSpec, VolumeCreateRequest,
};

use crate::actions::{act, manager_agent_id, wait_status};
use crate::processes::{
    ControllerOpts, INVENTORY_WAIT, eventually, start_agents_per_node, start_controller,
};
use crate::swarm::{CallError, op, teardown_ctx};
use crate::testing::{Fatal, TestHandle, TestResult, cluster, swarm};

/// `password=hunter2`, base64-encoded as the Engine API takes a config's or a secret's data.
pub const PAYLOAD_BASE64: &str = "cGFzc3dvcmQ9aHVudGVyMg==";

#[derive(Debug, Deserialize)]
#[serde(rename_all = "camelCase")]
struct Verdict {
    safe_to_remove: String,
    unknown_reason: Option<String>,
}

/// What a test creates beside the cluster, labelled with the run's envid.
pub fn run_labels() -> HashMap<String, String> {
    HashMap::from([(ENV_IDS.label.to_owned(), cluster().spec.env_id.clone())])
}

/// A kind of resource the API removes.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Kind {
    Network,
    Volume,
    Config,
    Secret,
}

impl Kind {
    /// The API's path segment.
    pub const fn segment(self) -> &'static str {
        match self {
            Self::Network => "networks",
            Self::Volume => "volumes",
            Self::Config => "configs",
            Self::Secret => "secrets",
        }
    }

    const fn action(self) -> &'static str {
        match self {
            Self::Network => "network.remove",
            Self::Volume => "volume.remove",
            Self::Config => "config.remove",
            Self::Secret => "secret.remove",
        }
    }

    /// The API path of `id`, with `suffix` (`/inspect`) after it. A volume name identifies a
    /// volume only together with its node, so a volume's path names the agent that reports it:
    /// `manager_agent`, since every volume a test creates is on the manager.
    pub fn path(self, id: &str, manager_agent: &str, suffix: &str) -> String {
        let path = format!("/api/{}/{id}{suffix}", self.segment());
        match self {
            Self::Volume => format!("{path}?agentId={manager_agent}"),
            Self::Network | Self::Config | Self::Secret => path,
        }
    }

    /// The daemon's inspect of `id`.
    async fn inspect(self, test: &TestHandle, id: &str) -> Result<(), CallError> {
        let ctx = test.ctx();
        match self {
            Self::Network => op(ctx, swarm().inspect_network(id, None)).await.map(drop),
            Self::Volume => op(ctx, swarm().inspect_volume(id)).await.map(drop),
            Self::Config => op(ctx, swarm().inspect_config(id)).await.map(drop),
            Self::Secret => op(ctx, swarm().inspect_secret(id)).await.map(drop),
        }
    }

    /// Removes `id`, best effort, when the test ends.
    fn remove_at_cleanup(self, test: &TestHandle, id: String) {
        test.cleanup(move || async move {
            let ctx = teardown_ctx();
            let _ = match self {
                Self::Network => op(&ctx, swarm().remove_network(&id)).await,
                Self::Volume => {
                    op(
                        &ctx,
                        swarm().remove_volume(
                            &id,
                            Some(
                                testenv_core::bollard::query_parameters::RemoveVolumeOptions {
                                    force: true,
                                },
                            ),
                        ),
                    )
                    .await
                }
                Self::Config => op(&ctx, swarm().delete_config(&id)).await,
                Self::Secret => op(&ctx, swarm().delete_secret(&id)).await,
            };
        });
    }
}

/// Creates a `kind` named `<prefix>-<envid>-<base>` on the manager (a bridge network, a local
/// volume, a config or a secret holding [`PAYLOAD_BASE64`]), removed when the test ends; returns
/// its ID (a volume's name) and its name.
pub async fn create_resource(
    test: &TestHandle,
    kind: Kind,
    base: &str,
) -> Result<(String, String), Fatal> {
    let name = ENV_IDS.resource_name(&cluster().spec.env_id, base);
    let ctx = test.ctx();
    let created = match kind {
        Kind::Network => op(
            ctx,
            swarm().create_network(NetworkCreateRequest {
                name: name.clone(),
                driver: Some("bridge".to_owned()),
                labels: Some(run_labels()),
                ..NetworkCreateRequest::default()
            }),
        )
        .await
        .map(|created| created.id),
        Kind::Volume => op(
            ctx,
            swarm().create_volume(VolumeCreateRequest {
                name: Some(name.clone()),
                labels: Some(run_labels()),
                ..VolumeCreateRequest::default()
            }),
        )
        .await
        .map(|created| created.name),
        Kind::Config => op(
            ctx,
            swarm().create_config(ConfigSpec {
                name: Some(name.clone()),
                labels: Some(run_labels()),
                data: Some(PAYLOAD_BASE64.to_owned()),
                ..ConfigSpec::default()
            }),
        )
        .await
        .map(|created| created.id),
        Kind::Secret => op(
            ctx,
            swarm().create_secret(SecretSpec {
                name: Some(name.clone()),
                labels: Some(run_labels()),
                data: Some(PAYLOAD_BASE64.to_owned()),
                ..SecretSpec::default()
            }),
        )
        .await
        .map(|created| created.id),
    }
    .map_err(|error| test.fatal(format!("create {} {name}: {error}", kind.segment())))?;
    kind.remove_at_cleanup(test, created.clone());
    Ok((created, name))
}

/// Waits until `GET path` reads `safeToRemove: safe`.
async fn wait_safe(test: &TestHandle, api: &Api, path: &str) -> Result<(), Fatal> {
    eventually(
        test,
        INVENTORY_WAIT,
        &format!("{path} safe to remove"),
        async || {
            let verdict: Verdict = api.get_json(test.ctx(), path).await?;
            if verdict.safe_to_remove == "safe" {
                Ok(())
            } else {
                Err(format!(
                    "safeToRemove {} ({:?})",
                    verdict.safe_to_remove, verdict.unknown_reason
                ))
            }
        },
    )
    .await
}

/// One removal: the safe verdict, the 202 with a successful audit row, then 404 from the daemon
/// and, once the inventory catches up, from the API.
async fn removes(
    test: &TestHandle,
    api: &Api,
    kind: Kind,
    id: &str,
    manager_agent: &str,
) -> TestResult {
    let path = kind.path(id, manager_agent, "");
    wait_safe(test, api, &path).await?;
    act(test, api, Method::DELETE, &path, kind.action()).await?;
    match kind.inspect(test, id).await {
        Err(error) if error.is_not_found() => {}
        Err(error) => test.error(format!("inspect the removed {}: {error}", kind.segment())),
        Ok(()) => test.error(format!("{path}: still on the daemon after its removal")),
    }
    wait_status(test, api, &path, 404, INVENTORY_WAIT).await
}

/// No Go test: the action-coverage rows `network.remove`, `volume.remove`, `config.remove` and
/// `secret.remove`, the black-box form of the phase 3 crate test ported from Go's
/// `TestResources_Removal`.
pub async fn resource_removal(test: TestHandle) -> TestResult {
    let api = start_controller(
        &test,
        &ControllerOpts {
            debug_endpoints: true,
            ..ControllerOpts::default()
        },
    )
    .await?;
    let mut created = Vec::new();
    for (kind, base) in [
        (Kind::Network, "removal-net"),
        (Kind::Volume, "removal-vol"),
        (Kind::Config, "removal-config"),
        (Kind::Secret, "removal-secret"),
    ] {
        let (id, _) = create_resource(&test, kind, base).await?;
        created.push((kind, id));
    }
    start_agents_per_node(&test, &api).await?;
    let manager_agent = manager_agent_id(&test, &api).await?;

    for (kind, id) in &created {
        let name = match kind {
            Kind::Network => "network",
            Kind::Volume => "volume",
            Kind::Config => "config",
            Kind::Secret => "secret",
        };
        test.run(name, async |sub| {
            removes(&sub, &api, *kind, id, &manager_agent).await
        })
        .await;
    }
    Ok(())
}
