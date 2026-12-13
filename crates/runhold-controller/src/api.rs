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

//! The REST API's handlers (`internal/api`): the shared answers every handler writes
//! ([`common`], Go's `apierr`), and each resource's handlers as the phase that ports it adds them.

pub mod agents;
pub mod audit;
pub mod common;
pub mod configs;
pub mod containers;
pub mod controller_status;
pub mod images;
pub mod jobs;
pub mod logs;
pub mod networks;
pub mod nodes;
pub mod problems;
pub mod quarantines;
pub mod secrets;
pub mod services;
pub mod stream;
pub mod tasks;
pub mod terminal;
pub mod volumes;
pub mod workloads;

#[cfg(test)]
pub(crate) mod testing;

/// What the ported handlers run on, built once by the controller and shared by every request.
#[derive(Clone)]
pub struct Services {
    /// The agent hub: the agents' sockets.
    pub hub: crate::hub::Hub,
    /// Enrollment and the agents list.
    pub agents: agents::Handler,
    /// The node reads.
    pub nodes: nodes::Handler,
    /// The container reads and the container inspect.
    pub containers: containers::Handler,
    /// The network reads.
    pub networks: networks::Handler,
    /// The volume reads.
    pub volumes: volumes::Handler,
    /// The config reads, metadata only.
    pub configs: configs::Handler,
    /// The secret reads, metadata only.
    pub secrets: secrets::Handler,
    /// The task reads.
    pub tasks: tasks::Handler,
    /// The service reads and timeline.
    pub services: services::Handler,
    /// The workload projection.
    pub workloads: workloads::Handler,
    /// The image list, detail, history and checks.
    pub images: images::Handler,
    /// The maintenance jobs, their manual trigger and the run history.
    pub jobs: jobs::Handler,
    /// The maintenance runner the scheduler and the trigger share.
    pub runner: crate::maintenance::runner::Runner,
    /// The maintenance scheduler, started and stopped by the controller.
    pub scheduler: std::sync::Arc<crate::maintenance::scheduler::Scheduler>,
    /// The log streams: their start, stop and lease renewal.
    pub logs: logs::Handler,
    /// The audit log's reads and its export.
    pub audit: audit::Handler,
    /// The quarantine list and the acknowledgement.
    pub quarantines: quarantines::Handler,
    /// The current-problems feed.
    pub problems: problems::Handler,
    /// The ticket route.
    pub tickets: stream::Tickets,
    /// The event stream.
    pub events: stream::Events,
    /// The tickets the ticket routes redeem, the store [`Services::tickets`] issues from.
    pub tickets_store: crate::wsticket::Store,
    /// The revocation route.
    pub revoke: agents::Revoker,
    /// The terminal socket and its sessions.
    pub terminal: terminal::Handler,
    /// The controller's own health.
    pub controller_status: controller_status::Handler,
    /// The sanitized server configuration.
    pub server_info: crate::http::meta::ServerInfo,
    /// The auditor: the debug audit write and the sinks' state on `/readyz`.
    pub auditor: crate::audit::Auditor,
    /// The dispatcher every action route sends through.
    pub dispatcher: crate::dispatcher::Dispatcher,
    /// The controller's clock.
    pub clock: std::sync::Arc<dyn clock::Clock>,
    /// The Prometheus families every subsystem records into, which `/metrics` exposes.
    pub metrics: std::sync::Arc<crate::metrics::Prometheus>,
    /// The SPA the catch-all serves.
    pub spa: crate::http::spa::Spa,
}

/// The four removable resource kinds' handlers (networks, volumes, configs and secrets), over one
/// consumer projector, one inspect reader and one auditor for their protect overrides.
#[derive(Debug, Clone)]
pub(crate) struct Resources {
    pub(crate) networks: networks::Handler,
    pub(crate) volumes: volumes::Handler,
    pub(crate) configs: configs::Handler,
    pub(crate) secrets: secrets::Handler,
}

impl Resources {
    /// The handlers over `db`.
    pub(crate) fn new(
        db: &sqlx::SqlitePool,
        projector: &crate::inventory::consumers::Projector,
        reader: &common::inspect::Reader,
        auditor: &crate::audit::Auditor,
    ) -> Self {
        Self {
            networks: networks::Handler::new(db.clone(), projector.clone(), reader.clone())
                .with_auditor(auditor.clone()),
            volumes: volumes::Handler::new(db.clone(), projector.clone(), reader.clone())
                .with_auditor(auditor.clone()),
            configs: configs::Handler::new(db.clone(), projector.clone(), reader.clone())
                .with_auditor(auditor.clone()),
            secrets: secrets::Handler::new(db.clone(), projector.clone(), reader.clone())
                .with_auditor(auditor.clone()),
        }
    }
}

impl std::fmt::Debug for Services {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        formatter
            .debug_struct("Services")
            .field("hub", &self.hub)
            .field("agents", &self.agents)
            .field("dispatcher", &self.dispatcher)
            .finish_non_exhaustive()
    }
}

#[cfg(test)]
impl Services {
    /// The bootstrap token of [`Services::for_tests`] (`bodies.json`'s).
    pub(crate) const TEST_BOOTSTRAP: &'static str = "test-bootstrap-token";

    /// `telemetry.disk.stale_after`'s default, for [`Services::for_tests`].
    const TEST_DISK_STALE_AFTER: std::time::Duration = std::time::Duration::from_mins(30);

    /// `inventory.completeness_stale_after`'s default, for [`Services::for_tests`].
    const TEST_COMPLETENESS_STALE_AFTER: std::time::Duration = std::time::Duration::from_mins(15);

    /// `resources.reclaim_candidate_after`'s default, for [`Services::for_tests`].
    pub(crate) const TEST_RECLAIM_AFTER: std::time::Duration = std::time::Duration::from_hours(720);

    /// Services over `db` for a router test: enrollment open with [`Self::TEST_BOOTSTRAP`] and
    /// never throttled, the hub on the test clock, a body deadline of `body_deadline`.
    pub(crate) fn for_tests(db: sqlx::SqlitePool, body_deadline: std::time::Duration) -> Self {
        Self::for_tests_with(db, body_deadline, crate::dispatcher::Tracker::new())
    }

    /// [`Self::for_tests`], the operations admitted by `tracker`.
    #[expect(
        clippy::too_many_lines,
        reason = "the composition root: one field per handler of Services, which grows with each ported route; the shared Core is already extracted, and splitting the rest would only scatter the wiring"
    )]
    pub(crate) fn for_tests_with(
        db: sqlx::SqlitePool,
        body_deadline: std::time::Duration,
        tracker: crate::dispatcher::Tracker,
    ) -> Self {
        use std::sync::Arc;
        let clock = crate::hub::testing::test_clock();
        let crate::controller::Core {
            bus,
            hub,
            auditor,
            publisher,
            tracker,
            dispatcher,
            metrics: _,
        } = crate::controller::Core::new(
            &db,
            &clock,
            crate::hub::PingConfig::default(),
            None,
            tracker,
            Arc::new(crate::metrics::Noop),
        );
        let tickets_store = crate::wsticket::Store::new(Arc::clone(&clock));
        let quarantines = quarantines::Handler::new(
            db.clone(),
            Arc::clone(&publisher),
            tracker.clone(),
            Arc::clone(&clock),
        );
        let revoke = agents::Revoker::new(
            db.clone(),
            hub.clone(),
            publisher,
            tracker.clone(),
            Arc::clone(&clock),
        );
        let manager = crate::terminal::Manager::new(
            db.clone(),
            Arc::new(hub.clone()),
            Arc::new(auditor.clone()),
            Some(bus.clone()),
            Self::test_terminal(),
            Arc::clone(&clock),
            Arc::new(crate::metrics::Noop),
        );
        let terminal = terminal::Handler::new(manager, tracker);
        let projector = crate::inventory::consumers::Projector::new(
            db.clone(),
            Arc::new(hub.clone()),
            Self::TEST_COMPLETENESS_STALE_AFTER,
            Self::TEST_RECLAIM_AFTER,
            Arc::clone(&clock),
        );
        let reader = common::inspect::Reader {
            dispatcher: dispatcher.clone(),
            router: crate::dispatcher::Router::new(
                Arc::new(hub.clone()) as Arc<dyn crate::dispatcher::Presence>
            ),
        };
        let Resources {
            networks,
            volumes,
            configs,
            secrets,
        } = Resources::new(&db, &projector, &reader, &auditor);
        let registry = crate::image::registry::Client::builder(None)
            .clock(Arc::clone(&clock))
            .build()
            .expect("a registry client without TLS options builds");
        let engine = crate::image::check::Engine::new(
            db.clone(),
            Arc::new(registry.clone()),
            Some(bus.clone()),
            runhold_protocol::labels::Defaults::default(),
            Arc::clone(&clock),
            Arc::new(crate::metrics::Noop),
        );
        let engine = Arc::new(engine);
        let dispatch: Arc<dyn crate::maintenance::refresh::Dispatch> = Arc::new(dispatcher.clone());
        let refresher = crate::maintenance::refresh::Refresher::new(
            crate::maintenance::refresh::RefresherParts {
                db: db.clone(),
                checker: Arc::clone(&engine) as Arc<dyn crate::maintenance::refresh::Checker>,
                dispatch: Arc::clone(&dispatch),
                bus: Some(bus.clone()),
                metrics: Arc::new(crate::metrics::Noop),
                clock: Arc::clone(&clock),
            },
        );
        let runner =
            crate::maintenance::runner::Runner::new(crate::maintenance::runner::RunnerParts {
                db: db.clone(),
                refresher: refresher.clone(),
                pruner: crate::maintenance::prune::Pruner::new(
                    dispatch,
                    Arc::new(crate::metrics::Noop),
                ),
                defaults: runhold_protocol::labels::Defaults::default(),
                sessions: Some(Arc::new(hub.clone())),
                auditor: auditor.clone(),
                bus: Some(bus.clone()),
                locks: crate::maintenance::lock::LockManager::new(),
                clock: Arc::clone(&clock),
                jobs: Vec::new(),
                registry_hosts: Vec::new(),
                release_checker: None,
                self_identity: runhold_protocol::selfid::SelfIdentity::Native,
                readiness: None,
            });
        let scheduler = Arc::new(crate::maintenance::scheduler::Scheduler::new(
            jiff::tz::TimeZone::UTC,
            Arc::new(runner.clone()),
            Arc::clone(&clock),
        ));
        let jobs = jobs::Handler::new(
            db.clone(),
            Arc::new(runner.clone()),
            Arc::clone(&scheduler) as Arc<dyn jobs::NextRuns>,
            body_deadline,
        );
        let images = images::Handler::new(
            db.clone(),
            engine,
            images::ScanRunDiagnostics {
                bus: Some(bus.clone()),
                stale_after: std::time::Duration::ZERO,
                registry_hosts: Vec::new(),
                budget: images::DEFAULT_DIAGNOSTIC_BUDGET,
                clock: Arc::clone(&clock),
            },
            body_deadline,
        );
        let planner = runner.clone();
        let controller_status = controller_status::Handler::new(
            Arc::new(db.clone()),
            auditor.clone(),
            clock.now(),
            Arc::clone(&clock),
        );
        Self {
            controller_status,
            server_info: crate::http::meta::ServerInfo::new(
                &crate::config::ControllerConfig::default().auth,
                None,
                Vec::new(),
            ),
            images,
            jobs,
            runner,
            scheduler,
            nodes: nodes::Handler::new(
                db.clone(),
                dispatcher.clone(),
                Self::TEST_DISK_STALE_AFTER,
                Arc::clone(&clock),
            )
            .with_planner(planner),
            containers: containers::Handler::new(
                db.clone(),
                dispatcher.clone(),
                Some(projector.clone()),
                Arc::clone(&clock),
            )
            .with_auditor(auditor.clone()),
            networks,
            volumes,
            configs,
            secrets,
            logs: logs::Handler::new(
                db.clone(),
                hub.clone(),
                reader.router.clone(),
                Arc::clone(&clock),
                body_deadline,
            ),
            workloads: workloads::Handler::new(
                db.clone(),
                runhold_protocol::labels::Defaults::default(),
                Some(projector),
                Some(Arc::new(hub.clone())),
                Arc::clone(&clock),
            )
            .with_refresh(dispatcher.clone(), refresher.clone()),
            tasks: tasks::Handler::new(db.clone()),
            services: services::Handler::new(
                db.clone(),
                runhold_protocol::labels::Defaults::default(),
                reader,
                Arc::clone(&clock),
            )
            .with_auditor(auditor.clone())
            .with_refresher(refresher),
            audit: audit::Handler::new(db.clone(), Arc::clone(&clock)),
            problems: problems::Handler::new(
                db.clone(),
                runhold_protocol::labels::Defaults::default(),
                problems::Thresholds::from(&crate::config::ControllerConfig::default().telemetry),
                Arc::clone(&clock),
            ),
            quarantines,
            revoke,
            terminal,
            auditor,
            dispatcher,
            hub,
            agents: agents::Handler::new(
                db,
                Arc::clone(&clock),
                crate::config::Secret::from(Self::TEST_BOOTSTRAP.to_owned()),
                Arc::new(agents::tests::AllowAll),
                body_deadline,
            ),
            tickets: stream::Tickets::new(tickets_store.clone(), body_deadline),
            events: stream::Events::new(bus, Arc::clone(&clock)),
            tickets_store,
            clock,
            metrics: Arc::new(crate::metrics::Prometheus::new()),
            spa: crate::http::spa::Spa::new(&crate::http::spa::tests::TEST_DIST),
        }
    }

    /// The terminal configuration of [`Self::for_tests`]: enabled, as `bodies.json` was recorded,
    /// with the shipped limits.
    pub(crate) fn test_terminal() -> crate::config::Terminal {
        crate::config::Terminal {
            enabled: true,
            ..crate::config::ControllerConfig::default().terminal
        }
    }

    /// Services whose database is never opened, for a router test that reaches no handler
    /// reading one.
    pub(crate) fn detached() -> Self {
        let db = sqlx::sqlite::SqlitePoolOptions::new()
            .connect_lazy("sqlite::memory:")
            .expect("a lazy pool");
        Self::for_tests(db, crate::http::body::DEADLINE)
    }
}
