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

//! The two end-of-scan-run diagnostics a full sweep owes (images.md §9.10.1, §9.10.4), as the
//! scheduled scan job and the startup sweep run them: the configured registry hosts no tracked
//! image uses, and the stale checks.
//!
//! Each runs on its own task under its own budget, started when the diagnostic starts: a sweep
//! is minutes of registry round trips, and a budget started before it would be spent. Its own
//! task, because a client that has its answer and goes away has not withdrawn a notification the
//! operator is owed.

use std::sync::Arc;
use std::time::Duration;

use clock::Clock;
use sqlx::SqlitePool;

use crate::eventbus::Bus;
use crate::image::check::{publish_stale_image_checks, warn_unmatched_registry_hosts};

/// How long one diagnostic may take (`defaultDiagnosticBudget`): two local reads and a publish.
pub const DEFAULT_DIAGNOSTIC_BUDGET: Duration = Duration::from_secs(30);

/// The warning of an unmatched-host check whose budget ran out: Go's, for its first read failing on
/// the expired context.
const HOSTS_EXPIRED: &str = "check configured registry hosts against tracked images failed";

/// The same for the stale checks.
const STALE_EXPIRED: &str = "list image checks for staleness detection failed";

/// What the diagnostics read (`SetScanRunDiagnostics`): the bus and `stale_after` of the stale
/// checks (either unset skips them), the configured registry hosts, and each one's budget.
#[derive(Clone)]
pub struct ScanRunDiagnostics {
    /// The bus `image.check_stale` is published on.
    pub bus: Option<Bus>,
    /// `maintenance.image_scan.stale_after`; zero skips the stale checks.
    pub stale_after: Duration,
    /// `registries[].host`.
    pub registry_hosts: Vec<String>,
    /// One diagnostic's budget.
    pub budget: Duration,
    /// The clock staleness is measured on.
    pub clock: Arc<dyn Clock>,
}

impl std::fmt::Debug for ScanRunDiagnostics {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        formatter
            .debug_struct("ScanRunDiagnostics")
            .field("stale_after", &self.stale_after)
            .field("registry_hosts", &self.registry_hosts)
            .field("budget", &self.budget)
            .finish_non_exhaustive()
    }
}

/// The diagnostics over one database.
#[derive(Debug, Clone)]
pub(super) struct Diagnostics {
    db: SqlitePool,
    hosts: Arc<[String]>,
    config: ScanRunDiagnostics,
}

impl Diagnostics {
    pub(super) fn new(db: SqlitePool, config: ScanRunDiagnostics) -> Self {
        Self {
            db,
            hosts: config.registry_hosts.clone().into(),
            config,
        }
    }

    pub(super) fn bus(&self) -> Option<Bus> {
        self.config.bus.clone()
    }

    /// The unmatched-host warning, owed once the sweep ends: run it with
    /// [`UnmatchedHosts::run`]; dropped unrun (the request went away mid-sweep), it still runs
    /// on its own, as Go's deferred call does.
    pub(super) fn unmatched_hosts(&self) -> UnmatchedHosts {
        UnmatchedHosts {
            db: self.db.clone(),
            hosts: Arc::clone(&self.hosts),
            budget: self.config.budget,
            owed: true,
        }
    }

    /// Publishes the stale checks on the configured bus (`PublishStaleImageChecks`).
    pub(super) async fn publish_stale(&self) {
        let db = self.db.clone();
        let bus = self.config.bus.clone();
        let stale_after = self.config.stale_after;
        let now = self.config.clock.now();
        bounded(
            self.config.budget,
            async move {
                publish_stale_image_checks(&db, bus.as_ref(), stale_after, now).await;
            },
            STALE_EXPIRED,
        )
        .await;
    }
}

/// The unmatched-host warning a sweep owes.
#[derive(Debug)]
pub(super) struct UnmatchedHosts {
    db: SqlitePool,
    hosts: Arc<[String]>,
    budget: Duration,
    owed: bool,
}

impl UnmatchedHosts {
    /// Runs the warning, waiting for it.
    pub(super) async fn run(mut self) {
        self.owed = false;
        bounded(
            self.budget,
            warn(self.db.clone(), Arc::clone(&self.hosts)),
            HOSTS_EXPIRED,
        )
        .await;
    }
}

impl Drop for UnmatchedHosts {
    fn drop(&mut self) {
        if self.owed
            && let Ok(runtime) = tokio::runtime::Handle::try_current()
        {
            drop(runtime.spawn(within(
                self.budget,
                warn(self.db.clone(), Arc::clone(&self.hosts)),
                HOSTS_EXPIRED,
            )));
        }
    }
}

async fn warn(db: SqlitePool, hosts: Arc<[String]>) {
    warn_unmatched_registry_hosts(&db, &hosts).await;
}

/// Runs `work` on its own task within `budget`, waiting for it.
async fn bounded(
    budget: Duration,
    work: impl Future<Output = ()> + Send + 'static,
    expired: &'static str,
) {
    // A task that panicked or ran out of budget has nothing to hand back.
    let _ended = tokio::spawn(within(budget, work, expired)).await;
}

async fn within(budget: Duration, work: impl Future<Output = ()>, expired: &'static str) {
    // At the budget the diagnostic is abandoned, and its first read reports the expired context
    // as Go's does.
    if tokio::time::timeout(budget, work).await.is_err() {
        tracing::warn!(err = "context deadline exceeded", "{expired}");
    }
}
