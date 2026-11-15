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
 * Adapted from swarm-scheduler-exporter/testenv/src/dind.rs at 2b6846a0f521, originally MIT, Copyright (c) 2026 Roberto Leinardi.
 */

//! Bring-up, teardown and the sweep: everything that creates or removes something on the host
//! daemon or inside the nodes. Checked against Go's `internal/testenv/dind.go`: the same bridge
//! network, privileged nodes with plain TCP on 2375, Swarm init and join, the two readiness
//! phases, and a keep-aware sweep before anything is created. `DinD` only (Go's Multipass
//! provider is not ported) and one manager. Go loads no workload image and creates no overlay
//! network, so neither does this: the nodes pull what a test deploys.

use std::collections::HashMap;
use std::net::IpAddr;
use std::time::Duration;

use bollard::Docker;
use bollard::errors::Error as DockerError;
use bollard::models::{
    ContainerCreateBody, EndpointSettings, HostConfig, NetworkCreateRequest, NetworkingConfig,
    NodeState, PortBinding, SwarmInitRequest, SwarmJoinRequest,
};
use bollard::query_parameters::{
    CreateContainerOptions, CreateImageOptions, InspectContainerOptions, ListNodesOptions,
    StartContainerOptions,
};
use futures_util::StreamExt as _;
use jiff::Timestamp;
use testenv_core::context::Context;
use testenv_core::host::{self, HostSweep, OP_TIMEOUT, with_timeout};
use testenv_core::redact::{Log as _, Logger};
use testenv_core::sweep_rules::{
    DEFAULT_STALE_AFTER, Owner, SweepRules, current_owner, stale_after_from_env,
};

use crate::Error;
use crate::cluster::{Cluster, DEFAULT_DIND_IMAGE, Node, NodeRole, Spec, run_labels};
use crate::config::{ENV_IDS, ENV_STALE_AFTER, KEEP_LABEL, LABELS, RESOURCES, cleanup_command};
use crate::wait::poll_until;

const DIND_DAEMON_PORT: &str = "2375/tcp";
const SWARM_MANAGE_PORT: &str = "2377";
const DAEMON_READY_WAIT: Duration = Duration::from_secs(60);
const SWARM_READY_WAIT: Duration = Duration::from_secs(90);

/// Bounds swarm init and join, which wait for Raft and TLS bootstrap.
const SWARM_OP_TIMEOUT: Duration = Duration::from_secs(90);
/// Bounds one image pull.
const IMAGE_TRANSFER_TIMEOUT: Duration = Duration::from_mins(5);
/// Bounds the removal of a failed bring-up.
const TEARDOWN_TIMEOUT: Duration = Duration::from_mins(2);

/// The sweep and cleanup of runs on the host daemon: containers with their volumes, then
/// networks, each call bounded by [`OP_TIMEOUT`] (so a hung daemon fails that call instead of
/// stalling the run until the suite deadline).
const HOST_SWEEP: HostSweep = HostSweep {
    labels: LABELS,
    resources: RESOURCES,
    op_timeout: OP_TIMEOUT,
};

/// Brings up a fresh cluster for `spec`: a bridge network, one manager and `spec.workers` workers
/// as privileged `DinD` containers, and a Swarm whose nodes are all Ready. Before anything is
/// created, the environments earlier runs abandoned are swept, keeping those a failed run kept
/// ([`KEEP_LABEL`]). If bring-up fails, everything it created is removed, unless the spec keeps
/// it on failure: then it is left in place and the cleanup command is logged.
///
/// # Errors
///
/// The step that failed, with the envid.
pub async fn up(ctx: &Context, mut spec: Spec) -> Result<Cluster, Error> {
    if spec.dind_image.is_empty() {
        DEFAULT_DIND_IMAGE.clone_into(&mut spec.dind_image);
    }

    let log = spec
        .logger
        .clone()
        .with_fields(&[("envid", spec.env_id.as_str())]);

    // Logged before anything exists, so a run killed at any later point can still be cleaned up
    // by hand.
    log.info(
        "bringing up test swarm; manual cleanup",
        &[("cmd", cleanup_command(&spec.env_id).as_str())],
    );

    let owner = current_owner()?;
    let rules = default_sweep_rules(&spec.env_id, &owner)?;
    let host_client = host_client()?;
    let started_at = Timestamp::now();

    HOST_SWEEP
        .sweep_keeping(ctx, &host_client, &rules, KEEP_LABEL, &log)
        .await;

    match bring_up(ctx, &spec, &owner, started_at, &host_client, &log).await {
        Ok(nodes) => Ok(Cluster {
            manager: nodes[0].clone(),
            nodes,
            started_at,
            host_client,
            owner,
            spec,
        }),
        Err(error) => {
            if spec.keeps_on_failure() {
                log.warn(
                    "bring-up failed; keeping the environment",
                    &[("cmd", cleanup_command(&spec.env_id).as_str())],
                );
            } else {
                let teardown = ctx.without_cancel().with_timeout(TEARDOWN_TIMEOUT);
                if let Err(cleanup_error) = HOST_SWEEP
                    .cleanup(&teardown, &host_client, &spec.env_id)
                    .await
                {
                    log.warn(
                        "bring-up failed and cleanup was incomplete",
                        &[("err", cleanup_error.to_string().as_str())],
                    );
                }
            }
            Err(error.context(format!("bring up test swarm {}", spec.env_id)))
        }
    }
}

impl Cluster {
    /// Removes every container and network of the cluster. Pass a context that is not the one
    /// that may have expired during the tests: teardown must still run.
    ///
    /// # Errors
    ///
    /// Every removal that failed, joined.
    pub async fn down(&self, ctx: &Context) -> Result<(), Error> {
        HOST_SWEEP
            .cleanup(ctx, &self.host_client, &self.spec.env_id)
            .await
    }
}

impl Node {
    /// A client for the node's daemon. It is built from the node's address alone, never from the
    /// environment, so a `DOCKER_*` variable in the caller's shell (TLS, context) cannot redirect
    /// or break it. Its requests are unversioned, as the host client's are, so the daemon serves
    /// each at its own API version.
    ///
    /// # Errors
    ///
    /// The address is not one bollard can dial.
    pub fn client(&self) -> Result<Docker, Error> {
        Docker::connect_with_http(
            &self.docker_host,
            IMAGE_TRANSFER_TIMEOUT.as_secs(),
            bollard::API_DEFAULT_VERSION,
        )
        .map_err(|error| {
            Error::new(format!(
                "create Docker client for node {:?}: {error}",
                self.name
            ))
        })
    }
}

/// The host daemon's client, from the environment by bollard's rules, which are narrower than
/// Go's `client.FromEnv`: `DOCKER_HOST` (the local socket by default), and TLS only when
/// `DOCKER_TLS_VERIFY` is set, with the certificates from `DOCKER_CERT_PATH` (or `~/.docker`).
/// Go also turns TLS on, unverified, when `DOCKER_CERT_PATH` alone is set, and honours a
/// `DOCKER_API_VERSION` pin; bollard does neither, and the harness needs neither.
///
/// There is no version negotiation, here or in [`Node::client`], and none is needed: bollard
/// builds each URL as `/v<version><path>` and then joins the absolute path onto it, which drops
/// the version prefix (bollard 0.21.1, `uri.rs`), so every request goes out unversioned and the
/// daemon serves it at its own API version. An older daemon therefore never sees a client
/// version that is too new, and `negotiate_version` would change nothing on the wire.
///
/// Its own timeout is set to the longest of the harness's, so the harness's deadlines are the
/// ones that apply.
fn host_client() -> Result<Docker, Error> {
    Docker::connect_with_defaults()
        .map(|client| client.with_timeout(IMAGE_TRANSFER_TIMEOUT))
        .map_err(|error| Error::new(format!("connect to host Docker daemon: {error}")))
}

// --- Bring-up ---

async fn bring_up(
    ctx: &Context,
    spec: &Spec,
    owner: &Owner,
    started_at: Timestamp,
    host_client: &Docker,
    log: &Logger,
) -> Result<Vec<Node>, Error> {
    // The network comes first, the image after it (Go pulls first): a pull that fails then leaves
    // a labelled resource, which is how a failed bring-up's retention is checked by hand.
    let labels = run_labels(spec, owner, started_at);
    let network_name = ENV_IDS.resource_name(&spec.env_id, "net");
    create_bridge_network(ctx, host_client, &network_name, &labels).await?;

    ensure_host_image(ctx, host_client, &spec.dind_image, log).await?;

    let mut nodes = provision_nodes(ctx, host_client, spec, &network_name, &labels).await?;
    log.info(
        "DinD containers started",
        &[("count", nodes.len().to_string().as_str())],
    );

    wait_for_daemons(ctx, &nodes).await?;
    log.info("inner daemons ready", &[]);

    let worker_token = init_swarm(ctx, &nodes[0]).await?;
    join_workers(ctx, &nodes[0].bridge_ip, &nodes[1..], &worker_token).await?;
    wait_for_swarm_ready(ctx, &nodes[0], nodes.len()).await?;
    record_swarm_node_ids(ctx, &mut nodes).await?;

    log.info(
        "all swarm nodes ready",
        &[("nodes", nodes.len().to_string().as_str())],
    );
    Ok(nodes)
}

async fn create_bridge_network(
    ctx: &Context,
    host_client: &Docker,
    name: &str,
    labels: &HashMap<String, String>,
) -> Result<(), Error> {
    with_timeout(
        ctx,
        OP_TIMEOUT,
        host_client.create_network(NetworkCreateRequest {
            name: name.to_owned(),
            driver: Some("bridge".to_owned()),
            labels: Some(labels.clone()),
            ..NetworkCreateRequest::default()
        }),
    )
    .await
    .map(|_| ())
    .map_err(|error| Error::new(format!("create bridge network {name:?}: {error}")))
}

async fn provision_nodes(
    ctx: &Context,
    host_client: &Docker,
    spec: &Spec,
    network_name: &str,
    labels: &HashMap<String, String>,
) -> Result<Vec<Node>, Error> {
    let mut nodes = Vec::with_capacity(spec.workers + 1);
    nodes.push(
        start_node(
            ctx,
            host_client,
            spec,
            labels,
            network_name,
            "manager-0",
            NodeRole::Manager,
        )
        .await?,
    );
    for index in 0..spec.workers {
        nodes.push(
            start_node(
                ctx,
                host_client,
                spec,
                labels,
                network_name,
                &format!("worker-{index}"),
                NodeRole::Worker,
            )
            .await?,
        );
    }
    Ok(nodes)
}

async fn start_node(
    ctx: &Context,
    host_client: &Docker,
    spec: &Spec,
    labels: &HashMap<String, String>,
    network_name: &str,
    hostname: &str,
    role: NodeRole,
) -> Result<Node, Error> {
    let name = ENV_IDS.resource_name(&spec.env_id, hostname);

    let body = ContainerCreateBody {
        image: Some(spec.dind_image.clone()),
        hostname: Some(hostname.to_owned()),
        // An empty DOCKER_TLS_CERTDIR makes the entrypoint serve plain TCP on 2375. The explicit
        // --tls=false matters too: without it dockerd deliberately stalls its start-up for
        // seconds to warn about unauthenticated TCP.
        env: Some(vec!["DOCKER_TLS_CERTDIR=".to_owned()]),
        cmd: Some(vec!["--tls=false".to_owned()]),
        labels: Some(labels.clone()),
        exposed_ports: Some(vec![DIND_DAEMON_PORT.to_owned()]),
        host_config: Some(HostConfig {
            privileged: Some(true),
            port_bindings: Some(HashMap::from([(
                DIND_DAEMON_PORT.to_owned(),
                Some(vec![PortBinding {
                    host_ip: Some("127.0.0.1".to_owned()),
                    host_port: Some("0".to_owned()),
                }]),
            )])),
            ..HostConfig::default()
        }),
        networking_config: Some(NetworkingConfig {
            endpoints_config: Some(HashMap::from([(
                network_name.to_owned(),
                EndpointSettings::default(),
            )])),
        }),
        ..ContainerCreateBody::default()
    };
    let created = with_timeout(
        ctx,
        OP_TIMEOUT,
        host_client.create_container(
            Some(CreateContainerOptions {
                name: Some(name.clone()),
                ..CreateContainerOptions::default()
            }),
            body,
        ),
    )
    .await
    .map_err(|error| Error::new(format!("create node {name:?}: {error}")))?;

    with_timeout(
        ctx,
        OP_TIMEOUT,
        host_client.start_container(&created.id, None::<StartContainerOptions>),
    )
    .await
    .map_err(|error| Error::new(format!("start node {name:?}: {error}")))?;

    inspect_node(
        ctx,
        host_client,
        created.id,
        name,
        hostname,
        role,
        network_name,
    )
    .await
}

async fn inspect_node(
    ctx: &Context,
    host_client: &Docker,
    container_id: String,
    name: String,
    hostname: &str,
    role: NodeRole,
    network_name: &str,
) -> Result<Node, Error> {
    let inspected = with_timeout(
        ctx,
        OP_TIMEOUT,
        host_client.inspect_container(&container_id, None::<InspectContainerOptions>),
    )
    .await
    .map_err(|error| Error::new(format!("inspect node {name:?}: {error}")))?;

    let not_attached = || {
        Error::new(format!(
            "node {name:?} on network {network_name:?}: network attachment missing"
        ))
    };
    let settings = inspected.network_settings.ok_or_else(not_attached)?;

    let bridge_ip = settings
        .networks
        .as_ref()
        .and_then(|networks| networks.get(network_name))
        .and_then(|endpoint| endpoint.ip_address.as_deref())
        .filter(|address| address.parse::<IpAddr>().is_ok())
        .ok_or_else(not_attached)?
        .to_owned();

    let host_port_text = settings
        .ports
        .as_ref()
        .and_then(|ports| ports.get(DIND_DAEMON_PORT))
        .and_then(Option::as_ref)
        .and_then(|bindings| bindings.first())
        .map(|binding| binding.host_port.clone().unwrap_or_default())
        .ok_or_else(|| {
            Error::new(format!(
                "node {name:?} port {DIND_DAEMON_PORT}: host port binding missing"
            ))
        })?;
    let host_port: u16 = host_port_text.parse().map_err(|error| {
        Error::new(format!(
            "node {name:?}: parse host port {host_port_text:?}: {error}"
        ))
    })?;

    Ok(Node {
        name,
        container_id,
        hostname: hostname.to_owned(),
        role,
        swarm_node_id: String::new(),
        docker_host: format!("tcp://127.0.0.1:{host_port}"),
        bridge_ip,
    })
}

/// The first readiness phase: every inner daemon answers a ping.
async fn wait_for_daemons(ctx: &Context, nodes: &[Node]) -> Result<(), Error> {
    for node in nodes {
        let client = node.client()?;
        poll_until(
            ctx,
            DAEMON_READY_WAIT,
            &format!("daemon on {} answers ping", node.name),
            async || {
                with_timeout(ctx, OP_TIMEOUT, client.ping())
                    .await
                    .map(|_| ())
                    .map_err(|error| error.to_string())
            },
        )
        .await
        .map_err(Error::new)?;
    }
    Ok(())
}

async fn init_swarm(ctx: &Context, manager: &Node) -> Result<String, Error> {
    let client = manager.client()?;
    with_timeout(
        ctx,
        SWARM_OP_TIMEOUT,
        client.init_swarm(SwarmInitRequest {
            listen_addr: Some(format!("0.0.0.0:{SWARM_MANAGE_PORT}")),
            advertise_addr: Some(manager.bridge_ip.clone()),
            ..SwarmInitRequest::default()
        }),
    )
    .await
    .map_err(|error| Error::new(format!("swarm init on {:?}: {error}", manager.name)))?;

    let inspected = with_timeout(ctx, OP_TIMEOUT, client.inspect_swarm())
        .await
        .map_err(|error| Error::new(format!("swarm inspect on {:?}: {error}", manager.name)))?;
    Ok(inspected
        .join_tokens
        .and_then(|tokens| tokens.worker)
        .unwrap_or_default())
}

async fn join_workers(
    ctx: &Context,
    manager_bridge_ip: &str,
    workers: &[Node],
    worker_token: &str,
) -> Result<(), Error> {
    let remote_addr = format!("{manager_bridge_ip}:{SWARM_MANAGE_PORT}");
    for worker in workers {
        let client = worker.client()?;
        with_timeout(
            ctx,
            SWARM_OP_TIMEOUT,
            client.join_swarm(SwarmJoinRequest {
                listen_addr: Some(format!("0.0.0.0:{SWARM_MANAGE_PORT}")),
                advertise_addr: Some(worker.bridge_ip.clone()),
                remote_addrs: Some(vec![remote_addr.clone()]),
                join_token: Some(worker_token.to_owned()),
                ..SwarmJoinRequest::default()
            }),
        )
        .await
        .map_err(|error| Error::new(format!("swarm join on {:?}: {error}", worker.name)))?;
    }
    Ok(())
}

/// The second readiness phase: the manager lists every node as Ready.
async fn wait_for_swarm_ready(
    ctx: &Context,
    manager: &Node,
    total_nodes: usize,
) -> Result<(), Error> {
    let client = manager.client()?;
    poll_until(
        ctx,
        SWARM_READY_WAIT,
        &format!("{total_nodes} swarm nodes Ready"),
        async || {
            let listed = with_timeout(ctx, OP_TIMEOUT, client.list_nodes(None::<ListNodesOptions>))
                .await
                .map_err(|error| format!("node list: {error}"))?;
            let ready = listed
                .iter()
                .filter(|node| {
                    node.status.as_ref().and_then(|status| status.state) == Some(NodeState::READY)
                })
                .count();
            if ready == total_nodes {
                return Ok(());
            }
            Err(format!("{ready} of {total_nodes} nodes Ready"))
        },
    )
    .await
    .map_err(Error::new)
}

async fn record_swarm_node_ids(ctx: &Context, nodes: &mut [Node]) -> Result<(), Error> {
    for node in nodes {
        let client = node.client()?;
        let info = with_timeout(ctx, OP_TIMEOUT, client.info())
            .await
            .map_err(|error| Error::new(format!("info on {:?}: {error}", node.name)))?;
        node.swarm_node_id = info
            .swarm
            .and_then(|swarm| swarm.node_id)
            .unwrap_or_default();
    }
    Ok(())
}

/// Makes `image_ref` available on the host daemon, pulling it only when it is missing.
async fn ensure_host_image(
    ctx: &Context,
    host_client: &Docker,
    image_ref: &str,
    log: &Logger,
) -> Result<(), Error> {
    match with_timeout(ctx, OP_TIMEOUT, host_client.inspect_image(image_ref)).await {
        Ok(_) => return Ok(()),
        Err(error) if !error.is_not_found() => {
            return Err(Error::new(format!(
                "inspect host image {image_ref:?}: {error}"
            )));
        }
        Err(_) => {}
    }

    log.info("pulling image on host", &[("image", image_ref)]);

    // The whole reference goes in fromImage: the daemon splits off the tag or digest itself.
    let pull = async {
        let mut progress = host_client.create_image(
            Some(CreateImageOptions {
                from_image: Some(image_ref.to_owned()),
                ..CreateImageOptions::default()
            }),
            None,
            None,
        );
        while let Some(message) = progress.next().await {
            message?;
        }
        Ok::<(), DockerError>(())
    };
    with_timeout(ctx, IMAGE_TRANSFER_TIMEOUT, pull)
        .await
        .map_err(|error| Error::new(format!("pull host image {image_ref:?}: {error}")))
}

// --- Teardown ---

/// The sweep rules for this process: now, this host, the configured window
/// ([`ENV_STALE_AFTER`], an hour by default) and a PID check on this host.
fn default_sweep_rules(self_id: &str, owner: &Owner) -> Result<SweepRules, Error> {
    let now = Timestamp::now();
    let stale_after = stale_after_from_env(ENV_STALE_AFTER, DEFAULT_STALE_AFTER, |key| {
        std::env::var(key).ok()
    })?;
    Ok(host::sweep_rules(now, stale_after, self_id, owner))
}

/// The sweep [`up`] runs before bring-up, on its own: the environments the rules for a run
/// `self_id` find abandoned are removed, every environment a failed run kept is left.
///
/// # Errors
///
/// No owner for this process, a bad [`ENV_STALE_AFTER`], or no host client.
pub async fn sweep(ctx: &Context, self_id: &str, log: &Logger) -> Result<(), Error> {
    let owner = current_owner()?;
    let rules = default_sweep_rules(self_id, &owner)?;
    let host_client = host_client()?;
    HOST_SWEEP
        .sweep_keeping(ctx, &host_client, &rules, KEEP_LABEL, log)
        .await;
    Ok(())
}

/// Removes every container (with its volumes) and network of the run `env_id` from the host.
///
/// # Errors
///
/// No host client, or every removal that failed, joined.
pub async fn cleanup(ctx: &Context, env_id: &str) -> Result<(), Error> {
    HOST_SWEEP.cleanup(ctx, &host_client()?, env_id).await
}
