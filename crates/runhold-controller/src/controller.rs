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
 */

//! The controller process (`cmd/controller/main.go`): the command line, the configuration and
//! the logger, then, on the runtime, startup in Go's order, the wait for SIGINT or SIGTERM, and
//! the shutdown sequence. The system clock is built here and only here.
//!
//! Startup follows `run` in `main.go`: the credential files are checked (`checkAuthFiles`, the one
//! read of the API token files) after the logger and before the database opens, then the
//! database, the auditor, the server and its background work, then the listener. Each is added,
//! in that order, by the phase that ports it (docs/internal/history/rust-port.md, M4): the database
//! in phase 2 (opened, then migrated once the signals are watched, as Go's), the credential check
//! in phase 3, the HTTP server in phase 4 (its listener opened last, on `server.addr`, as Go's
//! `ListenAndServe`), the agent hub in phase 5, the operations, the auditor and its sinks and the
//! intent sweep in phase 6 (the startup pass settles every intent a previous process left, before
//! the listener) and the terminals in phase 7. Maintenance is M5's: its runner and scheduler start
//! after the startup sweep, once the runs a previous process left `running` are failed (phase 9).
//! The notifications start before the startup sweep, since the bus has no replay, and stop in their
//! own shutdown step; the retention sweeps start around the maintenance, in Go's order (phase 11).

use std::ffi::OsString;
use std::future::Future;
use std::io::Write;
use std::process::ExitCode;
use std::sync::Arc;
use std::time::Duration;

use clock::{Clock, SystemClock};
use service_kit::tokio_util::sync::CancellationToken;
use sqlx::SqlitePool;
use tokio::net::TcpListener;
use tokio::time::Instant;

use crate::api::{self, Services, agents, stream};
use crate::audit::{self, AuditPublisher, Auditor, SinkAuditor};
use crate::auth;
use crate::auth::api_token::LoadedTokens;
use crate::cli::{self, CliError, Parsed};
use crate::clientip::Resolver;
use crate::config::{self, ControllerConfig};
use crate::db;
use crate::dispatcher::{Dispatcher, Presence, Router, Tracker};
use crate::eventbus::Bus;
use crate::http::auth::Authenticator;
use crate::http::body;
use crate::http::router::{App, DEBUG_ENDPOINTS_ENV, TableOptions, route_table};
use crate::http::server::{self, HttpServer, ListenError, ServeError};
use crate::hub::{Hub, PingConfig};
use crate::inventory::consumers::Projector;
use crate::logger::{self, Output};
use crate::maintenance::jobs::jobs_from_config;
use crate::maintenance::lock::LockManager;
use crate::maintenance::model::JOB_NAME_IMAGE_SCAN;
use crate::maintenance::prune::Pruner;
use crate::maintenance::refresh::{Checker, Dispatch, Refresher, RefresherParts, ReleaseChecker};
use crate::maintenance::runner::{Runner, RunnerParts};
use crate::maintenance::scheduler::Scheduler;
use crate::metrics;
use crate::ratelimit::enroll::EnrollLimiter;
use crate::shutdown::{self, Budgets, ShutdownError, StepError, Target};
use crate::terminal;
use crate::wsticket;

mod images;
mod notifications;
mod retention;
#[cfg(test)]
mod tests;

/// The exit status of a configuration that cannot run: 1, as Go's `main` exits on any error
/// `run` returns (the QA round of M5 phase 13, finding 219). A refused command line exits 2
/// instead ([`CliError::EXIT_CODE`]), as Go's `flag` package does.
pub const CONFIG_EXIT_CODE: u8 = 1;

/// Runs the controller with the process's arguments and environment.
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
        &mut std::io::stdout(),
        &mut std::io::stderr(),
    ) {
        Ok(config) => config,
        Err(code) => return code,
    };
    let dispatch = logger::build(config.log, Output::stdout());
    if let Err(error) = tracing::dispatcher::set_global_default(dispatch) {
        let _ = writeln!(std::io::stderr(), "controller: install the logger: {error}");
        return ExitCode::FAILURE;
    }
    for warning in config.warnings() {
        tracing::warn!("{warning}");
    }
    tracing::info!("runhold controller starting");
    // Not configuration: only a test harness sets it (difference 13).
    let debug_endpoints = environment
        .iter()
        .any(|(name, value)| name == DEBUG_ENDPOINTS_ENV && value == "true");
    let routes = TableOptions::new(&config, debug_endpoints);
    let clock: Arc<dyn Clock> = Arc::new(SystemClock);
    let runtime = match tokio::runtime::Builder::new_multi_thread()
        .enable_all()
        .build()
    {
        Ok(runtime) => runtime,
        Err(error) => {
            let _ = writeln!(std::io::stderr(), "controller: start the runtime: {error}");
            return ExitCode::FAILURE;
        }
    };
    match runtime.block_on(run(config, clock, routes)) {
        Ok(()) => ExitCode::SUCCESS,
        Err(error) => {
            let _ = writeln!(std::io::stderr(), "controller: {error}");
            ExitCode::FAILURE
        }
    }
}

/// The command line and the configuration: the configuration to run, or the exit code of a
/// help or version request (0, the usage or `controller <version>` on `stdout`, before any
/// configuration is read), of a refused command line (2) or of a configuration that cannot run
/// (1), the reason on `stderr`.
fn prepare(
    args: impl IntoIterator<Item = OsString>,
    environment: &[(String, String)],
    stdout: &mut impl Write,
    stderr: &mut impl Write,
) -> Result<ControllerConfig, ExitCode> {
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
        let _ = writeln!(stderr, "controller: load config: {error}");
        ExitCode::from(CONFIG_EXIT_CODE)
    })
}

/// Why the controller stopped with an error.
#[derive(Debug, thiserror::Error)]
#[non_exhaustive]
pub enum RunError {
    /// A credential file of the configured auth mode cannot authenticate anyone.
    #[error(transparent)]
    AuthFiles(#[from] auth::AuthFilesError),
    /// SIGINT or SIGTERM could not be watched.
    #[error("watch signals: {0}")]
    Signals(#[source] std::io::Error),
    /// The database could not be opened or migrated.
    #[error(transparent)]
    Db(#[from] db::DbError),
    /// An audit sink of the configuration cannot be built.
    #[error("build audit sinks: {0}")]
    AuditSinks(#[source] audit::sink::SinkConfigError),
    /// The registry client cannot be built.
    #[error(transparent)]
    Registry(#[from] images::RegistryError),
    /// The previous process's intents could not be listed: starting anyway would let the periodic
    /// sweep quarantine refreshes the startup reconciliation should have confirmed.
    #[error("list the previous process's action intents: {0}")]
    IntentSweep(#[source] crate::db::repo::action_lifecycle::LifecycleError),
    /// The shutdown sequence did not finish cleanly.
    #[error("shutdown: {0}")]
    Shutdown(#[from] ShutdownError),
    /// The server could not listen or stopped accepting; the shutdown sequence ran after it, and
    /// its failure, if any, follows on the next line (Go's `errors.Join`).
    #[error("server: listen and serve: {failure}{}", shutdown_line(.shutdown.as_ref()))]
    Serve {
        /// Why the server stopped.
        failure: ServeFailure,
        /// The shutdown sequence's failure after it.
        shutdown: Option<ShutdownError>,
    },
}

fn shutdown_line(shutdown: Option<&ShutdownError>) -> String {
    shutdown.map_or_else(String::new, |error| format!("\nshutdown: {error}"))
}

/// Why the server stopped serving on its own.
#[derive(Debug, thiserror::Error)]
pub enum ServeFailure {
    /// `server.addr` could not be listened on.
    #[error(transparent)]
    Listen(#[from] ListenError),
    /// The listener failed while serving.
    #[error(transparent)]
    Accept(#[from] ServeError),
}

/// The controller from startup to the end of its shutdown sequence.
async fn run(
    config: ControllerConfig,
    clock: Arc<dyn Clock>,
    routes: TableOptions,
) -> Result<(), RunError> {
    // Go's loadConfig ends with this check, so a controller that could authenticate nobody
    // stops before it opens the database.
    // It is also the one read of the API token files: the router compares against what it read.
    let tokens = auth::load_auth_files(&config.auth)?;
    let database = db::open(&config.db.path).await?;
    let result = serve(&config, clock, routes, &database, tokens).await;
    // Last, as Go's deferred Close: the shutdown sequence settles everything that writes first.
    database.close().await;
    result
}

/// The controller from a database that opened to the end of its shutdown sequence.
async fn serve(
    config: &ControllerConfig,
    clock: Arc<dyn Clock>,
    routes: TableOptions,
    database: &SqlitePool,
    tokens: LoadedTokens,
) -> Result<(), RunError> {
    let signal = shutdown_signal().map_err(RunError::Signals)?;
    db::migrate(database).await?;
    let sinks =
        audit::sink::sinks_from_config(&config.audit, &clock).map_err(RunError::AuditSinks)?;
    let sinks = (!sinks.is_empty()).then(|| SinkAuditor::new(sinks, &clock));
    let clients = Resolver::new(&config.server.trusted_proxy_prefixes());
    let checks = Authenticator::new(Some(config.auth.mode), &config.auth, tokens, &clients);
    let registry = images::build_registry(config, database, &clock)?;
    // Recorded always, as Go's collectors register at init; served only when enabled.
    let recorder = Arc::new(metrics::Prometheus::new());
    let (services, notifier) = services(
        config, &clock, database, &clients, sinks, &registry, recorder,
    );
    let dispatcher = services.dispatcher.clone();
    // Before the listener, while no agent session can exist (`startBackgroundWork`).
    reconcile_agent_liveness(database, clock.as_ref()).await;
    // Also before the listener: every intent left is a previous process's, whose target no
    // caller must see leased by a dead operation (`StartIntentSweep`), except the Swarm digest
    // refreshes the next complete inventory can confirm (maintenance.md §10.14). Their owner
    // starts the periodic sweep once it is done with them.
    let held = dispatcher
        .sweep_startup(clock.now())
        .await
        .map_err(RunError::IntentSweep)?;
    let background = CancellationToken::new();
    // Its task ends on its own, at the window's end or at `background`'s stop.
    let recovery = dispatcher.start_recovery(
        held,
        Arc::new(services.hub.clone()),
        services.hub.subscribe_published_marks(),
        background.clone(),
    );
    // Before the startup sweep, whose stale-image event the bus does not replay to a later
    // subscriber (`StartNotifications`).
    notifier.start(&background);
    images::StartupSweep {
        engine: services.images.engine(),
        database: database.clone(),
        bus: services.images.bus(),
        hosts: images::registry_hosts(config),
        // From the normalized job the scheduled scan uses, so both read one source of truth.
        stale_after: services
            .runner
            .job(JOB_NAME_IMAGE_SCAN)
            .map(|job| job.stale_after)
            .unwrap_or_default(),
        clock: Arc::clone(&clock),
    }
    .start(background.clone());
    retention::start_runtime_retention(
        database,
        &clock,
        config.events,
        config.tasks,
        config.service_update_history,
        &background,
    );
    // Then the maintenance: a run a crashed controller left `running` is failed before the
    // scheduler can start one beside it (`StartMaintenance`).
    if let Err(error) = services.runner.recover_orphans().await {
        tracing::error!(err = %error, "recover orphaned maintenance runs");
    }
    services.scheduler.start();
    // A digest refresh a stop or a crash cut short resumes once its intents are reconciled
    // (maintenance.md §10.14).
    services.runner.start_resume(recovery, background.clone());
    retention::start_notification_retention(database, &clock, &config.notifications, &background);
    tracing::info!(addr = %config.server.addr, "listening");
    let (listener, failure) = match server::listen(&config.server.addr).await {
        Ok(listener) => (Some(listener), None),
        Err(error) => (None, Some(ServeFailure::Listen(error))),
    };
    let controller = Controller::start(services, notifier, checks, &routes, listener);
    let failure = if failure.is_some() {
        failure
    } else {
        tokio::select! {
            () = signal => {
                tracing::info!("shutdown signal received");
                None
            }
            error = controller.serve_failed() => Some(ServeFailure::Accept(error)),
        }
    };
    // Go's signal context ends here, and with it the periodic sweep.
    background.cancel();
    let stopped = shutdown::run(&controller, Budgets::default()).await;
    match (failure, stopped) {
        (Some(failure), stopped) => Err(RunError::Serve {
            failure,
            shutdown: stopped.err(),
        }),
        (None, Err(error)) => Err(RunError::Shutdown(error)),
        (None, Ok(())) => {
            tracing::info!("controller stopped");
            Ok(())
        }
    }
}

/// The services every handler shares: the event bus, the hub, the auditor and what publishes
/// through it, the operation tracker and the dispatcher.
pub(crate) struct Core {
    pub(crate) bus: Bus,
    pub(crate) hub: Hub,
    pub(crate) auditor: Auditor,
    pub(crate) publisher: Arc<dyn AuditPublisher>,
    pub(crate) tracker: Tracker,
    pub(crate) dispatcher: Dispatcher,
    pub(crate) metrics: Arc<dyn metrics::Recorder>,
}

impl Core {
    /// [`Core`] as `server.New` builds it: the hub probing each session at `ping`'s cadence,
    /// and the auditor (the database, `sinks` and the bus) behind the dispatcher, admitted by
    /// `tracker`; the hub and the dispatcher count into `metrics`.
    pub(crate) fn new(
        database: &SqlitePool,
        clock: &Arc<dyn Clock>,
        ping: PingConfig,
        sinks: Option<SinkAuditor>,
        tracker: Tracker,
        metrics: Arc<dyn metrics::Recorder>,
    ) -> Self {
        let bus = Bus::new();
        let hub = Hub::new(
            database.clone(),
            Some(bus.clone()),
            Arc::clone(clock),
            Arc::clone(&metrics),
            ping,
        );
        let auditor = Auditor::new(database.clone(), Some(bus.clone()), sinks);
        let publisher: Arc<dyn AuditPublisher> = Arc::new(auditor.clone());
        let dispatcher = Dispatcher::new(
            hub.clone(),
            database.clone(),
            Arc::clone(&publisher),
            tracker.clone(),
            Arc::clone(&metrics),
            Arc::clone(clock),
        );
        Self {
            bus,
            hub,
            auditor,
            publisher,
            tracker,
            dispatcher,
            metrics,
        }
    }
}

/// The maintenance runner and scheduler (`maintenanceJobs`, `NewRunner`, `wireRunnerInputs` and
/// `scheduler.New`). An invalid maintenance configuration is logged and leaves scheduling
/// disabled rather than failing startup, and a schedule that does not register is logged.
fn maintenance(
    config: &ControllerConfig,
    core: &Core,
    database: &SqlitePool,
    engine: &Arc<crate::image::check::Engine>,
    clock: &Arc<dyn Clock>,
) -> (Runner, Arc<Scheduler>, Refresher) {
    let jobs = jobs_from_config(&config.maintenance).unwrap_or_else(|error| {
        tracing::error!(err = %error, "invalid maintenance config — maintenance scheduling disabled");
        Vec::new()
    });
    let zone = jobs
        .first()
        .map_or(jiff::tz::TimeZone::UTC, |job| job.location.clone());
    let (refresher, pruner) = maintenance_engines(core, database, engine, clock);
    let runner = Runner::new(RunnerParts {
        db: database.clone(),
        refresher: refresher.clone(),
        pruner,
        defaults: config.image.label_defaults(),
        sessions: Some(Arc::new(core.hub.clone())),
        auditor: core.auditor.clone(),
        bus: Some(core.bus.clone()),
        locks: LockManager::new(),
        clock: Arc::clone(clock),
        jobs: jobs.clone(),
        registry_hosts: images::registry_hosts(config),
        // Its own seam, apart from the checker: a refresh evaluation must never wait on a tag list.
        release_checker: Some(Arc::clone(engine) as Arc<dyn ReleaseChecker>),
        self_identity: self_identity(),
        readiness: Some(Arc::new(core.hub.clone())),
    });
    let scheduler = Arc::new(Scheduler::new(
        zone,
        Arc::new(runner.clone()),
        Arc::clone(clock),
    ));
    if let Err(error) = scheduler.register(&jobs) {
        tracing::error!(err = %error, "register maintenance jobs");
    }
    (runner, scheduler, refresher)
}

/// What this controller runs as, read once: a process does not move between containers.
fn self_identity() -> runhold_protocol::selfid::SelfIdentity {
    let identity = runhold_protocol::selfid::detect(std::path::Path::new("/"));
    tracing::info!(self_identity = ?identity, "controller identity detected");
    identity
}

/// The digest refresh and node prune engines (`NewRefresher`, `NewPruner`), dispatching through
/// `core`'s dispatcher, shared by the runner and the manual routes.
pub(crate) fn maintenance_engines(
    core: &Core,
    database: &SqlitePool,
    engine: &Arc<crate::image::check::Engine>,
    clock: &Arc<dyn Clock>,
) -> (Refresher, Pruner) {
    let dispatch: Arc<dyn Dispatch> = Arc::new(core.dispatcher.clone());
    let refresher = Refresher::new(RefresherParts {
        db: database.clone(),
        checker: Arc::clone(engine) as Arc<dyn Checker>,
        dispatch: Arc::clone(&dispatch),
        bus: Some(core.bus.clone()),
        metrics: Arc::clone(&core.metrics),
        clock: Arc::clone(clock),
    });
    let pruner = Pruner::new(dispatch, Arc::clone(&core.metrics));
    (refresher, pruner)
}

/// The handlers' services as `server.New` wires them: one event bus, the hub probing each
/// session at the configured cadence, the ticket store, enrollment throttled per client, and the
/// auditor (the database, `sinks` and the bus) behind the dispatcher, the revocation and the
/// terminal sessions, all admitted by one operation tracker.
#[expect(
    clippy::too_many_lines,
    reason = "the composition root: one field per handler of Services, which grows with each ported route; the shared Core is already extracted, and splitting the rest would only scatter the wiring"
)]
fn services(
    config: &ControllerConfig,
    clock: &Arc<dyn Clock>,
    database: &SqlitePool,
    clients: &Resolver,
    sinks: Option<SinkAuditor>,
    registry: &crate::image::registry::Client,
    recorder: Arc<metrics::Prometheus>,
) -> (Services, Arc<crate::notify::Notifier>) {
    let core = Core::new(
        database,
        clock,
        PingConfig::new(
            Duration::try_from(config.agents.ping_interval).unwrap_or_default(),
            Duration::try_from(config.agents.ping_timeout).unwrap_or_default(),
        ),
        sinks,
        Tracker::new(),
        Arc::clone(&recorder) as Arc<dyn metrics::Recorder>,
    );
    let engine = Arc::new(images::engine(
        config,
        database,
        registry,
        &core.bus,
        clock,
        Arc::clone(&core.metrics),
    ));
    let (runner, scheduler, refresher) = maintenance(config, &core, database, &engine, clock);
    let notifier = Arc::new(notifications::notifier(
        &core.bus,
        &config.notifications,
        database,
        Arc::clone(&core.metrics),
        clock,
    ));
    let Core {
        bus,
        hub,
        auditor,
        publisher,
        tracker,
        dispatcher,
        metrics,
    } = core;
    let tickets_store = wsticket::Store::new(Arc::clone(clock));
    let terminals = terminal::Manager::new(
        database.clone(),
        Arc::new(hub.clone()),
        Arc::new(auditor.clone()),
        Some(bus.clone()),
        config.terminal.clone(),
        Arc::clone(clock),
        metrics,
    );
    let projector = Projector::new(
        database.clone(),
        Arc::new(hub.clone()),
        Duration::try_from(config.inventory.completeness_stale_after).unwrap_or_default(),
        Duration::try_from(config.resources.reclaim_candidate_after).unwrap_or_default(),
        Arc::clone(clock),
    );
    let reader = api::common::inspect::Reader {
        dispatcher: dispatcher.clone(),
        router: Router::new(Arc::new(hub.clone()) as Arc<dyn Presence>),
    };
    let api::Resources {
        networks,
        volumes,
        configs,
        secrets,
    } = api::Resources::new(database, &projector, &reader, &auditor);
    let jobs = api::jobs::Handler::new(
        database.clone(),
        Arc::new(runner.clone()),
        Arc::clone(&scheduler) as Arc<dyn api::jobs::NextRuns>,
        body::DEADLINE,
    );
    let images = api::images::Handler::new(
        database.clone(),
        engine,
        api::images::ScanRunDiagnostics {
            bus: Some(bus.clone()),
            stale_after: Duration::try_from(config.maintenance.image_scan.stale_after)
                .unwrap_or_default(),
            registry_hosts: images::registry_hosts(config),
            budget: api::images::DEFAULT_DIAGNOSTIC_BUDGET,
            clock: Arc::clone(clock),
        },
        body::DEADLINE,
    );
    let planner = runner.clone();
    let self_identity = runner.self_identity().clone();
    // Taken here, as Go's newControllerStatus does: the moment the controller became able to
    // serve, which is what an uptime read off the status endpoint should mean.
    let controller_status = api::controller_status::Handler::new(
        Arc::new(database.clone()),
        auditor.clone(),
        clock.now(),
        Arc::clone(clock),
    );
    let services = Services {
        controller_status,
        server_info: crate::http::meta::ServerInfo::new(
            &config.auth,
            config.image.update_policy,
            images::registry_hosts(config),
        ),
        images,
        jobs,
        runner,
        scheduler,
        nodes: api::nodes::Handler::new(
            database.clone(),
            dispatcher.clone(),
            Duration::try_from(config.telemetry.disk.stale_after).unwrap_or_default(),
            Arc::clone(clock),
        )
        .with_planner(planner),
        containers: api::containers::Handler::new(
            database.clone(),
            dispatcher.clone(),
            Some(projector.clone()),
            Arc::clone(clock),
        )
        .with_auditor(auditor.clone()),
        networks,
        volumes,
        configs,
        secrets,
        logs: api::logs::Handler::new(
            database.clone(),
            hub.clone(),
            reader.router.clone(),
            Arc::clone(clock),
            body::DEADLINE,
        ),
        workloads: api::workloads::Handler::new(
            database.clone(),
            config.image.label_defaults(),
            Some(projector),
            Some(Arc::new(hub.clone())),
            Arc::clone(clock),
        )
        .with_refresh(dispatcher.clone(), refresher.clone())
        .with_self_identity(self_identity)
        .with_auditor(auditor.clone()),
        tasks: api::tasks::Handler::new(database.clone()),
        services: api::services::Handler::new(
            database.clone(),
            config.image.label_defaults(),
            reader,
            Arc::clone(clock),
        )
        .with_auditor(auditor.clone())
        .with_refresher(refresher),
        audit: api::audit::Handler::new(database.clone(), Arc::clone(clock)),
        problems: api::problems::Handler::new(
            database.clone(),
            config.image.label_defaults(),
            api::problems::Thresholds::from(&config.telemetry),
            Arc::clone(clock),
        ),
        quarantines: api::quarantines::Handler::new(
            database.clone(),
            Arc::clone(&publisher),
            tracker.clone(),
            Arc::clone(clock),
        ),
        revoke: agents::Revoker::new(
            database.clone(),
            hub.clone(),
            publisher,
            tracker.clone(),
            Arc::clone(clock),
        ),
        terminal: api::terminal::Handler::new(terminals, tracker),
        auditor,
        dispatcher,
        clock: Arc::clone(clock),
        hub,
        agents: agents::Handler::new(
            database.clone(),
            Arc::clone(clock),
            config.auth.bootstrap_token.clone(),
            Arc::new(EnrollLimiter::new(clients.clone())),
            body::DEADLINE,
        ),
        tickets: stream::Tickets::new(tickets_store.clone(), body::DEADLINE),
        events: stream::Events::new(bus, Arc::clone(clock)),
        tickets_store,
        metrics: recorder,
        spa: crate::http::spa::Spa::embedded(),
    };
    (services, notifier)
}

/// Marks offline every agent a previous process left online (`ReconcileAgentLiveness`). Only
/// sound before the listener: run later, it would race a reconnecting agent's own online write.
/// A failure is logged, not fatal: only the unattended node-binding handoff degrades.
async fn reconcile_agent_liveness(database: &SqlitePool, clock: &dyn Clock) {
    match db::repo::agents::reconcile_agent_liveness(database, clock.now()).await {
        Ok(0) => {}
        Ok(agents) => tracing::info!(agents, "reconciled stale agent liveness at startup"),
        Err(error) => tracing::warn!(err = %error, "agent liveness reconciliation failed"),
    }
}

/// Resolves on the first SIGINT or SIGTERM.
fn shutdown_signal() -> std::io::Result<impl Future<Output = ()>> {
    use tokio::signal::unix::{SignalKind, signal};
    let mut interrupt = signal(SignalKind::interrupt())?;
    let mut terminate = signal(SignalKind::terminate())?;
    Ok(async move {
        tokio::select! {
            _ = interrupt.recv() => {}
            _ = terminate.recv() => {}
        }
    })
}

/// The running controller's subsystems, as the shutdown sequence sees them. Each step is empty
/// until the phase that ports its subsystem fills it (see the module documentation).
#[derive(Debug, Default)]
struct Controller {
    /// The HTTP server; absent when its listener could not be opened.
    http: Option<HttpServer>,
    /// The agent hub, whose sessions the drain closes.
    hub: Option<Hub>,
    /// The operations' admission and their open set.
    tracker: Option<Tracker>,
    /// The terminal sessions, ended first at shutdown.
    terminal: Option<terminal::Manager>,
    /// The auditor, whose sink workers stop last.
    auditor: Option<Auditor>,
    /// The maintenance scheduler, stopped after the terminals.
    scheduler: Option<Arc<Scheduler>>,
    /// The notification engine, stopped after the maintenance.
    notifier: Option<Arc<crate::notify::Notifier>>,
    /// The maintenance runner, whose runs the shutdown drains.
    runner: Option<Runner>,
    /// The dispatcher, whose waiting operations the shutdown decides.
    dispatcher: Option<Dispatcher>,
}

impl Controller {
    /// The subsystems `services` holds, the HTTP server serving them on `listener` when it
    /// opened (`ListenAndServe`); without one, the shutdown sequence still settles the rest.
    fn start(
        services: Services,
        notifier: Arc<crate::notify::Notifier>,
        checks: Authenticator,
        routes: &TableOptions,
        listener: Option<TcpListener>,
    ) -> Self {
        let hub = services.hub.clone();
        let tracker = services.dispatcher.tracker().clone();
        let auditor = services.auditor.clone();
        let terminal = services.terminal.manager().clone();
        let scheduler = Arc::clone(&services.scheduler);
        let runner = services.runner.clone();
        let dispatcher = services.dispatcher.clone();
        let http = listener.map(|listener| {
            let drain = shutdown::GRACE.saturating_sub(shutdown::RESERVE);
            let app = App::new(route_table(routes), checks, services);
            HttpServer::start(listener, app.into_router(), server::config(drain))
        });
        Self {
            http,
            hub: Some(hub),
            tracker: Some(tracker),
            terminal: Some(terminal),
            auditor: Some(auditor),
            scheduler: Some(scheduler),
            notifier: Some(notifier),
            runner: Some(runner),
            dispatcher: Some(dispatcher),
        }
    }

    /// Resolves when the server stopped accepting on its own; never without a server.
    async fn serve_failed(&self) -> ServeError {
        match &self.http {
            Some(http) => http.failed().await,
            None => std::future::pending().await,
        }
    }
}

impl Target for Controller {
    /// Closes maintenance at the stop signal (maintenance.md §10.14): no run starts and no
    /// running one starts another target, while the terminals are still being closed.
    fn close_maintenance_admission(&self) {
        if let Some(runner) = &self.runner {
            runner.begin_shutdown();
        }
        if let Some(scheduler) = &self.scheduler {
            scheduler.stop_admitting();
        }
    }

    /// Ends every terminal session and drains their records (`StopTerminal`), first, so every
    /// agent is asked to stop its sessions while its socket is still open.
    fn stop_terminal(&self, deadline: Instant) -> impl Future<Output = ()> + Send {
        let terminal = self.terminal.clone();
        async move {
            let Some(terminal) = terminal else {
                return;
            };
            if let Err(error) = terminal.close(deadline).await {
                tracing::error!(err = %error, "stop terminal sessions");
            }
        }
    }

    /// Stops the maintenance scheduler and waits for its runs in flight, up to `deadline`
    /// (`StopMaintenance`).
    fn stop_maintenance(&self, deadline: Instant) -> impl Future<Output = ()> + Send {
        let scheduler = self.scheduler.clone();
        let runner = self.runner.clone();
        let dispatcher = self.dispatcher.clone();
        async move {
            let Some(scheduler) = scheduler else {
                return;
            };
            let (Some(runner), Some(dispatcher)) = (runner, dispatcher) else {
                if let Err(error) = scheduler.stop(deadline).await {
                    tracing::error!(err = %error, "stop maintenance scheduler");
                }
                return;
            };
            let budget = crate::maintenance::runner::DrainBudget {
                in_flight: shutdown::MAINTENANCE_IN_FLIGHT,
                report: shutdown::MAINTENANCE_REPORT,
            };
            crate::maintenance::runner::drain_maintenance(
                &scheduler,
                &runner,
                &dispatcher,
                deadline,
                budget,
            )
            .await;
        }
    }

    /// Unsubscribes the notification engine and lets its flap timers and queued records finish,
    /// up to `deadline` (`StopNotifications`).
    fn stop_notifications(&self, deadline: Instant) -> impl Future<Output = ()> + Send {
        let notifier = self.notifier.clone();
        async move {
            if let Some(notifier) = notifier {
                notifier.stop(deadline).await;
            }
        }
    }

    async fn shutdown_http(&self, deadline: Instant) -> Result<(), StepError> {
        match &self.http {
            Some(http) => http.shutdown(deadline).await,
            None => Ok(()),
        }
    }

    /// Decides every operation still waiting (maintenance.md §10.14): a Swarm digest refresh is
    /// handed to the next start, any other one settles when its agent's session ends.
    fn hand_off_operations(&self) {
        if let Some(dispatcher) = &self.dispatcher {
            let decided = dispatcher.cut_off_all();
            if !decided.is_empty() {
                tracing::info!(
                    operations = decided.len(),
                    "shutdown: decided the operations still waiting"
                );
            }
        }
    }

    /// Refuses every later operation; returns at once (`CloseAdmission`).
    fn close_admission(&self) {
        if let Some(tracker) = &self.tracker {
            tracker.close_admission();
        }
    }

    /// Closes every agent session and waits for each teardown (`DrainAgentSessions`): they are
    /// not the HTTP server's to wait for, and their writes must land before the database closes.
    async fn drain_agent_sessions(&self, deadline: Instant) -> Result<(), StepError> {
        match &self.hub {
            Some(hub) => hub
                .drain_sessions(deadline)
                .await
                .map_err(|error| StepError::Failed(error.to_string())),
            None => Ok(()),
        }
    }

    /// Waits for every open operation to settle (`WaitOperations`); the drain before it has
    /// woken each one whose agent it closed.
    async fn wait_operations(&self, deadline: Instant) -> Result<(), StepError> {
        match &self.tracker {
            Some(tracker) => tracker
                .wait(deadline)
                .await
                .map_err(|error| StepError::Failed(error.to_string())),
            None => Ok(()),
        }
    }

    /// Stops the sink workers (decision 8 of the M4 plan). The delivery still in flight is
    /// interrupted [`shutdown::CLOSE_MARGIN`] before the step's own deadline, so the close reports the
    /// interruption itself, as Go's does, before the sequence cuts the step (finding 135).
    async fn close_auditor(&self, deadline: Instant) -> Result<(), StepError> {
        match &self.auditor {
            Some(auditor) => auditor
                .close(
                    deadline
                        .checked_sub(shutdown::CLOSE_MARGIN)
                        .unwrap_or(deadline),
                )
                .await
                .map_err(|error| StepError::Failed(error.to_string())),
            None => Ok(()),
        }
    }
}
