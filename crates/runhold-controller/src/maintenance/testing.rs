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

//! The maintenance tests' shared fakes (`runner_test.go`'s `fakeChecker`, `refresh_test.go`'s
//! `fakeDispatcher`).

use std::collections::HashMap;
use std::sync::Mutex;
use std::sync::atomic::{AtomicUsize, Ordering};

use futures_util::future::BoxFuture;
use runhold_protocol::wire::{
    ActionResultPayload, ActionStatus, ActionType, OutputRef, RolloutKind, ServiceUpdateResult,
    UpdateLanded,
};

use super::prune::Pruner;
use super::refresh::{Checker, Dispatch, Refresher, RefresherParts, ReleaseChecker};
use crate::db::repo::services::Service;
use crate::dispatcher::{Caller, DispatchError, Options, Origin};

pub(crate) mod compose;
use crate::image::check::{
    CheckError, CheckResult, ReleaseSummary, SweepStops, TargetCheck, Unchecked,
};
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
    /// The targets re-checked after a refresh, in order (`rechecks`).
    pub rechecks: Mutex<Vec<CheckTarget>>,
    /// The runner whose shutdown begins once the sweep's first check has started: a shutdown
    /// arriving mid-sweep. Taken when used, so the cycle through the runner's checker ends.
    pub shutdown_on_first_check: Mutex<Option<super::runner::Runner>>,
    /// Every check is still waiting on the registry when the shutdown's cutoff ends it.
    pub cut_off: bool,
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
        stops: SweepStops<'call>,
    ) -> BoxFuture<'call, Vec<Result<TargetCheck, Unchecked>>> {
        Box::pin(async move {
            let mut asked = self.image_checks.lock().expect("lock poisoned");
            targets
                .iter()
                .map(|target| {
                    // As the engine does: a check starts only while the shutdown has not begun.
                    if stops.admission.is_cancelled() {
                        return Err(Unchecked::NotStarted);
                    }
                    if self.cut_off {
                        return Err(Unchecked::Cut);
                    }
                    asked.push(target.clone());
                    if let Some(runner) = self
                        .shutdown_on_first_check
                        .lock()
                        .expect("lock poisoned")
                        .take()
                    {
                        runner.begin_shutdown();
                    }
                    Ok(TargetCheck {
                        result: self.by_id.get(&target.id).cloned().unwrap_or_else(current),
                        error: self.target_errors.get(&target.id).cloned(),
                    })
                })
                .collect()
        })
    }

    fn recheck_image<'call>(
        &'call self,
        target: &'call CheckTarget,
    ) -> BoxFuture<'call, TargetCheck> {
        Box::pin(async move {
            self.rechecks
                .lock()
                .expect("lock poisoned")
                .push(target.clone());
            TargetCheck {
                result: self.by_id.get(&target.id).cloned().unwrap_or_else(current),
                error: self.target_errors.get(&target.id).cloned(),
            }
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
    // Native unless a test says otherwise: an agent that never said what it runs as gets no
    // Compose refresh at all.
    sqlx::query(
        "UPDATE agents SET status = ?, self_identity = COALESCE(self_identity, 'native') \
         WHERE agent_id = ?",
    )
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
    /// The Swarm service whose task it is.
    pub swarm_service: &'spec str,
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
         swarm_service_id, platform_os, platform_arch, labels, collected_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, 0, ?, ?, ?, ?, 'linux', 'amd64', ?, '2026-11-18T10:00:00Z')",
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
    .bind(some(spec.swarm_service))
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

/// A runner over `db` with a checker answering current and a dispatcher answering success.
pub(crate) fn runner(
    db: &sqlx::SqlitePool,
    jobs: Vec<super::jobs::JobDefinition>,
) -> super::runner::Runner {
    super::runner::Runner::new(runner_parts(
        db,
        std::sync::Arc::new(FakeChecker::default()),
        std::sync::Arc::new(FakeDispatch::succeeding()),
        jobs,
    ))
}

/// What one dispatch asked for (`fakeDispatcher`'s recorded options).
#[derive(Debug, Clone)]
pub(crate) struct Sent {
    pub action: ActionType,
    pub agent_id: String,
    pub target_id: String,
    pub params: std::collections::BTreeMap<String, String>,
    pub read_only: bool,
    /// The caller of a dispatch that started its own operation.
    pub caller: Option<Caller>,
    /// What it asked the intent to keep.
    pub intent_params: Option<crate::db::repo::action_lifecycle::IntentParams>,
    /// The outcome its `outcome_fn` read from the answer, as text.
    pub outcome: Option<Result<Option<crate::audit::Outcome>, String>>,
    /// Whether it asked the lease to arm a rollout to wait on.
    pub tracked: bool,
}

/// The answer a [`FakeDispatch`] gives one dispatch.
pub(crate) type Answer =
    Box<dyn Fn(&Options) -> Result<ActionResultPayload, DispatchError> + Send + Sync>;

/// A dispatcher answering for the agent (`fakeDispatcher`), recording what it was sent.
pub(crate) struct FakeDispatch {
    answer: Answer,
    sent: Mutex<Vec<Sent>>,
    /// Never answers: an agent that went quiet.
    hang: bool,
}

impl std::fmt::Debug for FakeDispatch {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        formatter
            .debug_struct("FakeDispatch")
            .finish_non_exhaustive()
    }
}

impl FakeDispatch {
    /// A dispatcher answering every dispatch with `answer`.
    pub fn answering(
        answer: impl Fn(&Options) -> Result<ActionResultPayload, DispatchError> + Send + Sync + 'static,
    ) -> Self {
        Self {
            answer: Box::new(answer),
            sent: Mutex::new(Vec::new()),
            hang: false,
        }
    }

    /// A dispatcher recording every dispatch and answering none.
    pub fn hanging() -> Self {
        Self {
            hang: true,
            ..Self::succeeding()
        }
    }

    /// A dispatcher answering every dispatch with a success carrying no output.
    pub fn succeeding() -> Self {
        Self::answering(|_| Ok(success(None)))
    }

    /// What it was sent, in order.
    pub fn sent(&self) -> Vec<Sent> {
        self.sent.lock().expect("lock poisoned").clone()
    }
}

impl Dispatch for FakeDispatch {
    fn run<'call>(
        &'call self,
        origin: Origin<'call>,
        options: Options,
    ) -> BoxFuture<'call, Result<ActionResultPayload, DispatchError>> {
        let answer = (self.answer)(&options);
        let outcome = match (&answer, &options.outcome_fn) {
            (Ok(result), Some(outcome_fn)) => Some(outcome_fn(result)),
            _ => None,
        };
        self.sent.lock().expect("lock poisoned").push(Sent {
            action: options.action,
            agent_id: options.agent_id.clone(),
            target_id: options.target_id.clone(),
            params: options.params.clone(),
            read_only: options.read_only,
            intent_params: options.intent_params.clone(),
            caller: match origin {
                Origin::Caller(caller) => Some(caller),
                Origin::Within(_) => None,
            },
            outcome,
            tracked: options.rollout.is_some(),
        });
        if self.hang {
            return Box::pin(std::future::pending());
        }
        Box::pin(std::future::ready(answer))
    }
}

/// A success carrying `inline` as its output. A digest refresh it answers wrote a spec that
/// does not roll out, so a run does not wait on a rollout, and a failure built on it sent
/// nothing; a test of the wait answers with [`rolling`].
pub(crate) fn success(inline: Option<&str>) -> ActionResultPayload {
    ActionResultPayload {
        operation_id: "op-1".to_owned(),
        status: ActionStatus::Success,
        output_ref: inline.map(|inline| OutputRef {
            inline: inline.as_bytes().to_vec(),
            url: String::new(),
        }),
        service_update: Some(ServiceUpdateResult {
            rollout: RolloutKind::None,
            landed: UpdateLanded::No,
            ..ServiceUpdateResult::default()
        }),
        ..ActionResultPayload::default()
    }
}

/// A digest refresh's success that wrote `new_image` over `old_image` at `version`, and rolls out.
pub(crate) fn rolling(version: u64, old_image: &str, new_image: &str) -> ActionResultPayload {
    ActionResultPayload {
        service_update: Some(ServiceUpdateResult {
            written_at_version: Some(version),
            old_image: old_image.to_owned(),
            new_image: new_image.to_owned(),
            rollout: RolloutKind::Rolling,
            ..ServiceUpdateResult::default()
        }),
        ..success(None)
    }
}

/// A refresher over `db`, checking with `checker` and dispatching through `dispatch`.
pub(crate) fn refresher(
    db: &sqlx::SqlitePool,
    checker: std::sync::Arc<dyn Checker>,
    dispatch: std::sync::Arc<dyn Dispatch>,
) -> Refresher {
    Refresher::new(RefresherParts {
        db: db.clone(),
        checker,
        dispatch,
        bus: None,
        metrics: std::sync::Arc::new(crate::metrics::Noop),
        clock: crate::hub::testing::test_clock(),
    })
}

/// The runner's parts over `db`: the checker and dispatcher given, no sessions, no auditor
/// sink, no bus and no release pass.
pub(crate) fn runner_parts(
    db: &sqlx::SqlitePool,
    checker: std::sync::Arc<dyn Checker>,
    dispatch: std::sync::Arc<dyn Dispatch>,
    jobs: Vec<super::jobs::JobDefinition>,
) -> super::runner::RunnerParts {
    super::runner::RunnerParts {
        db: db.clone(),
        refresher: refresher(db, checker, std::sync::Arc::clone(&dispatch)),
        pruner: Pruner::new(dispatch, std::sync::Arc::new(crate::metrics::Noop)),
        defaults: runhold_protocol::labels::Defaults::default(),
        sessions: None,
        auditor: crate::audit::Auditor::new(db.clone(), None, None),
        bus: None,
        locks: super::lock::LockManager::new(),
        clock: crate::hub::testing::test_clock(),
        jobs,
        registry_hosts: Vec::new(),
        release_checker: None,
        self_identity: runhold_protocol::selfid::SelfIdentity::Native,
        readiness: None,
    }
}
