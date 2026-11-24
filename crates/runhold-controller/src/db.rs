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

//! The database (`internal/db`): one SQLite connection with Go's pragmas, and the schema as one
//! embedded baseline migration (difference 11).
//!
//! The baseline is the schema a database migrated by the Go controller through goose's 044 holds,
//! and `testenv/fixtures/db/schema.json`, written from Go, is the gate that keeps them equal. A
//! database the Go controller migrated carries `goose_db_version` and is refused: Runhold is
//! unreleased, so there is no installed base to carry over, and the fix is a fresh volume.
//!
//! Migrations after the baseline go forward only (decision 2): no down step, and a data
//! migration is tested by migrating to the version before it, seeding, migrating and asserting
//! (`db::testing::at_version`, test-only).

use std::path::{Path, PathBuf};
use std::time::Duration;

use sqlx::migrate::{MigrateError, Migrator};
use sqlx::sqlite::{SqliteConnectOptions, SqliteJournalMode, SqlitePoolOptions, SqliteSynchronous};
use sqlx::{ConnectOptions as _, SqlitePool};

pub mod repo;
pub mod stamp;
#[cfg(test)]
pub(crate) mod testing;
#[cfg(test)]
mod tests;

/// The schema's migrations, embedded in the binary and applied at startup.
pub static MIGRATOR: Migrator = sqlx::migrate!("./migrations");

/// How long a statement waits on a lock held elsewhere (`PRAGMA busy_timeout=5000`).
const BUSY_TIMEOUT: Duration = Duration::from_secs(5);

/// The page cache, in KiB when negative (`PRAGMA cache_size=-16384`, 16 MiB).
const CACHE_SIZE: &str = "-16384";

/// Why the database could not be opened or migrated.
#[derive(Debug, thiserror::Error)]
#[non_exhaustive]
pub enum DbError {
    /// The file could not be opened or created, or a pragma was refused.
    #[error("open database {path:?}: {source}")]
    Open {
        /// The configured `db.path`.
        path: PathBuf,
        /// What SQLite answered.
        #[source]
        source: sqlx::Error,
    },
    /// The database was migrated by the Go controller (difference 11).
    #[error(
        "migrate database: it was migrated by the Go controller (goose_db_version); the Rust \
         controller does not read it: start on a fresh volume"
    )]
    GoDatabase,
    /// Whether the database holds Go's migration table could not be read.
    #[error("migrate database: inspect the schema: {0}")]
    Inspect(#[source] sqlx::Error),
    /// A migration failed, or the applied ones do not match the embedded ones.
    #[error("migrate database: {0}")]
    Migrate(#[source] MigrateError),
}

/// The connection options for `path`: Go's pragmas, the file created when missing, and no
/// statement logging. sqlx logs every statement at debug and a slow one at warn, which Go's
/// `database/sql` never did: `log.level: debug` drowned Runhold's own lines in SQL text (the QA
/// round of M5 phase 13).
fn options(path: &Path) -> SqliteConnectOptions {
    SqliteConnectOptions::new()
        .disable_statement_logging()
        .filename(path)
        .create_if_missing(true)
        .journal_mode(SqliteJournalMode::Wal)
        .busy_timeout(BUSY_TIMEOUT)
        .foreign_keys(true)
        .synchronous(SqliteSynchronous::Normal)
        .pragma("cache_size", CACHE_SIZE)
}

/// A pool of exactly one connection, as Go's `SetMaxOpenConns(1)`: SQLite has one writer, and a
/// single connection avoids contention for its lock (decision 10). The connection is never
/// retired, so an in-memory database lives as long as the pool.
async fn connect(options: SqliteConnectOptions) -> Result<SqlitePool, sqlx::Error> {
    SqlitePoolOptions::new()
        .max_connections(1)
        .min_connections(1)
        .idle_timeout(None)
        .max_lifetime(None)
        .connect_with(options)
        .await
}

/// Opens the SQLite database at `path`, creating it when missing, with Go's pragmas.
///
/// # Errors
///
/// [`DbError::Open`] when the file cannot be opened or created, or a pragma is refused.
pub async fn open(path: &Path) -> Result<SqlitePool, DbError> {
    connect(options(path))
        .await
        .map_err(|source| DbError::Open {
            path: path.to_owned(),
            source,
        })
}

/// Applies the migrations not yet applied, after refusing a database the Go controller migrated.
///
/// # Errors
///
/// [`DbError::GoDatabase`] for a database holding `goose_db_version`; [`DbError::Inspect`] or
/// [`DbError::Migrate`] when the schema cannot be read or a migration fails.
pub async fn migrate(pool: &SqlitePool) -> Result<(), DbError> {
    refuse_go_database(pool).await?;
    MIGRATOR.run(pool).await.map_err(DbError::Migrate)
}

/// Refuses a database whose schema holds goose's version table.
async fn refuse_go_database(pool: &SqlitePool) -> Result<(), DbError> {
    let goose = sqlx::query_scalar!(
        r#"SELECT COUNT(*) AS "count!: i64" FROM sqlite_master
           WHERE type = 'table' AND name = 'goose_db_version'"#
    )
    .fetch_one(pool)
    .await
    .map_err(DbError::Inspect)?;
    if goose == 0 {
        Ok(())
    } else {
        Err(DbError::GoDatabase)
    }
}
