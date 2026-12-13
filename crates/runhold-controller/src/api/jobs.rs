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

//! `/api/jobs` and `/api/maintenance/runs` (`internal/api/jobs`): the configured jobs with their
//! next and last runs and current targets, a job's manual trigger, and the run history.
//!
//! The trigger is a runtime action, never an edit of a job: what a run does is the configuration's,
//! and a run audits itself (`job.run`, `job.dry_run`, `job.skip`) through the runner.

#[cfg(test)]
pub(crate) mod tests;

use std::collections::{BTreeMap, HashMap};
use std::sync::Arc;
use std::time::Duration;

use axum::body::Body;
use futures_util::future::BoxFuture;
use http::{HeaderMap, StatusCode};
use jiff::ZonedDateTime;
use serde::Serialize;
use service_kit::tokio_util::sync::CancellationToken;
use sqlx::SqlitePool;
use tokio::time::Instant;

use crate::api::common::{self, Response};
use crate::audit::Trigger;
use crate::auth::identity::Identity;
use crate::config::TargetSelector;
use crate::db::repo::ops_history::{self, OpsRun, OpsRunFilter};
use crate::db::stamp;
use crate::dispatcher::Caller;
use crate::http::body::{self, json};
use crate::maintenance::jobs::JobDefinition;
use crate::maintenance::model::JobType;
use crate::maintenance::report::{
    PrunePolicySummary, RunReport, RunSummary, StoredSummary, TargetResult,
};
use crate::maintenance::runner::{RunError, RunOptions, Runner};
use crate::maintenance::scheduler::Scheduler;
use crate::maintenance::targets::{JobTargets, TargetsError};

/// The runner, as the handler uses it (Go's `runner` interface).
pub trait Jobs: Send + Sync {
    /// The configured jobs, by name.
    fn jobs(&self) -> Vec<JobDefinition>;
    /// Runs a job and waits for it.
    fn run<'call>(
        &'call self,
        job_name: &'call str,
        options: RunOptions,
    ) -> BoxFuture<'call, Result<RunReport, RunError>>;
    /// Starts a job and returns its running report.
    fn run_async<'call>(
        &'call self,
        job_name: &'call str,
        options: RunOptions,
    ) -> BoxFuture<'call, Result<RunReport, RunError>>;
    /// Every job's current targets.
    fn resolve_job_targets(
        &self,
    ) -> BoxFuture<'_, Result<HashMap<String, JobTargets>, TargetsError>>;
}

impl Jobs for Runner {
    fn jobs(&self) -> Vec<JobDefinition> {
        Runner::jobs(self).cloned().collect()
    }

    fn run<'call>(
        &'call self,
        job_name: &'call str,
        options: RunOptions,
    ) -> BoxFuture<'call, Result<RunReport, RunError>> {
        Box::pin(Runner::run(self, job_name, options))
    }

    fn run_async<'call>(
        &'call self,
        job_name: &'call str,
        options: RunOptions,
    ) -> BoxFuture<'call, Result<RunReport, RunError>> {
        Box::pin(Runner::run_async(self, job_name, options))
    }

    fn resolve_job_targets(
        &self,
    ) -> BoxFuture<'_, Result<HashMap<String, JobTargets>, TargetsError>> {
        Box::pin(Runner::resolve_job_targets(self))
    }
}

/// When each job fires next (Go's `scheduler` interface).
pub trait NextRuns: Send + Sync {
    /// `None` for a job with no entry; `Some(None)` for Go's zero time.
    fn next_run(&self, job_name: &str) -> Option<Option<ZonedDateTime>>;
}

impl NextRuns for Scheduler {
    fn next_run(&self, job_name: &str) -> Option<Option<ZonedDateTime>> {
        Scheduler::next_run(self, job_name)
    }
}

/// Go's zero time as `time.RFC3339` writes it, a scheduled entry's next run before it is known.
const ZERO_TIME: &str = "0001-01-01T00:00:00Z";

/// The fields of the trigger's body (`jobRunRequestJSON`).
const RUN_FIELDS: [(&str, json::Kind); 1] = [("dryRun", json::Kind::Bool)];

#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
struct JobJson<'job> {
    name: &'job str,
    #[serde(rename = "type")]
    job_type: &'static str,
    source: &'static str,
    config_key: &'static str,
    enabled: bool,
    schedule: &'job str,
    /// The schedule's zone, so a console in another zone can mark the cadence's times.
    timezone: Option<&'job str>,
    notify_on_failure: bool,
    scope: ScopeJson<'job>,
    #[serde(skip_serializing_if = "Option::is_none")]
    workload_count: Option<usize>,
    #[serde(skip_serializing_if = "Option::is_none")]
    next_run: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    last_run: Option<RunJson>,
    #[serde(skip_serializing_if = "Option::is_none")]
    prune_policy: Option<PrunePolicySummary>,
    target_nodes: Vec<TargetNodeJson<'job>>,
}

/// What a job is configured to act on (`jobScopeJSON`).
#[derive(Serialize, Default)]
#[serde(rename_all = "camelCase")]
struct ScopeJson<'job> {
    #[serde(skip_serializing_if = "Option::is_none")]
    swarm_services: Option<LabelSelectorJson<'job>>,
    #[serde(skip_serializing_if = "Option::is_none")]
    compose_containers: Option<LabelSelectorJson<'job>>,
    #[serde(skip_serializing_if = "Option::is_none")]
    nodes: Option<NodeSelectorJson<'job>>,
}

#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
struct LabelSelectorJson<'job> {
    include_labels: &'job BTreeMap<String, String>,
    exclude_labels: &'job BTreeMap<String, String>,
}

#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
struct NodeSelectorJson<'job> {
    all: bool,
    node_ids: &'job [String],
    include_labels: &'job BTreeMap<String, String>,
    exclude_labels: &'job BTreeMap<String, String>,
}

#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
struct TargetNodeJson<'job> {
    node_id: &'job str,
    #[serde(skip_serializing_if = "str::is_empty")]
    agent_id: &'job str,
    hostname: &'job str,
    agent_state: &'job str,
}

/// A run (`maintenanceRunJSON`).
#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
struct RunJson {
    run_id: String,
    job_name: String,
    job_type: String,
    trigger: String,
    actor: String,
    status: String,
    dry_run: bool,
    started_at: String,
    #[serde(skip_serializing_if = "Option::is_none")]
    ended_at: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    summary: Option<RunSummary>,
    #[serde(skip_serializing_if = "Vec::is_empty")]
    targets: Vec<TargetResult>,
    #[serde(skip_serializing_if = "Vec::is_empty")]
    notes: Vec<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    prune_policy: Option<PrunePolicySummary>,
    #[serde(skip_serializing_if = "Option::is_none")]
    resumed_from: Option<String>,
}

#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
struct AcceptedJson<'run> {
    run_id: &'run str,
    status: &'run str,
}

#[derive(Serialize)]
struct RunListJson {
    items: Vec<RunJson>,
    total: i64,
}

/// A stored run that does not decode (`unmarshal run summary: %w` and the like).
#[derive(Debug, thiserror::Error)]
enum DecodeError {
    #[error("unmarshal run summary: {0}")]
    Summary(#[source] serde_json::Error),
    #[error("unmarshal run targets: {0}")]
    Targets(#[source] serde_json::Error),
}

/// `/api/jobs` and `/api/maintenance/runs` (`jobs.Handler`).
#[derive(Clone)]
pub struct Handler {
    db: SqlitePool,
    jobs: Arc<dyn Jobs>,
    next_runs: Arc<dyn NextRuns>,
    body_deadline: Duration,
}

impl std::fmt::Debug for Handler {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        formatter.debug_struct("Handler").finish_non_exhaustive()
    }
}

impl Handler {
    /// The handler over `db`, `jobs` and `next_runs`; a trigger's body must arrive within
    /// `body_deadline`.
    #[must_use]
    pub fn new(
        db: SqlitePool,
        jobs: Arc<dyn Jobs>,
        next_runs: Arc<dyn NextRuns>,
        body_deadline: Duration,
    ) -> Self {
        Self {
            db,
            jobs,
            next_runs,
            body_deadline,
        }
    }

    /// `GET /api/jobs` (`List`): every job with its next run, its last run without its
    /// lines, its prune policy for the prune job, and the nodes it would act on now.
    pub async fn list(&self) -> Response {
        let definitions = self.jobs.jobs();
        let latest = match ops_history::latest_ops_run_per_job(&self.db).await {
            Ok(latest) => latest,
            Err(error) => return common::internal("list latest ops runs", &error),
        };
        let latest: HashMap<&str, &OpsRun> = latest
            .iter()
            .map(|row| (row.job_name.as_str(), row))
            .collect();
        let targets = match self.jobs.resolve_job_targets().await {
            Ok(targets) => targets,
            Err(error) => return common::internal("resolve job targets", &error),
        };
        let none = JobTargets::default();
        let mut items = Vec::with_capacity(definitions.len());
        for definition in &definitions {
            let last_run = match latest.get(definition.name) {
                Some(row) => match run_json(row, false) {
                    Ok(run) => Some(run),
                    Err(error) => return common::internal("decode last ops run", &error),
                },
                None => None,
            };
            let job_targets = targets.get(definition.name).unwrap_or(&none);
            items.push(JobJson {
                name: definition.name,
                job_type: definition.job_type.as_str(),
                source: definition.source,
                config_key: definition.config_key,
                enabled: definition.enabled,
                schedule: &definition.schedule,
                timezone: definition.location.iana_name(),
                notify_on_failure: definition.notify.on_failure,
                scope: scope(definition),
                workload_count: job_targets.workload_count,
                next_run: self.next_runs.next_run(definition.name).map(|next| {
                    next.map_or_else(
                        || ZERO_TIME.to_owned(),
                        |next| stamp::rfc3339(next.timestamp()),
                    )
                }),
                last_run,
                prune_policy: (definition.job_type == JobType::Prune)
                    .then(|| PrunePolicySummary::new(&definition.prune_policy)),
                target_nodes: job_targets
                    .nodes
                    .iter()
                    .map(|node| TargetNodeJson {
                        node_id: &node.node_id,
                        agent_id: &node.agent_id,
                        hostname: &node.hostname,
                        agent_state: &node.agent_state,
                    })
                    .collect(),
            });
        }
        let total = items.len();
        common::list("encode response", items, total)
    }

    /// `POST /api/jobs/{jobName}/run` (`Run`): `{"dryRun": true}` previews the run and answers
    /// its report, unpersisted; anything else starts a persisted run and answers 202 with its ID.
    /// An empty body is no options.
    pub async fn run(
        &self,
        identity: Option<&Identity>,
        job_name: &str,
        headers: &HeaderMap,
        query: Option<&str>,
        request_body: Body,
    ) -> Response {
        let deadline = Instant::now() + self.body_deadline;
        let read = json::read_optional_leading_value(request_body, deadline).await;
        let decoded = read.value.and_then(|value| match value {
            Some(value) => json::decode_fields(&value, RUN_FIELDS, json::UnknownFields::Skip),
            None => Ok([None]),
        });
        let Ok([field]) = decoded else {
            let refused = common::error(
                StatusCode::BAD_REQUEST,
                "invalid_body",
                "invalid request body",
            );
            return if read.close {
                body::closing(refused)
            } else {
                refused
            };
        };
        let dry_run = field == Some(json::Scalar::Bool(true));
        let actor = identity
            .map(|identity| identity.actor.as_str())
            .filter(|actor| !actor.is_empty())
            .unwrap_or("unknown");
        // Taken only by a manual prune run; every other job ignores it.
        let override_protect = crate::inventory::protect_override::requested(headers, query);
        let options = RunOptions {
            trigger: Trigger::Manual,
            actor: actor.to_owned(),
            dry_run,
            persist: !dry_run,
            override_protect,
            caller: Caller::from_identity(identity, ""),
            // A manual run is not stopped by a controller shutdown: only the scheduler's runs
            // carry its token, as only Go's scheduler context carries the shutdown signal.
            cancel: CancellationToken::new(),
        };
        if dry_run {
            return match self.jobs.run(job_name, options).await {
                Ok(report) => common::json("encode response", &report_json(report)),
                Err(error) => run_error(&error),
            };
        }
        match self.jobs.run_async(job_name, options).await {
            Ok(report) => common::json_status(
                StatusCode::ACCEPTED,
                "encode response",
                &AcceptedJson {
                    run_id: &report.run_id,
                    status: report.status,
                },
            ),
            Err(error) => run_error(&error),
        }
    }

    /// `GET /api/maintenance/runs` (`ListRuns`): newest first, filtered by `jobName`,
    /// `jobType` and `status`, paginated, without their lines.
    pub async fn list_runs(&self, query: Option<&str>) -> Response {
        let (limit, offset) = common::parse_pagination(query);
        let value = |name| common::query_value(query, name).unwrap_or_default();
        let (job_name, job_type, status) = (value("jobName"), value("jobType"), value("status"));
        let filter = OpsRunFilter {
            job_name: &job_name,
            job_type: &job_type,
            status: &status,
            since: None,
            limit: i64::try_from(limit).unwrap_or(i64::MAX),
            offset: i64::try_from(offset).unwrap_or(i64::MAX),
        };
        let total = match ops_history::count_ops_runs(&self.db, &filter).await {
            Ok(total) => total,
            Err(error) => return common::internal("count ops runs", &error),
        };
        let rows = match ops_history::list_ops_runs(&self.db, &filter).await {
            Ok(rows) => rows,
            Err(error) => return common::internal("list ops runs", &error),
        };
        let mut items = Vec::with_capacity(rows.len());
        for row in &rows {
            match run_json(row, false) {
                Ok(run) => items.push(run),
                Err(error) => return common::internal("decode ops run", &error),
            }
        }
        common::json("encode response", &RunListJson { items, total })
    }

    /// `GET /api/maintenance/runs/{runId}` (`GetRun`): one run with its lines.
    pub async fn get_run(&self, run_id: &str) -> Response {
        let row = match ops_history::get_ops_run_by_run_id(&self.db, run_id).await {
            Ok(Some(row)) => row,
            Ok(None) => return common::not_found(),
            Err(error) => return common::internal("get ops run", &error),
        };
        match run_json(&row, true) {
            Ok(run) => common::json("encode response", &run),
            Err(error) => common::internal("decode ops run", &error),
        }
    }
}

/// The selectors a job's configuration sets, per type (`jobScope`).
fn scope(definition: &JobDefinition) -> ScopeJson<'_> {
    match definition.job_type {
        JobType::DigestRefresh => ScopeJson {
            swarm_services: label_selector(&definition.targets.swarm_services),
            compose_containers: label_selector(&definition.targets.compose_containers),
            nodes: None,
        },
        JobType::Prune => {
            let targets = &definition.prune_targets;
            let all = targets.is_all();
            ScopeJson {
                nodes: Some(NodeSelectorJson {
                    all,
                    node_ids: if all { &[] } else { &targets.nodes },
                    include_labels: &targets.include_labels,
                    exclude_labels: &targets.exclude_labels,
                }),
                ..ScopeJson::default()
            }
        }
        JobType::Scan => ScopeJson::default(),
    }
}

fn label_selector(selector: &TargetSelector) -> Option<LabelSelectorJson<'_>> {
    selector.enabled.then_some(LabelSelectorJson {
        include_labels: &selector.include_labels,
        exclude_labels: &selector.exclude_labels,
    })
}

/// A runner error's answer (`writeRunError`).
fn run_error(error: &RunError) -> Response {
    match error {
        RunError::UnknownJob(_) => common::not_found(),
        RunError::ShuttingDown => common::shutting_down(),
        RunError::Locked(_) => common::error(
            StatusCode::CONFLICT,
            "job_locked",
            "a conflicting maintenance job is already running",
        ),
        RunError::Insert(_)
        | RunError::Canceled(_)
        | RunError::Discovery { .. }
        | RunError::NotPersisted { .. } => common::internal("run maintenance job", error),
    }
}

/// A live report as the API writes a run (`runReportToJSON`).
fn report_json(report: RunReport) -> RunJson {
    let ended = report.ended;
    RunJson {
        run_id: report.run_id,
        job_name: report.job_name,
        job_type: report.job_type.as_str().to_owned(),
        trigger: report.trigger.as_str().to_owned(),
        actor: report.actor,
        status: report.status.to_owned(),
        dry_run: report.dry_run,
        started_at: report
            .started
            .timestamp()
            .map(stamp::rfc3339)
            .unwrap_or_default(),
        ended_at: if ended.is_zero() {
            None
        } else {
            ended.timestamp().map(stamp::rfc3339)
        },
        summary: Some(report.summary),
        targets: report.targets,
        notes: report.notes,
        prune_policy: report.prune_policy,
        // A live report answers a manual trigger, which never resumes a run.
        resumed_from: None,
    }
}

/// A stored run as the API writes it (`opsHistoryToJSON`); its lines only when asked for.
fn run_json(row: &OpsRun, with_targets: bool) -> Result<RunJson, DecodeError> {
    // The counts and the run's notes share the column (`StoredSummary`).
    let (summary, notes) = match row.summary_json.as_deref() {
        Some(text) if !text.is_empty() => {
            let stored: StoredSummary = serde_json::from_str(text).map_err(DecodeError::Summary)?;
            (Some(stored.summary), stored.notes)
        }
        _ => (None, Vec::new()),
    };
    let targets = match row.detail_json.as_deref() {
        Some(text) if with_targets && !text.is_empty() => {
            let targets: Option<Vec<TargetResult>> =
                serde_json::from_str(text).map_err(DecodeError::Targets)?;
            backfill_target_identity(targets.unwrap_or_default(), &row.job_type)
        }
        _ => Vec::new(),
    };
    Ok(RunJson {
        run_id: row.run_id.clone(),
        job_name: row.job_name.clone(),
        job_type: row.job_type.clone(),
        trigger: row.trigger.clone(),
        actor: row.actor.clone(),
        status: row.status.clone(),
        dry_run: row.dry_run,
        started_at: stamp::rfc3339(row.started_at),
        ended_at: row.ended_at.map(stamp::rfc3339),
        summary,
        targets,
        notes,
        prune_policy: None,
        resumed_from: row.resumed_from.clone(),
    })
}

/// Gives a stored line the generic identity it was written without (`backfillTargetIdentity`):
/// a prune job's lines have always carried a node in the legacy pair, every other job's a Swarm
/// service. The run-level skip line has neither and stays as it is.
fn backfill_target_identity(mut targets: Vec<TargetResult>, job_type: &str) -> Vec<TargetResult> {
    for target in &mut targets {
        if !target.target_type.is_empty() || target.service_id.is_empty() {
            continue;
        }
        let target_type = if job_type == JobType::Prune.as_str() {
            "node"
        } else {
            "service"
        };
        target_type.clone_into(&mut target.target_type);
        target.target_id.clone_from(&target.service_id);
        target.target_name.clone_from(&target.service);
    }
    targets
}
