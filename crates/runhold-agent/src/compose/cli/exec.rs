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

//! The one mutating Compose command and its safety envelope (Go's `exec.go`): a pinned argv, a
//! constructed environment, a bounded budget, a process group killed as a group, and output that
//! never leaves this module.

use std::ffi::OsStr;
use std::os::unix::ffi::OsStrExt as _;
use std::process::{ExitStatus, Stdio};
use std::time::Duration;

use runhold_docker::{CallContext, ContextError};
use rustix::process::{Pid, Signal, kill_process_group};
use tokio::process::{Child, Command};

use super::invoke::{project_args, working_dir};
use super::refusal::{Reason, Refusal, quoted, refuse};
use crate::compose::probe::go_bytes::text;
use crate::compose::probe::runner::read_bounded;
use crate::compose::probe::{MAX_OUTPUT_BYTES, probe_daemon_endpoint};
use crate::compose::scan::gofs;
use crate::config::ComposeProject;

/// How long one `compose up` may run (`CLIBudget`). A cold pull of a large image over a slow link
/// takes minutes, and a forced kill is the most expensive outcome this operation has, since it
/// resolves to unknown.
pub const CLI_BUDGET: Duration = Duration::from_mins(10);
/// How long the process group gets to exit after `SIGTERM` before `SIGKILL` (`TerminateGrace`).
pub const TERMINATE_GRACE: Duration = Duration::from_secs(10);
/// How long the agent waits to collect an already-killed process (`ReapWait`): one that cannot be
/// reaped is not a reason to block the agent forever.
pub const REAP_WAIT: Duration = Duration::from_secs(5);

/// The `PATH` the child is given (`childPath`): fixed, so nothing in the agent's own environment
/// decides which binary a helper resolves to.
const CHILD_PATH: &str = "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin";

/// How a child process ended (Go's `Termination`).
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Termination {
    /// It exited on its own, with whatever status.
    Completed,
    /// Runhold killed it.
    Forced,
}

impl Termination {
    /// Go's text of the value.
    #[must_use]
    pub const fn as_str(self) -> &'static str {
        match self {
            Self::Completed => "completed",
            Self::Forced => "forced",
        }
    }
}

/// The closed classification that goes to logs in place of the CLI's own error text (Go's
/// `FailureKind`).
///
/// Compose's stderr is arbitrary and can quote the values that must not escape (an interpolated
/// environment value, a registry URL carrying credentials), so it is read once in memory, reduced
/// to one of these, and dropped.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum FailureKind {
    /// The command exited zero.
    None,
    /// Runhold killed it for exceeding its budget.
    Timeout,
    /// The caller went away: an agent shutting down, not a verdict.
    Canceled,
    /// The process never ran at all.
    StartFailed,
    /// The registry refused the credential, or wanted one.
    RegistryAuth,
    /// The registry could not be contacted.
    RegistryUnreachable,
    /// The reference does not exist there.
    ImageNotFound,
    /// The project does not contain the service.
    ServiceNotFound,
    /// The Docker endpoint did not answer.
    DaemonUnreachable,
    /// It failed and none of the above recognized it: a terminal answer, never a prompt to log
    /// text nobody has vetted.
    Unclassified,
}

impl FailureKind {
    /// The text on the wire and in the logs.
    #[must_use]
    pub const fn as_str(self) -> &'static str {
        match self {
            Self::None => "none",
            Self::Timeout => "timeout",
            Self::Canceled => "canceled",
            Self::StartFailed => "start-failed",
            Self::RegistryAuth => "registry-auth",
            Self::RegistryUnreachable => "registry-unreachable",
            Self::ImageNotFound => "image-not-found",
            Self::ServiceNotFound => "service-not-found",
            Self::DaemonUnreachable => "daemon-unreachable",
            Self::Unclassified => "unclassified",
        }
    }
}

/// Everything one invocation is allowed to leave behind (Go's `Execution`).
///
/// Neither stdout nor stderr is here, by design: raw output never reaches a log, an audit record,
/// a wire message, the API or the database. None of these fields is an outcome either: `up` can
/// fail after recreating a container and succeed without changing anything, so what happened is
/// settled by looking at the world afterwards.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub struct Execution {
    /// The exit status, -1 when it never ran, was killed or ended on a signal.
    pub exit_code: i32,
    /// How it ended.
    pub termination: Termination,
    /// The recognized kind of failure.
    pub failure: FailureKind,
}

impl Execution {
    /// Whether this execution's effect on the daemon is unknown (`Indeterminate`).
    ///
    /// A forced kill always is: killing the client does not stop the daemon, and a sample that
    /// looks stable only shows that nothing has changed yet.
    #[must_use]
    pub fn indeterminate(&self) -> bool {
        self.termination == Termination::Forced
    }

    const fn start_failed() -> Self {
        Self {
            exit_code: -1,
            termination: Termination::Completed,
            failure: FailureKind::StartFailed,
        }
    }
}

/// The three durations of the kill escalation (Go's `Budget`, `Grace` and `Reap` overrides).
///
/// Production runs with [`Escalation::default`]; a test shortens them, so a child that ignores
/// `SIGTERM` can be escalated without a ten-second wall clock.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub struct Escalation {
    /// How long the command may run ([`CLI_BUDGET`]).
    pub budget: Duration,
    /// How long after `SIGTERM` before `SIGKILL` ([`TERMINATE_GRACE`]).
    pub grace: Duration,
    /// How long to wait for a killed group ([`REAP_WAIT`]).
    pub reap: Duration,
}

impl Default for Escalation {
    fn default() -> Self {
        Self {
            budget: CLI_BUDGET,
            grace: TERMINATE_GRACE,
            reap: REAP_WAIT,
        }
    }
}

/// One allowlisted Compose command, fully specified (Go's `Invocation`).
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct Invocation {
    /// The absolute path of the pinned Compose plugin.
    pub plugin: String,
    /// The configured entry the argv is built from.
    pub project: ComposeProject,
    /// The one service to refresh: with `scale`, the only values of the argv that vary.
    pub service: String,
    /// The running count the preflight froze.
    pub scale: usize,
    /// The endpoint the agent's own Docker client resolved; see [`execute`].
    pub docker_host: String,
    /// The operator's `DOCKER_CONFIG` directory, handed over as is; empty for none.
    pub docker_config_dir: String,
    /// The kill escalation.
    pub escalation: Escalation,
}

/// Whether `service` has Compose's own name shape, `^[a-zA-Z0-9][a-zA-Z0-9._-]*$`
/// (`serviceNamePattern`).
fn is_service_name(service: &str) -> bool {
    let mut bytes = service.bytes();
    bytes
        .next()
        .is_some_and(|first| first.is_ascii_alphanumeric())
        && bytes.all(|byte| byte.is_ascii_alphanumeric() || matches!(byte, b'.' | b'_' | b'-'))
}

/// The argv of a Compose digest refresh, without the plugin itself (`RefreshArgs`).
///
/// Public because the operator is shown the exact command before authorizing it, and the dialog
/// and the child agree only if both come from here. Every flag is load-bearing: `--pull always`
/// is the operation, `--no-deps` keeps it to this service, `--no-build` refuses to build,
/// `--scale <service>=<frozen count>` pins the count Compose's own hash ignores, and `--detach`
/// makes it return. Accepting caller-supplied arguments is what this replaces: `--force-recreate`,
/// `--remove-orphans` or another `--scale` would each be a different operation.
///
/// # Errors
///
/// A refusal for a blank service, one that is not a Compose service name (a value starting with
/// `-` would land as a flag), or no frozen count.
pub fn refresh_args(
    project: &ComposeProject,
    service: &str,
    scale: usize,
) -> Result<Vec<String>, Refusal> {
    if service.trim().is_empty() {
        return Err(refuse(
            Reason::NoTargetService,
            "the invocation names no Compose service",
        ));
    }
    if !is_service_name(service) {
        return Err(refuse(
            Reason::NoTargetService,
            format!("{} is not a Compose service name", quoted(service)),
        ));
    }
    if scale < 1 {
        return Err(refuse(
            Reason::CliFailed,
            format!(
                "the invocation carries no frozen instance count for {}",
                quoted(service)
            ),
        ));
    }
    let scale = format!("{service}={scale}");
    Ok(project_args(
        project,
        &[
            "up",
            "--detach",
            "--pull",
            "always",
            "--no-deps",
            "--no-build",
            "--scale",
            &scale,
            service,
        ],
    ))
}

/// Runs one invocation under the whole safety envelope (`Execute`).
///
/// The child runs in a process group of its own, and the budget is enforced against the whole
/// group: the Compose plugin works through descendants, so signalling the direct child alone
/// would leave a `compose up` pulling and recreating after the agent believes it is over.
///
/// # Errors
///
/// A refusal for an argv that cannot be built, a plugin not named by an absolute path (a relative
/// one would resolve through the parent's `PATH`), or a Docker endpoint the child cannot be
/// pinned to. A process that cannot start is an [`Execution`], not an error.
pub async fn execute(cx: &CallContext, invocation: &Invocation) -> Result<Execution, Refusal> {
    let args = refresh_args(&invocation.project, &invocation.service, invocation.scale)?;
    if !gofs::is_abs(&invocation.plugin) {
        return Err(refuse(
            Reason::CliUnavailable,
            "the Compose plugin must be named by an absolute path",
        ));
    }
    let env = child_environment(&invocation.docker_host, &invocation.docker_config_dir)?;
    let run_cx = cx.with_timeout(invocation.escalation.budget);
    let working_dir = working_dir(&invocation.project);
    let Ok(child) = spawn(&invocation.plugin, &args, &env, &working_dir) else {
        // Never ran: there is nothing on the daemon to be uncertain about.
        return Ok(Execution::start_failed());
    };
    Ok(wait(&run_cx, child, &invocation.escalation).await)
}

/// Starts the child: its own process group, the constructed environment only, stdin from
/// `/dev/null`, both outputs piped, and not killed when dropped (a group is killed only on
/// purpose, by [`terminate`]).
#[expect(
    clippy::disallowed_methods,
    reason = "compose::cli, one of the two places a process is spawned: the pinned Compose plugin \
              at an absolute path, a structured argv, a constructed environment, its own process \
              group"
)]
fn spawn(
    plugin: &str,
    args: &[String],
    env: &[(&'static str, String)],
    working_dir: &str,
) -> std::io::Result<Child> {
    let mut command = Command::new(OsStr::from_bytes(plugin.as_bytes()));
    command
        .args(args)
        .env_clear()
        .envs(env.iter().map(|(name, value)| (*name, value.as_str())))
        .stdin(Stdio::null())
        .stdout(Stdio::piped())
        .stderr(Stdio::piped())
        .process_group(0)
        .kill_on_drop(false);
    // The child's own working directory, so a relative path in the project's files resolves
    // where Compose says it does; empty keeps the agent's, as Go's empty `Dir` does.
    if !working_dir.is_empty() {
        command.current_dir(working_dir);
    }
    command.spawn()
}

/// Runs the child to completion, or kills its group when `cx` ends (`wait`).
///
/// Completion is Go's `cmd.Wait`: the process has exited and both pipes have reached their end,
/// so a descendant that still holds one keeps the command running.
async fn wait(cx: &CallContext, mut child: Child, escalation: &Escalation) -> Execution {
    let group = child
        .id()
        .and_then(|pid| i32::try_from(pid).ok())
        .and_then(Pid::from_raw);
    let stdout = child.stdout.take();
    let stderr = child.stderr.take();
    let completion = async move {
        let (_, stderr, status) = tokio::join!(
            read_bounded(stdout, MAX_OUTPUT_BYTES),
            read_bounded(stderr, MAX_OUTPUT_BYTES),
            child.wait(),
        );
        (stderr, status)
    };
    tokio::pin!(completion);
    tokio::select! {
        (stderr, status) = &mut completion => {
            let exit_code = exit_code_of(&status);
            Execution {
                exit_code,
                termination: Termination::Completed,
                failure: classify(exit_code, &stderr),
            }
        }
        why = cx.done() => {
            terminate(group, completion, escalation).await;
            // The exit status of a process Runhold killed says nothing about what it did, so it
            // is not reported as one: this is a forced termination, permanently indeterminate.
            Execution {
                exit_code: -1,
                termination: Termination::Forced,
                failure: if why == ContextError::Canceled {
                    FailureKind::Canceled
                } else {
                    FailureKind::Timeout
                },
            }
        }
    }
}

/// Signals the whole group, gives it a bounded grace, kills it, then stops waiting
/// (`terminate`). Every step is bounded: a process in uninterruptible sleep does not die on
/// `SIGKILL` either, and an agent that waited forever for it would be a stuck agent.
async fn terminate(
    group: Option<Pid>,
    mut completion: impl Future<Output = impl Sized> + Unpin,
    escalation: &Escalation,
) {
    signal_group(group, Signal::TERM);
    if tokio::time::timeout(escalation.grace, &mut completion)
        .await
        .is_ok()
    {
        return;
    }
    signal_group(group, Signal::KILL);
    let _ = tokio::time::timeout(escalation.reap, &mut completion).await;
}

/// Sends `signal` to the child's whole process group (`signalGroup`); signalling the process
/// alone would leave the plugin's descendants running. Errors are dropped: by now the group may
/// already be gone, which is the outcome asked for.
fn signal_group(group: Option<Pid>, signal: Signal) {
    if let Some(group) = group {
        let _ = kill_process_group(group, signal);
    }
}

/// Go's `exitCodeOf`: the status's code, -1 for a signal or a failed wait.
fn exit_code_of(status: &std::io::Result<ExitStatus>) -> i32 {
    status
        .as_ref()
        .ok()
        .and_then(ExitStatus::code)
        .unwrap_or(-1)
}

/// Builds the entire environment of a Compose child (`childEnvironment`).
///
/// Nothing is inherited: `COMPOSE_FILE` or `COMPOSE_PROFILES` in the agent's environment would
/// redirect the operation to another project or set of services, `DOCKER_CONTEXT` to another
/// daemon. `DOCKER_HOST` is set rather than dropped, to the endpoint the agent's own client
/// resolved, so the child mutates the engine Runhold inspected, by construction. Only `unix://`
/// is supported, by the rule capability reporting advertises with, so the two cannot disagree.
fn child_environment(
    docker_host: &str,
    docker_config_dir: &str,
) -> Result<Vec<(&'static str, String)>, Refusal> {
    let host = docker_host.trim();
    if probe_daemon_endpoint(host).is_err() {
        return Err(refuse(
            Reason::DaemonEndpointUnsupported,
            "this agent's Docker endpoint cannot be reproduced for a child process",
        ));
    }
    let mut env = vec![
        ("PATH", CHILD_PATH.to_owned()),
        ("DOCKER_HOST", host.to_owned()),
    ];
    // Handed over as is, never copied: the credential is the operator's and stays where they put
    // it. It was validated as data before it got here, since the Docker CLI reads a config file
    // as instructions.
    if !docker_config_dir.is_empty() {
        env.push(("DOCKER_CONFIG", docker_config_dir.to_owned()));
    }
    Ok(env)
}

/// The recognized failures, in the order they are matched: the daemon set first, because the
/// CLI's text when the socket goes away mid-`up` (`error during connect: … connect: connection
/// refused`) would otherwise be claimed by the registry patterns, sending an operator to the
/// wrong place.
const KNOWN_FAILURES: [(FailureKind, &[&str]); 5] = [
    (
        FailureKind::DaemonUnreachable,
        &[
            "cannot connect to the docker daemon",
            "is the docker daemon running",
            "permission denied while trying to connect",
            "error during connect",
        ],
    ),
    (
        FailureKind::RegistryAuth,
        &[
            "unauthorized",
            "authentication required",
            "denied: requested access",
            "no basic auth credentials",
            "login required",
        ],
    ),
    (
        FailureKind::ImageNotFound,
        &[
            "manifest unknown",
            "not found: manifest",
            "repository does not exist",
            "no such image",
        ],
    ),
    (
        FailureKind::RegistryUnreachable,
        &[
            "no such host",
            "connection refused",
            "i/o timeout",
            "tls handshake timeout",
            "temporary failure in name resolution",
        ],
    ),
    (
        FailureKind::ServiceNotFound,
        &["no such service", "is not defined in", "no service named"],
    ),
];

/// Reduces one invocation to a class, reading the CLI's own text once and keeping none of it
/// (`classify`). The patterns match Go's lowercasing of a bounded buffer.
pub(super) fn classify(exit_code: i32, stderr: &[u8]) -> FailureKind {
    if exit_code == 0 {
        return FailureKind::None;
    }
    let lowered = runhold_protocol::go_text::to_lower(&text(stderr));
    KNOWN_FAILURES
        .iter()
        .find(|(_, patterns)| patterns.iter().any(|pattern| lowered.contains(pattern)))
        .map_or(FailureKind::Unclassified, |(kind, _)| *kind)
}
