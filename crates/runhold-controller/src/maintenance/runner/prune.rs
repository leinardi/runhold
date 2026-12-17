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

//! A prune run's targets (`runner.go`'s `evaluatePruneTargets` and `evaluatePruneTarget`,
//! `discovery.go`'s `discoverPruneTargets` and the agent statuses) and the node-scoped prune and
//! its preview (`nodeprune.go`).

use service_kit::tokio_util::sync::CancellationToken;
use std::collections::HashMap;

use futures_util::StreamExt;
use futures_util::stream;
use runhold_protocol::go_text::quote;
use tokio::time::Instant;

use super::evaluate::{concurrency, elapsed_ms, quarantine_skip_detail};
use super::{ActiveRun, Begun, RunError, RunOptions, Runner};
use crate::config::PrunePolicy;
use crate::db::repo::agents::list_agents;
use crate::db::repo::nodes::{Node, get_node_by_id, list_nodes};
use crate::dispatcher::{Caller, Origin};
use crate::maintenance::model::{JOB_NAME_PRUNE, TargetRef};
use crate::maintenance::prune::{NodePrunePlan, RESULT_PRUNED, RESULT_WOULD_PRUNE};
use crate::maintenance::report::{
    PrunePolicySummary, RESULT_FAILED, RESULT_NOT_STARTED, RESULT_SKIPPED, RESULT_UNRESOLVED,
    RunReport, RunSummary, TargetResult,
};
use crate::maintenance::targets::filter_prune_targets;

/// The agent status a node must have to be pruned (`agentStatusOnline`): a degraded or offline
/// agent cannot run one (edge-cases.md §15.12).
const AGENT_STATUS_ONLINE: &str = "online";

/// Why a node-scoped prune or its preview was not started (`PlanNodePrune`'s and
/// `RunNodePrune`'s errors). Nothing is recorded for any of them but [`RunError::Locked`].
#[derive(Debug, thiserror::Error)]
pub enum NodePruneError {
    /// No prune job is configured, so there is no policy to apply (`ErrUnknownJob`).
    #[error("unknown maintenance job: {}", quote(JOB_NAME_PRUNE))]
    NoPruneJob,
    /// No node of that ID (`sql.ErrNoRows`).
    #[error("get node {}: sql: no rows in result set", quote(.0))]
    NodeNotFound(String),
    /// The node could not be read.
    #[error("get node {}: {source}", quote(.node_id))]
    Node {
        /// The node.
        node_id: String,
        /// Why.
        #[source]
        source: sqlx::Error,
    },
    /// The agent statuses could not be read: the answer would be a claim about a node nobody
    /// checked.
    #[error("list agents: {0}")]
    Agents(String),
    /// The node's agent is not reporting (`ErrAgentOffline`).
    #[error("the node's agent is offline")]
    AgentOffline,
    /// The run could not start: a lock conflict (recorded as skipped) or its row.
    #[error(transparent)]
    Run(#[from] RunError),
}

impl Runner {
    /// A prune run's lines (`evaluatePruneTargets`), at most the job's concurrency at a time,
    /// sorted by hostname.
    pub(super) async fn evaluate_prune_targets(
        &self,
        run: &ActiveRun<'_>,
        nodes: Vec<Node>,
        override_protect: bool,
    ) -> (Vec<TargetResult>, RunSummary) {
        let statuses = self.agent_status_by_node_agent_id().await;
        let statuses = &statuses;
        // A cancelled run starts no further node; the prunes under way end on the token.
        let mut results: Vec<TargetResult> = stream::iter(nodes)
            .take_while(|_| std::future::ready(!run.options.cancel.is_cancelled()))
            .map(|node| async move {
                self.evaluate_prune_target(
                    run.origin(),
                    &node,
                    statuses,
                    &run.job.prune_policy,
                    (run.dry_run, override_protect),
                    &run.options.cancel,
                )
                .await
            })
            .buffer_unordered(concurrency(run.job.concurrency))
            .collect()
            .await;
        let mut summary = RunSummary::default();
        for line in &results {
            tally_prune(&mut summary, &line.result);
        }
        results.sort_by(|first, second| first.service.cmp(&second.service));
        (results, summary)
    }

    /// One node's line (`evaluatePruneTarget`). A node whose agent cannot be reached fails
    /// rather than being skipped, so a run is never completed with nodes left unpruned for
    /// connectivity; a quarantined one is passed over, except by a dry run, whose preview is what
    /// an operator needs before acknowledging the block.
    async fn evaluate_prune_target(
        &self,
        origin: Origin<'_>,
        node: &Node,
        statuses: &HashMap<String, String>,
        policy: &PrunePolicy,
        (dry_run, override_protect): (bool, bool),
        cancel: &CancellationToken,
    ) -> TargetResult {
        let start = Instant::now();
        // The controller is stopping: no further node is pruned.
        if self.is_draining() {
            return super::drain::not_started(prune_line(node, RESULT_SKIPPED, "", start));
        }
        let Some(agent_id) = node.agent_id.as_deref() else {
            return prune_line(node, RESULT_FAILED, "no agent enrolled for node", start);
        };
        if statuses.get(agent_id).map(String::as_str) != Some(AGENT_STATUS_ONLINE) {
            return prune_line(node, RESULT_FAILED, "agent offline", start);
        }
        if !dry_run && let Some(reason) = self.quarantine_reason("node", &node.node_id).await {
            return prune_line(
                node,
                RESULT_SKIPPED,
                &quarantine_skip_detail(&reason),
                start,
            );
        }
        let prune =
            self.inner
                .pruner
                .prune_until(origin, node, policy, dry_run, override_protect, cancel);
        if !dry_run {
            // The dispatcher's cutoff decides a prune that mutates, through its gate.
            return prune.await;
        }
        // A preview leases nothing, so no gate ends it: the cutoff does, or the run would hold
        // its report past the budget waiting for an answer that changes nothing.
        tokio::select! {
            line = prune => line,
            () = self.cut() => {
                super::drain::cut_with(prune_line(node, RESULT_UNRESOLVED, "", start), PREVIEW_CUT_DETAIL)
            }
        }
    }

    /// The nodes a prune job selects (`discoverPruneTargets`).
    pub(super) async fn discover_prune_targets(
        &self,
        run: &ActiveRun<'_>,
    ) -> Result<Vec<Node>, String> {
        let nodes = list_nodes(&self.inner.db)
            .await
            .map_err(|error| format!("list nodes: {error}"))?;
        Ok(filter_prune_targets(nodes, run.job))
    }

    /// Each agent's status (`agentStatusByNodeAgentID`); a failed read is logged and reads as no
    /// agent online, which reports a sweep's targets as failed, honest for a set it set out to
    /// visit.
    async fn agent_status_by_node_agent_id(&self) -> HashMap<String, String> {
        self.agent_statuses().await.unwrap_or_else(|error| {
            tracing::warn!(err = %error, "list agents for prune target evaluation");
            HashMap::new()
        })
    }

    /// Each agent's status, its read failure kept (`agentStatuses`).
    async fn agent_statuses(&self) -> Result<HashMap<String, String>, String> {
        let agents = list_agents(&self.inner.db)
            .await
            .map_err(|error| error.to_string())?;
        Ok(agents
            .into_iter()
            .map(|agent| (agent.agent_id, agent.status))
            .collect())
    }

    /// One node's prune preview under the prune job's policy (`PlanNodePrune`): never mutates,
    /// never overrides the protect label, and runs even when the job is disabled, since
    /// enablement gates scheduling only.
    ///
    /// # Errors
    ///
    /// [`NodePruneError::NoPruneJob`], or the node's lookup.
    pub async fn plan_node_prune(
        &self,
        caller: Caller,
        node_id: &str,
    ) -> Result<NodePrunePlan, NodePruneError> {
        let job = self.job(JOB_NAME_PRUNE).ok_or(NodePruneError::NoPruneJob)?;
        let node = self.node(node_id).await?;
        let statuses = self.agent_status_by_node_agent_id().await;
        let target = self
            .evaluate_prune_target(
                Origin::Caller(caller),
                &node,
                &statuses,
                &job.prune_policy,
                (true, false),
                &CancellationToken::new(),
            )
            .await;
        Ok(NodePrunePlan {
            target,
            prune_policy: PrunePolicySummary::new(&job.prune_policy),
        })
    }

    /// Prunes one node now, on an operator's request (`RunNodePrune`): the prune job's policy on
    /// one target, recorded in the same history under `prune` with its trigger, under the
    /// prune job-type lock, cluster-wide as Go's is. An unreachable agent is refused before any of
    /// that, with nothing recorded: the operator is waiting for an answer about that node.
    ///
    /// The prune finishes on a task of its own, so the request going away leaves nothing
    /// half-done; its `running` report is answered at once.
    ///
    /// # Errors
    ///
    /// [`NodePruneError`]; a lock conflict is recorded as a skipped run.
    pub async fn run_node_prune(
        &self,
        node_id: &str,
        options: RunOptions,
    ) -> Result<RunReport, NodePruneError> {
        let job = self
            .job(JOB_NAME_PRUNE)
            .cloned()
            .ok_or(NodePruneError::NoPruneJob)?;
        let node = self.node(node_id).await?;
        // Read with its error, unlike a sweep: here "offline" would be a claim nobody checked.
        let statuses = self
            .agent_statuses()
            .await
            .map_err(NodePruneError::Agents)?;
        let online = node
            .agent_id
            .as_deref()
            .and_then(|agent_id| statuses.get(agent_id))
            .is_some_and(|status| status == AGENT_STATUS_ONLINE);
        if !online {
            return Err(NodePruneError::AgentOffline);
        }
        let dry_run = options.dry_run || job.dry_run;
        // Persisted whatever the options say, as Go's node prune always records its row.
        let options = RunOptions {
            persist: true,
            ..options
        };
        // Taken before the draining check, as for a run started from the API.
        let slot = self.inner.drain.tasks.token();
        let (job, run_id, started, guard) = match self.begin_job(job, &options, dry_run).await? {
            Begun::Running(begun) => begun,
            Begun::Skipped(report) => return Err(RunError::Locked(Box::new(report)).into()),
        };
        let report = super::running_report(&run_id, &job, &options, started, dry_run);
        let runner = self.clone();
        // On the runner's own tracker, so the shutdown waits for it as it does a scheduled run.
        self.inner.drain.tasks.spawn(async move {
            let _slot = slot;
            let _guard = guard;
            let run = ActiveRun {
                run_id: &run_id,
                job: &job,
                options: &options,
                started,
                dry_run,
                plan: None,
            };
            runner.run_node_prune_target(&run, &node, &statuses).await;
        });
        Ok(report)
    }

    /// The body of a node prune once the lock is held and its row open (`runNodePruneTarget`):
    /// the run's own bookkeeping over a target set of one.
    async fn run_node_prune_target(
        &self,
        run: &ActiveRun<'_>,
        node: &Node,
        statuses: &HashMap<String, String>,
    ) {
        // Among the active runs, so the shutdown's cutoff decides its dispatch too.
        let _active = self.inner.drain.enter(run.run_id);
        let override_protect = run.overrides();
        let target = self
            .evaluate_prune_target(
                run.origin(),
                node,
                statuses,
                &run.job.prune_policy,
                (run.dry_run, override_protect),
                &run.options.cancel,
            )
            .await;
        let mut summary = RunSummary::default();
        tally_prune(&mut summary, &target.result);
        if let Err(error) = self
            .complete_run(run, vec![target], summary, Vec::new())
            .await
        {
            tracing::error!(run_id = run.run_id, err = %error, "finish node prune run");
        }
    }

    async fn node(&self, node_id: &str) -> Result<Node, NodePruneError> {
        match get_node_by_id(&self.inner.db, node_id).await {
            Ok(Some(node)) => Ok(node),
            Ok(None) => Err(NodePruneError::NodeNotFound(node_id.to_owned())),
            Err(source) => Err(NodePruneError::Node {
                node_id: node_id.to_owned(),
                source,
            }),
        }
    }
}

/// Counts one prune line into a run's tally.
fn tally_prune(summary: &mut RunSummary, result: &str) {
    summary.scanned += 1;
    match result {
        RESULT_PRUNED | RESULT_WOULD_PRUNE => summary.updated += 1,
        RESULT_SKIPPED | RESULT_NOT_STARTED => summary.skipped += 1,
        RESULT_FAILED | RESULT_UNRESOLVED => summary.failed += 1,
        _ => {}
    }
}

/// Why a preview the shutdown's cutoff ended has no line of its own.
const PREVIEW_CUT_DETAIL: &str =
    "the controller stopped before the preview answered; a preview prunes nothing";

/// A prune line that never reached the node (`pruneTargetResult`).
fn prune_line(node: &Node, result: &str, detail: &str, start: Instant) -> TargetResult {
    let mut line = TargetResult::new(&TargetRef::node(node), "");
    line.node.clone_from(&node.node_id);
    result.clone_into(&mut line.result);
    detail.clone_into(&mut line.detail);
    line.duration_ms = elapsed_ms(start);
    line
}
