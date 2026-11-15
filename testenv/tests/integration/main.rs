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
 * Adapted from swarm-scheduler-exporter/testenv/tests/integration/main.rs at 2b6846a0f521, originally MIT, Copyright (c) 2026 Roberto Leinardi.
 */

//! The black-box integration suite (`harness = false`): the controller and agent binaries under
//! test, each `go` or `rust` (`RUNHOLD_TEST_IMPL_{CONTROLLER,AGENT}`, required), run as processes
//! against a throwaway Swarm of `DinD` containers, and are checked through the API, the wire
//! protocol and Docker only.
//!
//! Setup runs in this order: the environment is read, each binary's identity is proved (a
//! mismatch fails the run, never skips it), the keep-aware sweep removes what earlier runs
//! abandoned, and the cluster comes up. As Go's `TestMain`, one cluster serves the whole run and
//! is torn down after the last test on a context of its own, so teardown still runs after the
//! suite deadline (`RUNHOLD_TEST_SUITE_TIMEOUT`, default 10m) or an interrupt. With
//! `RUNHOLD_TEST_KEEP_ON_FAILURE=true` a failed run keeps it: the cleanup command is printed and
//! the run exits non-zero. Tests run one after another and keep their Go names; `--run <pattern>`
//! selects them with Go's `-run` semantics, and a pattern that selects no test fails the run.

mod auth;
mod cluster_smoke;
mod docker_names;
mod enrollment;
mod harness;
mod inventory;
mod processes;
mod swarm;
mod testing;

use std::process::ExitCode;
use std::time::Duration;

use testenv::identity;
use testenv::launcher::Binaries;
use testenv::wait::go_duration;
use testenv::{Spec, cleanup_command, spec_from_env, up};
use testenv_core::run_filter::RunFilter;
use testenv_core::testing::{Runner, RunnerConfig, TallyStyle, Test, TimeoutRule};
use tokio::time::Instant;

use crate::testing::{Suite, cluster, install, suite};

/// The runner's lines and exit codes: a negative `RUNHOLD_TEST_SUITE_TIMEOUT` is clamped to zero,
/// a test that starts after the deadline still runs (its waits fail on the dead context), and a
/// skipped test counts as passed. The default is Go's `INTEGRATION_TIMEOUT`.
const RUNNER: RunnerConfig = RunnerConfig {
    prefix: "[it]",
    usage: "usage: integration [--run <pattern>]",
    timeout_env: "RUNHOLD_TEST_SUITE_TIMEOUT",
    default_timeout: Duration::from_mins(10),
    timeout_rule: TimeoutRule::Clamped,
    deadline_check: false,
    tally: TallyStyle::PassedFailed,
};

/// Every test, in the order they run.
const TESTS: &[Test] = &[
    Test {
        name: "TestCluster_SwarmSmoke",
        run: |test| Box::pin(cluster_smoke::swarm_smoke(test)),
    },
    Test {
        name: "TestHarness_SweepKeepsRetained",
        run: |test| Box::pin(harness::sweep_keeps_retained(test)),
    },
    Test {
        name: "TestHarness_FakeAgentHello",
        run: |test| Box::pin(harness::fake_agent_hello(test)),
    },
    Test {
        name: "TestController_Healthz",
        run: |test| Box::pin(enrollment::controller_healthz(test)),
    },
    Test {
        name: "TestAgent_Enrollment",
        run: |test| Box::pin(enrollment::agent_enrollment(test)),
    },
    Test {
        name: "TestAuth_RolesAndTokens",
        run: |test| Box::pin(auth::roles_and_tokens(test)),
    },
    Test {
        name: "TestInventory_NodesAndAudit",
        run: |test| Box::pin(inventory::nodes_and_audit(test)),
    },
    Test {
        name: "TestInventory_Read",
        run: |test| Box::pin(inventory::read(test)),
    },
    Test {
        name: "TestInventory_ContainerState",
        run: |test| Box::pin(inventory::container_state(test)),
    },
    Test {
        name: "TestInventory_MovedTagKeepsDeclaredReference",
        run: |test| Box::pin(inventory::moved_tag_keeps_declared_reference(test)),
    },
    Test {
        name: "TestDocker_NamesRefuseEscapedCharacters",
        run: |test| Box::pin(docker_names::names_refuse_escaped_characters(test)),
    },
];

fn main() -> ExitCode {
    let runner = Runner::new(RUNNER);
    let args: Vec<String> = std::env::args().skip(1).collect();
    let (filter, tests) = match runner.select(&args, TESTS) {
        Ok(selected) => selected,
        Err(code) => return ExitCode::from(code),
    };
    let runtime = match runner.runtime() {
        Ok(runtime) => runtime,
        Err(code) => return ExitCode::from(code),
    };
    runtime.block_on(run_suite(&runner, filter, &tests))
}

async fn run_suite(runner: &Runner, filter: RunFilter, tests: &[&Test]) -> ExitCode {
    // The suite context: ends at the deadline, or on SIGINT or SIGTERM, so the waits return and
    // teardown runs instead of the process being killed mid-test.
    let ctx = match runner
        .suite_timeout(|key| std::env::var(key).ok())
        .and_then(|timeout| runner.suite_context(timeout))
    {
        Ok(ctx) => ctx,
        Err(code) => return ExitCode::from(code),
    };
    let (binaries, spec) = match checked_spec(runner).await {
        Ok(checked) => checked,
        Err(code) => return code,
    };
    let env_id = spec.env_id.clone();
    let keep_on_failure = spec.keeps_on_failure();

    let started = Instant::now();
    let up_cluster = match up(&ctx, spec).await {
        Ok(cluster) => cluster,
        Err(error) => {
            runner.say(&format!("cluster up: {error}"));
            if keep_on_failure {
                runner.say(&format!(
                    "bring-up failed; keeping environment {env_id}. Clean up with:\n  {}",
                    cleanup_command(&env_id)
                ));
            }
            return ExitCode::FAILURE;
        }
    };
    runner.say(&format!(
        "cluster {env_id} up in {} ({} nodes)",
        go_duration(Duration::from_millis(
            u64::try_from(started.elapsed().as_millis()).unwrap_or(u64::MAX)
        )),
        up_cluster.nodes.len()
    ));
    let swarm = match up_cluster.manager.client() {
        Ok(client) => client,
        Err(error) => {
            runner.say(&format!("manager client: {error}"));
            if !keep_on_failure && let Err(down) = up_cluster.down(&swarm::teardown_ctx()).await {
                runner.say(&format!(
                    "cluster down: {down}\nClean up with:\n  {}",
                    cleanup_command(&env_id)
                ));
            }
            return ExitCode::FAILURE;
        }
    };
    install(Suite {
        cluster: up_cluster,
        swarm,
        binaries,
        ctx: ctx.clone(),
    });

    // Each test stops the controllers and agents it launched in its own cleanup, so every
    // process is gone here, whichever branch follows.
    let failed = runner.run_tests(tests, &suite().ctx, &filter).await.failed;

    if failed > 0 && keep_on_failure {
        runner.say(&format!(
            "tests failed; keeping cluster {env_id} (manager {}). Clean up with:\n  {}",
            cluster().manager.docker_host,
            cleanup_command(&env_id)
        ));
        return ExitCode::FAILURE;
    }

    let teardown = swarm::teardown_ctx();
    let mut code = if failed > 0 {
        ExitCode::FAILURE
    } else {
        ExitCode::SUCCESS
    };
    if let Err(error) = cluster().down(&teardown).await {
        runner.say(&format!(
            "cluster down: {error}\nClean up with:\n  {}",
            cleanup_command(&env_id)
        ));
        code = ExitCode::FAILURE;
    } else if let Err(message) = harness::assert_nothing_left(&teardown, cluster()).await {
        runner.say(&format!("cluster down left resources behind: {message}"));
        code = ExitCode::FAILURE;
    }
    code
}

/// The binaries and settings of the run, after the binaries under test have proved their identity: each one's
/// implementation and sha256 is printed, and a mismatch fails the run.
async fn checked_spec(runner: &Runner) -> Result<(Binaries, Spec), ExitCode> {
    let binaries = match Binaries::from_lookup(|key| std::env::var(key).ok()) {
        Ok(binaries) => binaries,
        Err(error) => {
            runner.say(&format!("binaries under test: {error}"));
            return Err(ExitCode::FAILURE);
        }
    };
    let spec = match spec_from_env(|key| std::env::var(key).ok()) {
        Ok(spec) => spec,
        Err(error) => {
            runner.say(&format!("spec from env: {error}"));
            return Err(ExitCode::FAILURE);
        }
    };
    for binary in [&binaries.controller, &binaries.agent] {
        match identity::check(binary).await {
            Ok(checked) => runner.say(&format!(
                "{} {}: {} (sha256 {})",
                checked.role.as_str(),
                checked.implementation.as_str(),
                binary.path.display(),
                checked.sha256
            )),
            Err(error) => {
                runner.say(&format!("identity: {error}"));
                return Err(ExitCode::FAILURE);
            }
        }
    }
    Ok((binaries, spec))
}
