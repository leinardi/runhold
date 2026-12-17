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

//! The runner (`runner_test.go`, `bookkeeping_test.go`, `runner_audit_test.go` and
//! `discovery_test.go`), for the runs this build carries out: the image scan and a digest
//! refresh's dry run. A test that dispatches (an applied refresh, a Compose refresh, a prune)
//! arrives with M5 phase 10's engines.

use std::sync::Arc;
use std::sync::atomic::Ordering;

use jiff::Timestamp;
use service_kit::tokio_util::sync::CancellationToken;
use sqlx::SqlitePool;

use super::*;
use crate::auth::tests::capture_logs;
use crate::config::Maintenance;
use crate::db::repo::ops_history;
use crate::db::testing::memory;
use crate::image::check::CheckError;
use crate::image::check::CheckResult;
use crate::image::checkmodel::{
    STATE_CURRENT, STATE_MAJOR_AVAILABLE, STATE_PINNED, STATE_SEMVER_PINNED, STATE_UPDATE_AVAILABLE,
};
use crate::inventory::workload_id;
use crate::maintenance::jobs::jobs_from_config;
use crate::maintenance::model::{JOB_NAME_DIGEST_REFRESH, JOB_NAME_IMAGE_SCAN, JOB_NAME_PRUNE};
use crate::maintenance::refresh::{Checker, Dispatch};
use crate::maintenance::testing::{
    FakeChecker, FakeDispatch, FakeReleases, Seeded, runner_parts, seed_container, seed_node,
    seed_service,
};

mod compose;
mod dispatching;
mod drain;
mod prune;
mod resume;
mod rollout;
mod self_last;
mod skip_audit;

const BARE_ID: &str = "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef";

/// The jobs of `newTestJobs`: the digest refresh on Swarm services, the image scan.
fn test_jobs(configure: impl FnOnce(&mut Maintenance)) -> Vec<JobDefinition> {
    let mut config = Maintenance::default();
    config.digest_refresh.enabled = true;
    config.digest_refresh.schedule = "0 4 * * *".to_owned();
    config.digest_refresh.concurrency = 4;
    config.digest_refresh.targets.swarm_services.enabled = true;
    config.digest_refresh.targets.compose_containers.enabled = false;
    config.image_scan.enabled = true;
    config.image_scan.schedule = "30 8 * * *".to_owned();
    configure(&mut config);
    jobs_from_config(&config).expect("the test jobs")
}

struct Harness {
    db: SqlitePool,
    runner: Runner,
    checker: Arc<FakeChecker>,
    releases: Arc<FakeReleases>,
    locks: LockManager,
}

impl Harness {
    async fn new(checker: FakeChecker) -> Self {
        Self::with(
            memory().await,
            checker,
            FakeReleases::default(),
            test_jobs(|_| {}),
            Vec::new(),
        )
    }

    fn with(
        db: SqlitePool,
        checker: FakeChecker,
        releases: FakeReleases,
        jobs: Vec<JobDefinition>,
        registry_hosts: Vec<String>,
    ) -> Self {
        Self::dispatching(
            db,
            checker,
            FakeDispatch::succeeding(),
            releases,
            jobs,
            registry_hosts,
        )
    }

    fn dispatching(
        db: SqlitePool,
        checker: FakeChecker,
        dispatch: FakeDispatch,
        releases: FakeReleases,
        jobs: Vec<JobDefinition>,
        registry_hosts: Vec<String>,
    ) -> Self {
        let checker = Arc::new(checker);
        let dispatch = Arc::new(dispatch);
        let releases = Arc::new(releases);
        let mut parts = runner_parts(
            &db,
            Arc::clone(&checker) as Arc<dyn Checker>,
            Arc::clone(&dispatch) as Arc<dyn Dispatch>,
            jobs,
        );
        parts.registry_hosts = registry_hosts;
        parts.release_checker = Some(Arc::clone(&releases) as Arc<dyn ReleaseChecker>);
        let locks = parts.locks.clone();
        let runner = Runner::new(parts);
        Self {
            db,
            runner,
            checker,
            releases,
            locks,
        }
    }

    async fn run(&self, job: &str, dry_run: bool, persist: bool) -> Result<RunReport, RunError> {
        self.runner
            .run(
                job,
                RunOptions {
                    trigger: Trigger::Schedule,
                    actor: "scheduler".to_owned(),
                    dry_run,
                    persist,
                    override_protect: false,
                    caller: Caller::from_identity(None, ""),
                    cancel: CancellationToken::new(),
                },
            )
            .await
    }

    /// The job rows of the audit log: action, result and outcome, oldest first.
    async fn job_audit(&self) -> Vec<(String, String, Option<String>, Option<String>)> {
        sqlx::query_as(
            "SELECT action, result, outcome, run_id FROM audit_events WHERE target_type = 'job' \
             ORDER BY id",
        )
        .fetch_all(&self.db)
        .await
        .expect("the job audit rows")
    }
}

fn check(state: &str, remote: &str) -> CheckResult {
    CheckResult {
        update_state: state.to_owned(),
        remote_digest: remote.to_owned(),
        ..CheckResult::default()
    }
}

/// Go: `TestRunner_Run_UnknownJob`
#[tokio::test]
async fn an_unknown_job_is_refused() {
    let harness = Harness::new(FakeChecker::default()).await;
    let error = harness
        .run("does-not-exist", false, false)
        .await
        .expect_err("unknown");
    assert!(matches!(error, RunError::UnknownJob(_)), "{error}");
    assert_eq!(
        error.to_string(),
        "unknown maintenance job: \"does-not-exist\""
    );
}

/// Go: `TestRunner_Run_DigestRefresh_SkipsQuarantinedService`, as a dry run: a quarantined
/// service is passed over with the quarantine named, and its line names no node.
#[tokio::test]
async fn a_quarantined_service_is_passed_over() {
    let harness = Harness::new(FakeChecker::answering([(
        "svc-quarantined",
        check(STATE_UPDATE_AVAILABLE, "sha256:new"),
    )]))
    .await;
    seed_service(&harness.db, "svc-quarantined", Some("agent-1"), None).await;
    sqlx::query(
        "INSERT INTO action_quarantines (target_type, target_id, operation_id, reason, \
         created_at) VALUES ('service', 'svc-quarantined', 'op-1', 'indeterminate_outcome', \
         '2026-11-18T09:00:00Z')",
    )
    .execute(&harness.db)
    .await
    .expect("seed the quarantine");
    let report = harness
        .run(JOB_NAME_DIGEST_REFRESH, true, true)
        .await
        .expect("the run");
    assert_eq!((report.summary.skipped, report.summary.updated), (1, 0));
    assert_eq!(report.targets.len(), 1);
    assert_eq!(
        report.targets[0].detail,
        "skipped: quarantined after an unresolved outcome (indeterminate_outcome); acknowledge it \
         to unblock"
    );
    assert_eq!(report.targets[0].node, "");
    assert_eq!(
        harness.checker.calls(),
        0,
        "a quarantined target is not even checked"
    );
}

/// Go: `TestRunner_Run_DryRun_NeverDispatches`: an eligible service reads would-refresh.
#[tokio::test]
async fn a_dry_run_previews_the_refresh() {
    let harness = Harness::new(FakeChecker::answering([(
        "svc-eligible",
        check(STATE_UPDATE_AVAILABLE, "sha256:new"),
    )]))
    .await;
    seed_service(&harness.db, "svc-eligible", Some("agent-1"), None).await;
    let report = harness
        .run(JOB_NAME_DIGEST_REFRESH, true, false)
        .await
        .expect("the run");
    assert_eq!(report.targets.len(), 1);
    let line = &report.targets[0];
    assert_eq!(line.result, "would_refresh");
    assert_eq!(line.detail, "would refresh to new digest");
    assert_eq!(
        (line.old_digest.as_str(), line.new_digest.as_str()),
        ("sha256:old", "sha256:new")
    );
    assert_eq!(line.target_type, "service");
    assert_eq!(line.service_id, "svc-eligible");
    assert!(report.dry_run);
    assert_eq!(report.status, "completed");
}

/// QA-164: a preview is never saved, so its audit row names no run (Activity would link a report
/// that answers 404); a saved dry run keeps its run ID.
#[tokio::test]
async fn a_preview_is_audited_without_a_run_id() {
    let harness = Harness::new(FakeChecker::answering([(
        "svc-eligible",
        check(STATE_UPDATE_AVAILABLE, "sha256:new"),
    )]))
    .await;
    seed_service(&harness.db, "svc-eligible", Some("agent-1"), None).await;
    harness
        .run(JOB_NAME_DIGEST_REFRESH, true, false)
        .await
        .expect("the preview");
    let saved = harness
        .run(JOB_NAME_DIGEST_REFRESH, true, true)
        .await
        .expect("the saved dry run");
    let audit = harness.job_audit().await;
    assert_eq!(audit.len(), 2);
    assert_eq!(
        (audit[0].0.as_str(), audit[0].3.as_deref()),
        ("job.dry_run", None)
    );
    assert_eq!(
        (audit[1].0.as_str(), audit[1].3.as_deref()),
        ("job.dry_run", Some(saved.run_id.as_str()))
    );
}

/// Go: `TestRunner_Run_ScanJob_NeverDispatchesEvenWithoutDryRunFlag`
#[tokio::test]
async fn a_scan_is_always_a_dry_run() {
    let harness = Harness::new(FakeChecker::answering([(
        "svc-eligible",
        check(STATE_UPDATE_AVAILABLE, "sha256:new"),
    )]))
    .await;
    seed_service(&harness.db, "svc-eligible", Some("agent-1"), None).await;
    let report = harness
        .run(JOB_NAME_IMAGE_SCAN, false, true)
        .await
        .expect("the run");
    assert!(report.dry_run);
    assert_eq!(report.targets[0].result, "would_refresh");
    let audit = harness.job_audit().await;
    assert_eq!(audit.len(), 1);
    assert_eq!(audit[0].0, "job.dry_run");
}

/// Go: `TestRunner_Run_ScanJob_ChecksReleasesOncePerRun`
#[tokio::test]
async fn a_scan_checks_releases_once() {
    let harness = Harness::new(FakeChecker::default()).await;
    seed_service(&harness.db, "svc-a", Some("agent-1"), None).await;
    seed_service(&harness.db, "svc-b", None, None).await;
    harness
        .run(JOB_NAME_IMAGE_SCAN, false, false)
        .await
        .expect("the run");
    assert_eq!(harness.releases.calls.load(Ordering::SeqCst), 1);
}

/// Go: `TestRunner_Run_DigestRefreshJob_ChecksNoReleases`
#[tokio::test]
async fn a_refresh_checks_no_releases() {
    let harness = Harness::new(FakeChecker::default()).await;
    seed_service(&harness.db, "svc-a", Some("agent-1"), None).await;
    harness
        .run(JOB_NAME_DIGEST_REFRESH, true, false)
        .await
        .expect("the run");
    assert_eq!(harness.releases.calls.load(Ordering::SeqCst), 0);
}

/// Go: `TestRunner_Run_ScanJob_ReleaseFailureDoesNotFailTheRun`
#[tokio::test]
async fn a_failed_release_pass_does_not_fail_the_scan() {
    let releases = FakeReleases {
        fail: true,
        ..FakeReleases::default()
    };
    let harness = Harness::with(
        memory().await,
        FakeChecker::default(),
        releases,
        test_jobs(|_| {}),
        Vec::new(),
    );
    seed_service(&harness.db, "svc-a", Some("agent-1"), None).await;
    let report = harness
        .run(JOB_NAME_IMAGE_SCAN, false, false)
        .await
        .expect("the run");
    assert_eq!(report.summary.failed, 0);
    assert_eq!(report.status, "completed");
    assert_eq!(harness.releases.calls.load(Ordering::SeqCst), 1);
}

/// The lines of `a_scan_checks_every_workload`, by name: type, result, detail, old digest, new
/// digest and node.
/// One expected line: type, result, detail, old digest, new digest and node.
type Line = (
    &'static str,
    &'static str,
    &'static str,
    &'static str,
    &'static str,
    &'static str,
);

const EVERY_WORKLOAD: [(&str, Line); 7] = [
    (
        "svc-1",
        ("service", "skipped", "up to date", "sha256:old", "", ""),
    ),
    (
        "media/web",
        (
            "compose_service",
            "would_refresh",
            "would refresh to new digest",
            "sha256:old",
            "sha256:new",
            "node-a",
        ),
    ),
    (
        "solo",
        (
            "container",
            "skipped",
            "skipped: semver-pinned",
            "sha256:aaa",
            "",
            "",
        ),
    ),
    (
        "untagged",
        (
            "container",
            "skipped",
            SCAN_SKIP_NO_REPOSITORY_TEXT,
            "",
            "",
            "",
        ),
    ),
    (
        "mixed/app",
        (
            "compose_service",
            "skipped",
            SCAN_SKIP_MIXED_TEXT,
            "sha256:one",
            "",
            "",
        ),
    ),
    (
        "local/built",
        (
            "compose_service",
            "skipped",
            SCAN_SKIP_NO_REPOSITORY_TEXT,
            "",
            "",
            "",
        ),
    ),
    (
        "broken",
        (
            "container",
            "failed",
            "check image \"redis:7\": list services: parse image ref",
            "",
            "",
            "node-b",
        ),
    ),
];

/// Every kind of workload a scan meets: a service, a Compose service with two instances and a
/// one-off run, a mixed and a local-only Compose service, named and untagged containers, and a
/// service's task.
async fn seed_every_workload(db: &SqlitePool) {
    seed_service(db, "svc-1", Some("agent-1"), None).await;
    seed_node(db, "node-a", None, None).await;
    seed_node(db, "node-b", None, None).await;
    let media = Seeded {
        project: "media",
        service: "web",
        image: "nginx:1",
        digest: "nginx@sha256:old",
        node: "node-a",
        ..Seeded::default()
    };
    let mixed = |image, digest| Seeded {
        project: "mixed",
        service: "app",
        image,
        digest,
        ..Seeded::default()
    };
    seed_container(db, "mixed-app-1", mixed("nginx:1", "nginx@sha256:one")).await;
    seed_container(db, "mixed-app-2", mixed("nginx:2", "nginx@sha256:two")).await;
    let local = Seeded {
        project: "local",
        service: "built",
        image: BARE_ID,
        image_id: BARE_ID,
        ..Seeded::default()
    };
    seed_container(db, "local-built-1", local).await;
    let broken = Seeded {
        image: "redis:7",
        node: "node-b",
        ..Seeded::default()
    };
    seed_container(db, "broken", broken).await;
    seed_container(db, "media-web-1", media).await;
    seed_container(db, "media-web-2", media).await;
    let solo = Seeded {
        image: "redis:7",
        digest: "redis@sha256:aaa",
        ..Seeded::default()
    };
    seed_container(db, "solo", solo).await;
    let untagged = Seeded {
        image: BARE_ID,
        image_id: BARE_ID,
        ..Seeded::default()
    };
    seed_container(db, "untagged", untagged).await;
    let task = Seeded {
        image: "nginx:latest",
        task_id: "task-1",
        ..Seeded::default()
    };
    seed_container(db, "svc-1-task", task).await;
    let one_off = Seeded {
        labels: r#"{"com.docker.compose.oneoff":"True"}"#,
        ..media
    };
    seed_container(db, "media-run", one_off).await;
}

/// Go: `TestRunner_Run_ScanJob_ChecksEveryWorkload`
#[tokio::test]
async fn a_scan_checks_every_workload() {
    let compose_id = workload_id::compose("agent-1", "media", "web");
    let mut checker = FakeChecker::answering([("solo", check(STATE_SEMVER_PINNED, ""))]);
    checker.by_id.insert(
        compose_id.clone(),
        check(STATE_UPDATE_AVAILABLE, "sha256:new"),
    );
    checker.target_errors.insert(
        "broken".to_owned(),
        CheckError::ListServices("parse image ref".to_owned()),
    );
    let harness = Harness::new(checker).await;
    seed_every_workload(&harness.db).await;

    let report = harness
        .run(JOB_NAME_IMAGE_SCAN, false, false)
        .await
        .expect("the run");

    let want = EVERY_WORKLOAD;
    assert_eq!(report.summary.scanned, want.len());
    assert_eq!(report.targets.len(), want.len(), "{:?}", report.targets);
    for line in &report.targets {
        let (_, expected) = want
            .iter()
            .find(|(name, _)| *name == line.target_name)
            .unwrap_or_else(|| panic!("an unexpected line {line:?}"));
        let got = (
            line.target_type.as_str(),
            line.result.as_str(),
            line.detail.as_str(),
            line.old_digest.as_str(),
            line.new_digest.as_str(),
            line.node.as_str(),
        );
        assert_eq!(&got, expected, "{}", line.target_name);
        if line.target_type != "service" {
            assert!(
                line.service_id.is_empty() && line.service.is_empty(),
                "{line:?}"
            );
        }
    }
    let summary = report.summary;
    assert_eq!(
        (summary.updated, summary.skipped, summary.failed),
        (1, 5, 1)
    );
    let asked = harness.checker.image_checks.lock().expect("lock").clone();
    assert_eq!(
        asked.len(),
        3,
        "the Compose service and the two named containers"
    );
    let compose = asked
        .iter()
        .find(|target| target.id == compose_id)
        .expect("compose");
    assert_eq!(compose.platforms.len(), 1);
    assert!(compose.platforms_complete);
}

/// A scheduled scan asks no registry about locally built images, neither a Compose service whose
/// containers all run one nor a standalone container: each reads skipped with the local reason.
#[tokio::test]
async fn a_scan_skips_local_images_without_asking_the_registry() {
    use crate::image::check::testing::{FakeRegistry, StepClock, new_engine};
    use crate::image::registry::Kind;
    use crate::maintenance::testing::seed_agent;

    let db = memory().await;
    seed_agent(&db, "agent-1", "online").await;
    let local = Seeded {
        project: "herd",
        service: "quay",
        image: "herdquay:local",
        image_id: BARE_ID,
        ..Seeded::default()
    };
    seed_container(&db, "herd-quay-1", local).await;
    seed_container(&db, "herd-quay-2", local).await;
    let solo = Seeded {
        image: "herdquay:local",
        image_id: BARE_ID,
        ..Seeded::default()
    };
    seed_container(&db, "solo-local", solo).await;
    sqlx::query("UPDATE containers SET repo_digests_json = '[]'")
        .execute(&db)
        .await
        .expect("mark the images local");

    let registry = FakeRegistry::failing(Kind::NoCredential, "no credential");
    let engine = new_engine(&db, registry.clone(), &StepClock::new());
    let runner = Runner::new(runner_parts(
        &db,
        Arc::new(engine),
        Arc::new(FakeDispatch::succeeding()),
        test_jobs(|_| {}),
    ));
    let report = runner
        .run(
            JOB_NAME_IMAGE_SCAN,
            RunOptions {
                trigger: Trigger::Schedule,
                actor: "scheduler".to_owned(),
                dry_run: false,
                persist: false,
                override_protect: false,
                caller: Caller::from_identity(None, ""),
                cancel: CancellationToken::new(),
            },
        )
        .await
        .expect("the run");

    assert_eq!(registry.calls(), 0, "the registry was asked");
    let detail = format!("skipped: {}", crate::image::checkmodel::REASON_LOCAL_IMAGE);
    let lines: Vec<(&str, &str, &str)> = report
        .targets
        .iter()
        .map(|line| {
            (
                line.target_name.as_str(),
                line.result.as_str(),
                line.detail.as_str(),
            )
        })
        .collect();
    assert_eq!(
        lines,
        [
            ("herd/quay", "skipped", detail.as_str()),
            ("solo-local", "skipped", detail.as_str()),
        ]
    );
}

const SCAN_SKIP_MIXED_TEXT: &str =
    "skipped: the instances run different images; there is no single digest to compare";
const SCAN_SKIP_NO_REPOSITORY_TEXT: &str =
    "skipped: the image names no registry repository to check";

/// Go: `TestRunner_Run_ScanJob_PinnedIsNotUpToDate`
#[tokio::test]
async fn a_pinned_image_is_not_up_to_date() {
    let harness = Harness::new(FakeChecker::answering([
        ("svc-current", check(STATE_CURRENT, "")),
        ("svc-digest", check(STATE_PINNED, "")),
        ("svc-semver", check(STATE_SEMVER_PINNED, "")),
        ("svc-major", check(STATE_MAJOR_AVAILABLE, "")),
    ]))
    .await;
    for service in ["svc-current", "svc-digest", "svc-semver", "svc-major"] {
        seed_service(&harness.db, service, Some("agent-1"), None).await;
    }
    let report = harness
        .run(JOB_NAME_IMAGE_SCAN, false, false)
        .await
        .expect("the run");
    let lines: Vec<(&str, &str, &str)> = report
        .targets
        .iter()
        .map(|line| {
            (
                line.target_name.as_str(),
                line.result.as_str(),
                line.detail.as_str(),
            )
        })
        .collect();
    assert_eq!(
        lines,
        [
            ("svc-current", "skipped", "up to date"),
            ("svc-digest", "skipped", "skipped: pinned"),
            (
                "svc-major",
                "skipped",
                "skipped: image state is major-available"
            ),
            ("svc-semver", "skipped", "skipped: semver-pinned"),
        ]
    );
}

/// QA-172 (Q-1): the scheduled refresh skips a service whose running digest could not be read,
/// with the check's reason, rather than refreshing it.
#[tokio::test]
async fn a_scheduled_refresh_skips_an_unknown_running_digest() {
    let unknown = CheckResult {
        reason: crate::image::checkmodel::REASON_RUNNING_DIGEST_UNKNOWN.to_owned(),
        ..check(crate::image::checkmodel::STATE_UNKNOWN, "sha256:new")
    };
    let harness = Harness::new(FakeChecker::answering([("svc-unknown", unknown)])).await;
    seed_service(&harness.db, "svc-unknown", Some("agent-1"), None).await;
    let report = harness
        .run(JOB_NAME_DIGEST_REFRESH, false, false)
        .await
        .expect("the run");
    assert_eq!(report.targets.len(), 1);
    assert_eq!(report.targets[0].result, "skipped");
    assert_eq!(
        report.targets[0].detail,
        "skipped: running digest could not be read, so nothing was compared"
    );
}

/// A service no agent reports is skipped as offline, without a check.
#[tokio::test]
async fn a_service_without_an_agent_is_offline() {
    let harness = Harness::new(FakeChecker::default()).await;
    seed_service(&harness.db, "svc-orphan", None, None).await;
    let report = harness
        .run(JOB_NAME_DIGEST_REFRESH, true, false)
        .await
        .expect("the run");
    assert_eq!(report.targets[0].result, "skipped");
    assert_eq!(report.targets[0].detail, "agent offline");
    assert_eq!(harness.checker.calls(), 0);
}

/// Go: `TestRunner_Run_DiscoverTargetsFailure_MarksPersistedRunFailed` and
/// `TestRunner_Run_Failed_AuditEventCarriesRunID`, as a dry run: a
/// discovery failure finishes the persisted row as failed, audits `job.run` failed with
/// `run_failed`, and reports the run failed with one failure.
#[tokio::test]
async fn a_discovery_failure_fails_the_persisted_run() {
    let harness = Harness::new(FakeChecker::default()).await;
    sqlx::query("DROP TABLE services")
        .execute(&harness.db)
        .await
        .expect("drop services");
    let error = harness
        .run(JOB_NAME_DIGEST_REFRESH, true, true)
        .await
        .expect_err("discovery");
    let RunError::Discovery { report, .. } = &error else {
        panic!("a discovery error, got {error}");
    };
    assert!(
        error
            .to_string()
            .starts_with("discover targets for job \"digest-refresh\": list services: "),
        "{error}"
    );
    assert_eq!(report.status, "failed");
    assert_eq!(report.summary.failed, 1);
    assert!(
        !report.dry_run,
        "Go's failed report leaves the dry-run flag unset"
    );
    let run = ops_history::get_ops_run_by_run_id(&harness.db, &report.run_id)
        .await
        .expect("a query")
        .expect("the row");
    assert_eq!(run.status, "failed");
    assert_eq!(run.detail_json.as_deref(), Some("null"));
    let audit = harness.job_audit().await;
    assert_eq!(audit.len(), 1);
    assert_eq!(
        (audit[0].0.as_str(), audit[0].1.as_str()),
        ("job.run", "failure")
    );
    assert_eq!(
        audit[0].2.as_deref(),
        Some(r#"{"kind":"error","error":{"code":"run_failed"}}"#)
    );
    assert_eq!(audit[0].3.as_deref(), Some(report.run_id.as_str()));
}

/// Go: `TestRunner_Run_LockedJobIsSkippedAndRecorded` and
/// `TestRunner_Run_Skipped_AuditEventCarriesRunID`, as a dry run: a run that meets a
/// conflicting one is recorded skipped, the holder named in its only line, and audited
/// `job.skip` with the slug `job-locked`.
#[tokio::test]
async fn a_locked_job_is_skipped_and_recorded() {
    let harness = Harness::new(FakeChecker::default()).await;
    let started: Timestamp = "2026-11-18T09:00:00Z".parse().expect("a timestamp");
    let _held = harness
        .locks
        .try_acquire(
            JobType::DigestRefresh,
            HolderInfo {
                run_id: "already-running".to_owned(),
                job_name: JOB_NAME_DIGEST_REFRESH.to_owned(),
                trigger: "schedule".to_owned(),
                since: started,
            },
        )
        .expect("the first lock");
    let error = harness
        .run(JOB_NAME_DIGEST_REFRESH, true, true)
        .await
        .expect_err("locked");
    let RunError::Locked(report) = &error else {
        panic!("a lock conflict, got {error}");
    };
    assert_eq!(report.status, "skipped");
    assert_eq!(
        report.skip_reason,
        "skipped: a digest_refresh job run (already-running, trigger=schedule) is already active"
    );
    let run = ops_history::get_ops_run_by_run_id(&harness.db, &report.run_id)
        .await
        .expect("a query")
        .expect("the row");
    assert_eq!(run.status, "skipped");
    assert_eq!(
        run.detail_json.as_deref(),
        Some(
            r#"[{"image":"","result":"skipped","detail":"skipped: a digest_refresh job run (already-running, trigger=schedule) is already active","durationMs":0}]"#
        )
    );
    assert_eq!(
        run.summary_json.as_deref(),
        Some(r#"{"scanned":0,"updated":0,"skipped":0,"failed":0}"#)
    );
    let audit = harness.job_audit().await;
    assert_eq!(
        (audit[0].0.as_str(), audit[0].1.as_str()),
        ("job.skip", "success")
    );
    assert_eq!(
        audit[0].2.as_deref(),
        Some(r#"{"kind":"reason","reason":{"phase":"blocked","reason":"job-locked"}}"#)
    );
    assert_eq!(audit[0].3.as_deref(), Some(report.run_id.as_str()));
}

/// Go: `TestRunner_Run_LockedJobIsSkippedAndRecorded_EffectiveDryRun`
#[tokio::test]
async fn a_skipped_run_keeps_the_job_s_dry_run() {
    let db = memory().await;
    let harness = Harness::with(
        db,
        FakeChecker::default(),
        FakeReleases::default(),
        test_jobs(|config| config.digest_refresh.dry_run = true),
        Vec::new(),
    );
    let _held = harness
        .locks
        .try_acquire(
            JobType::DigestRefresh,
            HolderInfo {
                run_id: "already-running".to_owned(),
                job_name: JOB_NAME_DIGEST_REFRESH.to_owned(),
                trigger: "schedule".to_owned(),
                since: Timestamp::UNIX_EPOCH,
            },
        )
        .expect("the first lock");
    let error = harness
        .run(JOB_NAME_DIGEST_REFRESH, false, true)
        .await
        .expect_err("locked");
    let RunError::Locked(report) = &error else {
        panic!("a lock conflict, got {error}");
    };
    assert!(report.dry_run);
    let run = ops_history::get_ops_run_by_run_id(&harness.db, &report.run_id)
        .await
        .expect("a query")
        .expect("the row");
    assert!(run.dry_run);
}

/// Go: `TestRunner_RecoverOrphans`
#[tokio::test]
async fn orphaned_runs_are_failed() {
    let harness = Harness::new(FakeChecker::default()).await;
    ops_history::insert_ops_run(
        &harness.db,
        &ops_history::NewOpsRun {
            run_id: "orphan-1",
            job_name: JOB_NAME_DIGEST_REFRESH,
            job_type: "digest_refresh",
            trigger: "schedule",
            actor: "scheduler",
            status: "running",
            dry_run: false,
            started_at: "2026-11-18T09:00:00Z".parse().expect("a timestamp"),
        },
    )
    .await
    .expect("insert the run");
    harness.runner.recover_orphans().await.expect("recover");
    let run = ops_history::get_ops_run_by_run_id(&harness.db, "orphan-1")
        .await
        .expect("a query")
        .expect("the row");
    assert_eq!(run.status, "failed");
}

/// Go: `TestRunner_Run_Success_AuditEventCarriesRunID`: a completed run's row is `job.dry_run` here
/// (the scan), with its run ID, the summary as its prior state and the counts as its outcome.
#[tokio::test]
async fn a_completed_run_is_audited_with_its_counts() {
    let harness = Harness::new(FakeChecker::default()).await;
    seed_service(&harness.db, "svc-1", Some("agent-1"), None).await;
    let report = harness
        .run(JOB_NAME_IMAGE_SCAN, false, true)
        .await
        .expect("the run");
    let row: (String, String, String, Option<String>) = sqlx::query_as(
        "SELECT action, result, prev_state, outcome FROM audit_events WHERE run_id = ?",
    )
    .bind(&report.run_id)
    .fetch_one(&harness.db)
    .await
    .expect("the row");
    assert_eq!(row.0, "job.dry_run");
    assert_eq!(row.1, "success");
    assert_eq!(row.2, r#"{"scanned":1,"updated":0,"skipped":1,"failed":0}"#);
    assert_eq!(
        row.3.as_deref(),
        Some(
            r#"{"kind":"run","run":{"dryRun":true,"scanned":1,"updated":0,"skipped":1,"failed":0}}"#
        )
    );
    let run = ops_history::get_ops_run_by_run_id(&harness.db, &report.run_id)
        .await
        .expect("a query")
        .expect("the row");
    assert_eq!(run.status, "completed");
}

/// Go: `TestRunner_Run_ScanJob_FailedDiscovery_StillAttemptsUnmatchedHostWarning`
#[tokio::test]
async fn a_failed_scan_still_checks_the_registry_hosts() {
    let (logs, _guard) = capture_logs();
    let harness = Harness::with(
        memory().await,
        FakeChecker::default(),
        FakeReleases::default(),
        test_jobs(|_| {}),
        vec!["ghrc.io".to_owned()],
    );
    sqlx::query("DROP TABLE services")
        .execute(&harness.db)
        .await
        .expect("drop services");
    harness
        .run(JOB_NAME_IMAGE_SCAN, false, true)
        .await
        .expect_err("discovery");
    assert!(
        logs.text()
            .contains("check configured registry hosts against tracked images failed"),
        "{}",
        logs.text()
    );
}

/// Go: `TestRunner_Run_ScanJob_Completes_WarnsUnmatchedHost`
#[tokio::test]
async fn a_completed_scan_warns_of_an_unmatched_host() {
    let (logs, _guard) = capture_logs();
    let harness = Harness::with(
        memory().await,
        FakeChecker::default(),
        FakeReleases::default(),
        test_jobs(|_| {}),
        vec!["ghrc.io".to_owned()],
    );
    seed_service(&harness.db, "svc-1", Some("agent-1"), None).await;
    let report = harness
        .run(JOB_NAME_IMAGE_SCAN, false, false)
        .await
        .expect("the run");
    assert_eq!(report.status, "completed");
    assert!(
        logs.text().contains("matches no tracked image"),
        "{}",
        logs.text()
    );
}

/// Go: `TestRunner_Run_ScanJob_Completes_WarnOrderedAfterTerminalBookkeeping`: the end-of-scan
/// passes run after the run's audit row and its finished row; the release pass, the first of
/// them, finds both already written, and the warning follows it.
#[tokio::test]
async fn the_end_of_scan_passes_follow_the_bookkeeping() {
    struct Observing {
        db: SqlitePool,
        seen: std::sync::Mutex<Option<(i64, i64)>>,
    }
    impl ReleaseChecker for Observing {
        fn check_releases(
            &self,
        ) -> futures_util::future::BoxFuture<
            '_,
            Result<crate::image::check::ReleaseSummary, CheckError>,
        > {
            Box::pin(async move {
                let audited: i64 = sqlx::query_scalar(
                    "SELECT COUNT(*) FROM audit_events WHERE action = 'job.dry_run'",
                )
                .fetch_one(&self.db)
                .await
                .expect("count");
                let finished: i64 = sqlx::query_scalar(
                    "SELECT COUNT(*) FROM ops_history WHERE status = 'completed'",
                )
                .fetch_one(&self.db)
                .await
                .expect("count");
                *self.seen.lock().expect("lock") = Some((audited, finished));
                Ok(crate::image::check::ReleaseSummary::default())
            })
        }
    }
    let (logs, _guard) = capture_logs();
    let db = memory().await;
    seed_service(&db, "svc-1", Some("agent-1"), None).await;
    let observing = Arc::new(Observing {
        db: db.clone(),
        seen: std::sync::Mutex::new(None),
    });
    let mut parts = runner_parts(
        &db,
        Arc::new(FakeChecker::default()),
        Arc::new(FakeDispatch::succeeding()),
        test_jobs(|_| {}),
    );
    parts.registry_hosts = vec!["ghrc.io".to_owned()];
    parts.release_checker = Some(Arc::clone(&observing) as Arc<dyn ReleaseChecker>);
    let runner = Runner::new(parts);
    let options = RunOptions {
        trigger: Trigger::Schedule,
        actor: "scheduler".to_owned(),
        dry_run: false,
        persist: true,
        override_protect: false,
        caller: Caller::from_identity(None, ""),
        cancel: CancellationToken::new(),
    };
    runner
        .run(JOB_NAME_IMAGE_SCAN, options)
        .await
        .expect("the run");
    assert_eq!(*observing.seen.lock().expect("lock"), Some((1, 1)));
    let text = logs.text();
    let release = text
        .find("release check complete")
        .expect("the release line");
    let warning = text.find("matches no tracked image").expect("the warning");
    assert!(release < warning, "{text}");
}

/// Go: `TestRunner_Run_LabelFiltering` and `TestRunner_Run_LabelFiltering_Exclude`, as dry
/// runs: the include and exclude selectors pick the services a refresh evaluates.
#[tokio::test]
async fn the_label_selectors_pick_the_services() {
    for (include, exclude, want) in [
        (Some(("tier", "web")), None, vec!["svc-web"]),
        (None, Some(("tier", "web")), vec!["svc-db", "svc-plain"]),
    ] {
        let jobs = test_jobs(|config| {
            let selector = &mut config.digest_refresh.targets.swarm_services;
            if let Some((key, value)) = include {
                selector
                    .include_labels
                    .insert(key.to_owned(), value.to_owned());
            }
            if let Some((key, value)) = exclude {
                selector
                    .exclude_labels
                    .insert(key.to_owned(), value.to_owned());
            }
        });
        let harness = Harness::with(
            memory().await,
            FakeChecker::default(),
            FakeReleases::default(),
            jobs,
            Vec::new(),
        );
        seed_service(
            &harness.db,
            "svc-web",
            Some("agent-1"),
            Some(r#"{"tier":"web"}"#),
        )
        .await;
        seed_service(
            &harness.db,
            "svc-db",
            Some("agent-1"),
            Some(r#"{"tier":"db"}"#),
        )
        .await;
        seed_service(&harness.db, "svc-plain", Some("agent-1"), None).await;
        let report = harness
            .run(JOB_NAME_DIGEST_REFRESH, true, false)
            .await
            .expect("the run");
        let names: Vec<&str> = report
            .targets
            .iter()
            .map(|line| line.service.as_str())
            .collect();
        assert_eq!(names, want);
    }
}

/// Go: `TestRunner_Run_DisabledJob_StillRunsManually`, as a dry run: `enabled` gates the schedule
/// only, and a manual run of a disabled job goes ahead.
#[tokio::test]
async fn a_disabled_job_still_runs_manually() {
    let harness = Harness::with(
        memory().await,
        FakeChecker::answering([("svc-eligible", check(STATE_UPDATE_AVAILABLE, "sha256:new"))]),
        FakeReleases::default(),
        test_jobs(|config| config.digest_refresh.enabled = false),
        Vec::new(),
    );
    seed_service(&harness.db, "svc-eligible", Some("agent-1"), None).await;
    let options = RunOptions {
        trigger: Trigger::Manual,
        actor: "roberto".to_owned(),
        dry_run: true,
        persist: true,
        override_protect: false,
        caller: Caller::from_identity(None, ""),
        cancel: CancellationToken::new(),
    };
    let report = harness
        .runner
        .run(JOB_NAME_DIGEST_REFRESH, options)
        .await
        .expect("the run");
    assert_eq!(report.status, "completed");
    assert_eq!(
        report.summary.updated, 1,
        "a would-refresh line counts as updated"
    );
}
