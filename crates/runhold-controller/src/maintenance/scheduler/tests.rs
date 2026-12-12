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

//! The scheduler on a paused runtime: the injected `TokioClock` moves with tokio's time, so a
//! cron fire time is reached by sleeping to it. Go trusts robfig/cron for the firing and asserts
//! only `runJob` and `Stop`; the firing tests here are adapted from awtrix-controller's
//! scheduler, whose loop this one is.

use std::sync::atomic::{AtomicUsize, Ordering};

use clock::TokioClock;
use jiff::Timestamp;
use tokio::sync::Semaphore;

use super::*;
use crate::auth::tests::capture_logs;
use crate::config::Maintenance;
use crate::maintenance::jobs::jobs_from_config;
use crate::maintenance::model::{JOB_NAME_DIGEST_REFRESH, JOB_NAME_IMAGE_SCAN, JobType};
use crate::maintenance::report::RunSummary;
use runhold_protocol::go_json::GoTime;

/// What the fake answers.
#[derive(Clone, Copy)]
enum Answer {
    Ok,
    Locked,
    Unknown,
}

/// A runner that records its calls (`fakeRunner`), each held until the gate lets it through.
struct FakeRunner {
    calls: Mutex<Vec<(String, RunOptions)>>,
    answer: Answer,
    gate: Option<Arc<Semaphore>>,
    finished: AtomicUsize,
}

impl FakeRunner {
    fn new(answer: Answer) -> Arc<Self> {
        Arc::new(Self {
            calls: Mutex::new(Vec::new()),
            answer,
            gate: None,
            finished: AtomicUsize::new(0),
        })
    }

    fn gated(gate: &Arc<Semaphore>) -> Arc<Self> {
        Arc::new(Self {
            calls: Mutex::new(Vec::new()),
            answer: Answer::Ok,
            gate: Some(Arc::clone(gate)),
            finished: AtomicUsize::new(0),
        })
    }

    fn calls(&self) -> Vec<(String, RunOptions)> {
        self.calls.lock().expect("lock poisoned").clone()
    }

    fn jobs_run(&self) -> Vec<String> {
        self.calls().into_iter().map(|(job, _)| job).collect()
    }
}

fn report(job_name: &str) -> RunReport {
    RunReport {
        run_id: "run-1".to_owned(),
        job_name: job_name.to_owned(),
        job_type: JobType::DigestRefresh,
        trigger: Trigger::Schedule,
        actor: ACTOR_SCHEDULER.to_owned(),
        status: "completed",
        dry_run: false,
        started: GoTime::utc(Timestamp::UNIX_EPOCH),
        ended: GoTime::utc(Timestamp::UNIX_EPOCH),
        summary: RunSummary::default(),
        targets: Vec::new(),
        notes: Vec::new(),
        skip_reason: String::new(),
        prune_policy: None,
        notify: crate::maintenance::jobs::NotifyPolicy::default(),
    }
}

impl JobRunner for FakeRunner {
    fn run<'call>(
        &'call self,
        job_name: &'call str,
        options: RunOptions,
    ) -> BoxFuture<'call, Result<RunReport, RunError>> {
        Box::pin(async move {
            self.calls
                .lock()
                .expect("lock poisoned")
                .push((job_name.to_owned(), options));
            if let Some(gate) = &self.gate {
                let _permit = gate.acquire().await.expect("the gate stays open");
            }
            self.finished.fetch_add(1, Ordering::SeqCst);
            match self.answer {
                Answer::Ok => Ok(report(job_name)),
                Answer::Locked => Err(RunError::Locked(Box::new(report(job_name)))),
                Answer::Unknown => Err(RunError::UnknownJob(job_name.to_owned())),
            }
        })
    }
}

/// 03:59:30 UTC: the next minute boundary is 30 s away.
fn base() -> Timestamp {
    "2026-11-18T03:59:30Z".parse().expect("a timestamp")
}

fn scheduler(zone: TimeZone, runner: &Arc<FakeRunner>) -> Scheduler {
    Scheduler::new(
        zone,
        Arc::clone(runner) as Arc<dyn JobRunner>,
        Arc::new(TokioClock::new(base())),
    )
}

/// The default jobs, the named ones enabled on `schedule`.
fn jobs(enabled: &[&str], schedule: &str) -> Vec<JobDefinition> {
    let mut jobs = jobs_from_config(&Maintenance::default()).expect("the default jobs");
    for job in &mut jobs {
        job.enabled = enabled.contains(&job.name);
        schedule.clone_into(&mut job.schedule);
    }
    jobs
}

/// Lets every task the scheduler spawned reach its next await.
async fn settle() {
    for _ in 0..10 {
        tokio::task::yield_now().await;
    }
}

fn far() -> Instant {
    Instant::now() + Duration::from_secs(3600)
}

/// Go: `TestScheduler_Register_SkipsDisabledJobsAndReportsNextRun`: the enabled job's next run
/// is its next fire time in the maintenance zone, a disabled or unknown job has none, and Go's
/// zero time stands before the scheduler starts.
#[tokio::test(start_paused = true)]
async fn register_skips_disabled_jobs_and_reports_the_next_run() {
    let zone = TimeZone::get("America/New_York").expect("the zone");
    let runner = FakeRunner::new(Answer::Ok);
    let scheduler = Arc::new(scheduler(zone, &runner));
    let mut jobs = jobs(&[JOB_NAME_DIGEST_REFRESH], "0 4 * * *");
    for job in &mut jobs {
        if job.name == JOB_NAME_IMAGE_SCAN {
            "30 8 * * *".clone_into(&mut job.schedule);
        }
    }
    scheduler.register(&jobs).expect("register");
    assert_eq!(
        scheduler.next_run(JOB_NAME_DIGEST_REFRESH),
        Some(None),
        "not started yet"
    );
    scheduler.start();
    settle().await;
    let next = scheduler
        .next_run(JOB_NAME_DIGEST_REFRESH)
        .expect("an entry for the enabled job")
        .expect("a next fire time");
    assert_eq!(next.time_zone().iana_name(), Some("America/New_York"));
    assert_eq!(
        next.timestamp(),
        "2026-11-18T09:00:00Z".parse::<Timestamp>().expect("09:00Z")
    );
    assert_eq!(
        scheduler.next_run(JOB_NAME_IMAGE_SCAN),
        None,
        "a disabled job has no entry"
    );
    assert_eq!(scheduler.next_run("unknown-job"), None);
    scheduler.stop(far()).await.expect("stop");
}

/// Go: `TestScheduler_Register_RecordsJitterEvenForDisabledJobs`
#[tokio::test]
async fn register_records_the_jitter_of_a_disabled_job() {
    let runner = FakeRunner::new(Answer::Ok);
    let scheduler = scheduler(TimeZone::UTC, &runner);
    let mut jobs = jobs(&[], "30 4 * * 0");
    jobs[0].jitter = Duration::from_secs(300);
    let name = jobs[0].name;
    scheduler.register(&jobs).expect("register");
    let jitters = scheduler.jitters.lock().expect("lock poisoned");
    assert_eq!(jitters.get(name), Some(&Duration::from_secs(300)));
}

/// Go: `TestScheduler_Register_InvalidScheduleReturnsError`
#[tokio::test]
async fn register_refuses_a_schedule_that_does_not_parse() {
    let runner = FakeRunner::new(Answer::Ok);
    let scheduler = scheduler(TimeZone::UTC, &runner);
    let error = scheduler
        .register(&jobs(&[JOB_NAME_DIGEST_REFRESH], "not a cron expression"))
        .expect_err("an invalid schedule");
    assert!(
        error.to_string().starts_with(
            r#"register job "digest-refresh" with schedule "not a cron expression": "#
        ),
        "{error}"
    );
}

/// Go: `TestScheduler_RunJob_UsesScheduleTriggerAndIdentity`: a scheduled run is the
/// scheduler's, persisted, with the schedule trigger. Go also attaches an admin identity to the
/// context; the Rust runner takes the actor in its options and has no context to carry one.
#[tokio::test]
async fn a_scheduled_run_is_the_scheduler_s() {
    let runner = FakeRunner::new(Answer::Ok);
    let scheduler = scheduler(TimeZone::UTC, &runner);
    scheduler.run_job(JOB_NAME_DIGEST_REFRESH).await;
    let calls = runner.calls();
    assert_eq!(calls.len(), 1);
    let (job, options) = &calls[0];
    assert_eq!(job, JOB_NAME_DIGEST_REFRESH);
    assert_eq!(options.trigger, Trigger::Schedule);
    assert_eq!(options.actor, ACTOR_SCHEDULER);
    assert!(options.persist);
    assert!(!options.dry_run && !options.override_protect);
}

/// Go: `TestScheduler_RunJob_WaitsOutJitterBeforeRunning`
#[tokio::test(start_paused = true)]
async fn a_run_waits_out_its_jitter() {
    let runner = FakeRunner::new(Answer::Ok);
    let scheduler = scheduler(TimeZone::UTC, &runner).with_jitter(Arc::new(|max| max));
    let delay = Duration::from_millis(30);
    scheduler
        .jitters
        .lock()
        .expect("lock poisoned")
        .insert("weekly-prune".to_owned(), delay);
    let before = Instant::now();
    scheduler.run_job("weekly-prune").await;
    assert!(before.elapsed() >= delay, "elapsed {:?}", before.elapsed());
    assert_eq!(runner.jobs_run(), ["weekly-prune"]);
}

/// Go: `TestScheduler_RunJob_ZeroJitterDispatchesImmediately`
#[tokio::test(start_paused = true)]
async fn a_run_without_jitter_starts_at_once() {
    let runner = FakeRunner::new(Answer::Ok);
    let scheduler = scheduler(TimeZone::UTC, &runner).with_jitter(Arc::new(|_| {
        panic!("no jitter is drawn without a configured one")
    }));
    let before = Instant::now();
    scheduler.run_job(JOB_NAME_DIGEST_REFRESH).await;
    assert_eq!(before.elapsed(), Duration::ZERO);
    assert_eq!(runner.jobs_run(), [JOB_NAME_DIGEST_REFRESH]);
}

/// Go: `TestScheduler_RunJob_JitterAbortedByContextCancellation`: a stopping scheduler abandons
/// a jitter wait and never starts its run.
#[tokio::test(start_paused = true)]
async fn a_stop_abandons_a_jitter_wait() {
    let runner = FakeRunner::new(Answer::Ok);
    let scheduler = scheduler(TimeZone::UTC, &runner).with_jitter(Arc::new(|max| max));
    scheduler
        .jitters
        .lock()
        .expect("lock poisoned")
        .insert("weekly-prune".to_owned(), Duration::from_secs(3600));
    scheduler.cancel.cancel();
    let before = Instant::now();
    scheduler.run_job("weekly-prune").await;
    assert_eq!(before.elapsed(), Duration::ZERO, "returned without waiting");
    assert!(runner.calls().is_empty());
}

/// Go: `TestScheduler_RunJob_JobLockedDoesNotPanic`: a lock conflict, which the runner already
/// recorded, is not logged; any other failure is.
#[tokio::test]
async fn only_an_unexpected_failure_is_logged() {
    let (logs, _guard) = capture_logs();
    let locked = FakeRunner::new(Answer::Locked);
    scheduler(TimeZone::UTC, &locked)
        .run_job(JOB_NAME_DIGEST_REFRESH)
        .await;
    assert_eq!(locked.calls().len(), 1);
    assert!(
        !logs.text().contains("scheduled job run failed"),
        "{}",
        logs.text()
    );
    let unknown = FakeRunner::new(Answer::Unknown);
    scheduler(TimeZone::UTC, &unknown).run_job("gone").await;
    let text = logs.text();
    assert!(text.contains("scheduled job run failed"), "{text}");
    assert!(text.contains("gone"), "{text}");
}

/// Go: `TestScheduler_Stop_WaitsForInFlightRun`
#[tokio::test(start_paused = true)]
async fn stop_waits_for_the_run_in_flight() {
    let gate = Arc::new(Semaphore::new(0));
    let runner = FakeRunner::gated(&gate);
    let scheduler = Arc::new(scheduler(TimeZone::UTC, &runner));
    scheduler
        .register(&jobs(&[JOB_NAME_DIGEST_REFRESH], "* * * * *"))
        .expect("register");
    scheduler.start();
    tokio::time::sleep(Duration::from_secs(31)).await;
    assert_eq!(runner.calls().len(), 1, "the 04:00 tick started a run");
    let stopping = tokio::spawn({
        let scheduler = Arc::clone(&scheduler);
        async move { scheduler.stop(far()).await }
    });
    tokio::time::sleep(Duration::from_millis(50)).await;
    assert!(
        !stopping.is_finished(),
        "stop returned before the run finished"
    );
    gate.add_permits(1);
    assert_eq!(stopping.await.expect("the stop task"), Ok(()));
    assert_eq!(runner.finished.load(Ordering::SeqCst), 1);
}

/// Go: `TestScheduler_Stop_ReturnsErrorOnDeadlineExceeded`
#[tokio::test(start_paused = true)]
async fn stop_fails_at_its_deadline() {
    let gate = Arc::new(Semaphore::new(0));
    let runner = FakeRunner::gated(&gate);
    let scheduler = Arc::new(scheduler(TimeZone::UTC, &runner));
    scheduler
        .register(&jobs(&[JOB_NAME_DIGEST_REFRESH], "* * * * *"))
        .expect("register");
    scheduler.start();
    tokio::time::sleep(Duration::from_secs(31)).await;
    assert_eq!(runner.calls().len(), 1);
    let error = scheduler
        .stop(Instant::now() + Duration::from_millis(30))
        .await
        .expect_err("the run outlives the deadline");
    assert_eq!(
        error.to_string(),
        "stop scheduler: context deadline exceeded"
    );
    gate.add_permits(1);
}

/// Adapted from awtrix's `job_recurs_at_each_fire_time`: an entry fires at each fire time and
/// its next run moves on.
#[tokio::test(start_paused = true)]
async fn an_entry_fires_at_each_fire_time() {
    let runner = FakeRunner::new(Answer::Ok);
    let scheduler = Arc::new(scheduler(TimeZone::UTC, &runner));
    scheduler
        .register(&jobs(&[JOB_NAME_DIGEST_REFRESH], "* * * * *"))
        .expect("register");
    scheduler.start();
    tokio::time::sleep(Duration::from_secs(29)).await;
    assert!(runner.calls().is_empty(), "nothing before 04:00");
    tokio::time::sleep(Duration::from_secs(2)).await;
    assert_eq!(runner.calls().len(), 1);
    let next = scheduler
        .next_run(JOB_NAME_DIGEST_REFRESH)
        .flatten()
        .expect("a next fire time");
    assert_eq!(
        next.timestamp(),
        "2026-11-18T04:01:00Z".parse::<Timestamp>().expect("04:01Z")
    );
    tokio::time::sleep(Duration::from_secs(120)).await;
    assert_eq!(runner.calls().len(), 3, "04:01 and 04:02");
    scheduler.stop(far()).await.expect("stop");
}

/// Adapted from awtrix's `two_concurrent_jobs_both_fire`.
#[tokio::test(start_paused = true)]
async fn two_entries_both_fire() {
    let runner = FakeRunner::new(Answer::Ok);
    let scheduler = Arc::new(scheduler(TimeZone::UTC, &runner));
    let both = [JOB_NAME_DIGEST_REFRESH, JOB_NAME_IMAGE_SCAN];
    scheduler
        .register(&jobs(&both, "* * * * *"))
        .expect("register");
    scheduler.start();
    tokio::time::sleep(Duration::from_secs(31)).await;
    let mut run = runner.jobs_run();
    run.sort_unstable();
    assert_eq!(run, [JOB_NAME_DIGEST_REFRESH, JOB_NAME_IMAGE_SCAN]);
    scheduler.stop(far()).await.expect("stop");
}

/// robfig/cron runs a tick while the previous run of the same entry still goes (no
/// `SkipIfStillRunning`): overlap is the locks' to arbitrate.
#[tokio::test(start_paused = true)]
async fn a_tick_is_not_skipped_while_a_run_goes_on() {
    let gate = Arc::new(Semaphore::new(0));
    let runner = FakeRunner::gated(&gate);
    let scheduler = Arc::new(scheduler(TimeZone::UTC, &runner));
    scheduler
        .register(&jobs(&[JOB_NAME_DIGEST_REFRESH], "* * * * *"))
        .expect("register");
    scheduler.start();
    tokio::time::sleep(Duration::from_secs(91)).await;
    assert_eq!(
        runner.calls().len(),
        2,
        "04:00 and 04:01, the first still held"
    );
    assert_eq!(runner.finished.load(Ordering::SeqCst), 0);
    gate.add_permits(2);
    scheduler.stop(far()).await.expect("stop");
    assert_eq!(runner.finished.load(Ordering::SeqCst), 2);
}

/// Adapted from awtrix's `stop_before_fire`: a stopped scheduler fires nothing more.
#[tokio::test(start_paused = true)]
async fn a_stopped_scheduler_fires_nothing() {
    let runner = FakeRunner::new(Answer::Ok);
    let scheduler = Arc::new(scheduler(TimeZone::UTC, &runner));
    scheduler
        .register(&jobs(&[JOB_NAME_DIGEST_REFRESH], "* * * * *"))
        .expect("register");
    scheduler.start();
    settle().await;
    scheduler.stop(far()).await.expect("stop");
    tokio::time::sleep(Duration::from_secs(300)).await;
    assert!(runner.calls().is_empty());
}
