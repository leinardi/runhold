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

//! The image checks' wiring (`buildRegistry`, `wireReleaseDetection`, `StartupSweep`): the
//! registry client every check asks, the engine over it, and the one-shot sweep shortly after
//! startup.

#[cfg(test)]
mod tests;

use std::sync::Arc;
use std::time::Duration;

use clock::Clock;
use service_kit::tokio_util::sync::CancellationToken;
use sqlx::SqlitePool;

use crate::config::ControllerConfig;
use crate::eventbus::Bus;
use crate::image::check::{Engine, publish_stale_image_checks, warn_unmatched_registry_hosts};
use crate::image::registry::{
    BuildError, Client, CredentialError, CredentialStore, DbBackoffStore,
};
use crate::metrics;

/// How long after startup the sweep waits, so agents have pushed their first inventory
/// (`startupSweepDelay`).
pub(crate) const STARTUP_SWEEP_DELAY: Duration = Duration::from_secs(30);

/// Why the registry client could not be built.
#[derive(Debug, thiserror::Error)]
pub enum RegistryError {
    /// A `registries[]` entry is refused (`build credential store: %w`).
    #[error("build credential store: {0}")]
    Credentials(#[from] CredentialError),
    /// The HTTP client's TLS could not be set up, which Go's client cannot fail at.
    #[error(transparent)]
    Client(#[from] BuildError),
}

/// The registry client (`buildRegistry`): the configured credentials, host backoff persisted so
/// a restart mid-backoff does not resume asking a rate-limited registry, and the tag hard limit.
///
/// # Errors
///
/// A `registries[]` entry is refused, or the HTTP client cannot be built.
pub(crate) fn build_registry(
    config: &ControllerConfig,
    database: &SqlitePool,
    clock: &Arc<dyn Clock>,
) -> Result<Client, RegistryError> {
    let credentials = CredentialStore::new(&config.registries)?;
    let limit = usize::try_from(config.image.release_tag_hard_limit).unwrap_or_default();
    Ok(Client::builder(Some(credentials))
        .backoff_store(Arc::new(DbBackoffStore::new(database.clone())))
        .tag_hard_limit(limit)
        .clock(Arc::clone(clock))
        .build()?)
}

/// The engine over `client` (`imagecheck.New`, `wireReleaseDetection`): the configured label
/// defaults, release detection listing tags through the same client at the configured interval.
pub(crate) fn engine(
    config: &ControllerConfig,
    database: &SqlitePool,
    client: &Client,
    bus: &Bus,
    clock: &Arc<dyn Clock>,
    metrics: Arc<dyn metrics::Recorder>,
) -> Engine {
    let mut engine = Engine::new(
        database.clone(),
        Arc::new(client.clone()),
        Some(bus.clone()),
        config.image.label_defaults(),
        Arc::clone(clock),
        metrics,
    );
    engine.set_tag_lister(Arc::new(client.clone()));
    engine.set_release_check_interval(
        Duration::try_from(config.image.release_check_interval).unwrap_or_default(),
    );
    engine
}

/// The configured registry hosts, as the diagnostics compare them (`registryHosts`).
pub(crate) fn registry_hosts(config: &ControllerConfig) -> Vec<String> {
    config
        .registries
        .iter()
        .map(|entry| entry.host.clone())
        .collect()
}

/// What the startup sweep runs on.
#[derive(Clone)]
pub(crate) struct StartupSweep {
    pub(crate) engine: Arc<Engine>,
    pub(crate) database: SqlitePool,
    pub(crate) bus: Option<Bus>,
    pub(crate) hosts: Vec<String>,
    /// `maintenance.image_scan.stale_after`, the scheduled scan's threshold.
    pub(crate) stale_after: Duration,
    pub(crate) clock: Arc<dyn Clock>,
}

impl StartupSweep {
    /// Starts the sweep on its own task, after [`STARTUP_SWEEP_DELAY`] (`StartupSweep`); the
    /// token ends the wait and the sweep.
    pub(crate) fn start(self, token: CancellationToken) {
        drop(tokio::spawn(async move {
            tokio::select! {
                () = token.cancelled() => return,
                () = tokio::time::sleep(STARTUP_SWEEP_DELAY) => {}
            }
            token.run_until_cancelled(self.run_now()).await;
        }));
    }

    /// The sweep itself (`RunStartupSweepNow`): the unmatched-host warning before and after it,
    /// whatever its outcome, then the stale checks once it succeeded.
    pub(crate) async fn run_now(&self) {
        tracing::info!("starting startup image-check sweep");
        // First, so a registry that stalls the sweep cannot starve this config-sanity warning.
        warn_unmatched_registry_hosts(&self.database, &self.hosts).await;
        let swept = self.engine.sweep_all().await;
        // Again after the sweep, whatever its outcome: the startup sweep is a scan run too.
        warn_unmatched_registry_hosts(&self.database, &self.hosts).await;
        let (summary, releases) = match swept {
            Ok(swept) => swept,
            Err(error) => {
                tracing::warn!(err = %error, "startup image-check sweep failed");
                return;
            }
        };
        tracing::info!(
            checked = summary.checked,
            updateAvailable = summary.update_available,
            authFailed = summary.auth_failed,
            releasesChecked = releases.checked,
            majorAvailable = releases.major_available,
            "startup image-check sweep complete"
        );
        publish_stale_image_checks(
            &self.database,
            self.bus.as_ref(),
            self.stale_after,
            self.clock.now(),
        )
        .await;
    }
}
