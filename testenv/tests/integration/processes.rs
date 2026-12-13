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

//! The controller and agents a test runs, the black-box form of Go's `newController`,
//! `launchAgent`, `launchAgentPerNode` and `launchComposeAgent`
//! (`test/integration/helpers_{controller,agent}_test.go`): the binaries under test started by
//! the launcher, stopped when the test ends, their output logged when it failed.
//!
//! Unlike Go's in-process agent, the binary enrolls itself with the bootstrap token under the
//! hostname its Docker reports, and advertises its own protocol version (Go's `launchAgent`
//! advertises 0 unless `launchAgentAtProtocol` says otherwise).

use std::path::PathBuf;
use std::sync::Arc;
use std::time::Duration;

use testenv::Node;
use testenv::api::{AgentStatus, Api};
use testenv::launcher::{
    AgentEnv, AgentLaunch, Auth, ControllerLaunch, Options, Ping, Process, host_hostname,
};
use testenv::wait::poll_until;
use testenv_core::redact::Secret;

use crate::swarm::teardown_ctx;
use crate::testing::{Fatal, TestHandle, cluster, suite};

/// Go's `testBootstrapToken`.
pub const BOOTSTRAP_TOKEN: &str = "e2e-bootstrap-token";

/// Go's `inventoryWait`: how long the inventory gets to reflect what a test did.
pub const INVENTORY_WAIT: Duration = Duration::from_secs(30);

/// The Docker host of an agent whose Docker never answers: port 1 is reserved, so every
/// connection is refused (Go's `TestAgent_DockerUnavailableAtStartup`).
pub const UNAVAILABLE_DOCKER_HOST: &str = "tcp://127.0.0.1:1";

/// What a test needs of a controller that differs from the defaults: Go's `controllerOpts`, as
/// far as a config file can say it.
#[derive(Debug, Clone)]
pub struct ControllerOpts {
    /// The authentication mode; Go's default is `none` with the bootstrap token.
    pub auth: Auth,
    /// The liveness probe, when the test needs a faster one.
    pub ping: Option<Ping>,
    /// Sets `RUNHOLD_DEBUG_ENDPOINTS`, which gates `/api/_debug/audit`.
    pub debug_endpoints: bool,
    /// Go's `terminal`, `maintenance`, `notifications` and `registries` options, and the audit
    /// sinks Go's `auditor` option builds, as top-level YAML sections of the config
    /// (`terminal:\n  enabled: true\n`); never `server`, `db`, `auth`, nor `agents` with `ping`
    /// set.
    pub extra_config: String,
    /// The database file, for a test that restarts a controller on the state an earlier one
    /// left; `None` opens a fresh one.
    pub db_path: Option<PathBuf>,
    /// The port, for a test that restarts a controller where its agents still dial the first
    /// one; `None` takes a free one.
    pub port: Option<u16>,
}

impl Default for ControllerOpts {
    fn default() -> Self {
        Self {
            auth: Auth::None,
            ping: None,
            debug_endpoints: false,
            extra_config: String::new(),
            db_path: None,
            port: None,
        }
    }
}

/// The bootstrap token as a secret.
pub fn bootstrap_token() -> Secret {
    Secret::new(BOOTSTRAP_TOKEN)
}

/// Stops `process` when the test ends and logs what it printed if the test failed; `keep` (its
/// temporary directory) goes after it.
fn stop_on_cleanup<Keep: 'static>(
    test: &TestHandle,
    role: &'static str,
    process: Arc<Process>,
    keep: Keep,
) {
    let cleanup_t = test.clone();
    test.cleanup(move || async move {
        if let Err(error) = process.stop(&teardown_ctx()).await {
            cleanup_t.error(format!("stop {role}: {error}"));
        }
        if cleanup_t.failed() {
            cleanup_t.log(format!("{role} output:\n{}", process.output()));
        }
        drop(keep);
    });
}

/// Starts the controller under test with `opts` and returns its unauthenticated API; it is
/// stopped when the test ends.
pub async fn start_controller(test: &TestHandle, opts: &ControllerOpts) -> Result<Api, Fatal> {
    start_controller_process(test, opts)
        .await
        .map(|(api, _)| api)
}

/// [`start_controller`], also returning the process, for a test that stops it itself
/// ([`Process::stop`] sends SIGTERM, Go's `srv.Shutdown`); the cleanup then finds it stopped.
pub async fn start_controller_process(
    test: &TestHandle,
    opts: &ControllerOpts,
) -> Result<(Api, Arc<Process>), Fatal> {
    let launch = ControllerLaunch {
        binary: &suite().binaries.controller,
        bootstrap_token: bootstrap_token(),
        auth: opts.auth.clone(),
        ping: opts.ping,
        debug_endpoints: opts.debug_endpoints,
        extra_config: opts.extra_config.clone(),
        db_path: opts.db_path.clone(),
        port: opts.port,
        options: Options::default(),
    };
    let controller = launch
        .start(test.ctx())
        .await
        .map_err(|error| test.fatal(format!("start controller: {error}")))?;
    if !controller.launched.earlier.is_empty() {
        test.log(format!(
            "controller attempts before it started:\n{}",
            controller.launched.earlier
        ));
    }
    let mut api = Api::new(&controller.base_url).map_err(|error| test.fatal(error))?;
    if opts.debug_endpoints {
        api = api.with_debug_endpoints();
    }
    let process = Arc::new(controller.launched.process);
    stop_on_cleanup(test, "controller", Arc::clone(&process), controller.dir);
    Ok((api, process))
}

/// Where an agent runs: the Docker host it is given and the hostname it enrolls with.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct AgentTarget {
    /// Its `DOCKER_HOST`.
    pub docker_host: String,
    /// The hostname the controller lists it under.
    pub hostname: String,
}

impl AgentTarget {
    /// The agent of `node`: its daemon, its hostname.
    pub fn node(node: &Node) -> Self {
        Self {
            docker_host: node.docker_host.clone(),
            hostname: node.hostname.clone(),
        }
    }

    /// An agent whose Docker never answers ([`UNAVAILABLE_DOCKER_HOST`]): it enrolls under this
    /// host's name, as `os.Hostname` gives it.
    pub fn docker_unavailable() -> Self {
        Self {
            docker_host: UNAVAILABLE_DOCKER_HOST.to_owned(),
            hostname: host_hostname(),
        }
    }
}

/// What a test needs of an agent that differs from the defaults.
#[derive(Debug, Clone)]
pub struct AgentOpts {
    /// The status that makes it ready: online, or degraded for an unreachable Docker.
    pub ready_status: AgentStatus,
    /// [`AgentEnv::Compose`] for an agent that runs the Compose CLI (Go's `launchComposeAgent`).
    pub env: AgentEnv,
    /// Top-level YAML sections of its config (`compose_projects:`).
    pub extra_config: String,
    /// How long one start gets to reach `ready_status`.
    pub ready_timeout: Duration,
}

impl Default for AgentOpts {
    fn default() -> Self {
        Self {
            ready_status: AgentStatus::Online,
            env: AgentEnv::Cleared,
            extra_config: String::new(),
            ready_timeout: Options::default().ready_timeout,
        }
    }
}

/// Starts the agent under test on `node`, enrolling with the bootstrap token, and waits until
/// `api` lists it online; it is stopped when the test ends.
pub async fn start_agent(test: &TestHandle, api: &Api, node: &Node) -> Result<Arc<Process>, Fatal> {
    start_agent_on(test, api, &AgentTarget::node(node), &AgentOpts::default()).await
}

/// Starts the agent under test on `target` with `opts`, and waits until `api` lists it in
/// `opts.ready_status`; it is stopped when the test ends, or earlier by the returned process.
pub async fn start_agent_on(
    test: &TestHandle,
    api: &Api,
    target: &AgentTarget,
    opts: &AgentOpts,
) -> Result<Arc<Process>, Fatal> {
    let launch = AgentLaunch {
        binary: &suite().binaries.agent,
        controller_url: api.base_url().to_owned(),
        bootstrap_token: bootstrap_token(),
        docker_host: target.docker_host.clone(),
        hostname: target.hostname.clone(),
        ready_status: opts.ready_status,
        env: opts.env.clone(),
        extra_config: opts.extra_config.clone(),
        // The bearer `api` itself carries, so a controller in api_tokens mode lists the agent.
        api_token: api.token().cloned(),
        options: Options {
            ready_timeout: opts.ready_timeout,
            ..Options::default()
        },
    };
    let agent = launch.start(test.ctx()).await.map_err(|error| {
        test.fatal(format!(
            "start agent on {} ({}): {error}",
            target.hostname, target.docker_host
        ))
    })?;
    let process = Arc::new(agent.launched.process);
    stop_on_cleanup(test, "agent", Arc::clone(&process), agent.dir);
    Ok(process)
}

/// Go's `launchAgentPerNode`: an agent on every node of the cluster, then a wait until the
/// controller binds every node to one. A node-scoped action needs it: an agent claims only the
/// node it runs on, so a manager agent alone leaves the workers it reports with no agent.
pub async fn start_agents_per_node(test: &TestHandle, api: &Api) -> Result<(), Fatal> {
    for node in &cluster().nodes {
        start_agent(test, api, node).await?;
    }
    let want = cluster().nodes.len();
    eventually(
        test,
        INVENTORY_WAIT,
        &format!("every one of the {want} cluster nodes bound to an agent"),
        async || {
            let nodes = api.nodes(test.ctx()).await?;
            let bound = nodes.iter().filter(|node| node.agent_id.is_some()).count();
            if nodes.len() >= want && bound == nodes.len() {
                Ok(())
            } else {
                Err(format!("{bound} of {} listed nodes bound", nodes.len()))
            }
        },
    )
    .await
}

/// Go's `poll` with a fatal message: `check` until it passes within `timeout`.
pub async fn eventually(
    test: &TestHandle,
    timeout: Duration,
    what: &str,
    check: impl AsyncFnMut() -> Result<(), String>,
) -> Result<(), Fatal> {
    poll_until(test.ctx(), timeout, what, check)
        .await
        .map_err(|error| test.fatal(error))
}
