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
//! The database-backed [`BackoffStore`] (`backoffstore_db.go`): a controller that restarts
//! mid-backoff would otherwise resume asking a registry that told it to stop.

use futures_util::future::BoxFuture;
use jiff::Timestamp;
use sqlx::SqlitePool;

use super::throttle::{BackoffState, BackoffStore, OpClass, StoreError};
use crate::db::repo::registry_host_backoff::{self, RegistryHostBackoff};

/// Backoff in `registry_host_backoff` (`NewDBBackoffStore`).
#[derive(Debug, Clone)]
pub struct DbBackoffStore {
    db: SqlitePool,
}

impl DbBackoffStore {
    /// A store over `db`.
    #[must_use]
    pub const fn new(db: SqlitePool) -> Self {
        Self { db }
    }
}

/// `time.UnixNano` (an instant outside `int64` nanoseconds saturates; Go's is undefined).
fn unix_nano(instant: Timestamp) -> i64 {
    i64::try_from(instant.as_nanosecond()).unwrap_or(if instant < Timestamp::UNIX_EPOCH {
        i64::MIN
    } else {
        i64::MAX
    })
}

/// `time.Unix(0, nanos)`.
fn from_unix_nano(nanos: i64) -> Timestamp {
    Timestamp::from_nanosecond(i128::from(nanos)).unwrap_or(Timestamp::UNIX_EPOCH)
}

impl BackoffStore for DbBackoffStore {
    fn get<'store>(
        &'store self,
        host: &'store str,
        class: OpClass,
    ) -> BoxFuture<'store, Result<Option<BackoffState>, StoreError>> {
        Box::pin(async move {
            let row =
                registry_host_backoff::get_registry_host_backoff(&self.db, host, class.as_str())
                    .await
                    .map_err(|error| StoreError(format!("read host backoff: {error}")))?;
            Ok(row.map(|row| BackoffState {
                attempt: row.attempt,
                next_attempt_at: from_unix_nano(row.next_attempt_at),
                set_at: from_unix_nano(row.set_at),
                last_error: row.last_error.unwrap_or_default(),
            }))
        })
    }

    fn set<'store>(
        &'store self,
        host: &'store str,
        class: OpClass,
        state: BackoffState,
    ) -> BoxFuture<'store, Result<(), StoreError>> {
        Box::pin(async move {
            let row = RegistryHostBackoff {
                host: host.to_owned(),
                class: class.as_str().to_owned(),
                attempt: state.attempt,
                next_attempt_at: unix_nano(state.next_attempt_at),
                set_at: unix_nano(state.set_at),
                last_error: Some(state.last_error).filter(|text| !text.is_empty()),
                updated_at: unix_nano(state.set_at),
            };
            registry_host_backoff::upsert_registry_host_backoff(&self.db, &row)
                .await
                .map_err(|error| StoreError(format!("record host backoff: {error}")))
        })
    }

    fn clear_older_than<'store>(
        &'store self,
        host: &'store str,
        class: OpClass,
        started_at: Timestamp,
    ) -> BoxFuture<'store, Result<(), StoreError>> {
        Box::pin(async move {
            registry_host_backoff::delete_registry_host_backoff_older_than(
                &self.db,
                host,
                class.as_str(),
                unix_nano(started_at),
            )
            .await
            .map_err(|error| StoreError(format!("clear host backoff: {error}")))
        })
    }
}
