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

//! The agent process (`cmd/agent/main.go`): the command line, the configuration and the logger,
//! then, on the runtime, Docker, enrollment, the collector and the controller link, in Go's
//! order. The system clock is built here and only here.

use std::ffi::OsString;
use std::io::{self, Write as _};
use std::path::{Path, PathBuf};
use std::process::ExitCode;
use std::sync::Arc;
use std::time::Duration;

use clock::{Clock, SystemClock};
use jiff::SignedDuration;
use runhold_docker::{CallContext, Client, EngineInfo};
use runhold_protocol::wire::{CAPABILITY_PINNED_REFRESH, HelloPayload, PROTOCOL_VERSION};

use crate::cli::{self, CliError, Parsed};
use crate::collector::Collector;
use crate::compose::probe::{self as compose_probe, MountLookup};
use crate::compose::refresh::{self as compose_refresh, Refresher};
use crate::compose::report::{self as compose_report, Builder as ComposeBuilder};
use crate::compose::scan::{Limits, gofs};
use crate::config::{self, AgentConfig};
use crate::enroll::{self, Attempt, EnrollBody};
use crate::executor::{ActionExecutor, Operations};
use crate::health::{EngineInfoSource, Probe};
use crate::link::{DiskSampler, Endpoint, Link, Sessions};
use crate::logger::{self, DEFAULT_RING_BYTES, Output, Ring};
use crate::logstream::{LogSource, LogStreams};
use crate::state::{self, State};
use crate::terminal::{ExecRunner, Terminals};
use crate::{buildinfo, tls};

/// The exit status of a configuration that cannot run: 1, as Go's `main` exits on any error
/// `run` returns (the QA round of M5 phase 13, finding 219); a refused command line exits 2, as
/// Go's `flag` package does.
const CONFIG_EXIT_CODE: u8 = 1;

/// How long the exit waits for terminal sessions to end (`terminalDrainBudget`, decision 4): each
/// one's teardown takes up to 4 s and its final inspect up to 1 s.
const TERMINAL_DRAIN_BUDGET: Duration = Duration::from_secs(6);

/// The command line and the configuration: the configuration to run, or the exit code of a
/// help or version request (0, the usage or `agent <version>` on `stdout`, before any
/// configuration is read), of a refused command line (2) or of a configuration that cannot run
/// (1), the reason on `stderr`.
fn prepare(
    args: impl IntoIterator<Item = OsString>,
    environment: &[(String, String)],
    stdout: &mut impl io::Write,
    stderr: &mut impl io::Write,
) -> Result<AgentConfig, ExitCode> {
    let options = match cli::parse(args) {
        Ok(Parsed::Run(options)) => options,
        Ok(Parsed::Help(text) | Parsed::Version(text)) => {
            let _ = stdout.write_all(text.as_bytes());
            return Err(ExitCode::SUCCESS);
        }
        Err(error) => {
            let _ = stderr.write_all(error.stderr().as_bytes());
            return Err(ExitCode::from(CliError::EXIT_CODE));
        }
    };
    config::load(options.config.as_deref(), environment).map_err(|error| {
        let _ = writeln!(stderr, "agent: load config: {error}");
        ExitCode::from(CONFIG_EXIT_CODE)
    })
}

/// Runs the agent with the process's arguments and environment.
#[must_use]
pub fn main() -> ExitCode {
    // Every variable, a non-UTF-8 one read lossily so that a RUNHOLD_ one is still checked.
    let environment: Vec<(String, String)> = std::env::vars_os()
        .map(|(name, value)| {
            (
                name.to_string_lossy().into_owned(),
                value.to_string_lossy().into_owned(),
            )
        })
        .collect();
    let config = match prepare(
        std::env::args_os().skip(1),
        &environment,
        &mut io::stdout(),
        &mut io::stderr(),
    ) {
        Ok(config) => config,
        Err(code) => return code,
    };
    let clock: Arc<dyn Clock> = Arc::new(SystemClock);
    // The agent keeps its recent output in memory, redacted as stdout is, so the console can
    // show it without shell access to the host.
    let ring = Ring::new(DEFAULT_RING_BYTES, Arc::clone(&clock));
    let dispatch = logger::build(config.log, Output::stdout(Some(ring.clone())));
    if let Err(error) = tracing::dispatcher::set_global_default(dispatch) {
        let _ = writeln!(io::stderr(), "agent: install the logger: {error}");
        return ExitCode::FAILURE;
    }
    let runtime = match tokio::runtime::Builder::new_multi_thread()
        .enable_all()
        .build()
    {
        Ok(runtime) => runtime,
        Err(error) => {
            let _ = writeln!(io::stderr(), "agent: start the runtime: {error}");
            return ExitCode::FAILURE;
        }
    };
    match runtime.block_on(run(config, ring, clock)) {
        Ok(()) => ExitCode::SUCCESS,
        Err(error) => {
            let _ = writeln!(io::stderr(), "agent: {error}");
            ExitCode::FAILURE
        }
    }
}

/// The agent until SIGINT or SIGTERM, or the first error that stops it.
async fn run(config: AgentConfig, ring: Ring, clock: Arc<dyn Clock>) -> Result<(), String> {
    tracing::info!("runhold agent starting");
    let docker = Arc::new(
        Client::from_env(|name| std::env::var(name).ok(), Arc::clone(&clock))
            .map_err(|error| format!("connect docker: {error}"))?,
    );
    let cx = CallContext::new();
    cancel_on_signal(&cx).map_err(|error| format!("watch signals: {error}"))?;

    // The probe retries on its own and reports each transition; an unreachable daemon still
    // enrolls and connects, so the console can show the agent as degraded.
    let probe = Probe::new(Arc::clone(&docker) as Arc<dyn EngineInfoSource>);
    let engine = docker.info(&cx).await.map_err(|error| error.to_string());
    let mut hello = build_hello(&engine, hostname);
    // Read once: a process does not move between containers, and the controller needs the answer
    // from the first hello to find Runhold's own services in a digest refresh.
    hello.self_identity = Some(compose_probe::detect_self_identity(Path::new("/")));
    // Built once, so enrollment and the WebSocket honour the same controller.tls.
    let tls = tls::client_config(&config.controller.tls)
        .map_err(|error| format!("build TLS config: {error}"))?;
    let state = match state::load(&config.data_dir) {
        Ok(state) => state,
        Err(state::LoadError::NotFound) => {
            let state = enroll_agent(&cx, &config, engine.as_ref().ok(), &tls, &*clock)
                .await
                .map_err(|error| format!("enroll: {error}"))?;
            state::save(&config.data_dir, &state)
                .map_err(|error| format!("save agent state: {error}"))?;
            state
        }
        Err(error) => return Err(format!("load agent state: {error}")),
    };

    let collector = Collector::new(Arc::clone(&docker), probe.clone(), Arc::clone(&clock));
    let executor = {
        let collector = collector.clone();
        ActionExecutor::new(
            Arc::clone(&docker) as Arc<dyn Operations>,
            Arc::new(move || collector.trigger_refresh()),
        )
        .with_compose_refresh(Arc::new(compose_refresher(&config, &docker)))
    };
    let terminals = Terminals::new(Arc::clone(&docker) as Arc<dyn ExecRunner>);
    let sessions = Sessions {
        streams: LogStreams::new(Arc::clone(&docker) as Arc<dyn LogSource>),
        ring: Some(ring),
        terminals: terminals.clone(),
    };
    tracing::info!(
        agent_id = state.agent_id,
        docker_available = engine.is_ok(),
        "starting agent"
    );
    // One builder for both Compose reports: capability, on every heartbeat, and the declared
    // project set, on its own slower cadence. They read the same configuration and run the same
    // probes, so building them from two objects would let the two answers describe different
    // configurations of the same agent.
    let compose = compose_reporter(&config, &docker, Arc::clone(&clock));
    // Volume sizing is the expensive part of a disk sample, so it has its own slower cadence.
    collector.set_volume_interval(std_duration(config.telemetry.volume_interval));
    let link = Link::builder(
        Endpoint {
            controller_url: config.controller.url.clone(),
            agent_id: state.agent_id,
            token: state.token,
            tls,
        },
        hello,
        probe.clone(),
        collector.clone(),
        Arc::new(executor),
        sessions,
        Arc::clone(&clock),
    )
    .with_compose(Arc::new(compose))
    .with_heartbeat_interval(std_duration(config.controller.heartbeat_interval))
    .with_disk_telemetry(
        Arc::new(collector) as Arc<dyn DiskSampler>,
        std_duration(config.telemetry.disk_interval),
    )
    .build();

    let probing = {
        let (probe, cx) = (probe, cx.clone());
        tokio::spawn(async move { probe.run(&cx).await })
    };
    link.run(&cx).await;

    // Disconnecting asked every terminal session to end. Their teardowns are still running, and
    // exiting under them would leave the shells they are ending behind in their containers.
    terminals.stop_all();
    let drain = CallContext::new().with_timeout(TERMINAL_DRAIN_BUDGET);
    if let Err(error) = terminals.wait(&drain).await {
        tracing::warn!(err = error, "terminal sessions still ending at exit");
    }
    let _ = probing.await;
    Ok(())
}

/// Enrolls with the bootstrap token, describing this node as the engine did.
async fn enroll_agent(
    cx: &CallContext,
    config: &AgentConfig,
    engine: Option<&EngineInfo>,
    tls: &Arc<rustls::ClientConfig>,
    clock: &dyn Clock,
) -> Result<State, enroll::EnrollError> {
    let body = EnrollBody::new(engine, hostname);
    let attempt = Attempt::new(
        &config.controller.url,
        config.controller.bootstrap_token.clone(),
        &body,
        Arc::clone(tls),
    )?;
    enroll::enroll(cx, &attempt, clock, |delay| enroll::sleep(cx, delay)).await
}

/// The agent's Compose reporter (`composeReporter`): capability once per heartbeat, and the
/// declared project set on its own cadence.
///
/// The configuration is captured here, at startup, and never re-read, so an edited
/// `compose_projects` takes effect on restart. What is re-evaluated every heartbeat is runtime
/// capability against it: whether the CLI is there, whether the files are still readable, whether
/// the mounts prove path identity. The agent's own mounts are read once per process: they are
/// fixed when its container is created.
fn compose_reporter(
    config: &AgentConfig,
    docker: &Arc<Client>,
    clock: Arc<dyn Clock>,
) -> ComposeBuilder {
    ComposeBuilder::new(compose_report::Options {
        projects: config.compose_projects.clone(),
        runner: Arc::new(compose_probe::ExecRunner::new()),
        plugin_path: String::new(),
        root: PathBuf::from("/"),
        mounts: Some(Arc::clone(docker) as Arc<dyn MountLookup>),
        docker_config_dir: docker_config_dir(|name| std::env::var_os(name)),
        // The endpoint this agent's own client resolved. A refresh pins its child process to it,
        // so an endpoint no child can be pinned to is reported as a capability answer rather
        // than discovered after a dispatch that then fails.
        docker_host: docker.daemon_host().to_owned(),
        limits: Limits::DEFAULT,
        clock,
    })
}

/// The agent's Compose refresher (`composeRefresher`): the same projects, runner, root, Docker
/// config and endpoint as the reporter, and the engine observed through the agent's own client.
fn compose_refresher(config: &AgentConfig, docker: &Arc<Client>) -> Refresher {
    Refresher::new(compose_refresh::Options {
        projects: config.compose_projects.clone(),
        runner: Arc::new(compose_probe::ExecRunner::new()),
        plugin_path: String::new(),
        root: PathBuf::from("/"),
        mounts: Some(Arc::clone(docker) as Arc<dyn MountLookup>),
        docker_config_dir: docker_config_dir(|name| std::env::var_os(name)),
        docker_host: docker.daemon_host().to_owned(),
        limits: Limits::DEFAULT,
        node: Arc::clone(docker) as Arc<dyn crate::compose::cli::Node>,
    })
}

/// The operator's Docker config directory, resolved as the Docker CLI resolves it
/// (`dockerConfigDir`): `DOCKER_CONFIG`, else `$HOME/.docker`, else none.
///
/// The directory, not the file: it is both what is read (for which registry hosts the agent holds
/// an inline credential) and what a Compose invocation is handed as `DOCKER_CONFIG`, so the
/// operator's credentials stay where the operator put them. A value that is not UTF-8 is read
/// lossily, since the reporter takes the directory as text.
fn docker_config_dir(lookup: impl Fn(&str) -> Option<OsString>) -> String {
    let set = |name: &str| {
        lookup(name)
            .filter(|value| !value.is_empty())
            .map(|value| value.to_string_lossy().into_owned())
    };
    if let Some(dir) = set("DOCKER_CONFIG") {
        return dir;
    }
    // Go's os.UserHomeDir on Unix: $HOME, an error when it is empty.
    set("HOME").map_or_else(String::new, |home| gofs::join(&home, ".docker"))
}

/// Cancels `cx` on SIGINT or SIGTERM.
fn cancel_on_signal(cx: &CallContext) -> io::Result<()> {
    use tokio::signal::unix::{SignalKind, signal};
    let mut interrupt = signal(SignalKind::interrupt())?;
    let mut terminate = signal(SignalKind::terminate())?;
    let cx = cx.clone();
    tokio::spawn(async move {
        tokio::select! {
            _ = interrupt.recv() => {}
            _ = terminate.recv() => {}
        }
        cx.cancel();
    });
    Ok(())
}

/// A validated configuration duration, which is never negative.
fn std_duration(duration: SignedDuration) -> Duration {
    Duration::try_from(duration).unwrap_or(Duration::ZERO)
}

/// This host's name (Go's `os.Hostname`), empty when it cannot be read.
fn hostname() -> String {
    rustix::system::uname()
        .nodename()
        .to_string_lossy()
        .into_owned()
}

/// The first hello: the engine's own description, or this host's name and why the engine did not
/// answer. It says its protocol version and its build, so the controller can tell "will never
/// report Compose capability" from "has not yet", and the console can mark a differing build.
fn build_hello(
    engine: &Result<EngineInfo, String>,
    hostname: impl FnOnce() -> String,
) -> HelloPayload {
    let mut hello = HelloPayload {
        docker_available: engine.is_ok(),
        swarm_role: "none".to_owned(),
        protocol_version: PROTOCOL_VERSION,
        version: buildinfo::version().to_owned(),
        capabilities: vec![CAPABILITY_PINNED_REFRESH.to_owned()],
        ..HelloPayload::default()
    };
    match engine {
        Ok(info) => {
            hello.hostname.clone_from(&info.hostname);
            hello.os.clone_from(&info.os);
            hello.arch.clone_from(&info.arch);
            hello.engine_version.clone_from(&info.engine_version);
            hello.swarm_role.clone_from(&info.swarm_role);
            hello.self_node_id.clone_from(&info.swarm_node_id);
        }
        Err(error) => {
            hello.hostname = hostname();
            hello.docker_error.clone_from(error);
        }
    }
    hello
}

#[cfg(test)]
mod tests;
