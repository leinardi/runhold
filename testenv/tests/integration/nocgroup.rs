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

//! Go's `internal/testenv/nocgroup.go`: a throwaway rootless engine that reports
//! `CgroupDriver: none`, for `TestStats_NoCgroupAccounting`.
//!
//! It is the host's own `dockerd-rootless.sh` with the `cgroupfs` driver: a rootless engine that
//! does not use systemd reports `none`, the answer the agent cannot confirm per-container
//! accounting from. Its containers do still get a cgroup of their own when the user's cgroup is
//! writable; what it reproduces is the signal the agent keys on, not engine-wide figures
//! (edge-cases.md §15.17). The engine's own answer is checked before it is handed out, so a host
//! whose rootless engine reports something else is unavailable rather than a false pass. It needs
//! no privilege and no change to the host's security policy.

use std::path::{Path, PathBuf};
use std::time::Duration;

use runhold_docker::{ACCOUNTING_CGROUP_DRIVER_NONE, cgroup_accounting};
use testenv::launcher::{Command, Process};
use testenv::wait::POLL_INTERVAL;
use testenv_core::bollard::Docker;
use testenv_core::context::Context;

use crate::swarm::teardown_ctx;
use crate::testing::TestHandle;

/// How long the engine gets to answer `docker info`.
const READY_WAIT: Duration = Duration::from_mins(1);
/// How long the engine gets to exit after SIGTERM before it is killed.
const STOP_WAIT: Duration = Duration::from_secs(20);
/// How much of the engine's output an unavailable fixture quotes.
const LOG_TAIL: usize = 2048;
/// The rootless tooling the fixture needs on `PATH`.
const TOOLS: [&str; 3] = ["dockerd-rootless.sh", "rootlesskit", "newuidmap"];
/// The client's timeout for one call.
const CLIENT_TIMEOUT: Duration = Duration::from_mins(2);

/// Why the engine did not start.
#[derive(Debug)]
pub enum StartError {
    /// Go's `ErrFixtureUnavailable`: this host cannot run the fixture, and the text says why, so a
    /// test can skip with the reason, or fail with it when the fixture was required.
    Unavailable(String),
    /// Anything else, which fails the test.
    Failed(String),
}

/// The running engine; [`start`] stops it when the test ends.
#[derive(Debug, Clone)]
pub struct Engine {
    /// Its `unix://` address.
    pub docker_host: String,
    /// The name its `docker info` reports, the hostname an agent on it enrolls with.
    pub hostname: String,
    /// A client of it.
    pub docker: Docker,
}

/// Go's `StartNoCgroupEngine`: starts the engine, waits until it answers reporting `none`, and
/// stops it when `test` ends.
pub async fn start(test: &TestHandle) -> Result<Engine, StartError> {
    for tool in TOOLS {
        if look_path(tool).is_none() {
            return Err(StartError::Unavailable(format!("{tool} is not on PATH")));
        }
    }
    let dir = tempfile::Builder::new()
        .prefix("runhold-nocgroup-")
        .tempdir()
        .map_err(|error| StartError::Failed(format!("create the engine's directory: {error}")))?;
    let socket = dir.path().join("docker.sock");
    let docker_host = format!("unix://{}", socket.display());
    let process = spawn(dir.path(), &docker_host)?;
    let process = std::sync::Arc::new(process);
    {
        let process = std::sync::Arc::clone(&process);
        test.cleanup(move || async move { stop(&process, dir).await });
    }
    let (docker, hostname) = wait_for_none(test.ctx(), &socket, &process).await?;
    test.log(format!("cgroup-driver-none engine ready on {docker_host}"));
    Ok(Engine {
        docker_host,
        hostname,
        docker,
    })
}

/// Starts `dockerd-rootless.sh` on `dir`, in this process's environment as Go's `exec.Command`
/// is (the launcher's own variables excepted, which it refuses to pass on).
fn spawn(dir: &Path, docker_host: &str) -> Result<Process, StartError> {
    let path = |name: &str| dir.join(name).to_string_lossy().into_owned();
    let mut command = Command::new("dockerd-rootless.sh", "dockerd-rootless.sh");
    for arg in [
        "--data-root".to_owned(),
        path("data"),
        "--exec-root".to_owned(),
        path("exec"),
        "--pidfile".to_owned(),
        path("dockerd.pid"),
        "--host".to_owned(),
        docker_host.to_owned(),
        "--exec-opt".to_owned(),
        "native.cgroupdriver=cgroupfs".to_owned(),
    ] {
        command = command.arg(arg);
    }
    for (key, value) in std::env::vars() {
        if key.starts_with("RUNHOLD_TEST_") {
            continue;
        }
        command = command
            .env(&key, &value)
            .map_err(|error| StartError::Failed(error.to_string()))?;
    }
    Process::spawn(&command, STOP_WAIT)
        .map_err(|error| StartError::Unavailable(format!("start dockerd-rootless.sh: {error}")))
}

/// Go's `waitForNone`: waits for the engine to answer `docker info` on `socket` and requires it to
/// report `none`; returns a client of it and the name it reports. The client is made once the
/// socket exists, since bollard refuses a path that does not.
async fn wait_for_none(
    ctx: &Context,
    socket: &Path,
    process: &Process,
) -> Result<(Docker, String), StartError> {
    let deadline = tokio::time::Instant::now() + READY_WAIT;
    loop {
        let last = match ctx.with_timeout(READY_WAIT).run(info(socket)).await {
            Ok(Ok((docker, info))) => {
                let driver = info
                    .cgroup_driver
                    .map(|driver| driver.to_string())
                    .unwrap_or_default();
                if cgroup_accounting(&driver) != ACCOUNTING_CGROUP_DRIVER_NONE {
                    return Err(StartError::Unavailable(format!(
                        "the rootless engine reports cgroup driver {driver:?}, not none"
                    )));
                }
                return Ok((docker, info.name.unwrap_or_default()));
            }
            Ok(Err(error)) => error,
            Err(ended) => {
                return Err(StartError::Failed(format!(
                    "wait for the rootless engine: {ended}"
                )));
            }
        };
        // Go polls until the deadline whatever the daemon does; an engine that has exited will
        // not answer, so its log is quoted at once.
        if process.has_exited() || tokio::time::Instant::now() >= deadline {
            return Err(StartError::Unavailable(format!(
                "the rootless engine did not answer within {}s: {last}; log: {}",
                READY_WAIT.as_secs(),
                log_tail(&process.output())
            )));
        }
        if ctx.run(tokio::time::sleep(POLL_INTERVAL)).await.is_err() {
            return Err(StartError::Failed(
                "wait for the rootless engine: the test ended".to_owned(),
            ));
        }
    }
}

/// A client of the engine on `socket` and its `docker info`. The client sends no API version, so an
/// engine older than bollard's default answers it.
async fn info(
    socket: &Path,
) -> Result<(Docker, testenv_core::bollard::models::SystemInfo), String> {
    let docker = Docker::connect_with_host(&format!("unix://{}", socket.display()))
        .map_err(|error| error.to_string())?
        .with_timeout(CLIENT_TIMEOUT);
    let info = docker.info().await.map_err(|error| error.to_string())?;
    Ok((docker, info))
}

/// Go's `Stop`: ends the engine and removes its directory. The data root holds files owned by
/// the user's subordinate IDs, which only the user namespace can remove, so the removal runs
/// through rootlesskit, and the directory's own removal takes whatever that leaves.
async fn stop(process: &Process, dir: tempfile::TempDir) {
    let _ = process.stop(&teardown_ctx()).await;
    let _ = tokio::process::Command::new("rootlesskit")
        .arg("rm")
        .arg("-rf")
        .arg(dir.path())
        .stdin(std::process::Stdio::null())
        .stdout(std::process::Stdio::null())
        .stderr(std::process::Stdio::null())
        .status()
        .await;
    drop(dir);
}

/// The last [`LOG_TAIL`] bytes of `output`, trimmed (Go's `logTail`).
fn log_tail(output: &str) -> &str {
    let text = output.trim();
    let mut start = text.len().saturating_sub(LOG_TAIL);
    while !text.is_char_boundary(start) {
        start += 1;
    }
    &text[start..]
}

/// Go's `exec.LookPath` for a bare name: the first executable `name` on `PATH`.
fn look_path(name: &str) -> Option<PathBuf> {
    use std::os::unix::fs::PermissionsExt as _;
    let path = std::env::var_os("PATH")?;
    std::env::split_paths(&path)
        .map(|dir| dir.join(name))
        .find(|candidate| {
            std::fs::metadata(candidate)
                .is_ok_and(|meta| meta.is_file() && meta.permissions().mode() & 0o111 != 0)
        })
}
