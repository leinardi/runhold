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

//! A digest refresh's workset (maintenance.md §10.14): the Swarm services the run resolved,
//! recorded in its order before anything is dispatched, and the line of each one it decided
//! without a dispatch. The dispatcher moves the rest with the lease and the settlement, so a run
//! cut short leaves exactly what is still to do.

use super::self_refresh::{Baseline, self_targets_order};
use super::{ActiveRun, Runner};
use crate::db::repo::ops_workset::{self, NewTarget};
use crate::db::repo::services::Service;
use crate::maintenance::model::JobType;
use crate::maintenance::report::{RESULT_NOT_STARTED, RESULT_UNRESOLVED, TargetResult};
use crate::maintenance::self_targets::SelfTargets;

/// The target type the workset and the dispatcher's intents name a Swarm service by.
const SERVICE: &str = "service";

impl Runner {
    /// Whether `run` keeps a workset: a digest refresh that changes things and keeps its row.
    pub(super) fn tracks_workset(run: &ActiveRun<'_>) -> bool {
        run.job.job_type == JobType::DigestRefresh && !run.dry_run && run.options.persist
    }

    /// Records the run's Swarm services in the order it refreshes them: every other service by
    /// name, then Runhold's own, agents before the controller. A failure is logged: the run goes
    /// on, but cannot be resumed.
    pub(super) async fn record_workset(
        &self,
        run: &ActiveRun<'_>,
        others: &[Service],
        own: &[Service],
        self_targets: &SelfTargets,
    ) {
        if !Self::tracks_workset(run) {
            return;
        }
        let mut ordered: Vec<&Service> = others.iter().collect();
        ordered.sort_by(|first, second| first.name.cmp(&second.name));
        ordered.extend(self_targets_order(own, self_targets));
        let refs: Vec<(String, String)> = ordered
            .iter()
            .map(|service| {
                (
                    runhold_protocol::image::base_ref_of(service.spec_ref()),
                    service.image_digest.clone().unwrap_or_default(),
                )
            })
            .collect();
        let targets: Vec<NewTarget<'_>> = ordered
            .iter()
            .zip(&refs)
            .zip(0_i64..)
            .map(
                |((service, (planned_ref, old_digest)), ordinal)| NewTarget {
                    ordinal,
                    target_type: SERVICE,
                    target_id: &service.service_id,
                    target_name: &service.name,
                    planned_ref,
                    planned_old_digest: old_digest,
                },
            )
            .collect();
        if let Err(error) = ops_workset::insert_workset(&self.inner.db, run.run_id, &targets).await
        {
            tracing::warn!(run_id = run.run_id, err = %error, "record the run's workset");
        }
    }

    /// Records the line of a service the run decided without dispatching it. A line the shutdown
    /// left (never started, or sent and unresolved) keeps the target where its lease left it.
    pub(super) async fn record_line(&self, run: &ActiveRun<'_>, line: &TargetResult) {
        if !Self::tracks_workset(run)
            || line.target_type != SERVICE
            || matches!(line.result.as_str(), RESULT_NOT_STARTED | RESULT_UNRESOLVED)
        {
            return;
        }
        let recorded = ops_workset::mark_skipped(
            &self.inner.db,
            run.run_id,
            SERVICE,
            &line.target_id,
            &line.result,
        )
        .await;
        if let Err(error) = recorded {
            tracing::warn!(run_id = run.run_id, target = line.target_id, err = %error, "record a target's line");
        }
    }

    /// Records an agent service's gate baseline, before its refresh is leased: why it could not,
    /// in which case the refresh must not be sent, since a resumed run could not finish its gate.
    pub(super) async fn record_gate_baseline(
        &self,
        run: &ActiveRun<'_>,
        service_id: &str,
        baseline: &Baseline,
    ) -> Result<(), String> {
        if !Self::tracks_workset(run) {
            return Ok(());
        }
        let baseline = serde_json::to_string(baseline)
            .map_err(|error| format!("encode its gate baseline: {error}"))?;
        ops_workset::set_gate_baseline(&self.inner.db, run.run_id, service_id, &baseline)
            .await
            .map(|_| ())
            .map_err(|error| format!("record its gate baseline: {error}"))
    }

    /// Records how an agent service's gate was judged. A wait the shutdown cut off is no verdict:
    /// the gate stays as it was, for a resumed run to finish from its baseline.
    pub(super) async fn record_gate(
        &self,
        run: &ActiveRun<'_>,
        service_id: &str,
        verdict: &Result<(), String>,
    ) {
        if !Self::tracks_workset(run) {
            return;
        }
        let Some(state) = gate_state_for(verdict) else {
            return;
        };
        if let Err(error) =
            ops_workset::set_gate_state(&self.inner.db, run.run_id, service_id, state).await
        {
            tracing::warn!(run_id = run.run_id, service_id, err = %error, "record a gate's verdict");
        }
    }
}

/// The gate state a verdict records; `None` for a wait the shutdown cut off, which is no verdict.
pub(super) fn gate_state_for(verdict: &Result<(), String>) -> Option<&'static str> {
    match verdict {
        Ok(()) => Some(ops_workset::GATE_PASSED),
        Err(why) if why == super::self_refresh::GATE_CUT => None,
        Err(_) => Some(ops_workset::GATE_FAILED),
    }
}
