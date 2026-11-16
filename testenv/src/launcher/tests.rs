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

//! The launcher's controls, on stub binaries: shell scripts run by `/bin/sh` (an executed script
//! freshly written by a multi-threaded test can fail with `ETXTBSY`) and `/usr/bin/env`.

use std::collections::{BTreeSet, HashMap};
use std::path::{Path, PathBuf};
use std::time::Duration;

use testenv_core::context::Context;
use testenv_core::redact::Secret;

use super::{
    ApiToken, Auth, Binaries, Binary, Command, ControllerLaunch, Implementation, Options, Ping,
    Process, Ready, Role, free_port, launch, local_addr,
};
use crate::wait::poll_until;

const SHORT: Options = Options {
    attempts: 2,
    ready_timeout: Duration::from_secs(1),
    stop_grace: Duration::from_millis(300),
};

fn script(dir: &Path, name: &str, body: &str) -> PathBuf {
    let path = dir.join(name);
    std::fs::write(&path, body).unwrap();
    path
}

/// A URL nothing answers on.
fn nobody() -> Ready {
    Ready::Http {
        url: format!("http://127.0.0.1:{}/readyz", free_port().unwrap()),
    }
}

/// A child sees only the variables its launch sets: no `RUNHOLD_TEST_*` variable, nothing from
/// this process's environment, and a `RUNHOLD_TEST_*` variable cannot even be set.
#[tokio::test]
async fn the_child_sees_only_the_launch_s_variables() {
    let ctx = Context::background();
    let error = launch(&ctx, SHORT, |_| {
        let command = Command::new("/usr/bin/env", "agent")
            .env("DOCKER_HOST", "tcp://127.0.0.1:1")?
            .env("RUNHOLD_DEBUG_ENDPOINTS", "true")?;
        Ok((command, nobody()))
    })
    .await
    .unwrap_err()
    .to_string();
    assert!(error.contains("did not start in 2 attempts"), "{error}");
    let printed: BTreeSet<&str> = error
        .lines()
        .filter(|line| !line.starts_with("---") && line.contains('='))
        .collect();
    assert_eq!(
        printed,
        BTreeSet::from([
            "DOCKER_HOST=tcp://127.0.0.1:1",
            "RUNHOLD_DEBUG_ENDPOINTS=true"
        ]),
        "{error}"
    );

    let refused = Command::new("/usr/bin/env", "agent")
        .env("RUNHOLD_TEST_IMPL_AGENT", "go")
        .unwrap_err()
        .to_string();
    assert!(
        refused.contains("never reach a binary under test"),
        "{refused}"
    );
}

/// A child that ignores SIGTERM is killed once the grace period has passed.
#[tokio::test]
async fn a_child_that_ignores_sigterm_is_killed() {
    let dir = tempfile::tempdir().unwrap();
    let stub = script(
        dir.path(),
        "stubborn.sh",
        "trap '' TERM\necho started\nwhile :; do sleep 0.1; done\n",
    );
    let ctx = Context::background();
    let process = Process::spawn(
        &Command::new("/bin/sh", "controller").arg(stub.to_string_lossy()),
        SHORT.stop_grace,
    )
    .unwrap();
    poll_until(&ctx, Duration::from_secs(5), "stub started", async || {
        if process.output().contains("started") {
            Ok(())
        } else {
            Err(process.output())
        }
    })
    .await
    .unwrap();
    let error = process.stop(&ctx).await.unwrap_err().to_string();
    assert!(
        error.contains("did not exit within 300ms of SIGTERM; killed"),
        "{error}"
    );
    assert!(process.has_exited());
    assert!(
        process.output().contains("signal: 9"),
        "{}",
        process.output()
    );
}

/// A child still running when its handle is dropped is killed.
#[tokio::test]
async fn a_dropped_child_is_killed() {
    let dir = tempfile::tempdir().unwrap();
    let stub = script(dir.path(), "idle.sh", "echo started\nexec sleep 30\n");
    let ctx = Context::background();
    let process = Process::spawn(
        &Command::new("/bin/sh", "agent").arg(stub.to_string_lossy()),
        SHORT.stop_grace,
    )
    .unwrap();
    poll_until(&ctx, Duration::from_secs(5), "stub started", async || {
        if process.output().contains("started") {
            Ok(())
        } else {
            Err(process.output())
        }
    })
    .await
    .unwrap();
    let pid = process.pid.unwrap();
    let exited = process.exited.clone();
    drop(process);
    let mut exited = exited;
    tokio::time::timeout(Duration::from_secs(5), exited.wait_for(|done| *done))
        .await
        .expect("the dropped child exits")
        .unwrap();
    assert!(
        rustix::process::test_kill_process(pid).is_err(),
        "{pid:?} still exists"
    );
}

/// A child that stays up but never becomes ready fails the launch with its output, every secret
/// of the launch redacted.
#[tokio::test]
async fn an_unready_child_fails_with_its_redacted_output() {
    let dir = tempfile::tempdir().unwrap();
    let stub = script(
        dir.path(),
        "unready.sh",
        "echo \"bootstrap s3cr3t-token here\"\nexec sleep 30\n",
    );
    let token = Secret::new("s3cr3t-token");
    let ctx = Context::background();
    let error = launch(&ctx, SHORT, |_| {
        Ok((
            Command::new("/bin/sh", "controller")
                .arg(stub.to_string_lossy())
                .secret(&token),
            nobody(),
        ))
    })
    .await
    .unwrap_err()
    .to_string();
    assert!(
        error.contains("controller not ready: not ready within 1s"),
        "{error}"
    );
    assert!(error.contains("bootstrap [redacted] here"), "{error}");
    assert!(!error.contains("s3cr3t"), "{error}");
}

fn binaries(vars: &[(&str, &str)]) -> Result<Binaries, String> {
    let vars: HashMap<String, String> = vars
        .iter()
        .map(|(key, value)| ((*key).to_owned(), (*value).to_owned()))
        .collect();
    Binaries::from_lookup(|key| vars.get(key).cloned()).map_err(|error| error.to_string())
}

/// Each implementation must be named `go` or `rust`; a missing, empty or other value is refused
/// with the variable's name, as is a binary that is not a file.
#[test]
fn implementations_are_required_and_closed() {
    let file = std::env::current_exe().unwrap();
    let file = file.to_str().unwrap();
    let complete = [
        ("RUNHOLD_TEST_IMPL_CONTROLLER", "go"),
        ("RUNHOLD_TEST_IMPL_AGENT", "rust"),
        ("RUNHOLD_TEST_CONTROLLER_BINARY", file),
        ("RUNHOLD_TEST_AGENT_BINARY", file),
    ];
    let both = binaries(&complete).unwrap();
    assert_eq!(both.controller.role, Role::Controller);
    assert_eq!(both.controller.implementation, Implementation::Go);
    assert_eq!(both.agent.implementation, Implementation::Rust);

    for (key, value, want) in [
        (
            "RUNHOLD_TEST_IMPL_CONTROLLER",
            "",
            "RUNHOLD_TEST_IMPL_CONTROLLER is required",
        ),
        (
            "RUNHOLD_TEST_IMPL_AGENT",
            "Go",
            "RUNHOLD_TEST_IMPL_AGENT must be go or rust, not \"Go\"",
        ),
        ("RUNHOLD_TEST_IMPL_AGENT", "golang", "must be go or rust"),
        (
            "RUNHOLD_TEST_AGENT_BINARY",
            "/nonexistent/agent",
            "not a file",
        ),
    ] {
        let mut vars = complete.to_vec();
        vars.retain(|(name, _)| *name != key);
        vars.push((key, value));
        let error = binaries(&vars).unwrap_err();
        assert!(error.contains(want), "{key}={value:?}: {error}");
    }
    let mut missing = complete.to_vec();
    missing.retain(|(name, _)| *name != "RUNHOLD_TEST_IMPL_AGENT");
    let error = binaries(&missing).unwrap_err();
    assert!(
        error.contains("RUNHOLD_TEST_IMPL_AGENT is required"),
        "{error}"
    );
}

/// The controller's config says each auth mode and the liveness probe as Go's loader reads them,
/// every value quoted.
#[test]
fn the_controller_config_carries_auth_and_ping() {
    let binary = Binary {
        role: Role::Controller,
        implementation: Implementation::Go,
        path: PathBuf::from("/dist/controller"),
    };
    let mut launch = ControllerLaunch {
        binary: &binary,
        bootstrap_token: Secret::new("boot\"strap"),
        auth: Auth::None,
        ping: None,
        debug_endpoints: false,
        options: Options::default(),
    };
    let addr = local_addr(8080);
    assert_eq!(
        launch.config(addr, Path::new("/tmp/runhold.db")),
        "server:\n  addr: \"127.0.0.1:8080\"\ndb:\n  path: \"/tmp/runhold.db\"\nauth:\n  \
         bootstrap_token: \"boot\\\"strap\"\n  mode: none\n"
    );
    launch.auth = Auth::ApiTokens(vec![ApiToken {
        name: "viewer".to_owned(),
        role: "viewer".to_owned(),
        token_file: PathBuf::from("/tmp/viewer.token"),
    }]);
    launch.ping = Some(Ping {
        interval: Duration::from_secs(5),
        timeout: Duration::from_millis(1500),
    });
    let config = launch.config(addr, Path::new("/tmp/runhold.db"));
    assert!(
        config.ends_with(
            "  mode: api_tokens\n  api_tokens:\n    - name: \"viewer\"\n      role: \"viewer\"\n      \
             token_file: \"/tmp/viewer.token\"\nagents:\n  ping_interval: \"5000ms\"\n  \
             ping_timeout: \"1500ms\"\n"
        ),
        "{config}"
    );
}

/// Go's `flag` reads `-config`; the Rust binaries refuse a single-dash long flag (difference 2).
#[test]
fn the_config_flag_follows_the_implementation() {
    assert_eq!(Implementation::Go.config_flag(), "-config");
    assert_eq!(Implementation::Rust.config_flag(), "--config");
}
