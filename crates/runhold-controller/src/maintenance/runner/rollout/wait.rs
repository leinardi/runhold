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
//! The runner's side of the rollout wait (maintenance.md §10.3): a tracked refresh holds its run's
//! slot while the runner reads the service row, and the verdict is recorded on the workset so a
//! resumed run never waits on it again.

use std::time::Duration;

use tokio::time::Instant;

use super::{Dispatched, ImageId, Step, Tracked, Verdict, rollout_line, rollout_step};
use crate::audit::TargetType;
use crate::db::repo::ops_workset::{self, Target};
use crate::db::repo::services::{Service, get_service_by_id};
use crate::maintenance::dispatched::{OUTCOME_UNKNOWN_DETAIL, ambiguous_line};
use crate::maintenance::model::{Landing, TargetRef, landing};
use crate::maintenance::refresh;
use crate::maintenance::report::{Cut, RESULT_FAILED, RESULT_UPDATED, TargetResult};
use crate::maintenance::runner::resume::Plan;
use crate::maintenance::runner::{ActiveRun, Runner};

/// How often a waited rollout's service row is read. The inventory's refresh is what moves the
/// row, so a shorter pause only reads the same row again.
pub(in crate::maintenance::runner) const ROLLOUT_POLL: Duration = Duration::from_secs(2);

/// How long a query after the wait, the settlement's reread or the verdict's write, may hold the
/// slot. One that runs longer finishes on its own task; a verdict it leaves unrecorded keeps the
/// row waiting, for a resumed run to judge again.
const QUERY_WAIT: Duration = Duration::from_secs(5);

/// What a wait the run's stop ended adds to the dispatch's line.
const WAIT_CUT: &str = "rollout not confirmed (run stopped)";

/// The workset's target type of a Swarm service.
const SERVICE: &str = "service";

/// The detail of a resumed wait on a refresh the agent answered it wrote.
const APPLIED_DETAIL: &str = "refreshed to new digest";

/// How a wait ended.
#[derive(Debug)]
pub(in crate::maintenance::runner) enum Waited {
    /// The rollout reached a verdict.
    Over(Verdict),
    /// The run was stopped or the shutdown cut it first; the workset row stays waiting.
    Cut,
}

/// The rollout a refresh left to wait on: `None` when nothing was written, or what was written
/// does not roll out. `remote` is the digest the refresh asked for, and `line` the dispatch's line.
fn tracked_of(
    applied: &refresh::Applied,
    service: &Service,
    remote: &str,
    line: &TargetResult,
) -> Option<Tracked> {
    let answer = match &applied.error {
        Some(error) => Err(&error.source),
        None => Ok(&applied.result.result),
    };
    // The images the dispatch armed the workset with, for an answer that names none.
    let armed_old = || service.spec_ref().to_owned();
    let armed_new = || {
        format!(
            "{}@{remote}",
            runhold_protocol::image::base_ref_of(service.spec_ref())
        )
    };
    let (floor, old, new) = match landing(answer) {
        Landing::No => return None,
        Landing::Yes(written) if !written.rolls_out => return None,
        Landing::Yes(written) => (
            written
                .at_version
                .and_then(|version| i64::try_from(version).ok()),
            Some(written.old_image)
                .filter(|image| !image.is_empty())
                .unwrap_or_else(armed_old),
            Some(written.new_image)
                .filter(|image| !image.is_empty())
                .unwrap_or_else(armed_new),
        ),
        Landing::Maybe => (None, armed_old(), armed_new()),
    };
    let dispatch = if applied.error.is_none() && line.result == RESULT_UPDATED {
        Dispatched::Applied
    } else {
        Dispatched::Ambiguous {
            result: line.result.clone(),
            detail: line.detail.clone(),
        }
    };
    Some(Tracked {
        floor,
        old: ImageId::of(&old),
        new: ImageId::of(&new),
        foreign: false,
        dispatch,
    })
}

/// The rollout a resumed run finds on `target`'s workset row, as its root recorded it.
fn tracked_row(target: &Target) -> Tracked {
    let old = target
        .rollout_old_image
        .clone()
        .unwrap_or_else(|| target.planned_ref.clone());
    let new = target.rollout_new_image.clone().unwrap_or_else(|| {
        format!(
            "{}@{}",
            runhold_protocol::image::base_ref_of(&target.planned_ref),
            target.planned_new_digest.as_deref().unwrap_or_default()
        )
    });
    let dispatch = match (
        target.rollout_state.as_str(),
        &target.rollout_dispatch_result,
    ) {
        (ops_workset::ROLLOUT_WAITING, None) => Dispatched::Applied,
        (ops_workset::ROLLOUT_WAITING, Some(result)) => Dispatched::Ambiguous {
            result: result.clone(),
            detail: target.rollout_dispatch_detail.clone().unwrap_or_default(),
        },
        // Armed and never settled: nothing says whether it was written, as for an orphan.
        _ => {
            let (result, detail) =
                ambiguous_line((RESULT_FAILED, OUTCOME_UNKNOWN_DETAIL.to_owned()));
            Dispatched::Ambiguous { result, detail }
        }
    };
    Tracked {
        floor: target.rollout_floor,
        old: ImageId::of(&old),
        new: ImageId::of(&new),
        foreign: target.rollout_foreign,
        dispatch,
    }
}

/// The line of `target`, before its rollout's verdict.
fn resumed_line(target: &Target, dispatch: &Dispatched) -> TargetResult {
    let reference = TargetRef {
        target_type: TargetType::Service,
        id: target.target_id.clone(),
        name: target.target_name.clone(),
    };
    let mut line = TargetResult::new(&reference, &target.planned_ref);
    target.planned_old_digest.clone_into(&mut line.old_digest);
    line.new_digest = target.planned_new_digest.clone().unwrap_or_default();
    match dispatch {
        Dispatched::Applied => {
            RESULT_UPDATED.clone_into(&mut line.result);
            APPLIED_DETAIL.clone_into(&mut line.detail);
        }
        Dispatched::Ambiguous { result, detail } => {
            result.clone_into(&mut line.result);
            detail.clone_into(&mut line.detail);
        }
    }
    line
}

/// Gives `line` the verdict `(result, detail)`: a digest stays only on a refresh that rolled out.
fn conclude(line: &mut TargetResult, (result, detail): (String, String)) {
    if result != RESULT_UPDATED {
        line.new_digest.clear();
    }
    line.result = result;
    line.detail = detail;
    line.cut = None;
}

/// Marks `line` as a wait the run's stop ended: its dispatch's reading stands.
fn cut_wait(line: &mut TargetResult) {
    line.detail = if line.detail.is_empty() {
        WAIT_CUT.to_owned()
    } else {
        format!("{}; {WAIT_CUT}", line.detail)
    };
    line.cut = Some(Cut::WaitCut);
}

/// What a resumed run `run` finds of its root's rollouts in `plan`: the lines of those an earlier
/// attempt of this run already ended, and the ones still to wait on, in the workset's order. A
/// pending target is never among them: it is not sent yet, so it has no rollout.
pub(in crate::maintenance::runner) fn resume_work(
    run: &ActiveRun<'_>,
    plan: &Plan,
) -> (Vec<TargetResult>, Vec<Target>) {
    let mut targets: Vec<&Target> = plan.values().collect();
    targets.sort_by_key(|target| target.ordinal);
    let mut lines = Vec::new();
    let mut outstanding = Vec::new();
    for target in targets {
        match target.rollout_state.as_str() {
            ops_workset::ROLLOUT_DONE if target.rollout_run_id.as_deref() == Some(run.run_id) => {
                let mut line = resumed_line(target, &tracked_row(target).dispatch);
                conclude(
                    &mut line,
                    (
                        target.rollout_result.clone().unwrap_or_default(),
                        target.rollout_detail.clone().unwrap_or_default(),
                    ),
                );
                lines.push(line);
            }
            ops_workset::ROLLOUT_ARMED | ops_workset::ROLLOUT_WAITING
                if target.state != ops_workset::STATE_PENDING =>
            {
                outstanding.push(target.clone());
            }
            _ => {}
        }
    }
    (lines, outstanding)
}

impl Runner {
    /// Waits on the rollout `applied` left, if any, and gives `line` its verdict: the run's slot
    /// stays held until the rollout ends, the run stops or the job's `rollout_timeout` passes.
    pub(in crate::maintenance::runner) async fn follow_rollout(
        &self,
        run: &ActiveRun<'_>,
        service: &Service,
        remote: &str,
        applied: &refresh::Applied,
        line: &mut TargetResult,
    ) {
        // A dispatch the shutdown ended is left to the resumed run, which waits on its row.
        if line.cut.is_some() {
            return;
        }
        let Some(tracked) = tracked_of(applied, service, remote, line) else {
            return;
        };
        let dispatch = tracked.dispatch.clone();
        match self
            .wait_for_rollout(run, &service.service_id, tracked)
            .await
        {
            Waited::Over(verdict) => {
                let (verdict, _) = self
                    .record_verdict(run, &service.service_id, &dispatch, &verdict, None)
                    .await;
                conclude(line, verdict);
            }
            Waited::Cut => cut_wait(line),
        }
    }

    /// One root's unfinished rollout, waited on by the resumed run `run`: its line.
    pub(in crate::maintenance::runner) async fn resume_rollout(
        &self,
        run: &ActiveRun<'_>,
        target: &Target,
    ) -> TargetResult {
        let tracked = tracked_row(target);
        let dispatch = tracked.dispatch.clone();
        let mut line = resumed_line(target, &dispatch);
        match Box::pin(self.wait_for_rollout(run, &target.target_id, tracked)).await {
            Waited::Over(verdict) => {
                let verdict = self
                    .record_resumed_verdict(run, target, dispatch, &verdict)
                    .await;
                conclude(&mut line, verdict);
            }
            Waited::Cut => cut_wait(&mut line),
        }
        line
    }

    /// The line `verdict` gives a resumed rollout, composed from the row as it stands when the
    /// rollout ends and stored only over that same state: a settlement of an armed row (the
    /// reconciliation's retry, or a sweep) can move it during the wait, and what it settled then
    /// decides the line in place of the unknown outcome the wait began with. A row that cannot be
    /// read keeps `dispatch`.
    async fn record_resumed_verdict(
        &self,
        run: &ActiveRun<'_>,
        target: &Target,
        mut dispatch: Dispatched,
        verdict: &Verdict,
    ) -> (String, String) {
        let mut expect = target.rollout_state.clone();
        // A settlement moves an armed row once, so a second reading is the last that can differ.
        for _ in 0..2 {
            let reread = {
                let db = self.inner.db.clone();
                let (run_id, service_id) = (run.run_id.to_owned(), target.target_id.clone());
                self.bounded(run, async move {
                    ops_workset::get_target(&db, &run_id, SERVICE, &service_id).await
                })
                .await
            };
            match reread {
                Ok(Some(row))
                    if matches!(
                        row.rollout_state.as_str(),
                        ops_workset::ROLLOUT_ARMED | ops_workset::ROLLOUT_WAITING
                    ) =>
                {
                    dispatch = tracked_row(&row).dispatch;
                    expect = row.rollout_state;
                }
                Ok(_) => {}
                Err(error) => {
                    tracing::warn!(run_id = run.run_id, service_id = target.target_id, err = %error, "reread a rollout's settlement");
                }
            }
            let (line, recorded) = self
                .record_verdict(run, &target.target_id, &dispatch, verdict, Some(&expect))
                .await;
            // Nothing matched: a settlement moved the row since it was read; read it again.
            if !matches!(recorded, Ok(0)) {
                return line;
            }
        }
        rollout_line(&dispatch, verdict)
    }

    /// Reads `service_id`'s row until [`rollout_step`] says the rollout is over, the timeout
    /// passes, or the run's stop or the shutdown's cutoff ends the wait. The deadline bounds the
    /// reads too: a read that hangs still ends at it.
    pub(in crate::maintenance::runner) async fn wait_for_rollout(
        &self,
        run: &ActiveRun<'_>,
        service_id: &str,
        tracked: Tracked,
    ) -> Waited {
        let timeout = run.job.rollout_timeout;
        // A timeout too large for the clock never fires: the rollout's end or the run's stop
        // ends the wait instead.
        let deadline = Instant::now().checked_add(timeout);
        let expiry = async {
            match deadline {
                Some(deadline) => tokio::time::sleep_until(deadline).await,
                None => std::future::pending().await,
            }
        };
        // The last update state read, for the timeout's line.
        let last_state = std::sync::Mutex::new(None);
        let observe = self.observe_rollout(run, service_id, tracked, &last_state);
        tokio::select! {
            verdict = observe => Waited::Over(verdict),
            () = expiry => Waited::Over(Verdict::TimedOut {
                after: timeout,
                state: last_state.lock().ok().and_then(|mut state| state.take()),
            }),
            () = run.options.cancel.cancelled() => Waited::Cut,
            () = self.cut() => Waited::Cut,
        }
    }

    /// Reads `service_id`'s row every poll until its rollout is over, keeping the last update
    /// state read in `last_state`.
    async fn observe_rollout(
        &self,
        run: &ActiveRun<'_>,
        service_id: &str,
        mut tracked: Tracked,
        last_state: &std::sync::Mutex<Option<String>>,
    ) -> Verdict {
        loop {
            // Spawned: the deadline or the stop may end the wait during a read, and a query dropped
            // mid-flight takes the pool's connection with it. The read finishes on its own.
            let read = {
                let db = self.inner.db.clone();
                let service_id = service_id.to_owned();
                tokio::spawn(async move { get_service_by_id(&db, &service_id).await })
            };
            let read = match read.await {
                Ok(read) => read.map_err(|error| error.to_string()),
                Err(error) => Err(error.to_string()),
            };
            match read {
                Ok(row) => {
                    if let Ok(mut state) = last_state.lock() {
                        *state = row.as_ref().and_then(|row| row.update_state.clone());
                    }
                    match rollout_step(&tracked, row.as_ref()) {
                        Step::Done(verdict) => return verdict,
                        Step::Foreign => {
                            tracked.foreign = true;
                            self.record_foreign(run, service_id).await;
                        }
                        Step::Wait(why) => {
                            tracing::debug!(
                                run_id = run.run_id,
                                service_id,
                                why,
                                "waiting on a rollout"
                            );
                        }
                    }
                }
                // The next read may succeed, and the deadline bounds the wait either way.
                Err(error) => {
                    tracing::warn!(run_id = run.run_id, service_id, err = %error, "read a rolling-out service");
                }
            }
            tokio::time::sleep(self.inner.rollout_poll).await;
        }
    }

    /// Records that another update ran during `service_id`'s rollout, so a resumed wait does not
    /// attribute its end to the refresh either.
    async fn record_foreign(&self, run: &ActiveRun<'_>, service_id: &str) {
        // Spawned, as the read is: the wait may end during the write.
        let write = {
            let db = self.inner.db.clone();
            let (run_id, service_id) = (run.run_id.to_owned(), service_id.to_owned());
            tokio::spawn(async move {
                ops_workset::set_rollout_foreign(&db, &run_id, SERVICE, &service_id).await
            })
        };
        let recorded = match write.await {
            Ok(recorded) => recorded.map_err(|error| error.to_string()),
            Err(error) => Err(error.to_string()),
        };
        if let Err(error) = recorded {
            tracing::warn!(run_id = run.run_id, service_id, err = %error, "record a foreign update");
        }
    }

    /// The line `verdict` gives the refresh, recorded on the workset so its slot is not waited on
    /// again, with how many rows the write moved. The detail carries the update state Docker
    /// reported, so it is redacted before it is stored or reported. With `expect`, only a row
    /// still in that state is written.
    async fn record_verdict(
        &self,
        run: &ActiveRun<'_>,
        service_id: &str,
        dispatch: &Dispatched,
        verdict: &Verdict,
        expect: Option<&str>,
    ) -> ((String, String), Result<u64, String>) {
        let (result, detail) = rollout_line(dispatch, verdict);
        let detail = runhold_protocol::redact::credentials(&detail);
        // A verdict left unrecorded keeps the row waiting, for a resumed run to judge again.
        let recorded = {
            let db = self.inner.db.clone();
            let (run_id, service_id) = (run.run_id.to_owned(), service_id.to_owned());
            let (result, detail) = (result.clone(), detail.clone());
            let expect = expect.map(str::to_owned);
            self.bounded(run, async move {
                ops_workset::set_rollout_done(
                    &db,
                    &run_id,
                    SERVICE,
                    &service_id,
                    expect.as_deref(),
                    &result,
                    &detail,
                )
                .await
            })
            .await
        };
        if let Err(error) = &recorded {
            tracing::warn!(run_id = run.run_id, service_id, err = %error, "record a rollout's verdict");
        }
        ((result, detail), recorded)
    }

    /// `query`'s answer, run on its own task so one already under way finishes on its
    /// connection, and awaited at most [`QUERY_WAIT`], and only until the run's stop or the
    /// shutdown's cutoff: a busy pool does not hold the slot past the rollout's end.
    pub(in crate::maintenance::runner) async fn bounded<T: Send + 'static>(
        &self,
        run: &ActiveRun<'_>,
        query: impl Future<Output = Result<T, sqlx::Error>> + Send + 'static,
    ) -> Result<T, String> {
        let task = tokio::spawn(query);
        tokio::select! {
            answered = task => match answered {
                Ok(answer) => answer.map_err(|error| error.to_string()),
                Err(error) => Err(error.to_string()),
            },
            () = run.options.cancel.cancelled() => Err("the run stopped first".to_owned()),
            () = self.cut() => Err("the shutdown's cutoff came first".to_owned()),
            () = tokio::time::sleep(QUERY_WAIT) => {
                Err(format!("the database did not answer within {QUERY_WAIT:?}"))
            }
        }
    }
}
