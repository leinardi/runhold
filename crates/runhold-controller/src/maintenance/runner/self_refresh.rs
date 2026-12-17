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

//! Refreshing Runhold's own Swarm services last (maintenance.md §10.14): each agent service in
//! turn, gated on proof that its new tasks run and its agents came back in them, then the
//! controller's service as the run's last dispatch.

use std::collections::{BTreeMap, HashMap, HashSet};
use std::time::Duration;

use runhold_protocol::selfid::SelfIdentity;
use tokio::time::Instant;

use super::resume::ResumedGate;
use super::skip_audit::RefreshSkip;
use super::{ActiveRun, Runner};
use crate::audit::{ReasonPhase, ReasonSlug, TargetType};
use crate::db::repo::action_lifecycle::{
    LifecycleError, get_action_intent_by_target, get_action_quarantine,
};
use crate::db::repo::agents::list_agent_self_identities;
use crate::db::repo::nodes::list_nodes;
use crate::db::repo::services::{Service, get_service_by_id};
use crate::db::repo::tasks::{Task, list_running_tasks_by_service};
use crate::maintenance::model::TargetRef;
use crate::maintenance::report::{RESULT_FAILED, RESULT_SKIPPED, RESULT_UPDATED, TargetResult};
use crate::maintenance::self_targets::{ControllerTarget, SelfAgent, SelfTargets};

#[cfg(test)]
mod tests;

/// How long one agent service's gate waits for its proof (maintenance.md §10.14): a rollout of
/// a few agents takes well under a minute, and a controller kept waiting longer only delays the
/// targets nobody else is refreshing.
pub(crate) const SELF_WAIT: Duration = Duration::from_mins(5);

/// Why a gate the shutdown ended did not pass; the Runhold lines after it read not started.
pub(super) const GATE_CUT: &str = "the controller stopped before the proof arrived";

/// How often the gate looks again while it waits.
const GATE_POLL: Duration = Duration::from_secs(2);

/// How many quick reads a baseline makes before it falls back to the gate's pace, and how long it
/// waits between them: a snapshot is stored in milliseconds, so a few short retries usually find
/// a quiet moment. A baseline that finds none within the self wait refuses the refresh.
const BASELINE_ATTEMPTS: u32 = 5;
const BASELINE_RETRY: Duration = Duration::from_millis(100);

/// Why an agent service's baseline could not be recorded.
#[derive(Debug, thiserror::Error)]
pub(super) enum BaselineError {
    #[error(transparent)]
    Db(#[from] sqlx::Error),
    #[error("no complete inventory stood still long enough to read it")]
    Unsettled,
    #[error("the run was cancelled")]
    Cancelled,
    #[error("{GATE_CUT}")]
    Cut,
}

/// Runhold's own services in the order a run refreshes them: agent services by name, then the
/// controller's.
pub(super) fn self_targets_order<'service>(
    own: &'service [Service],
    targets: &SelfTargets,
) -> Vec<&'service Service> {
    let is_controller = |service: &Service| {
        targets.controller == Some(ControllerTarget::Service(service.service_id.clone()))
    };
    let mut agents: Vec<&Service> = own
        .iter()
        .filter(|service| !is_controller(service))
        .collect();
    agents.sort_by(|first, second| first.name.cmp(&second.name));
    let mut controller: Vec<&Service> = own
        .iter()
        .filter(|service| is_controller(service))
        .collect();
    controller.sort_by(|first, second| first.name.cmp(&second.name));
    agents.extend(controller);
    agents
}

/// What an agent service looked like just before its refresh. Kept on its workset row, so a
/// resumed run can finish the gate; the mark is not, as a readiness count means nothing to
/// another process.
#[derive(Debug, Clone, PartialEq, Eq, serde::Serialize, serde::Deserialize)]
pub(super) struct Baseline {
    /// The service's Swarm version.
    pub(super) version: i64,
    /// The connected agents it runs, and the containers they ran in.
    pub(super) agents: Vec<SelfAgent>,
    /// The nodes its running tasks were on: a global service must come back on each one that is
    /// still ready.
    pub(super) nodes: HashSet<String>,
    /// Its running tasks: a refresh replaces every one. Task IDs, not versions: a task's Swarm
    /// version is a cluster-wide index of its last state change, which an old task can carry
    /// past the service's own.
    pub(super) tasks: HashSet<String>,
    /// The readiness count when the baseline was taken; only a later mark is fresh.
    #[serde(skip)]
    pub(super) mark: u64,
}

/// What the gate saw on one look.
#[derive(Debug, Clone, Default)]
pub(super) struct Observation {
    /// The service row now; `None` when it is gone.
    pub(super) service: Option<Service>,
    /// Its tasks that run and are meant to.
    pub(super) running: Vec<Task>,
    /// Each affected agent's container now, when it has a live session and named one.
    pub(super) agent_containers: BTreeMap<String, String>,
    /// The nodes that are ready and active now.
    pub(super) ready_nodes: HashSet<String>,
    /// Whether a readiness mark newer than the baseline's was current throughout the look.
    pub(super) fresh: bool,
    /// Whether another action on the service is in flight.
    pub(super) busy: bool,
    /// Why the service is quarantined, when it is.
    pub(super) quarantined: Option<String>,
}

/// The gate's answer on one look.
#[derive(Debug, Clone, PartialEq, Eq)]
pub(super) enum Verdict {
    /// The dependency is met.
    Pass,
    /// Not yet, and why.
    Wait(String),
    /// Never: the reason the controller is not refreshed.
    Fail(String),
}

/// The digest part of a reference or a bare digest.
fn digest_of(text: &str) -> &str {
    text.rsplit_once('@').map_or(text, |(_, digest)| digest)
}

/// Whether two container IDs name one container, either side possibly short.
fn same_container(left: &str, right: &str) -> bool {
    !left.is_empty() && !right.is_empty() && (left.starts_with(right) || right.starts_with(left))
}

/// Judges one look (maintenance.md §10.14). `requested` is the digest the refresh asked for,
/// `None` when nothing was sent.
pub(super) fn judge(baseline: &Baseline, requested: Option<&str>, seen: &Observation) -> Verdict {
    let Some(service) = &seen.service else {
        return Verdict::Fail("the service is gone".to_owned());
    };
    // An action whose outcome nobody confirmed leaves the service in an unknown state, and one
    // still in flight can replace its tasks again: neither proves the rollout settled.
    if let Some(reason) = &seen.quarantined {
        return Verdict::Fail(format!("the service is quarantined: {reason}"));
    }
    if seen.busy {
        return Verdict::Wait("another action on the service is in flight".to_owned());
    }
    let state = service.update_state.as_deref().unwrap_or_default();
    let advanced = service.version > baseline.version;
    // A rollback state belongs to this rollout only once the version moved past the baseline;
    // before that it describes an older update.
    if advanced && requested.is_some() {
        match state {
            "rollback_started" | "rollback_paused" | "rollback_completed" => {
                return Verdict::Fail("the rollout rolled back".to_owned());
            }
            "paused" => return Verdict::Fail("the rollout paused on a failure".to_owned()),
            _ => {}
        }
    }
    let want = if let Some(digest) = requested {
        if !advanced {
            return Verdict::Wait("the update has not reached the service yet".to_owned());
        }
        if state != "completed" {
            return Verdict::Wait(format!("the rollout is {}", or_unknown(state)));
        }
        if digest_of(service.image_digest.as_deref().unwrap_or_default()) != digest_of(digest) {
            return Verdict::Fail(
                "the service runs another digest than the one requested".to_owned(),
            );
        }
        digest_of(digest)
    } else {
        if matches!(
            state,
            "updating" | "rollback_started" | "paused" | "rollback_paused"
        ) {
            return Verdict::Wait(format!("a rollout is under way ({state})"));
        }
        digest_of(service.image_digest.as_deref().unwrap_or_default())
    };
    // A digest nobody recorded proves nothing: two empty ones are not a match.
    if want.is_empty() {
        return Verdict::Wait("the service's digest is not known".to_owned());
    }
    if let Some(why) = coverage_gap(baseline, requested.is_some(), want, service, seen) {
        return Verdict::Wait(why);
    }
    for agent in &baseline.agents {
        let Some(now) = seen.agent_containers.get(&agent.agent_id) else {
            return Verdict::Wait(format!("agent {} has not reconnected", agent.agent_id));
        };
        // A new session from the same container is a reconnect, not a replacement.
        if requested.is_some() && same_container(now, &agent.container_id) {
            return Verdict::Wait(format!(
                "agent {} still runs in its old container",
                agent.agent_id
            ));
        }
        let in_task = seen.running.iter().any(|task| {
            task.container_id
                .as_deref()
                .is_some_and(|id| same_container(id, now))
        });
        if !in_task {
            return Verdict::Wait(format!(
                "agent {} does not run in one of the service's current tasks",
                agent.agent_id
            ));
        }
    }
    if !seen.fresh {
        return Verdict::Wait(
            "no complete inventory from the Swarm leader since the refresh".to_owned(),
        );
    }
    Verdict::Pass
}

fn or_unknown(state: &str) -> &str {
    if state.is_empty() {
        "not reported"
    } else {
        state
    }
}

/// Why the running tasks do not yet cover the service, `None` when they do: every one runs
/// `want` (and, after a refresh, was not running at the baseline), and there are as many as the
/// service needs. An empty list never covers anything.
fn coverage_gap(
    baseline: &Baseline,
    sent: bool,
    want: &str,
    service: &Service,
    seen: &Observation,
) -> Option<String> {
    if seen.running.is_empty() {
        return Some("no task of the service is running".to_owned());
    }
    for task in &seen.running {
        if digest_of(task.image_digest.as_deref().unwrap_or_default()) != want {
            return Some(format!("task {} runs another digest", task.task_id));
        }
        if sent && baseline.tasks.contains(&task.task_id) {
            return Some(format!("task {} predates the refresh", task.task_id));
        }
    }
    if service.mode.starts_with("global") {
        let expected: HashSet<&String> = baseline.nodes.intersection(&seen.ready_nodes).collect();
        let covered: HashSet<&String> = seen
            .running
            .iter()
            .filter_map(|task| task.node_id.as_ref())
            .collect();
        if expected.is_empty() || !expected.is_subset(&covered) {
            return Some("not every node the service ran on runs a current task".to_owned());
        }
    } else {
        let desired = service.replicas_desired.unwrap_or_default();
        if i64::try_from(seen.running.len()).unwrap_or(i64::MAX) != desired || desired <= 0 {
            return Some(format!("{} of {desired} replicas run", seen.running.len()));
        }
    }
    None
}

impl Runner {
    /// Runhold's own Swarm services, last and in order: each agent service gated, then the
    /// controller's. `gate_only` holds agent services the job does not select: nothing is sent to
    /// them, but the controller still waits until they are settled, since a rollout of one can be
    /// under way all the same. A gate that fails stops the phase: every later line names the agent
    /// refresh that blocked it.
    pub(super) async fn evaluate_self_targets(
        &self,
        run: &ActiveRun<'_>,
        own: Vec<Service>,
        gate_only: Vec<Service>,
        targets: &SelfTargets,
        resumed: &HashMap<String, ResumedGate>,
    ) -> Vec<TargetResult> {
        let (agents, controller) = ordered_self(own, gate_only, targets);
        let mut results = Vec::new();
        let mut blocked: Option<String> = None;
        let mut unresolved = unresolved_gate(&agents, resumed);
        for (service, selected) in agents.iter().chain(&controller) {
            if run.options.cancel.is_cancelled() {
                break;
            }
            let is_controller =
                targets.controller == Some(ControllerTarget::Service(service.service_id.clone()));
            if is_controller && blocked.is_none() {
                blocked = unresolved.take();
            }
            // The shutdown began: nothing more of Runhold's is refreshed, whatever a gate said.
            if self.is_draining() {
                if *selected {
                    let mut line =
                        TargetResult::new(&TargetRef::service(service), &service.image_ref);
                    line.old_digest = service.image_digest.clone().unwrap_or_default();
                    results.push(super::drain::not_started(line));
                }
                continue;
            }
            if let Some(reason) = &blocked {
                if *selected {
                    results.push(self.blocked_line(run, service, reason).await);
                }
                continue;
            }
            // An agent service its resumed run's root already refreshed or judged: its gate is
            // finished, not sent again.
            if let Some(gate) = resumed.get(&service.service_id) {
                blocked = self.finish_resumed_gate(run, service, gate).await;
                continue;
            }
            let affected = targets
                .agent_services
                .iter()
                .find(|candidate| candidate.service_id == service.service_id)
                .map(|candidate| candidate.agents.clone());
            let Some(affected) = affected else {
                // The controller's service: nothing waits on it, it is the last dispatch.
                results.push(self.evaluate_target(run, service, false).await);
                continue;
            };
            if run.dry_run {
                // A preview keeps the order but neither waits for a baseline nor gates.
                if *selected {
                    results.push(self.evaluate_target(run, service, false).await);
                }
                continue;
            }
            let baseline = match self.baseline(run, service, affected).await {
                Ok(baseline) => baseline,
                Err(error) => {
                    let reason =
                        format!("{}: could not record its baseline: {error}", service.name);
                    if *selected {
                        results.push(self.blocked_line(run, service, &reason).await);
                    }
                    blocked = Some(reason);
                    continue;
                }
            };
            if *selected
                && let Err(error) = self
                    .record_gate_baseline(run, &service.service_id, &baseline)
                    .await
            {
                let reason = format!("{}: could not {error}", service.name);
                results.push(self.blocked_line(run, service, &reason).await);
                blocked = Some(reason);
                continue;
            }
            let mut line = if *selected {
                Some(self.evaluate_target(run, service, false).await)
            } else {
                None
            };
            let gate = match line.as_ref().map_or(Ok(None), requested_digest) {
                Ok(requested) => self.wait_for_gate(run, service, &baseline, requested).await,
                Err(why) => Err(why),
            };
            // A refresh the shutdown kept from being sent has no gate to judge: it stays pending,
            // and a resumed run sends it.
            let sent = line
                .as_ref()
                .is_some_and(|line| line.result != super::super::report::RESULT_NOT_STARTED);
            if sent {
                self.record_gate(run, &service.service_id, &gate).await;
            }
            if let Err(why) = gate {
                if let Some(line) = &mut line {
                    gate_failed(line, &why);
                }
                blocked = Some(format!("{}: {why}", service.name));
            }
            results.extend(line);
        }
        results
    }

    /// Finishes the gate of an agent service a resumed run's root already refreshed: the reason it
    /// blocks the controller's refresh, `None` when it passed.
    async fn finish_resumed_gate(
        &self,
        run: &ActiveRun<'_>,
        service: &Service,
        gate: &ResumedGate,
    ) -> Option<String> {
        let verdict = match gate {
            ResumedGate::Passed => return None,
            ResumedGate::Failed(why) => Err(why.clone()),
            ResumedGate::Waiting {
                baseline,
                requested,
            } => {
                let verdict = self
                    .wait_for_gate(run, service, baseline, Some(requested))
                    .await;
                self.record_gate(run, &service.service_id, &verdict).await;
                verdict
            }
        };
        verdict.err().map(|why| format!("{}: {why}", service.name))
    }

    /// The line of a Runhold service not refreshed because an agent refresh before it did not
    /// prove itself, with its skip row.
    async fn blocked_line(
        &self,
        run: &ActiveRun<'_>,
        service: &Service,
        reason: &str,
    ) -> TargetResult {
        let target = TargetRef::service(service);
        let mut line = TargetResult::new(&target, &service.image_ref);
        line.old_digest = service.image_digest.clone().unwrap_or_default();
        RESULT_SKIPPED.clone_into(&mut line.result);
        line.detail = format!(
            "skipped: waiting on Runhold's agent refresh, which did not prove itself ({reason})"
        );
        let skip = RefreshSkip {
            detail: line.detail.clone(),
            ..RefreshSkip::new(ReasonPhase::Blocked, ReasonSlug::SelfGateUnproven)
        };
        self.note_refresh_skip(run, &target, "", skip).await;
        self.record_line(run, &line).await;
        line
    }

    /// The service's version, agents, task nodes and readiness count, read just before its
    /// refresh is evaluated, under one steady inventory.
    async fn baseline(
        &self,
        run: &ActiveRun<'_>,
        service: &Service,
        agents: Vec<SelfAgent>,
    ) -> Result<Baseline, BaselineError> {
        let readiness = self.inner.readiness.as_deref();
        let deadline = Instant::now() + self.inner.self_wait;
        let mut attempt = 0;
        let (row, running, listing) = loop {
            attempt += 1;
            let (mark, writes) = readiness.map_or((None, None), |readiness| {
                (readiness.current_mark(), readiness.settled_writes())
            });
            let mut snapshot = self.inner.db.begin().await?;
            let row = get_service_by_id(&mut *snapshot, &service.service_id).await?;
            let running =
                list_running_tasks_by_service(&mut *snapshot, &service.service_id).await?;
            snapshot.commit().await?;
            let Some(readiness) = readiness else {
                // No signal to judge by: every row counts, which can only make the gate stricter.
                break (row, running, None);
            };
            // The listing filters these rows only if it is the inventory they were read under: a
            // newer one stored in between can have replaced a task the older listing never named,
            // and a write under way can have pruned a task before storing its replacement. Either
            // would leave a node set no rollout can satisfy.
            let same_mark =
                readiness
                    .current_mark()
                    .zip(mark.as_ref())
                    .is_some_and(|(after, before)| {
                        after.session_id == before.session_id && after.seq == before.seq
                    });
            if same_mark && writes.is_some() && readiness.settled_writes() == writes {
                break (row, running, mark.map(|mark| mark.tasks));
            }
            if attempt >= BASELINE_ATTEMPTS && Instant::now() >= deadline {
                return Err(BaselineError::Unsettled);
            }
            let pause = if attempt < BASELINE_ATTEMPTS {
                BASELINE_RETRY
            } else {
                GATE_POLL
            };
            tokio::select! {
                () = run.options.cancel.cancelled() => return Err(BaselineError::Cancelled),
                () = self.cut() => return Err(BaselineError::Cut),
                () = tokio::time::sleep(pause) => {}
            }
        };
        Ok(Baseline {
            version: row.map_or(service.version, |row| row.version),
            agents,
            // The nodes a global service must come back on, from the tasks the authority's
            // listing named and the nodes it named for them: a row it did not list, or a node
            // another reporter wrote over a listed one, must not add a node no rollout will cover.
            nodes: running
                .iter()
                .filter_map(|task| match &listing {
                    Some(listed) => listed
                        .get(&task.task_id)
                        .filter(|node| !node.is_empty())
                        .cloned(),
                    None => task.node_id.clone(),
                })
                .collect(),
            tasks: running.into_iter().map(|task| task.task_id).collect(),
            mark: readiness.map_or(0, crate::hub::authority::InventoryReadiness::mark_baseline),
        })
    }

    /// Waits until the gate passes, fails, or its wait ([`SELF_WAIT`]) runs out. `requested` is the digest
    /// the refresh asked for, `None` when nothing was sent.
    async fn wait_for_gate(
        &self,
        run: &ActiveRun<'_>,
        service: &Service,
        baseline: &Baseline,
        requested: Option<&str>,
    ) -> Result<(), String> {
        let deadline = Instant::now() + self.inner.self_wait;
        loop {
            let seen = match self.observe(service, baseline).await {
                Ok(seen) => seen,
                Err(error) => return Err(format!("could not read its state: {error}")),
            };
            match judge(baseline, requested, &seen) {
                Verdict::Pass => return Ok(()),
                Verdict::Fail(why) => return Err(why),
                Verdict::Wait(why) => {
                    if Instant::now() >= deadline {
                        return Err(format!(
                            "not proven within {} minutes: {why}",
                            self.inner.self_wait.as_secs() / 60
                        ));
                    }
                }
            }
            tokio::select! {
                () = run.options.cancel.cancelled() => return Err("the run was cancelled".to_owned()),
                () = self.cut() => return Err(GATE_CUT.to_owned()),
                () = tokio::time::sleep(GATE_POLL) => {}
            }
        }
    }

    /// One look at the service, its tasks, its agents and the readiness signal.
    async fn observe(
        &self,
        service: &Service,
        baseline: &Baseline,
    ) -> Result<Observation, LifecycleError> {
        // The mark first: the hub publishes it only after its rows are stored, so a fresh mark
        // read now means every row read below includes that inventory.
        let read_mark = || {
            self.inner
                .readiness
                .as_ref()
                .and_then(|readiness| readiness.current_mark())
        };
        let read_writes = || {
            self.inner
                .readiness
                .as_ref()
                .and_then(|readiness| readiness.settled_writes())
        };
        let before = read_mark();
        let writes_before = read_writes();
        // One read transaction, one snapshot: the service, its tasks and the agents are judged
        // as they stood together, never a service row from before an update beside the tasks
        // from after it.
        let mut snapshot = self.inner.db.begin().await?;
        let db = &mut *snapshot;
        let current = get_service_by_id(&mut *db, &service.service_id).await?;
        let mut running = list_running_tasks_by_service(&mut *db, &service.service_id).await?;
        // Only a task the authority's complete listing named still exists: a row it did not list
        // can outlive its task. Membership, not the row's last writer, decides it: an older
        // listing from another manager can win the row and still describe a listed task.
        if let Some(before) = &before {
            running.retain_mut(|task| {
                let Some(node) = before.tasks.get(&task.task_id) else {
                    return false;
                };
                task.node_id = (!node.is_empty()).then(|| node.clone());
                true
            });
        }
        let target_type = TargetType::Service.as_str();
        let busy = get_action_intent_by_target(&mut *db, target_type, &service.service_id)
            .await?
            .is_some();
        let quarantined = get_action_quarantine(&mut *db, target_type, &service.service_id)
            .await?
            .map(|quarantine| quarantine.reason);
        let wanted: HashSet<&str> = baseline
            .agents
            .iter()
            .map(|agent| agent.agent_id.as_str())
            .collect();
        let agent_containers = list_agent_self_identities(&mut *db)
            .await?
            .into_iter()
            .filter(|agent| wanted.contains(agent.agent_id.as_str()))
            .filter(|agent| match &self.inner.sessions {
                Some(sessions) => sessions.current_session_id(&agent.agent_id).is_some(),
                None => agent.status != "offline",
            })
            .filter_map(|agent| {
                let id = SelfIdentity::from_column(agent.self_identity.as_deref())?
                    .container_id()?
                    .to_owned();
                Some((agent.agent_id, id))
            })
            .collect();
        let ready_nodes = list_nodes(&mut *db)
            .await?
            .into_iter()
            .filter(|node| node.status == "ready" && node.availability == "active")
            .map(|node| node.node_id)
            .collect();
        snapshot.commit().await?;
        // The rows count only as the one inventory the mark stood for: when authority moves, or
        // the same authority stores a newer inventory while the rows are read, the task filter
        // above judged them against the wrong listing, so the look waits for the next one. A
        // snapshot is stored row by row, so a write under way at either reading, or begun
        // between them, can have mixed the next inventory's rows into this look: it waits too.
        let after = read_mark();
        let writes_after = read_writes();
        let fresh = crate::hub::authority::is_fresh(before.as_ref(), baseline.mark)
            && after.zip(before.as_ref()).is_some_and(|(after, before)| {
                after.session_id == before.session_id && after.seq == before.seq
            })
            && writes_before.is_some()
            && writes_before == writes_after;
        Ok(Observation {
            service: current,
            running,
            agent_containers,
            ready_nodes,
            fresh,
            busy,
            quarantined,
        })
    }
}

/// What the gate waits for after `line`: the digest a sent refresh asked for, nothing when none
/// was sent, or why a failed refresh blocks the controller at once.
fn requested_digest(line: &TargetResult) -> Result<Option<&str>, String> {
    match line.result.as_str() {
        RESULT_UPDATED => Ok(Some(line.new_digest.as_str())),
        RESULT_FAILED => Err(format!("its refresh failed: {}", line.detail)),
        _ => Ok(None),
    }
}

/// Services in refresh order, each marked whether the job selected it.
type Ordered = Vec<(Service, bool)>;

/// Runhold's own services in refresh order: the agent services by name, each marked whether the
/// job selected it (a gate-only one is waited on, never refreshed), then the controller's.
fn ordered_self(
    own: Vec<Service>,
    gate_only: Vec<Service>,
    targets: &SelfTargets,
) -> (Ordered, Ordered) {
    let (controller, selected): (Vec<Service>, Vec<Service>) =
        own.into_iter().partition(|service| {
            targets.controller == Some(ControllerTarget::Service(service.service_id.clone()))
        });
    let mut agents: Vec<(Service, bool)> = selected
        .into_iter()
        .map(|service| (service, true))
        .chain(gate_only.into_iter().map(|service| (service, false)))
        .collect();
    agents.sort_by(|first, second| first.0.name.cmp(&second.0.name));
    let mut controller: Vec<(Service, bool)> = controller
        .into_iter()
        .map(|service| (service, true))
        .collect();
    controller.sort_by(|first, second| first.0.name.cmp(&second.0.name));
    (agents, controller)
}

/// Why a gate the resumed run's root recorded holds the controller back: one for an agent service
/// this run no longer resolves (its agents are gone, say) cannot be finished. `None` when every
/// recorded gate is resolved or passed.
fn unresolved_gate(
    agents: &[(Service, bool)],
    resumed: &HashMap<String, ResumedGate>,
) -> Option<String> {
    resumed
        .iter()
        .filter(|(id, gate)| {
            !agents.iter().any(|(service, _)| service.service_id == **id)
                && !matches!(gate, ResumedGate::Passed)
        })
        .map(|(id, _)| {
            format!("{id}: its recorded gate cannot be checked while its agents are unresolved")
        })
        .min()
}

/// Adds to an agent service's `line` why its gate failed, `why`.
fn gate_failed(line: &mut TargetResult, why: &str) {
    // The shutdown ended the wait for the proof: what is left resumes.
    if why == GATE_CUT {
        line.cut = Some(crate::maintenance::report::Cut::HandedOff);
    }
    if !line.detail.is_empty() {
        line.detail.push_str("; ");
    }
    line.detail
        .push_str("Runhold's controller was not refreshed: ");
    line.detail.push_str(why);
}
