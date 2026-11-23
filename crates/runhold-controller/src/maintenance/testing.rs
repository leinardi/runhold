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

//! The maintenance tests' shared fakes (`runner_test.go`'s `fakeChecker`).

use std::collections::HashMap;
use std::sync::Mutex;
use std::sync::atomic::{AtomicUsize, Ordering};

use futures_util::future::BoxFuture;

use super::refresh::{Checker, ReleaseChecker};
use crate::db::repo::services::Service;
use crate::image::check::{CheckError, CheckResult, ReleaseSummary, TargetCheck};
use crate::image::checkmodel::{CheckTarget, STATE_CURRENT};

/// A checker answering from a table keyed by target ID; an unknown target is current
/// (`fakeChecker`).
#[derive(Debug, Default)]
pub(crate) struct FakeChecker {
    /// The answer per service or target ID.
    pub by_id: HashMap<String, CheckResult>,
    /// The failure every service check returns.
    pub error: Option<CheckError>,
    /// A failure per target ID, for the sweep.
    pub target_errors: HashMap<String, CheckError>,
    /// Service checks, forced ones included.
    pub calls: AtomicUsize,
    /// Forced service checks.
    pub force_calls: AtomicUsize,
    /// The targets the sweep was asked about, in order.
    pub image_checks: Mutex<Vec<CheckTarget>>,
}

impl FakeChecker {
    /// A checker answering `by_id`.
    pub fn answering(by_id: impl IntoIterator<Item = (&'static str, CheckResult)>) -> Self {
        Self {
            by_id: by_id
                .into_iter()
                .map(|(id, result)| (id.to_owned(), result))
                .collect(),
            ..Self::default()
        }
    }

    /// The service checks made.
    pub fn calls(&self) -> usize {
        self.calls.load(Ordering::SeqCst)
    }

    /// The forced service checks made.
    pub fn force_calls(&self) -> usize {
        self.force_calls.load(Ordering::SeqCst)
    }

    fn answer(&self, id: &str) -> TargetCheck {
        self.calls.fetch_add(1, Ordering::SeqCst);
        TargetCheck {
            result: self.by_id.get(id).cloned().unwrap_or_else(current),
            error: self.error.clone(),
        }
    }
}

impl Checker for FakeChecker {
    fn check<'call>(&'call self, service: &'call Service) -> BoxFuture<'call, TargetCheck> {
        Box::pin(async move { self.answer(&service.service_id) })
    }

    fn check_force<'call>(&'call self, service: &'call Service) -> BoxFuture<'call, TargetCheck> {
        Box::pin(async move {
            self.force_calls.fetch_add(1, Ordering::SeqCst);
            self.answer(&service.service_id)
        })
    }

    fn check_targets<'call>(
        &'call self,
        targets: &'call [CheckTarget],
    ) -> BoxFuture<'call, Vec<TargetCheck>> {
        Box::pin(async move {
            let mut asked = self.image_checks.lock().expect("lock poisoned");
            targets
                .iter()
                .map(|target| {
                    asked.push(target.clone());
                    TargetCheck {
                        result: self.by_id.get(&target.id).cloned().unwrap_or_else(current),
                        error: self.target_errors.get(&target.id).cloned(),
                    }
                })
                .collect()
        })
    }
}

/// An answer of `current`, the fake's default.
fn current() -> CheckResult {
    CheckResult {
        update_state: STATE_CURRENT.to_owned(),
        ..CheckResult::default()
    }
}

/// The release pass, counted (`fakeReleaseChecker`); it fails when `fail` is set.
#[derive(Debug, Default)]
pub(crate) struct FakeReleases {
    /// Whether every pass fails.
    pub fail: bool,
    /// The passes asked for.
    pub calls: AtomicUsize,
}

impl ReleaseChecker for FakeReleases {
    fn check_releases(&self) -> BoxFuture<'_, Result<ReleaseSummary, CheckError>> {
        self.calls.fetch_add(1, Ordering::SeqCst);
        let answer = if self.fail {
            Err(CheckError::ListServices(
                "registry would not list tags".to_owned(),
            ))
        } else {
            Ok(ReleaseSummary {
                checked: 1,
                major_available: 1,
                ..ReleaseSummary::default()
            })
        };
        Box::pin(std::future::ready(answer))
    }
}

/// A service row as the Go tests' `insertTestService` seeds it.
pub(crate) fn service(service_id: &str, agent_id: Option<&str>) -> Service {
    Service {
        service_id: service_id.to_owned(),
        agent_id: agent_id.map(str::to_owned),
        name: service_id.to_owned(),
        mode: "replicated".to_owned(),
        image_ref: "nginx:latest".to_owned(),
        ..Service::default()
    }
}

/// Seeds the agent `agent_id` with `status`, once.
pub(crate) async fn seed_agent(db: &sqlx::SqlitePool, agent_id: &str, status: &str) {
    let enrolled: i64 = sqlx::query_scalar("SELECT COUNT(*) FROM agents WHERE agent_id = ?")
        .bind(agent_id)
        .fetch_one(db)
        .await
        .expect("count agents");
    if enrolled == 0 {
        crate::hub::testing::enroll(db, agent_id, &format!("{agent_id}.local")).await;
    }
    sqlx::query("UPDATE agents SET status = ? WHERE agent_id = ?")
        .bind(status)
        .bind(agent_id)
        .execute(db)
        .await
        .expect("set the agent status");
}

/// Seeds a replicated service on `nginx:latest` at `sha256:old` (`insertTestService`), its agent
/// enrolled first when it has one.
pub(crate) async fn seed_service(
    db: &sqlx::SqlitePool,
    service_id: &str,
    agent_id: Option<&str>,
    labels: Option<&str>,
) {
    if let Some(agent_id) = agent_id {
        seed_agent(db, agent_id, "online").await;
    }
    sqlx::query(
        "INSERT INTO services (service_id, agent_id, name, mode, image_ref, image_digest, labels, \
         collected_at) VALUES (?, ?, ?, 'replicated', 'nginx:latest', 'sha256:old', ?, \
         '2026-11-18T10:00:00Z')",
    )
    .bind(service_id)
    .bind(agent_id)
    .bind(service_id)
    .bind(labels)
    .execute(db)
    .await
    .expect("seed the service");
}

/// Seeds a node, bound to `agent_id` when it has one (`insertTestNode`).
pub(crate) async fn seed_node(
    db: &sqlx::SqlitePool,
    node_id: &str,
    agent: Option<(&str, &str)>,
    labels: Option<&str>,
) {
    if let Some((agent_id, status)) = agent {
        seed_agent(db, agent_id, status).await;
    }
    sqlx::query(
        "INSERT INTO nodes (node_id, agent_id, hostname, role, availability, status, \
         engine_version, os, arch, labels, collected_at) VALUES (?, ?, ?, 'worker', 'active', \
         'ready', '27.0.0', 'linux', 'amd64', ?, '2026-11-18T10:00:00Z')",
    )
    .bind(node_id)
    .bind(agent.map(|(agent_id, _)| agent_id))
    .bind(format!("{node_id}.local"))
    .bind(labels)
    .execute(db)
    .await
    .expect("seed the node");
}

/// What `seed_container` varies between containers (`scanContainer`).
#[derive(Debug, Default, Clone, Copy)]
pub(crate) struct Seeded<'spec> {
    pub project: &'spec str,
    pub service: &'spec str,
    pub image: &'spec str,
    pub image_id: &'spec str,
    pub digest: &'spec str,
    pub task_id: &'spec str,
    pub labels: &'spec str,
    pub node: &'spec str,
    pub status: &'spec str,
    /// The reporting agent; `agent-1` when empty.
    pub agent: &'spec str,
}

/// Seeds a container on linux/amd64 (`seedScanContainer`), of `agent-1` and running unless the
/// spec says otherwise.
pub(crate) async fn seed_container(db: &sqlx::SqlitePool, container_id: &str, spec: Seeded<'_>) {
    let some = |text: &str| (!text.is_empty()).then(|| text.to_owned());
    let or = |text: &'_ str, default: &'static str| -> String {
        if text.is_empty() { default } else { text }.to_owned()
    };
    sqlx::query(
        "INSERT INTO containers (container_id, agent_id, node_id, name, image_ref, image_id, \
         image_digest, status, restart_count, compose_project, compose_service, swarm_task_id, \
         platform_os, platform_arch, labels, collected_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, 0, ?, ?, ?, 'linux', 'amd64', ?, '2026-11-18T10:00:00Z')",
    )
    .bind(container_id)
    .bind(or(spec.agent, "agent-1"))
    .bind(some(spec.node))
    .bind(container_id)
    .bind(spec.image)
    .bind(some(spec.image_id))
    .bind(some(spec.digest))
    .bind(or(spec.status, "running"))
    .bind(some(spec.project))
    .bind(some(spec.service))
    .bind(some(spec.task_id))
    .bind(some(spec.labels))
    .execute(db)
    .await
    .expect("seed the container");
}

/// Seeds one task of `service_id` on `node_id` in `state` (`upsertServiceTask`).
pub(crate) async fn seed_task(
    db: &sqlx::SqlitePool,
    task_id: &str,
    service_id: &str,
    node_id: &str,
    state: &str,
) {
    sqlx::query(
        "INSERT INTO tasks (task_id, service_id, node_id, image_ref, current_state, \
         desired_state, collected_at) VALUES (?, ?, ?, 'nginx:latest', ?, ?, \
         '2026-11-18T10:00:00Z')",
    )
    .bind(task_id)
    .bind(service_id)
    .bind(node_id)
    .bind(state)
    .bind(state)
    .execute(db)
    .await
    .expect("seed the task");
}

/// A runner over `db` with a checker answering current, no auditor sink and no release pass.
pub(crate) fn runner(
    db: &sqlx::SqlitePool,
    jobs: Vec<super::jobs::JobDefinition>,
) -> super::runner::Runner {
    super::runner::Runner::new(super::runner::RunnerParts {
        db: db.clone(),
        checker: std::sync::Arc::new(FakeChecker::default()),
        auditor: crate::audit::Auditor::new(db.clone(), None, None),
        bus: None,
        locks: super::lock::LockManager::new(),
        clock: crate::hub::testing::test_clock(),
        jobs,
        registry_hosts: Vec::new(),
        release_checker: None,
    })
}
