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

//! The gate, the command and its envelope, and quiescence (`exec_test.go`).
//!
//! Every test that runs a script holds the crate's spawning lock (see
//! [`spawning`](crate::test_support::spawning)), as Go keeps its forking tests sequential.

use std::collections::BTreeMap;
use std::path::Path;
use std::sync::Arc;
use std::sync::atomic::{AtomicUsize, Ordering};
use std::time::Duration;

use runhold_docker::CallContext;
use rustix::process::{Pid, test_kill_process};

use super::super::{
    Escalation, Execution, FailureKind, Gate, Invocation, Quiescence, Reason, Target, Termination,
    execute,
};
use super::{spawning, text, write};
use crate::config::ComposeProject;

fn target(service: &str) -> Target {
    Target {
        project: "media".to_owned(),
        service: service.to_owned(),
    }
}

/// An invocation of `plugin` for one instance of `web`, in `dir`.
fn invocation(plugin: &str, dir: &Path) -> Invocation {
    Invocation {
        plugin: plugin.to_owned(),
        project: ComposeProject {
            project_name: "media".to_owned(),
            working_dir: dir.to_path_buf(),
            ..ComposeProject::default()
        },
        service: "web".to_owned(),
        scale: 1,
        docker_host: "unix:///var/run/docker.sock".to_owned(),
        docker_config_dir: String::new(),
        escalation: Escalation::default(),
    }
}

/// Go: `TestGateRefusesADuplicateRatherThanQueueingIt`
#[test]
fn gate_refuses_a_duplicate_rather_than_queueing_it() {
    let gate = Gate::new();
    let claim = gate.acquire(&target("web")).expect("the first claim");

    // Immediately, not after a wait: the assertion is that this returns at all.
    let refusal = gate.acquire(&target("web")).expect_err("a duplicate claim");
    assert_eq!(refusal.reason(), Reason::RefreshInFlight);

    // Another service on the same node is a different operation.
    drop(gate.acquire(&target("db")).expect("a different service"));

    drop(claim);
    // Released, including after a forced kill: a claim that outlived the operation would refuse
    // every later refresh of that service until the agent restarted.
    drop(
        gate.acquire(&target("web"))
            .expect("a claim after the release"),
    );
}

/// Go: `TestChildEnvironmentIsConstructedAndPinned`
///
/// Go sets `COMPOSE_FILE`, `COMPOSE_PROFILES`, `DOCKER_CONTEXT`, `HOME` and a disagreeing
/// `DOCKER_HOST` in its own environment first; setting a variable is `unsafe` in Rust 2024 and
/// this crate forbids `unsafe`, so the test checks that no variable of the test process's own
/// environment (`HOME`, cargo's `CARGO_*`) reaches the child.
#[tokio::test]
async fn child_environment_is_constructed_and_pinned() {
    let _spawning = spawning().await;
    let dir = tempfile::tempdir().expect("a temporary directory");
    let out = dir.path().join("env.txt");
    let plugin = dir.path().join("docker-compose");
    write(
        &plugin,
        &format!("#!/bin/sh\nenv > {}\n", out.display()),
        0o700,
    );
    let mut run = invocation(&text(&plugin), dir.path());
    run.docker_host = "unix:///run/user/1000/docker.sock".to_owned();
    run.docker_config_dir = "/etc/runhold/docker".to_owned();

    execute(&CallContext::new(), &run)
        .await
        .expect("the plugin runs");

    let raw = std::fs::read_to_string(&out).expect("the child's environment");
    let env: BTreeMap<&str, &str> = raw
        .lines()
        .filter_map(|line| line.split_once('='))
        .collect();
    // The agent's own endpoint, not the default one: a child left to its defaults would mutate
    // another engine than the one Runhold inspected.
    assert_eq!(
        env.get("DOCKER_HOST"),
        Some(&"unix:///run/user/1000/docker.sock")
    );
    assert_eq!(env.get("DOCKER_CONFIG"), Some(&"/etc/runhold/docker"));
    assert!(env.get("PATH").is_some_and(|path| !path.is_empty()));
    // The shell itself sets PWD (and some shells SHLVL and `_`) for the commands it runs.
    for (name, _) in std::env::vars_os() {
        let name = name.to_string_lossy();
        if [
            "PATH",
            "PWD",
            "OLDPWD",
            "SHLVL",
            "_",
            "DOCKER_HOST",
            "DOCKER_CONFIG",
        ]
        .contains(&name.as_ref())
        {
            continue;
        }
        assert!(
            !env.contains_key(name.as_ref()),
            "{name} was inherited; the child's environment is meant to be constructed"
        );
    }
}

/// Go: `TestChildEnvironmentRefusesAnEndpointItCannotPin`
#[tokio::test]
async fn child_environment_refuses_an_endpoint_it_cannot_pin() {
    let dir = tempfile::tempdir().expect("a temporary directory");
    for host in ["", "tcp://10.0.0.1:2376", "ssh://node", "unix://"] {
        let mut run = invocation("/nonexistent", dir.path());
        run.docker_host = host.to_owned();

        let refusal = execute(&CallContext::new(), &run).await.expect_err(host);

        assert_eq!(
            refusal.reason(),
            Reason::DaemonEndpointUnsupported,
            "{host:?}"
        );
    }
}

/// Go: `TestExecuteBuildsTheOnlyCommandItMayRun`
#[tokio::test]
async fn execute_builds_the_only_command_it_may_run() {
    let _spawning = spawning().await;
    let dir = tempfile::tempdir().expect("a temporary directory");
    let out = dir.path().join("argv.txt");
    let plugin = dir.path().join("docker-compose");
    write(
        &plugin,
        &format!("#!/bin/sh\nprintf '%s\\n' \"$@\" > {}\n", out.display()),
        0o700,
    );
    let mut run = invocation(&text(&plugin), dir.path());
    run.scale = 2;

    execute(&CallContext::new(), &run)
        .await
        .expect("the plugin runs");

    let joined = std::fs::read_to_string(&out)
        .expect("the recorded argv")
        .lines()
        .filter(|line| !line.is_empty())
        .collect::<Vec<_>>()
        .join(" ");
    for want in [
        "--project-name media",
        "up --detach --pull always --no-deps --no-build --scale web=2 web",
    ] {
        assert!(joined.contains(want), "argv {joined:?} is missing {want:?}");
    }
    // The two that would turn a digest refresh into something else, and the render that would
    // resolve every environment value and file-backed secret the project references.
    for forbidden in ["--force-recreate", "--remove-orphans", "--format", "config"] {
        assert!(
            !joined.contains(forbidden),
            "argv {joined:?} carries {forbidden:?}"
        );
    }
}

/// Go: `TestExecuteRefusesAnIncompleteInvocation` (its subtests are the rows; Go's "a negative
/// count" has no Rust form, since the count is a `usize`)
#[tokio::test]
async fn execute_refuses_an_incomplete_invocation() {
    let dir = tempfile::tempdir().expect("a temporary directory");
    for (name, service, scale) in [("no service", "", 1), ("no frozen count", "web", 0)] {
        let mut run = invocation("/nonexistent", dir.path());
        run.service = service.to_owned();
        run.scale = scale;

        let answer = execute(&CallContext::new(), &run).await;

        assert!(answer.is_err(), "{name}: {answer:?} is not a refusal");
    }
}

/// Go: `TestExecuteRefusesAServiceNameThatIsNotOne`
#[tokio::test]
async fn execute_refuses_a_service_name_that_is_not_one() {
    let dir = tempfile::tempdir().expect("a temporary directory");
    for service in ["--force-recreate", "-v", "web service", "web/api"] {
        let mut run = invocation("/usr/bin/true", dir.path());
        run.service = service.to_owned();

        let refusal = execute(&CallContext::new(), &run).await.expect_err(service);

        assert_eq!(refusal.reason(), Reason::NoTargetService, "{service:?}");
    }
}

/// Go: `TestExecuteRefusesAPluginItDidNotResolve`
#[tokio::test]
async fn execute_refuses_a_plugin_it_did_not_resolve() {
    let dir = tempfile::tempdir().expect("a temporary directory");

    let refusal = execute(
        &CallContext::new(),
        &invocation("docker-compose", dir.path()),
    )
    .await
    .expect_err("a relative plugin ran");

    assert_eq!(refusal.reason(), Reason::CliUnavailable);
}

/// Runs a shell script as though it were the pinned plugin (`execute`): what is under test is the
/// envelope around it, not Compose.
async fn run_script(script: &str, budget: Duration) -> Execution {
    let _spawning = spawning().await;
    let dir = tempfile::tempdir().expect("a temporary directory");
    let plugin = dir.path().join("docker-compose");
    write(&plugin, &format!("#!/bin/sh\n{script}"), 0o700);
    let mut run = invocation(&text(&plugin), dir.path());
    // Short enough that a child ignoring SIGTERM is escalated within a test's patience.
    run.escalation = Escalation {
        budget,
        grace: Duration::from_millis(200),
        reap: Duration::from_millis(200),
    };
    execute(&CallContext::new(), &run)
        .await
        .expect("the plugin runs")
}

/// Go: `TestExecuteReportsACleanRun`
#[tokio::test]
async fn execute_reports_a_clean_run() {
    let result = run_script("exit 0\n", Duration::from_secs(60)).await;

    assert_eq!(result.termination, Termination::Completed);
    assert_eq!(result.exit_code, 0);
    assert_eq!(result.failure, FailureKind::None);
    assert!(!result.indeterminate(), "a process that exited on its own");
}

/// Go: `TestExecuteClassifiesAFailureWithoutKeepingItsText` (its subtests are the rows)
#[tokio::test]
async fn execute_classifies_a_failure_without_keeping_its_text() {
    for (name, stderr, want) in [
        (
            "registry auth",
            "Error response from daemon: unauthorized",
            FailureKind::RegistryAuth,
        ),
        (
            "image not found",
            "manifest unknown",
            FailureKind::ImageNotFound,
        ),
        (
            "registry unreachable",
            "dial tcp: no such host",
            FailureKind::RegistryUnreachable,
        ),
        (
            "service not found",
            "no such service: web",
            FailureKind::ServiceNotFound,
        ),
        (
            "daemon unreachable",
            "Cannot connect to the Docker daemon at unix:///var/run/docker.sock",
            FailureKind::DaemonUnreachable,
        ),
        (
            "anything else",
            "something nobody has vetted",
            FailureKind::Unclassified,
        ),
    ] {
        // The secret is in the stderr the plugin prints; nothing in Execution may carry it.
        let script = format!("echo '{stderr} token=SUPERSECRET' >&2\nexit 1\n");

        let result = run_script(&script, Duration::from_secs(60)).await;

        assert_eq!(result.failure, want, "{name}");
        assert_eq!(result.exit_code, 1, "{name}: the CLI's own exit code");
    }
}

/// Go: `TestExecuteKillsTheWholeProcessGroup`
#[tokio::test]
async fn execute_kills_the_whole_process_group() {
    let dir = tempfile::tempdir().expect("a temporary directory");
    let pid_file = dir.path().join("grandchild.pid");
    // A descendant that outlives its parent unless the whole group is signalled.
    let script = format!("sleep 300 &\necho $! > {}\nsleep 300\n", pid_file.display());

    let result = run_script(&script, Duration::from_millis(300)).await;

    assert_eq!(result.termination, Termination::Forced);
    // Killing the client does not stop the daemon: permanently indeterminate.
    assert!(
        result.indeterminate(),
        "a forced kill was reported knowable"
    );
    assert_eq!(result.failure, FailureKind::Timeout);
    let pid: i32 = std::fs::read_to_string(&pid_file)
        .expect("the descendant's pid")
        .trim()
        .parse()
        .expect("a pid");
    let pid = Pid::from_raw(pid).expect("a positive pid");
    // Signal 0 tests for existence: the descendant must be gone, not merely orphaned.
    let deadline = tokio::time::Instant::now() + Duration::from_secs(2);
    while test_kill_process(pid).is_ok() {
        assert!(
            tokio::time::Instant::now() < deadline,
            "the plugin's descendant (pid {pid:?}) is still there"
        );
        tokio::time::sleep(Duration::from_millis(10)).await;
    }
}

/// Go: `TestExecuteEscalatesToSIGKILL`
#[tokio::test]
async fn execute_escalates_to_sigkill() {
    // `trap '' TERM` makes the shell ignore SIGTERM, so only the SIGKILL after the grace ends it.
    let script = "trap '' TERM\nwhile true; do sleep 0.05; done\n";
    let budget = Duration::from_millis(200);
    let start = tokio::time::Instant::now();

    let result = run_script(script, budget).await;

    assert_eq!(result.termination, Termination::Forced);
    assert!(
        result.indeterminate(),
        "a forced kill was reported knowable"
    );
    // It outlived the grace period: the SIGTERM was ignored and the SIGKILL ended it.
    let elapsed = start.elapsed();
    assert!(
        elapsed >= budget + Duration::from_millis(200),
        "it ended after {elapsed:?}, too soon to have gone through the grace period"
    );
}

/// Go: `TestExecuteReportsAStartFailureAsKnowable`
#[tokio::test]
async fn execute_reports_a_start_failure_as_knowable() {
    let dir = tempfile::tempdir().expect("a temporary directory");
    let plugin = text(&dir.path().join("not-a-binary"));
    // The spawn forks before its exec fails, so it takes the lock every forking test takes.
    let _spawning = spawning().await;

    let result = execute(&CallContext::new(), &invocation(&plugin, dir.path()))
        .await
        .expect("a start failure is an execution");

    assert_eq!(result.failure, FailureKind::StartFailed);
    assert_eq!(result.exit_code, -1);
    assert!(!result.indeterminate(), "a process that never ran");
}

/// Go: `TestQuiescenceBoundsWaitingWithoutEstablishingAnything` (its three subtests are the three
/// waits)
#[tokio::test(start_paused = true)]
async fn quiescence_bounds_waiting_without_establishing_anything() {
    let quiescence = Quiescence {
        window: Duration::from_secs(1),
        interval: Duration::from_millis(1),
        stable: 3,
    };
    let cx = CallContext::new();

    let settled = quiescence
        .wait(&cx, || async { Ok::<_, ()>("same".to_owned()) })
        .await;
    assert!(settled, "identical samples did not count as settled");

    let calls = Arc::new(AtomicUsize::new(0));
    let changing = quiescence
        .wait(&cx, || {
            let calls = Arc::clone(&calls);
            async move { Ok::<_, ()>(calls.fetch_add(1, Ordering::Relaxed).to_string()) }
        })
        .await;
    assert!(!changing, "changing samples were reported as settled");

    // Otherwise a gap in observation would be bridged by the answers either side of it.
    let unobservable = quiescence
        .wait(&cx, || async { Err::<String, _>(()) })
        .await;
    assert!(
        !unobservable,
        "an unobservable target was reported as settled"
    );
}
