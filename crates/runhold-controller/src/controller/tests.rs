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

use std::ffi::OsString;
use std::process::ExitCode;

use std::future::Future;
use std::net::SocketAddr;
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{Arc, Mutex};
use std::time::Duration;

use clock::FakeClock;
use tokio::time::Instant;

use super::{CONFIG_EXIT_CODE, Controller, RunError, prepare, run, services};
use crate::audit::sink::{Delivery, DeliveryError, Sink};
use crate::audit::{AuditPublisher as _, Event, SinkAuditor};
use crate::auth::api_token::LoadedTokens;
use crate::clientip::Resolver;
use crate::config::{AuthMode, ControllerConfig};
use crate::db::{self, DbError};
use crate::dispatcher::{Caller, Tracker};
use crate::http::auth::Authenticator;
use crate::http::router::TableOptions;
use crate::http::server;
use crate::shutdown::{self, Budgets, Step, StepError, Target};

/// What `prepare` answered and wrote.
fn prepared(args: &[&str], environment: &[(&str, &str)]) -> (Option<ExitCode>, String, String) {
    let environment: Vec<(String, String)> = environment
        .iter()
        .map(|(name, value)| ((*name).to_owned(), (*value).to_owned()))
        .collect();
    let (mut stdout, mut stderr) = (Vec::new(), Vec::new());
    let code = prepare(
        args.iter().map(OsString::from),
        &environment,
        &mut stdout,
        &mut stderr,
    )
    .err();
    (
        code,
        String::from_utf8(stdout).expect("UTF-8"),
        String::from_utf8(stderr).expect("UTF-8"),
    )
}

/// A help request prints the usage on stdout and exits 0.
#[test]
fn help_exits_zero_with_the_usage_on_stdout() {
    let (code, stdout, stderr) = prepared(&["--help"], &[]);
    assert_eq!(code, Some(ExitCode::SUCCESS));
    assert!(stdout.contains("--config <PATH>"), "{stdout}");
    assert!(stderr.is_empty(), "{stderr}");
}

/// A version request prints `controller <version>` on stdout and exits 0 before any
/// configuration is read: an environment and a config file that cannot load change nothing
/// (difference 37).
#[test]
fn version_exits_zero_with_the_version_on_stdout() {
    let want = format!("controller {}\n", runhold_protocol::buildinfo::version());
    for line in [
        &["--version"][..],
        &["--version", "--config", "/nonexistent/controller.yaml"],
    ] {
        let (code, stdout, stderr) = prepared(line, &[("RUNHOLD_NOT_A_KEY", "x")]);
        assert_eq!(code, Some(ExitCode::SUCCESS), "{line:?}: {stderr}");
        assert_eq!(stdout, want, "{line:?}");
        assert!(stderr.is_empty(), "{line:?}: {stderr}");
    }
}

/// The single-dash `-help` the identity check sends is refused with exit 2 and the exact text
/// the harness expects of the Rust controller (`testenv::identity::RUST_CONTROLLER_REFUSAL`).
#[test]
fn single_dash_help_is_refused_with_exit_two() {
    let (code, stdout, stderr) = prepared(&["-help"], &[]);
    assert_eq!(code, Some(ExitCode::from(2)));
    assert!(stdout.is_empty(), "{stdout}");
    assert_eq!(
        stderr,
        "controller: -help is not an option; write it as --help\nUsage: controller [OPTIONS]\n"
    );
}

/// A configuration that cannot run exits 1, as Go's `main` does, and names the problem on
/// stderr (finding 219).
#[test]
fn a_config_that_cannot_run_exits_one() {
    assert_eq!(CONFIG_EXIT_CODE, 1);
    let (code, _, stderr) = prepared(&[], &[("RUNHOLD_NOT_A_KEY", "x")]);
    assert_eq!(code, Some(ExitCode::FAILURE));
    assert!(stderr.starts_with("controller: load config: "), "{stderr}");
    assert!(stderr.contains("not_a_key"), "{stderr}");

    let (code, _, stderr) = prepared(&["--config", "/nonexistent/controller.yaml"], &[]);
    assert_eq!(code, Some(ExitCode::FAILURE));
    assert!(stderr.starts_with("controller: load config: "), "{stderr}");
}

/// The defaults run once an auth mode is chosen, which Go requires: `prepare` hands back a
/// configuration.
#[test]
fn the_defaults_run() {
    let (code, stdout, stderr) = prepared(&[], &[("RUNHOLD_AUTH__MODE", "none")]);
    assert_eq!(code, None, "{stderr}");
    assert!(stdout.is_empty() && stderr.is_empty());
}

/// Startup migrates the database before it serves, so a volume the Go controller migrated stops
/// the controller with the fresh-volume fix rather than running on a schema it does not know
/// (difference 11).
#[tokio::test]
async fn a_database_the_go_controller_migrated_stops_startup() {
    let directory = tempfile::tempdir().expect("a temporary directory");
    let path = directory.path().join("runhold.db");
    let pool = db::open(&path).await.expect("the database opens");
    sqlx::raw_sql("CREATE TABLE goose_db_version (id INTEGER PRIMARY KEY, version_id INTEGER)")
        .execute(&pool)
        .await
        .expect("Go's migration table is created");
    pool.close().await;
    let mut config = ControllerConfig::default();
    config.db.path = path;
    // A mode without credential files, so startup reaches the database.
    config.auth.mode = crate::config::AuthMode::None;
    let clock = Arc::new(FakeClock::new(jiff::Timestamp::UNIX_EPOCH));
    let error = run(config, clock, TableOptions::default())
        .await
        .expect_err("Go's database is refused");
    assert!(
        matches!(error, RunError::Db(DbError::GoDatabase)),
        "{error:?}"
    );
    assert!(error.to_string().contains("fresh volume"), "{error}");
}

/// A credential file that cannot authenticate anyone stops startup before the database opens
/// (Go's `checkAuthFiles` in `loadConfig`, finding 105): no database file is created, and the
/// error names the key and the file, never what it holds.
#[tokio::test]
async fn an_unusable_credential_file_stops_startup_before_the_database() {
    let directory = tempfile::tempdir().expect("a temporary directory");
    let mut config = ControllerConfig::default();
    config.db.path = directory.path().join("runhold.db");
    config.auth.mode = crate::config::AuthMode::LocalAdmin;
    config.auth.local_admin.password_file = directory.path().join("absent.hash");
    let clock = Arc::new(FakeClock::new(jiff::Timestamp::UNIX_EPOCH));
    let error = run(config, clock, TableOptions::default())
        .await
        .expect_err("the password file is missing");
    assert!(matches!(error, RunError::AuthFiles(_)), "{error:?}");
    assert!(
        error
            .to_string()
            .starts_with("auth.local_admin.password_file: read password file "),
        "{error}"
    );
    assert!(
        !directory.path().join("runhold.db").exists(),
        "the database was opened"
    );
}

/// How long a startup that must stop on its own is given before the test fails.
const STARTUP_STOPS: Duration = Duration::from_secs(30);

/// One token file under two roles, here through a symlink that config validation cannot see,
/// stops startup before the database as any unusable credential file does, so the controller
/// exits 1 (difference 39). The error names both entries, never the token.
#[tokio::test]
async fn a_token_file_under_two_roles_stops_startup_before_the_database() {
    let (directory, path) = crate::auth::tests::write_file(b"shared-secret");
    let symlink = directory.path().join("token-link");
    std::os::unix::fs::symlink(&path, &symlink).expect("a symlink");
    let mut config = ControllerConfig::default();
    config.db.path = directory.path().join("runhold.db");
    config.auth.mode = AuthMode::ApiTokens;
    config.auth.api_tokens = vec![
        crate::auth::api_token::tests::entry("ops", "admin", &path),
        crate::auth::api_token::tests::entry("ci", "viewer", &symlink),
    ];
    let clock = Arc::new(FakeClock::new(jiff::Timestamp::UNIX_EPOCH));
    // Bounded: a startup that got past the check would serve until a signal.
    let error = tokio::time::timeout(STARTUP_STOPS, run(config, clock, TableOptions::default()))
        .await
        .expect("startup stops")
        .expect_err("one file under two roles is refused");
    assert!(matches!(error, RunError::AuthFiles(_)), "{error:?}");
    let text = error.to_string();
    assert!(
        text.starts_with("auth.api_tokens: api token \"ci\" (entry 1)"),
        "{text}"
    );
    assert!(text.contains("\"ops\" (entry 0)"), "{text}");
    assert!(!text.contains("shared-secret"), "{text}");
    assert!(
        !directory.path().join("runhold.db").exists(),
        "the database was opened"
    );
}

/// Startup opens each token file exactly once, up to and past the router's check: a registry
/// entry the store refuses stops startup only after the check is built (`serve`), and by then
/// each file has been opened once, by the load before the database.
#[tokio::test]
async fn startup_opens_each_token_file_once() {
    let directory = tempfile::tempdir().expect("a temporary directory");
    let (_viewer_dir, viewer) = crate::auth::tests::write_file(b"viewer-token");
    let (_admin_dir, admin) = crate::auth::tests::write_file(b"admin-token");
    let files = [viewer, admin];
    let mut config = ControllerConfig::default();
    config.db.path = directory.path().join("runhold.db");
    config.auth.mode = AuthMode::ApiTokens;
    config.auth.api_tokens = vec![
        crate::auth::api_token::tests::entry("ci", "viewer", &files[0]),
        crate::auth::api_token::tests::entry("ops", "admin", &files[1]),
    ];
    // Unvalidated here, so the registry store refuses it after the router's check is built.
    config.registries = vec![crate::config::Registry {
        host: "registry.example".to_owned(),
        auth: crate::config::RegistryAuth {
            kind: "unknown".to_owned(),
            ..crate::config::RegistryAuth::default()
        },
    }];
    let log = crate::auth::api_token::tests::OpenLog::start();
    let clock = Arc::new(FakeClock::new(jiff::Timestamp::UNIX_EPOCH));
    let error = tokio::time::timeout(STARTUP_STOPS, run(config, clock, TableOptions::default()))
        .await
        .expect("startup stops")
        .expect_err("the registry entry is refused");
    assert!(
        error.to_string().contains("unsupported auth type"),
        "{error}"
    );
    assert_eq!(log.finish(), files, "each token file is opened once");
}

/// Short real budgets (Go's `testBudgets`): the shutdown tests assert order and proportion, and a
/// few hundred milliseconds keep both observable without a slow suite.
const BUDGETS: Budgets = Budgets {
    grace: Duration::from_millis(800),
    terminal: Duration::from_millis(100),
    reserve: Duration::from_millis(400),
};

/// The controller as `serve` assembles it, on a fresh database: the real services (hub, tracker,
/// dispatcher, auditor on `sinks`) and the HTTP server on a loopback port, whose address is
/// returned with it.
async fn started(sinks: Option<SinkAuditor>) -> (Controller, SocketAddr) {
    let mut config = ControllerConfig::default();
    config.auth.mode = AuthMode::None;
    let clock = crate::hub::testing::test_clock();
    let database = db::testing::memory().await;
    let clients = Resolver::new(&config.server.trusted_proxy_prefixes());
    let checks = Authenticator::new(
        Some(config.auth.mode),
        &config.auth,
        LoadedTokens::default(),
        &clients,
    );
    let registry =
        super::images::build_registry(&config, &database, &clock).expect("a registry client");
    let (services, notifier) = services(
        &config,
        &clock,
        &database,
        &clients,
        sinks,
        &registry,
        std::sync::Arc::new(crate::metrics::Prometheus::new()),
    );
    let listener = server::listen("127.0.0.1:0")
        .await
        .expect("a loopback listener");
    let addr = listener.local_addr().expect("its address");
    let controller = Controller::start(
        services,
        notifier,
        checks,
        &TableOptions::default(),
        Some(listener),
    );
    (controller, addr)
}

/// The controller's tracker.
fn tracker(controller: &Controller) -> &Tracker {
    controller.tracker.as_ref().expect("a tracker")
}

/// Whether `tracker` still admits an operation; one admitted is released at once.
fn admits(tracker: &Tracker) -> bool {
    tracker
        .detach(Caller::from_identity(None, ""), Duration::ZERO)
        .is_ok()
}

/// The real controller's steps, each noted as it starts with what the steps before it left.
struct Watched<'c> {
    controller: &'c Controller,
    addr: SocketAddr,
    steps: Mutex<Vec<&'static str>>,
}

impl Watched<'_> {
    fn note(&self, step: &'static str) {
        self.steps.lock().expect("lock poisoned").push(step);
    }
}

impl Target for Watched<'_> {
    fn close_maintenance_admission(&self) {
        self.note("maintenance_admission");
        self.controller.close_maintenance_admission();
    }

    fn stop_terminal(&self, deadline: Instant) -> impl Future<Output = ()> + Send {
        self.note("terminal");
        self.controller.stop_terminal(deadline)
    }

    fn stop_maintenance(&self, deadline: Instant) -> impl Future<Output = ()> + Send {
        self.note("maintenance");
        self.controller.stop_maintenance(deadline)
    }

    fn stop_notifications(&self, deadline: Instant) -> impl Future<Output = ()> + Send {
        self.note("notifications");
        self.controller.stop_notifications(deadline)
    }

    async fn shutdown_http(&self, deadline: Instant) -> Result<(), StepError> {
        self.note("http");
        assert!(
            tokio::net::TcpStream::connect(self.addr).await.is_ok(),
            "the server stopped accepting before its step"
        );
        self.controller.shutdown_http(deadline).await
    }

    fn close_admission(&self) {
        self.note("close_admission");
        assert!(
            admits(tracker(self.controller)),
            "admission closed before its step"
        );
        self.controller.close_admission();
    }

    fn hand_off_operations(&self) {
        self.note("hand_off");
        self.controller.hand_off_operations();
    }

    async fn drain_agent_sessions(&self, deadline: Instant) -> Result<(), StepError> {
        self.note("drain");
        assert!(
            !admits(tracker(self.controller)),
            "the drain ran with admission open"
        );
        assert!(
            tokio::net::TcpStream::connect(self.addr).await.is_err(),
            "the drain ran with the server still accepting"
        );
        self.controller.drain_agent_sessions(deadline).await
    }

    async fn wait_operations(&self, deadline: Instant) -> Result<(), StepError> {
        self.note("wait");
        self.controller.wait_operations(deadline).await
    }

    async fn close_auditor(&self, deadline: Instant) -> Result<(), StepError> {
        self.note("auditor");
        assert!(
            tracker(self.controller).open_operations().is_empty(),
            "the auditor closed with operations open"
        );
        self.controller.close_auditor(deadline).await
    }
}

/// The sequence over the real controller runs every step in decision 4's order, each after
/// what the one before it promised: the server serving until its step and refusing after it,
/// admission open until its step and closed for the drain, nothing open for the auditor close.
///
/// Go: `TestRunShutdown_Order`
#[tokio::test]
async fn the_real_controller_shuts_down_in_order() {
    let (controller, addr) = started(None).await;
    let watched = Watched {
        controller: &controller,
        addr,
        steps: Mutex::default(),
    };
    shutdown::run(&watched, BUDGETS)
        .await
        .expect("the shutdown is clean");
    assert_eq!(
        *watched.steps.lock().expect("lock poisoned"),
        [
            "maintenance_admission",
            "terminal",
            "maintenance",
            "notifications",
            "http",
            "close_admission",
            "hand_off",
            "drain",
            "wait",
            "auditor"
        ]
    );
}

/// An operation still open at the deadline is named by the real tracker's wait, and the
/// sequence still returns within its budget.
///
/// Go: `TestRunShutdown_OperationOpenAtTheDeadlineIsNamed`
#[tokio::test]
async fn the_real_controller_names_an_operation_open_at_the_deadline() {
    let (controller, _) = started(None).await;
    let stuck = tracker(&controller)
        .detach(Caller::from_identity(None, ""), Duration::from_secs(60))
        .expect("admission is open");
    stuck.label("op-stuck");
    let began = Instant::now();
    let stopped = shutdown::run(&controller, BUDGETS)
        .await
        .expect_err("the operation is still open");
    let elapsed = began.elapsed();
    drop(stuck);
    assert_eq!(stopped.failures.len(), 1, "{stopped}");
    assert_eq!(
        stopped.failed(Step::Operations),
        Some(&StepError::Failed(
            "operations still open (op-stuck): context deadline exceeded".to_owned()
        ))
    );
    assert!(
        elapsed < BUDGETS.grace + Duration::from_secs(1),
        "the shutdown took {elapsed:?}"
    );
}

/// A sink whose every delivery hangs until it is interrupted, noting that one started.
#[derive(Debug, Default)]
struct Hanging(AtomicBool);

impl Sink for Hanging {
    fn name(&self) -> &'static str {
        "hanging"
    }

    fn target(&self) -> &'static str {
        "nowhere"
    }

    fn deliver<'a>(&'a self, _event: &'a Event) -> Delivery<'a> {
        self.0.store(true, Ordering::SeqCst);
        Box::pin(std::future::pending())
    }

    fn timed_out(&self) -> DeliveryError {
        DeliveryError("timed out".to_owned())
    }
}

/// A sink delivery still hanging at the deadline is interrupted, so the real controller's
/// shutdown returns within the drain budget; the close reports the interruption itself, in Go's
/// words, rather than as the step's cut (decision 8, finding 135).
///
/// Go: `TestRunShutdown_HangingSinkDeliveryIsInterrupted`
#[tokio::test]
async fn the_real_controller_interrupts_a_hanging_sink_delivery() {
    let clock = crate::hub::testing::test_clock();
    let hanging = Arc::new(Hanging::default());
    let sinks = SinkAuditor::new(vec![Arc::clone(&hanging) as _], &clock);
    let (controller, _) = started(Some(sinks)).await;
    controller
        .auditor
        .as_ref()
        .expect("an auditor")
        .publish_audit(&crate::audit::tests::event("container.restart"));
    crate::hub::testing::wait_for(Duration::from_secs(5), "the delivery", || {
        hanging.0.load(Ordering::SeqCst)
    })
    .await;
    let began = Instant::now();
    let stopped = shutdown::run(&controller, BUDGETS)
        .await
        .expect_err("the delivery was interrupted");
    let elapsed = began.elapsed();
    assert!(
        elapsed < BUDGETS.grace + Duration::from_millis(500),
        "the hanging delivery outlived the drain budget: {elapsed:?}"
    );
    assert!(!admits(tracker(&controller)), "admission is closed");
    assert_eq!(stopped.failures.len(), 1, "{stopped}");
    assert_eq!(
        stopped.failed(Step::Auditor),
        Some(&StepError::Failed(
            "audit sink delivery interrupted at close (1 sinks): context deadline exceeded"
                .to_owned()
        ))
    );
}
