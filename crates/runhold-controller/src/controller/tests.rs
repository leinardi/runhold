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

use std::sync::Arc;

use clock::FakeClock;

use super::{CONFIG_EXIT_CODE, RunError, prepare, run};
use crate::config::ControllerConfig;
use crate::db::{self, DbError};
use crate::http::router::TableOptions;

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

/// A configuration that cannot run exits 2 and names the problem on stderr (difference 5).
#[test]
fn a_config_that_cannot_run_exits_two() {
    let (code, _, stderr) = prepared(&[], &[("RUNHOLD_NOT_A_KEY", "x")]);
    assert_eq!(code, Some(ExitCode::from(CONFIG_EXIT_CODE)));
    assert!(stderr.starts_with("controller: load config: "), "{stderr}");
    assert!(stderr.contains("not_a_key"), "{stderr}");

    let (code, _, stderr) = prepared(&["--config", "/nonexistent/controller.yaml"], &[]);
    assert_eq!(code, Some(ExitCode::from(CONFIG_EXIT_CODE)));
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
