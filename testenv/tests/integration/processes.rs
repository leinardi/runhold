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

//! The controller and agents a test runs, the black-box form of Go's `newController` and
//! `launchAgent` (`test/integration/helpers_{controller,agent}_test.go`): the binaries under test
//! started by the launcher, stopped when the test ends, their output logged when it failed.

use std::time::Duration;

use testenv::Node;
use testenv::api::Api;
use testenv::launcher::{AgentLaunch, Auth, ControllerLaunch, Options, Ping, Process};
use testenv::wait::poll_until;
use testenv_core::redact::Secret;

use crate::swarm::teardown_ctx;
use crate::testing::{Fatal, TestHandle, suite};

/// Go's `testBootstrapToken`.
pub const BOOTSTRAP_TOKEN: &str = "e2e-bootstrap-token";

/// Go's `inventoryWait`: how long the inventory gets to reflect what a test did.
pub const INVENTORY_WAIT: Duration = Duration::from_secs(30);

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
}

impl Default for ControllerOpts {
    fn default() -> Self {
        Self {
            auth: Auth::None,
            ping: None,
            debug_endpoints: false,
        }
    }
}

/// The bootstrap token as a secret.
pub fn bootstrap_token() -> Secret {
    Secret::new(BOOTSTRAP_TOKEN)
}

/// Stops `process` when the test ends and logs what it printed if the test failed.
fn stop_on_cleanup<Keep: 'static>(
    test: &TestHandle,
    role: &'static str,
    process: Process,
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
    let launch = ControllerLaunch {
        binary: &suite().binaries.controller,
        bootstrap_token: bootstrap_token(),
        auth: opts.auth.clone(),
        ping: opts.ping,
        debug_endpoints: opts.debug_endpoints,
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
    let api = Api::new(&controller.base_url).map_err(|error| test.fatal(error))?;
    stop_on_cleanup(
        test,
        "controller",
        controller.launched.process,
        controller.dir,
    );
    Ok(api)
}

/// Starts the agent under test on `node`, enrolling with the bootstrap token, and waits until
/// `api` lists it online; it is stopped when the test ends.
pub async fn start_agent(test: &TestHandle, api: &Api, node: &Node) -> Result<(), Fatal> {
    let launch = AgentLaunch {
        binary: &suite().binaries.agent,
        controller_url: api.base_url().to_owned(),
        bootstrap_token: bootstrap_token(),
        docker_host: node.docker_host.clone(),
        hostname: node.hostname.clone(),
        options: Options::default(),
    };
    let agent = launch
        .start(test.ctx())
        .await
        .map_err(|error| test.fatal(format!("start agent on {}: {error}", node.name)))?;
    stop_on_cleanup(test, "agent", agent.launched.process, agent.dir);
    Ok(())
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
