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

//! The append-only tables' retention sweeps (`internal/server/retention.go`): Docker events,
//! finished tasks, rollout transitions and notification dispatches each keep their configured
//! window. Every sweep runs once at once, so a controller restarted after a long downtime does not
//! carry the backlog until the first tick, then on its interval until the controller stops.

use std::future::Future;
use std::sync::Arc;
use std::time::Duration;

use clock::Clock;
use jiff::{SignedDuration, Timestamp};
use service_kit::tokio_util::sync::CancellationToken;
use sqlx::SqlitePool;
use tokio::time::MissedTickBehavior;

use crate::config::{Notifications, Retention};
use crate::db::repo::{docker_events, notification_dispatches, service_update_transitions, tasks};

/// The four tables a sweep prunes.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum Table {
    /// `docker_events` (`StartEventRetention`).
    DockerEvents,
    /// `tasks`, terminal rows only (`StartTaskRetention`).
    Tasks,
    /// `service_update_transitions` (`StartServiceUpdateHistoryRetention`).
    ServiceUpdateTransitions,
    /// `notification_dispatches` (`StartNotificationRetention`).
    NotificationDispatches,
}

impl Table {
    /// The warning a failed sweep logs, Go's.
    const fn failure(self) -> &'static str {
        match self {
            Self::DockerEvents => "prune docker events",
            Self::Tasks => "prune tasks",
            Self::ServiceUpdateTransitions => "prune service update transitions",
            Self::NotificationDispatches => "prune notification dispatches",
        }
    }

    /// Deletes the rows older than `cutoff`.
    async fn prune(self, database: &SqlitePool, cutoff: Timestamp) -> Result<(), sqlx::Error> {
        match self {
            Self::DockerEvents => docker_events::delete_stale_docker_events(database, cutoff).await,
            Self::Tasks => tasks::delete_stale_tasks(database, cutoff).await,
            Self::ServiceUpdateTransitions => {
                service_update_transitions::delete_stale_service_update_transitions(
                    database, cutoff,
                )
                .await
            }
            Self::NotificationDispatches => {
                notification_dispatches::delete_stale_notification_dispatches(database, cutoff)
                    .await
            }
        }
    }
}

/// Starts the four sweeps, in Go's order: the events, the tasks and the rollout history here, the
/// notifications after the maintenance starts ([`start_notification_retention`]).
pub(crate) fn start_runtime_retention(
    database: &SqlitePool,
    clock: &Arc<dyn Clock>,
    events: Retention,
    task_retention: Retention,
    service_update_history: Retention,
    stop: &CancellationToken,
) {
    for (table, retention) in [
        (Table::DockerEvents, events),
        (Table::Tasks, task_retention),
        (Table::ServiceUpdateTransitions, service_update_history),
    ] {
        start(
            table,
            retention.retention,
            retention.prune_interval,
            database,
            clock,
            stop,
        );
    }
}

/// Starts the notification dispatches' sweep (`StartNotificationRetention`).
pub(crate) fn start_notification_retention(
    database: &SqlitePool,
    clock: &Arc<dyn Clock>,
    config: &Notifications,
    stop: &CancellationToken,
) {
    start(
        Table::NotificationDispatches,
        config.history_retention,
        config.history_prune_interval,
        database,
        clock,
        stop,
    );
}

fn start(
    table: Table,
    retention: SignedDuration,
    interval: SignedDuration,
    database: &SqlitePool,
    clock: &Arc<dyn Clock>,
    stop: &CancellationToken,
) {
    let database = database.clone();
    let clock = Arc::clone(clock);
    let stop = stop.clone();
    // Validation refuses a non-positive interval, as Go's NewTicker would panic on one.
    let interval = Duration::try_from(interval)
        .ok()
        .filter(|interval| !interval.is_zero())
        .unwrap_or(Duration::from_hours(1));
    tokio::spawn(sweep_until(interval, stop, move || {
        let database = database.clone();
        let cutoff = clock
            .now()
            .saturating_sub(retention)
            .unwrap_or(Timestamp::MIN);
        async move {
            if let Err(error) = table.prune(&database, cutoff).await {
                tracing::warn!(err = %error, "{}", table.failure());
            }
        }
    }));
}

/// Runs `sweep` at once, then on every tick of `interval` until `stop` (`startSweep`). A tick
/// that came due during a slow sweep is dropped, as Go's ticker drops it.
pub(crate) async fn sweep_until<F, Fut>(interval: Duration, stop: CancellationToken, mut sweep: F)
where
    F: FnMut() -> Fut,
    Fut: Future<Output = ()>,
{
    let mut ticker = tokio::time::interval(interval);
    ticker.set_missed_tick_behavior(MissedTickBehavior::Skip);
    // The interval's first tick is immediate; the first sweep does not wait for it.
    ticker.tick().await;
    loop {
        sweep().await;
        tokio::select! {
            () = stop.cancelled() => return,
            _ = ticker.tick() => {}
        }
    }
}

#[cfg(test)]
mod tests;
