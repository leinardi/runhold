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
//! test (`RUNHOLD_TEST_{CONTROLLER,AGENT}_BINARY`, required, each proved the Rust build), run as
//! processes against a throwaway Swarm of `DinD` containers, and are checked through the API, the wire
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
//!
//! The run mode is read with the environment (`testenv::manifest`). With
//! `RUNHOLD_TEST_IDENTITY_ONLY=true` the run ends after the identity check, printing `identity
//! only`, before the sweep or the cluster. With `RUNHOLD_TEST_EXPECT_MANIFEST=<file>` the
//! selection must be exactly the manifest's tests, checked before the cluster comes up, and the
//! run fails unless each of them ran and passed and no other test ran. With
//! `RUNHOLD_TEST_SHARD=<k>/<n>` the run takes the kth of n parts of the selection (`testenv::shard`),
//! for a CI that runs the parts side by side; neither of the other two modes takes a shard.

mod agent_health;
mod auth;
mod cluster_smoke;
mod docker;
mod docker_names;
mod enrollment;
mod harness;
mod harness_helpers;
mod inventory;
mod processes;
mod swarm;
mod testing;
// Suite: logs, event stream, workloads, swap bytes.
mod events;
mod logs;
mod nocgroup;
mod swap_bytes;
mod workloads;
// Compose suites.
mod compose_cli;
mod compose_fixture;
mod compose_refresh;
mod container_health;
mod registry_client;
// Suite: actions, digest refresh, maintenance jobs, prune, inspect, engine inspect, legacy networks, stats.
mod actions;
mod digest_refresh;
mod inspect;
mod legacy_networks;
mod maintenance;
mod prune;
mod release;
mod resource_consumers;
mod resource_removal;
mod resume;
mod stats;
// Suite: terminal.
mod terminal;
mod terminal_sessions;
mod terminal_teardown;
// Suite: audit export.
mod audit_sink;
// Suite: notifications.
mod notifications;

use std::process::ExitCode;
use std::time::Duration;

use testenv::identity;
use testenv::launcher::Binaries;
use testenv::manifest::{IDENTITY_ONLY_LINE, Mode, run_recorded};
use testenv::shard::Shard;
use testenv::wait::go_duration;
use testenv::{Spec, cleanup_command, spec_from_env, up};
use testenv_core::run_filter::RunFilter;
use testenv_core::testing::{Output, Runner, RunnerConfig, TallyStyle, Test, TimeoutRule};
use tokio::time::Instant;

use crate::testing::{Suite, cluster, install, suite};

/// The runner's lines and exit codes: a negative `RUNHOLD_TEST_SUITE_TIMEOUT` is clamped to zero,
/// a test that starts after the deadline still runs (its waits fail on the dead context), and the
/// tally counts skipped tests apart: a skip on the go-controller/rust-agent cell leaves the M3
/// gate incomplete, so it must not read as a pass. The default is Go's `INTEGRATION_TIMEOUT`.
const RUNNER: RunnerConfig = RunnerConfig {
    prefix: "[it]",
    usage: "usage: integration [--run <pattern>]",
    timeout_env: "RUNHOLD_TEST_SUITE_TIMEOUT",
    default_timeout: Duration::from_mins(10),
    timeout_rule: TimeoutRule::Clamped,
    deadline_check: false,
    tally: TallyStyle::WithSkipped,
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
        name: "TestHarness_FakeAgentRefusedHello",
        run: |test| Box::pin(harness::fake_agent_refused_hello(test)),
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
        name: "TestAgent_DockerUnavailableAtStartup",
        run: |test| Box::pin(agent_health::docker_unavailable_at_startup(test)),
    },
    Test {
        name: "TestAgent_PingPongKeepsSessionOnline",
        run: |test| Box::pin(agent_health::ping_pong_keeps_session_online(test)),
    },
    Test {
        name: "TestHarness_SuiteHelpers",
        run: |test| Box::pin(harness_helpers::suite_helpers(test)),
    },
    Test {
        name: "TestDocker_NamesRefuseEscapedCharacters",
        run: |test| Box::pin(docker_names::names_refuse_escaped_characters(test)),
    },
    // Suite: logs, event stream, workloads, swap bytes.
    Test {
        name: "TestLogs_Basic",
        run: |test| Box::pin(logs::basic(test)),
    },
    Test {
        name: "TestLogs_TailSinceUntilAndDriver",
        run: |test| Box::pin(logs::tail_since_until_and_driver(test)),
    },
    Test {
        name: "TestLogs_Service",
        run: |test| Box::pin(logs::service(test)),
    },
    Test {
        name: "TestLogs_ServiceSinceUntil",
        run: |test| Box::pin(logs::service_since_until(test)),
    },
    Test {
        name: "TestLogs_ServiceUnreadableDriver",
        run: |test| Box::pin(logs::service_unreadable_driver(test)),
    },
    Test {
        name: "TestLogs_AgentOwn",
        run: |test| Box::pin(logs::agent_own(test)),
    },
    Test {
        name: "TestStream_InventoryEvents",
        run: |test| Box::pin(events::inventory_events(test)),
    },
    Test {
        name: "TestStream_DockerEvents",
        run: |test| Box::pin(events::docker_events(test)),
    },
    Test {
        name: "TestStream_ExecEventsAreNotForwarded",
        run: |test| Box::pin(events::exec_events_are_not_forwarded(test)),
    },
    Test {
        name: "TestStream_ContainerStartedAtAgentStartIsCollected",
        run: |test| Box::pin(events::container_started_at_agent_start_is_collected(test)),
    },
    Test {
        name: "TestWorkloads_ComposeProjection",
        run: |test| Box::pin(workloads::compose_projection(test)),
    },
    Test {
        name: "TestWorkloads_SwarmServiceCreatedAt",
        run: |test| Box::pin(workloads::swarm_service_created_at(test)),
    },
    Test {
        name: "TestSwapBytes_SurviveRestartAndRefresh",
        run: |test| Box::pin(swap_bytes::survive_restart_and_refresh(test)),
    },
    // Compose suites: the pinned plugin (compose_cli) and the digest refresh (compose_refresh).
    Test {
        name: "TestComposeCLI_ConfigHashIsStableAndDigestIndependent",
        run: |test| {
            Box::pin(compose_cli::config_hash_is_stable_and_digest_independent(
                test,
            ))
        },
    },
    Test {
        name: "TestComposeCLI_NameListsRenderNoEnvironment",
        run: |test| Box::pin(compose_cli::name_lists_render_no_environment(test)),
    },
    Test {
        name: "TestComposeCLI_ArgvNeutralizesExcludedHashFields",
        run: |test| Box::pin(compose_cli::argv_neutralizes_excluded_hash_fields(test)),
    },
    Test {
        name: "TestComposeCLI_ProfiledServiceIsAbsentWithoutItsProfile",
        run: |test| {
            Box::pin(compose_cli::profiled_service_is_absent_without_its_profile(
                test,
            ))
        },
    },
    Test {
        name: "TestComposeCLI_WildcardProfileEnumeratesEveryService",
        run: |test| Box::pin(compose_cli::wildcard_profile_enumerates_every_service(test)),
    },
    Test {
        name: "TestComposeCLI_UpCreatesMissingProjectResources",
        run: |test| Box::pin(compose_cli::up_creates_missing_project_resources(test)),
    },
    Test {
        name: "TestComposeCLI_VolumeIdentityMovesWhenReplaced",
        run: |test| Box::pin(compose_cli::volume_identity_moves_when_replaced(test)),
    },
    Test {
        name: "TestComposeCLI_PullNeedsInlineCredential",
        run: |test| Box::pin(compose_cli::pull_needs_inline_credential(test)),
    },
    Test {
        name: "TestComposeCLI_PinnedToolsSpeakToClusterDaemon",
        run: |test| Box::pin(compose_cli::pinned_tools_speak_to_cluster_daemon(test)),
    },
    Test {
        name: "TestCompose_DigestRefresh",
        run: |test| Box::pin(compose_refresh::digest_refresh(test)),
    },
    Test {
        name: "TestCompose_RefreshRefusesUnconfiguredProject",
        run: |test| Box::pin(compose_refresh::refresh_refuses_unconfigured_project(test)),
    },
    Test {
        name: "TestRegistry_PrivateRegistryClient",
        run: |test| Box::pin(registry_client::private_registry_client(test)),
    },
    // Suite: actions, digest refresh, prune, inspect, engine inspect, legacy networks, stats.
    Test {
        name: "TestActions_RestartRemove",
        run: |test| Box::pin(actions::restart_remove(test)),
    },
    Test {
        name: "TestActions_ProtectLabel",
        run: |test| Box::pin(actions::protect_label(test)),
    },
    Test {
        name: "TestActions_ContainerLifecycle",
        run: |test| Box::pin(actions::container_lifecycle(test)),
    },
    Test {
        name: "TestResources_ConsumerInventory",
        run: |test| Box::pin(resource_consumers::consumer_inventory(test)),
    },
    Test {
        name: "TestResources_ComposeProjectCountedOnce",
        run: |test| Box::pin(resource_consumers::compose_project_counted_once(test)),
    },
    Test {
        name: "TestActions_ResourceRemoval",
        run: |test| Box::pin(resource_removal::resource_removal(test)),
    },
    Test {
        name: "TestDigestRefresh_SwarmService",
        run: |test| Box::pin(digest_refresh::swarm_service(test)),
    },
    Test {
        name: "TestRelease_Detection",
        run: |test| Box::pin(release::detection(test)),
    },
    Test {
        name: "TestRelease_PrivateRegistry",
        run: |test| Box::pin(release::private_registry(test)),
    },
    Test {
        name: "TestMaintenance_Jobs",
        run: |test| Box::pin(maintenance::jobs(test)),
    },
    Test {
        name: "TestMaintenance_InterruptedRunsResume",
        run: |test| Box::pin(resume::interrupted_runs_resume(test)),
    },
    Test {
        name: "TestPrune_ScheduledJob",
        run: |test| Box::pin(prune::scheduled_job(test)),
    },
    Test {
        name: "TestPrune_LockedByDigestRefresh",
        run: |test| Box::pin(prune::locked_by_digest_refresh(test)),
    },
    Test {
        name: "TestPrune_NodeOnRequest",
        run: |test| Box::pin(prune::node_on_request(test)),
    },
    Test {
        name: "TestPrune_NodeOfflineAgentIsRefused",
        run: |test| Box::pin(prune::node_offline_agent_is_refused(test)),
    },
    Test {
        name: "TestContainerHealth_AnswersRedactedCappedProbes",
        run: |test| Box::pin(container_health::answers_redacted_capped_probes(test)),
    },
    Test {
        name: "TestInspect_RecordsNoAudit",
        run: |test| Box::pin(inspect::records_no_audit(test)),
    },
    Test {
        name: "TestEngineInspect_DescribesTheEngineOnAnyNode",
        run: |test| Box::pin(inspect::describes_the_engine_on_any_node(test)),
    },
    Test {
        name: "TestLegacyNetworks_ServiceUpdateRefused",
        run: |test| Box::pin(legacy_networks::service_update_refused(test)),
    },
    Test {
        name: "TestStats_OnDemand",
        run: |test| Box::pin(stats::on_demand(test)),
    },
    Test {
        name: "TestStats_NoCgroupAccounting",
        run: |test| Box::pin(stats::no_cgroup_accounting(test)),
    },
    // Suite: terminal.
    Test {
        name: "TestTerminal_Session",
        run: |test| Box::pin(terminal::session(test)),
    },
    Test {
        name: "TestTerminal_DetachedSessions",
        run: |test| Box::pin(terminal_sessions::detached_sessions(test)),
    },
    Test {
        name: "TestTerminal_StopLeavesNoShell",
        run: |test| Box::pin(terminal_teardown::stop_leaves_no_shell(test)),
    },
    // Suite: audit export.
    Test {
        name: "TestAudit_WebhookSink",
        run: |test| Box::pin(audit_sink::webhook_sink(test)),
    },
    // Suite: notifications.
    Test {
        name: "TestNotifications_WebhookBatchAndDedup",
        run: |test| Box::pin(notifications::webhook_batch_and_dedup(test)),
    },
    Test {
        name: "TestNotifications_ServiceUpdateFailed",
        run: |test| Box::pin(notifications::service_update_failed(test)),
    },
];

fn main() -> ExitCode {
    let runner = Runner::new(RUNNER);
    let args: Vec<String> = std::env::args().skip(1).collect();
    let (filter, tests) = match runner.select(&args, TESTS) {
        Ok(selected) => selected,
        Err(code) => return ExitCode::from(code),
    };
    let mode = match run_mode(&filter, &tests) {
        Ok(mode) => mode,
        Err(message) => {
            runner.say(&message);
            return ExitCode::FAILURE;
        }
    };
    let tests = match shard_of(&runner, &mode, tests) {
        Ok(tests) => tests,
        Err(message) => {
            runner.say(&message);
            return ExitCode::FAILURE;
        }
    };
    let runtime = match runner.runtime() {
        Ok(runtime) => runtime,
        Err(code) => return ExitCode::from(code),
    };
    runtime.block_on(run_suite(&runner, filter, &tests, &mode))
}

/// The shard of the selected `tests` the environment names, or all of them without one.
fn shard_of<'tests>(
    runner: &Runner,
    mode: &Mode,
    tests: Vec<&'tests Test>,
) -> Result<Vec<&'tests Test>, String> {
    // Lossy, as in run_mode.
    let getenv =
        |key: &str| std::env::var_os(key).map(|value| value.to_string_lossy().into_owned());
    let Some(shard) = Shard::from_env(getenv, mode).map_err(|error| error.to_string())? else {
        return Ok(tests);
    };
    let part = shard.select(&tests).map_err(|error| error.to_string())?;
    runner.say(&format!(
        "shard {shard}: {} of the {} selected tests",
        part.len(),
        tests.len()
    ));
    Ok(part)
}

/// The run mode from the environment, checked against the selection: identity only takes no
/// `--run` (it runs no test, so a pattern would go unanswered), and a manifest must be exactly
/// what `--run` selected.
fn run_mode(filter: &RunFilter, tests: &[&Test]) -> Result<Mode, String> {
    let known: Vec<&str> = TESTS.iter().map(|test| test.name).collect();
    // Lossy, so a value that is not Unicode is refused rather than read as unset.
    let getenv =
        |key: &str| std::env::var_os(key).map(|value| value.to_string_lossy().into_owned());
    let mode = Mode::from_env(getenv, &known).map_err(|error| error.to_string())?;
    match &mode {
        Mode::Suite => {}
        Mode::IdentityOnly => {
            if !filter.pattern().is_empty() {
                return Err(format!(
                    "{}=true runs no test, so --run {:?} cannot be met",
                    testenv::manifest::ENV_IDENTITY_ONLY,
                    filter.pattern()
                ));
            }
        }
        Mode::Manifest(manifest) => {
            let selected: Vec<&str> = tests.iter().map(|test| test.name).collect();
            manifest
                .check_selection(&selected)
                .map_err(|error| error.to_string())?;
        }
    }
    Ok(mode)
}

async fn run_suite(runner: &Runner, filter: RunFilter, tests: &[&Test], mode: &Mode) -> ExitCode {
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
    if *mode == Mode::IdentityOnly {
        // Unprefixed, the whole line, so the matrix target can tell this mode ran.
        Output::stderr().say(IDENTITY_ONLY_LINE);
        return ExitCode::SUCCESS;
    }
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
    let (tally, outcomes) = run_recorded(runner, tests, &suite().ctx, &filter).await;
    let mut failed = tally.failed > 0;
    if let Mode::Manifest(manifest) = mode {
        match manifest.check_outcomes(&outcomes) {
            Ok(()) => runner.say(&format!(
                "manifest {}: every listed test ran and passed",
                manifest.path().display()
            )),
            Err(error) => {
                runner.say(&error.to_string());
                failed = true;
            }
        }
    }

    if failed && keep_on_failure {
        runner.say(&format!(
            "tests failed; keeping cluster {env_id} (manager {}). Clean up with:\n  {}",
            cluster().manager.docker_host,
            cleanup_command(&env_id)
        ));
        return ExitCode::FAILURE;
    }

    let teardown = swarm::teardown_ctx();
    let mut code = if failed {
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

/// The binaries and settings of the run, after the binaries under test have proved their identity
/// as the Rust builds of their roles: each one's path and sha256 is printed, and a mismatch fails
/// the run.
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
                "{}: {} (sha256 {})",
                checked.role.as_str(),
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
