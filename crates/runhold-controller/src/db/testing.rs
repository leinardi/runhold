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

//! Databases for tests: a fresh in-memory one per call, with Go's pragmas and one connection, as
//! `internal/db/dbtest` gives Go's tests.

use sqlx::SqlitePool;
use sqlx::sqlite::SqliteConnectOptions;

use super::{MIGRATOR, connect, migrate, options};

/// A fresh, empty in-memory database: nothing written to it reaches any other.
async fn empty() -> SqlitePool {
    // `:memory:` gives each connection its own database, and the pool holds exactly one.
    let options: SqliteConnectOptions = options(":memory:".as_ref());
    connect(options).await.expect("an in-memory database opens")
}

/// A fresh in-memory database with every migration applied.
pub(crate) async fn memory() -> SqlitePool {
    let pool = empty().await;
    migrate(&pool).await.expect("the migrations apply");
    pool
}

/// A fresh in-memory database migrated up to and including `version`, with `seed` run on it:
/// the state a data migration after `version` starts from. The test then calls
/// [`migrate`](super::migrate) and asserts on what the migration made of the seed (decision 2).
pub(crate) async fn at_version(version: i64, seed: &'static str) -> SqlitePool {
    let pool = empty().await;
    MIGRATOR
        .run_to(version, &pool)
        .await
        .expect("the migrations up to the version apply");
    sqlx::raw_sql(seed)
        .execute(&pool)
        .await
        .expect("the seed runs");
    pool
}
/// A running digest refresh `run_id` whose workset is the one Swarm service `target_id`,
/// pending: what a run records before it dispatches anything.
pub(crate) async fn seed_workset(db: &SqlitePool, run_id: &str, target_id: &str) {
    use super::repo::{ops_history, ops_workset};
    ops_history::insert_ops_run(
        db,
        &ops_history::NewOpsRun {
            run_id,
            job_name: "digest-refresh",
            job_type: "digest_refresh",
            trigger: "schedule",
            actor: "scheduler",
            status: "running",
            dry_run: false,
            started_at: jiff::Timestamp::from_second(1_800_000_000).expect("a time"),
        },
    )
    .await
    .expect("the run");
    ops_workset::insert_workset(
        db,
        run_id,
        &[ops_workset::NewTarget {
            ordinal: 0,
            target_type: "service",
            target_id,
            target_name: target_id,
            planned_ref: "docker.io/library/nginx:latest",
            planned_old_digest: "sha256:old",
        }],
    )
    .await
    .expect("the workset");
}

/// The workset row of `target_id` in `run_id`.
pub(crate) async fn workset_row(
    db: &SqlitePool,
    run_id: &str,
    target_id: &str,
) -> super::repo::ops_workset::Target {
    super::repo::ops_workset::list_workset(db, run_id)
        .await
        .expect("the workset")
        .into_iter()
        .find(|target| target.target_id == target_id)
        .expect("the target")
}
