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
 * Adapted from swarm-scheduler-exporter/testenv/tests/integration/launcher.rs at 2b6846a0f521, originally MIT, Copyright (c) 2026 Roberto Leinardi.
 */

//! Runs the controller and agent binaries under test as child processes, `go` or `rust` each.
//!
//! The Go suite has no model for this: it runs both in-process (`httptest`, the agent's client),
//! so the black-box launcher is SSE's exporter launcher reworked for two binaries.
//!
//! - **Which binaries.** [`Binaries::from_lookup`] takes the implementation of each from
//!   [`ENV_IMPL_CONTROLLER`] and [`ENV_IMPL_AGENT`], which must be `go` or `rust` and have no
//!   default, and the paths from [`ENV_CONTROLLER_BINARY`] and [`ENV_AGENT_BINARY`].
//! - **The environment is cleared** (docs/rust-port.md, finding 11). A child gets only what its
//!   launch sets: `DOCKER_HOST` for an agent, `DOCKER_CONFIG` with the harness's `PATH` and
//!   `HOME` for an agent that runs the Compose CLI ([`AgentEnv::Compose`]), and
//!   `RUNHOLD_DEBUG_ENDPOINTS` when asked for. No `RUNHOLD_TEST_*` variable ever reaches it, and
//!   nothing else from the developer's shell.
//! - **Configuration** is a YAML file in a temporary directory, passed with `-config` to a Go
//!   binary and `--config` to a Rust one (difference 2): the controller's address, database, auth
//!   mode and bootstrap token; the agent's controller URL, bootstrap token and data directory;
//!   then whatever top-level sections the test adds (`extra_config`).
//! - **Readiness:** the controller answers 200 on `/readyz`; the agent is listed by the
//!   controller's API under the hostname it enrolls with, in the status the launch waits for
//!   (online, or degraded for an agent whose Docker is unreachable).
//! - **Retries.** A child that exits before it is ready (a lost port race ends that way) is
//!   started again, on a new port, up to [`Options::attempts`] times.
//! - **Stopping:** SIGTERM, then SIGKILL [`Options::stop_grace`] later.
//! - **Output.** Stdout and stderr go to one transcript, every secret of the launch redacted.

use std::fmt::Write as _;
use std::net::{Ipv4Addr, SocketAddr, TcpListener};
use std::path::{Path, PathBuf};
use std::process::Stdio;
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{Arc, Mutex, PoisonError};
use std::time::Duration;

use rustix::process::{Pid, Signal, kill_process};
use tempfile::TempDir;
use testenv_core::context::Context;
use testenv_core::redact::{REDACTED, Secret};
use tokio::io::{AsyncRead, AsyncReadExt as _};
use tokio::sync::watch;
use tokio::time::{Instant, MissedTickBehavior};

use crate::Error;
use crate::api::{AgentStatus, Api};
use crate::wait::{POLL_INTERVAL, go_duration};

/// The controller's implementation, `go` or `rust`; required, no default.
pub const ENV_IMPL_CONTROLLER: &str = "RUNHOLD_TEST_IMPL_CONTROLLER";
/// The agent's implementation, `go` or `rust`; required, no default.
pub const ENV_IMPL_AGENT: &str = "RUNHOLD_TEST_IMPL_AGENT";
/// The controller binary under test; required.
pub const ENV_CONTROLLER_BINARY: &str = "RUNHOLD_TEST_CONTROLLER_BINARY";
/// The agent binary under test; required.
pub const ENV_AGENT_BINARY: &str = "RUNHOLD_TEST_AGENT_BINARY";
/// What a child reads to serve `/_debug/audit` (`internal/server/meta_handlers.go`); set only on
/// request ([`ControllerLaunch::debug_endpoints`]).
pub const ENV_DEBUG_ENDPOINTS: &str = "RUNHOLD_DEBUG_ENDPOINTS";
/// The prefix of the harness's own variables, which no child may receive.
const TEST_PREFIX: &str = "RUNHOLD_TEST_";

/// Which build of a binary is under test.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Implementation {
    /// The Go binary, `cmd/<role>`.
    Go,
    /// The Rust binary, `crates/runhold-<role>`.
    Rust,
}

impl Implementation {
    /// Reads an implementation variable's value: exactly `go` or `rust`.
    #[must_use]
    pub fn parse(value: &str) -> Option<Self> {
        match value {
            "go" => Some(Self::Go),
            "rust" => Some(Self::Rust),
            _ => None,
        }
    }

    /// The flag that names the configuration file: Go's `flag` reads `-config`, and the Rust
    /// binaries take `--` long flags only (docs/rust-port.md, difference 2).
    #[must_use]
    pub const fn config_flag(self) -> &'static str {
        match self {
            Self::Go => "-config",
            Self::Rust => "--config",
        }
    }

    /// The value the variables spell it with.
    #[must_use]
    pub const fn as_str(self) -> &'static str {
        match self {
            Self::Go => "go",
            Self::Rust => "rust",
        }
    }
}

/// Which binary.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Role {
    /// The controller.
    Controller,
    /// The agent.
    Agent,
}

impl Role {
    /// The role's name, which is also the `argv[0]` every launch gives the binary, so Go's
    /// `Usage of <argv0>:` reads the same whatever the path.
    #[must_use]
    pub const fn as_str(self) -> &'static str {
        match self {
            Self::Controller => "controller",
            Self::Agent => "agent",
        }
    }

    const fn variables(self) -> (&'static str, &'static str) {
        match self {
            Self::Controller => (ENV_IMPL_CONTROLLER, ENV_CONTROLLER_BINARY),
            Self::Agent => (ENV_IMPL_AGENT, ENV_AGENT_BINARY),
        }
    }
}

/// One binary under test.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Binary {
    /// What it is.
    pub role: Role,
    /// Which build it must be.
    pub implementation: Implementation,
    /// Where it is.
    pub path: PathBuf,
}

/// The two binaries under test.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Binaries {
    /// The controller.
    pub controller: Binary,
    /// The agent.
    pub agent: Binary,
}

impl Binaries {
    /// The binaries the `RUNHOLD_TEST_IMPL_*` and `RUNHOLD_TEST_*_BINARY` variables `lookup`
    /// returns name.
    ///
    /// # Errors
    ///
    /// A variable that is missing or empty, an implementation other than `go` or `rust`, or a
    /// path that is not a file.
    pub fn from_lookup(lookup: impl Fn(&str) -> Option<String>) -> Result<Self, Error> {
        let binary = |role: Role| -> Result<Binary, Error> {
            let (impl_var, binary_var) = role.variables();
            let required = |name: &str| {
                lookup(name).filter(|value| !value.is_empty()).ok_or_else(|| {
                    Error::new(format!(
                        "{name} is required and has no default (make rust-test-integration sets it)"
                    ))
                })
            };
            let raw = required(impl_var)?;
            let implementation = Implementation::parse(&raw)
                .ok_or_else(|| Error::new(format!("{impl_var} must be go or rust, not {raw:?}")))?;
            let path = PathBuf::from(required(binary_var)?);
            if !path.is_file() {
                return Err(Error::new(format!(
                    "{binary_var}={:?}: not a file (make rust-test-integration builds dist/)",
                    path.display()
                )));
            }
            Ok(Binary {
                role,
                implementation,
                path,
            })
        };
        Ok(Self {
            controller: binary(Role::Controller)?,
            agent: binary(Role::Agent)?,
        })
    }
}

/// How the launcher waits, retries and stops; [`Options::default`] is the suite's.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct Options {
    /// How many times a child that exits before it is ready is started.
    pub attempts: usize,
    /// Bounds one attempt.
    pub ready_timeout: Duration,
    /// How long a child sent SIGTERM gets before it is killed.
    pub stop_grace: Duration,
}

impl Default for Options {
    fn default() -> Self {
        Self {
            attempts: 3,
            ready_timeout: Duration::from_secs(60),
            stop_grace: Duration::from_secs(15),
        }
    }
}

/// What to run: the binary, its arguments, and its whole environment.
#[derive(Debug, Clone)]
pub struct Command {
    program: PathBuf,
    arg0: String,
    args: Vec<String>,
    env: Vec<(String, String)>,
    secrets: Vec<Secret>,
}

impl Command {
    /// `program` with `argv[0]` set to `arg0`, no arguments and an empty environment.
    #[must_use]
    pub fn new(program: impl Into<PathBuf>, arg0: &str) -> Self {
        Self {
            program: program.into(),
            arg0: arg0.to_owned(),
            args: Vec::new(),
            env: Vec::new(),
            secrets: Vec::new(),
        }
    }

    /// Adds an argument.
    #[must_use]
    pub fn arg(mut self, arg: impl Into<String>) -> Self {
        self.args.push(arg.into());
        self
    }

    /// Sets one variable of the child's environment, which is otherwise empty.
    ///
    /// # Errors
    ///
    /// A `RUNHOLD_TEST_*` variable: the harness's own settings never reach a binary.
    pub fn env(mut self, key: &str, value: &str) -> Result<Self, Error> {
        if key.starts_with(TEST_PREFIX) {
            return Err(Error::new(format!(
                "{key}: the harness's {TEST_PREFIX}* variables never reach a binary under test"
            )));
        }
        self.env.push((key.to_owned(), value.to_owned()));
        Ok(self)
    }

    /// Redacts `secret` from the transcript.
    #[must_use]
    pub fn secret(mut self, secret: &Secret) -> Self {
        self.secrets.push(secret.clone());
        self
    }
}

/// When a launch counts as up.
#[derive(Debug, Clone)]
pub enum Ready {
    /// `url` answers 200.
    Http {
        /// What is fetched.
        url: String,
    },
    /// The controller's API lists an agent under `hostname` in `status`.
    Agent {
        /// The controller's API.
        api: Api,
        /// The hostname the agent enrolls with: its node's, or this host's when its Docker is
        /// unreachable.
        hostname: String,
        /// [`AgentStatus::Online`], or [`AgentStatus::Degraded`] for an agent whose Docker
        /// reports unavailable.
        status: AgentStatus,
    },
}

impl Ready {
    async fn check(&self, ctx: &Context) -> Result<(), String> {
        match self {
            Self::Http { url } => {
                let status = Api::status_of(ctx, url).await?;
                if status == 200 {
                    Ok(())
                } else {
                    Err(format!("{url} answered {status}"))
                }
            }
            Self::Agent {
                api,
                hostname,
                status,
            } => {
                let agents = api.agents(ctx).await?;
                if agents
                    .iter()
                    .any(|agent| agent.hostname == *hostname && agent.status == *status)
                {
                    Ok(())
                } else {
                    Err(format!("no {status:?} agent on {hostname} in {agents:?}"))
                }
            }
        }
    }
}

/// One running child.
#[derive(Debug)]
pub struct Process {
    pid: Option<Pid>,
    /// Set as soon as the child is reaped, before its pipes are drained: from then on its PID may
    /// name another process, so nothing signals it.
    reaped: Arc<AtomicBool>,
    output: Arc<Mutex<Vec<u8>>>,
    exited: watch::Receiver<bool>,
    secrets: Vec<Secret>,
    stop_grace: Duration,
}

/// Why a launch is not up.
enum WaitError {
    /// It exited, which the caller retries: a lost port race ends that way too.
    Exited,
    Other(String),
}

impl Process {
    /// Starts `command`: stdin closed, stdout and stderr into one transcript.
    ///
    /// # Errors
    ///
    /// The binary could not be started.
    pub fn spawn(command: &Command, stop_grace: Duration) -> Result<Self, Error> {
        let mut child = tokio::process::Command::new(&command.program)
            .arg0(&command.arg0)
            .args(&command.args)
            .env_clear()
            .envs(command.env.iter().map(|(key, value)| (key, value)))
            .stdin(Stdio::null())
            .stdout(Stdio::piped())
            .stderr(Stdio::piped())
            .kill_on_drop(true)
            .spawn()
            .map_err(|error| Error::new(format!("start {}: {error}", command.program.display())))?;
        let output = Arc::new(Mutex::new(Vec::new()));
        let readers = [
            child
                .stdout
                .take()
                .map(|pipe| copy_into(pipe, Arc::clone(&output))),
            child
                .stderr
                .take()
                .map(|pipe| copy_into(pipe, Arc::clone(&output))),
        ];
        let pid = child
            .id()
            .and_then(|id| i32::try_from(id).ok())
            .and_then(Pid::from_raw);
        let (exited_tx, exited) = watch::channel(false);
        let exit_output = Arc::clone(&output);
        let reaped = Arc::new(AtomicBool::new(false));
        let reaped_by_waiter = Arc::clone(&reaped);
        tokio::spawn(async move {
            let status = child.wait().await;
            reaped_by_waiter.store(true, Ordering::SeqCst);
            // As Go's cmd.Wait, the output is complete once the process has exited and the pipes
            // are drained.
            for reader in readers.into_iter().flatten() {
                let _ = reader.await;
            }
            let line = match status {
                Ok(status) => format!("--- exited: {status} ---\n"),
                Err(error) => format!("--- exited: {error} ---\n"),
            };
            exit_output
                .lock()
                .unwrap_or_else(PoisonError::into_inner)
                .extend_from_slice(line.as_bytes());
            let _ = exited_tx.send(true);
        });
        Ok(Self {
            pid,
            reaped,
            output,
            exited,
            secrets: command.secrets.clone(),
            stop_grace,
        })
    }

    /// Whether the child has exited and its output is complete.
    #[must_use]
    pub fn has_exited(&self) -> bool {
        *self.exited.borrow()
    }

    async fn wait_exit(&self) {
        let mut exited = self.exited.clone();
        let _ = exited.wait_for(|done| *done).await;
    }

    /// The child's stdout and stderr so far, every secret of its launch redacted.
    #[must_use]
    pub fn output(&self) -> String {
        let raw =
            String::from_utf8_lossy(&self.output.lock().unwrap_or_else(PoisonError::into_inner))
                .into_owned();
        redact(&raw, &self.secrets)
    }

    /// Waits until `ready` holds, or [`WaitError::Exited`] as soon as the child exits.
    async fn wait_ready(
        &self,
        ctx: &Context,
        ready: &Ready,
        timeout: Duration,
    ) -> Result<(), WaitError> {
        let deadline = Instant::now() + timeout;
        let mut ticker = tokio::time::interval(POLL_INTERVAL);
        ticker.set_missed_tick_behavior(MissedTickBehavior::Skip);
        ticker.tick().await;
        loop {
            let last = ready.check(ctx).await;
            // A foreign process that grabbed the port could answer: checking the exit after a
            // successful probe settles whose answer it was.
            if self.has_exited() {
                return Err(WaitError::Exited);
            }
            let Err(last) = last else {
                return Ok(());
            };
            let next = async {
                tokio::select! {
                    () = self.wait_exit() => Some(WaitError::Exited),
                    () = tokio::time::sleep_until(deadline) => Some(WaitError::Other(format!(
                        "not ready within {}: {last}",
                        go_duration(timeout)
                    ))),
                    _ = ticker.tick() => None,
                }
            };
            match ctx.run(next).await {
                Err(ended) => return Err(WaitError::Other(format!("wait: {ended}: {last}"))),
                Ok(Some(error)) => return Err(error),
                Ok(None) => {}
            }
        }
    }

    /// Sends SIGTERM and waits for the child to exit, killing it if it has not after the grace
    /// period.
    ///
    /// # Errors
    ///
    /// The child had to be killed.
    pub async fn stop(&self, ctx: &Context) -> Result<(), Error> {
        if self.has_exited() {
            return Ok(());
        }
        self.signal(Signal::TERM);
        let waited = ctx
            .run(tokio::time::timeout(self.stop_grace, self.wait_exit()))
            .await;
        if matches!(waited, Ok(Ok(()))) {
            return Ok(());
        }
        self.signal(Signal::KILL);
        self.wait_exit().await;
        Err(Error::new(format!(
            "did not exit within {} of SIGTERM; killed",
            go_duration(self.stop_grace)
        )))
    }
}

impl Process {
    /// Sends `signal` unless the child has been reaped.
    fn signal(&self, signal: Signal) {
        if self.reaped.load(Ordering::SeqCst) {
            return;
        }
        if let Some(pid) = self.pid {
            let _ = kill_process(pid, signal);
        }
    }
}

/// A child still running when its handle goes (a test that failed before its cleanup, a panic)
/// is killed: `kill_on_drop` cannot do it, since the waiter task owns the child and outlives the
/// handle. Drop cannot wait, so this is SIGKILL with no grace; [`Process::stop`] is the orderly
/// stop.
impl Drop for Process {
    fn drop(&mut self) {
        self.signal(Signal::KILL);
    }
}

fn copy_into(
    mut pipe: impl AsyncRead + Unpin + Send + 'static,
    output: Arc<Mutex<Vec<u8>>>,
) -> tokio::task::JoinHandle<()> {
    tokio::spawn(async move {
        let mut chunk = [0_u8; 8192];
        while let Ok(read) = pipe.read(&mut chunk).await {
            if read == 0 {
                break;
            }
            output
                .lock()
                .unwrap_or_else(PoisonError::into_inner)
                .extend_from_slice(&chunk[..read]);
        }
    })
}

/// `text` with every non-empty secret's value replaced by [`REDACTED`].
fn redact(text: &str, secrets: &[Secret]) -> String {
    secrets
        .iter()
        .filter(|secret| !secret.expose().is_empty())
        .fold(text.to_owned(), |text, secret| {
            text.replace(secret.expose(), REDACTED)
        })
}

/// A launch that is up, and the transcript of every attempt before it.
#[derive(Debug)]
pub struct Launched {
    /// The running child.
    pub process: Process,
    /// The output of the failed attempts, redacted; the running child's is
    /// [`Process::output`].
    pub earlier: String,
}

/// Starts what `prepare` returns for each attempt (1-based) until it is [`Ready`], starting it
/// again when it exits first, up to `options.attempts` times.
///
/// # Errors
///
/// `prepare` failed, the child could not start, it was not ready in time (with its redacted
/// output), or every attempt exited.
pub async fn launch(
    ctx: &Context,
    options: Options,
    mut prepare: impl FnMut(usize) -> Result<(Command, Ready), Error>,
) -> Result<Launched, Error> {
    let mut earlier = String::new();
    for attempt in 1..=options.attempts {
        let (command, ready) = prepare(attempt)?;
        let process = Process::spawn(&command, options.stop_grace)?;
        match process.wait_ready(ctx, &ready, options.ready_timeout).await {
            Ok(()) => return Ok(Launched { process, earlier }),
            Err(WaitError::Exited) => {}
            Err(WaitError::Other(why)) => {
                let _ = process.stop(&ctx.without_cancel()).await;
                return Err(Error::new(format!(
                    "{} not ready: {why}\n{earlier}--- attempt {attempt} ---\n{}",
                    command.arg0,
                    process.output()
                )));
            }
        }
        let _ = writeln!(earlier, "--- attempt {attempt}, exited ---");
        earlier.push_str(&process.output());
    }
    Err(Error::new(format!(
        "did not start in {} attempts:\n{earlier}",
        options.attempts
    )))
}

/// A port nothing listens on right now.
///
/// # Errors
///
/// No port could be bound.
pub fn free_port() -> Result<u16, Error> {
    let listener = TcpListener::bind((Ipv4Addr::LOCALHOST, 0))
        .map_err(|error| Error::new(format!("probe free port: {error}")))?;
    listener
        .local_addr()
        .map(|address| address.port())
        .map_err(|error| Error::new(format!("probe free port: {error}")))
}

/// `127.0.0.1:<port>`.
#[must_use]
pub fn local_addr(port: u16) -> SocketAddr {
    SocketAddr::from((Ipv4Addr::LOCALHOST, port))
}

/// A YAML double-quoted scalar: JSON's string syntax is YAML's.
fn quoted(value: &str) -> String {
    serde_json::Value::String(value.to_owned()).to_string()
}

/// A running controller.
#[derive(Debug)]
pub struct Controller {
    /// The child.
    pub launched: Launched,
    /// `http://127.0.0.1:<port>`.
    pub base_url: String,
    /// Its config and database; removed when the controller is dropped.
    pub dir: TempDir,
}

/// The controller's authentication.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Auth {
    /// `auth.mode: none`: every request is the admin.
    None,
    /// `auth.mode: api_tokens`, with these tokens.
    ApiTokens(Vec<ApiToken>),
}

/// One `auth.api_tokens` entry.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct ApiToken {
    /// The actor it authenticates.
    pub name: String,
    /// `admin` or `viewer`.
    pub role: String,
    /// The file holding the token.
    pub token_file: PathBuf,
}

/// `agents.ping_interval` and `agents.ping_timeout`, the controller's liveness probe.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct Ping {
    /// How often a session is probed.
    pub interval: Duration,
    /// How long a pong may take.
    pub timeout: Duration,
}

/// How to start the controller.
#[derive(Debug, Clone)]
pub struct ControllerLaunch<'binary> {
    /// The binary.
    pub binary: &'binary Binary,
    /// The token agents enroll with.
    pub bootstrap_token: Secret,
    /// The authentication mode.
    pub auth: Auth,
    /// The liveness probe; `None` keeps the controller's defaults.
    pub ping: Option<Ping>,
    /// Sets [`ENV_DEBUG_ENDPOINTS`].
    pub debug_endpoints: bool,
    /// Top-level YAML sections appended to the config as given (`terminal:`, `maintenance:`,
    /// `registries:`, `audit:`): Go's `controllerOpts` config structs, written as the loader reads
    /// them. It must not repeat a section the launch writes (`server`, `db`, `auth`, and `agents`
    /// when [`ControllerLaunch::ping`] is set).
    pub extra_config: String,
    /// The database to open instead of a fresh one in the launch's own directory: a test that
    /// restarts a controller on the state an earlier one left (its audit trail, say) names the
    /// same file both times.
    pub db_path: Option<PathBuf>,
    /// The launcher's settings.
    pub options: Options,
}

/// `extra` as the end of a config: nothing when empty, otherwise ending in a newline.
fn appended(extra: &str) -> String {
    if extra.is_empty() || extra.ends_with('\n') {
        extra.to_owned()
    } else {
        format!("{extra}\n")
    }
}

impl ControllerLaunch<'_> {
    /// The controller's config: its address, its database, its authentication with the bootstrap
    /// token, and the liveness probe when one is set.
    #[must_use]
    pub fn config(&self, addr: SocketAddr, db_path: &Path) -> String {
        let mut config = format!(
            "server:\n  addr: {}\ndb:\n  path: {}\nauth:\n  bootstrap_token: {}\n",
            quoted(&addr.to_string()),
            quoted(&db_path.to_string_lossy()),
            quoted(self.bootstrap_token.expose()),
        );
        match &self.auth {
            Auth::None => config.push_str("  mode: none\n"),
            Auth::ApiTokens(tokens) => {
                config.push_str("  mode: api_tokens\n  api_tokens:\n");
                for token in tokens {
                    let _ = write!(
                        config,
                        "    - name: {}\n      role: {}\n      token_file: {}\n",
                        quoted(&token.name),
                        quoted(&token.role),
                        quoted(&token.token_file.to_string_lossy()),
                    );
                }
            }
        }
        if let Some(ping) = self.ping {
            let _ = write!(
                config,
                "agents:\n  ping_interval: {}\n  ping_timeout: {}\n",
                quoted(&format!("{}ms", ping.interval.as_millis())),
                quoted(&format!("{}ms", ping.timeout.as_millis())),
            );
        }
        config.push_str(&appended(&self.extra_config));
        config
    }

    /// Starts the controller and waits for `/readyz`.
    ///
    /// # Errors
    ///
    /// See [`launch`]; also the temporary directory or the config could not be written.
    pub async fn start(&self, ctx: &Context) -> Result<Controller, Error> {
        let dir = tempfile::Builder::new()
            .prefix("runhold-it-controller-")
            .tempdir()
            .map_err(|error| Error::new(format!("controller directory: {error}")))?;
        let mut base_url = String::new();
        let launched = launch(ctx, self.options, |attempt| {
            let port = free_port()?;
            let addr = local_addr(port);
            let config = dir.path().join(format!("controller-{attempt}.yaml"));
            let db = self
                .db_path
                .clone()
                .unwrap_or_else(|| dir.path().join(format!("runhold-{attempt}.db")));
            std::fs::write(&config, self.config(addr, &db))
                .map_err(|error| Error::new(format!("write {}: {error}", config.display())))?;
            let mut command = Command::new(&self.binary.path, Role::Controller.as_str())
                .arg(self.binary.implementation.config_flag())
                .arg(config.to_string_lossy())
                .secret(&self.bootstrap_token);
            if self.debug_endpoints {
                command = command.env(ENV_DEBUG_ENDPOINTS, "true")?;
            }
            base_url = format!("http://{addr}");
            Ok((
                command,
                Ready::Http {
                    url: format!("{base_url}/readyz"),
                },
            ))
        })
        .await?;
        Ok(Controller {
            launched,
            base_url,
            dir,
        })
    }
}

/// A running agent.
#[derive(Debug)]
pub struct Agent {
    /// The child.
    pub launched: Launched,
    /// Its config and data directory; removed when the agent is dropped.
    pub dir: TempDir,
}

/// How to start an agent.
#[derive(Debug, Clone)]
pub struct AgentLaunch<'binary> {
    /// The binary.
    pub binary: &'binary Binary,
    /// The controller's `http://` base URL.
    pub controller_url: String,
    /// The token it enrolls with.
    pub bootstrap_token: Secret,
    /// Its node's `DOCKER_HOST`.
    pub docker_host: String,
    /// The hostname it enrolls with: its node's, or [`host_hostname`] when its Docker is
    /// unreachable.
    pub hostname: String,
    /// The status that makes it ready: [`AgentStatus::Online`], or [`AgentStatus::Degraded`] for
    /// an agent whose Docker reports unavailable.
    pub ready_status: AgentStatus,
    /// What it inherits beyond `DOCKER_HOST`.
    pub env: AgentEnv,
    /// Top-level YAML sections appended to the config as given (`compose_projects:`); it must
    /// not repeat `controller` or `data_dir`.
    pub extra_config: String,
    /// The bearer the readiness check lists agents with: a controller in `api_tokens` mode
    /// answers an anonymous `GET /api/agents` with 401.
    pub api_token: Option<Secret>,
    /// The launcher's settings.
    pub options: Options,
}

/// What an agent's environment holds beyond `DOCKER_HOST`.
#[derive(Debug, Clone, PartialEq, Eq, Default)]
pub enum AgentEnv {
    /// Nothing (finding 11): the default.
    #[default]
    Cleared,
    /// What the Compose CLI it runs needs: `DOCKER_CONFIG` set to the test's directory, and
    /// `PATH` and `HOME` from the harness's own environment, so `docker compose` resolves as it
    /// does for the developer. Go's compose agent runs in-process and inherits the whole
    /// environment.
    Compose {
        /// The Docker config directory the agent and its Compose children read.
        docker_config: PathBuf,
    },
}

/// This host's name, as a Go or Rust agent enrolls with it when its Docker does not answer
/// (`os.Hostname`, `uname`).
#[must_use]
pub fn host_hostname() -> String {
    rustix::system::uname()
        .nodename()
        .to_string_lossy()
        .into_owned()
}

impl AgentLaunch<'_> {
    /// The agent's config: the controller's `ws://` URL, the bootstrap token and the data
    /// directory, then [`AgentLaunch::extra_config`].
    #[must_use]
    pub fn config(&self, data_dir: &Path) -> String {
        let url = self.controller_url.replacen("http://", "ws://", 1);
        format!(
            "controller:\n  url: {}\n  bootstrap_token: {}\ndata_dir: {}\n{}",
            quoted(&url),
            quoted(self.bootstrap_token.expose()),
            quoted(&data_dir.to_string_lossy()),
            appended(&self.extra_config),
        )
    }

    /// The command that runs the agent on `config`, its environment taken from `lookup` where
    /// [`AgentLaunch::env`] asks for the harness's own.
    ///
    /// # Errors
    ///
    /// A variable the launcher refuses ([`Command::env`]).
    pub fn command(
        &self,
        config: &Path,
        lookup: impl Fn(&str) -> Option<String>,
    ) -> Result<Command, Error> {
        let mut command = Command::new(&self.binary.path, Role::Agent.as_str())
            .arg(self.binary.implementation.config_flag())
            .arg(config.to_string_lossy())
            .env("DOCKER_HOST", &self.docker_host)?
            .secret(&self.bootstrap_token);
        if let AgentEnv::Compose { docker_config } = &self.env {
            command = command.env("DOCKER_CONFIG", &docker_config.to_string_lossy())?;
            for key in ["PATH", "HOME"] {
                if let Some(value) = lookup(key) {
                    command = command.env(key, &value)?;
                }
            }
        }
        Ok(command)
    }

    /// Starts the agent and waits until the controller lists it in
    /// [`AgentLaunch::ready_status`].
    ///
    /// # Errors
    ///
    /// See [`launch`]; also the temporary directory or the config could not be written.
    pub async fn start(&self, ctx: &Context) -> Result<Agent, Error> {
        let dir = tempfile::Builder::new()
            .prefix("runhold-it-agent-")
            .tempdir()
            .map_err(|error| Error::new(format!("agent directory: {error}")))?;
        let mut api = Api::new(&self.controller_url)?;
        if let Some(token) = &self.api_token {
            api = api.with_token(token.clone());
        }
        let launched = launch(ctx, self.options, |attempt| {
            let data_dir = dir.path().join(format!("data-{attempt}"));
            std::fs::create_dir(&data_dir)
                .map_err(|error| Error::new(format!("create {}: {error}", data_dir.display())))?;
            let config = dir.path().join(format!("agent-{attempt}.yaml"));
            std::fs::write(&config, self.config(&data_dir))
                .map_err(|error| Error::new(format!("write {}: {error}", config.display())))?;
            let command = self.command(&config, |key| std::env::var(key).ok())?;
            Ok((
                command,
                Ready::Agent {
                    api: api.clone(),
                    hostname: self.hostname.clone(),
                    status: self.ready_status,
                },
            ))
        })
        .await?;
        Ok(Agent { launched, dir })
    }
}

#[cfg(test)]
mod tests;
