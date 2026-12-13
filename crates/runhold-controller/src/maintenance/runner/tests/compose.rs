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

//! A run's Compose half (`compose_test.go` and `composesettle_test.go`'s runner test): each
//! condition that decides a Compose workload's fate, the kinds a job is configured for, its label
//! selector, and the settlement the scheduled path shares with the manual one.

use std::collections::BTreeMap;
use std::sync::Arc;

use runhold_protocol::wire::{
    ActionResultPayload, ActionStatus, COMPOSE_REFRESH_RESULT_VERSION, ComposeInstanceResult,
    ComposeRefreshResult,
};
use service_kit::tokio_util::sync::CancellationToken;

use super::*;
use crate::compose_plan::cap::Capability;
use crate::inventory::consumers::testing::FakeSessions;
use crate::maintenance::testing::compose::{
    self, AGENT, IMAGE, NODE, capability, seed_capability, seed_workload, workload,
};
use crate::maintenance::testing::success;

/// The digest the agent observed after a refresh (`landedDigest`).
pub(super) const LANDED_DIGEST: &str =
    "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa";

/// The jobs of `composeJobs`: the digest refresh over the kinds asked for, one at a time.
fn compose_jobs(swarm: bool, compose: bool) -> Vec<JobDefinition> {
    let mut config = Maintenance::default();
    config.digest_refresh.enabled = true;
    config.digest_refresh.schedule = "0 4 * * *".to_owned();
    config.digest_refresh.concurrency = 1;
    config.digest_refresh.targets.swarm_services.enabled = swarm;
    config.digest_refresh.targets.compose_containers.enabled = compose;
    jobs_from_config(&config).expect("the compose jobs")
}

/// A runner over `db` (`composeRunner`): `jobs`, `checker` and `dispatch`, the Compose agent
/// on `session`.
fn compose_runner(
    db: &SqlitePool,
    checker: Arc<FakeChecker>,
    dispatch: Arc<FakeDispatch>,
    jobs: Vec<JobDefinition>,
    session: &str,
) -> Runner {
    let mut parts = runner_parts(
        db,
        checker as Arc<dyn Checker>,
        dispatch as Arc<dyn Dispatch>,
        jobs,
    );
    let sessions = FakeSessions::default();
    sessions.set(AGENT, session);
    parts.sessions = Some(Arc::new(sessions));
    Runner::new(parts)
}

/// A scheduled run's options.
fn scheduled(dry_run: bool) -> RunOptions {
    RunOptions {
        trigger: Trigger::Schedule,
        actor: "scheduler".to_owned(),
        dry_run,
        persist: false,
        override_protect: false,
        caller: Caller::from_identity(None, ""),
        cancel: CancellationToken::new(),
    }
}

/// A dispatcher answering `status` (success when `None`) with `compose` (`fakeDispatcher`).
fn answering(status: Option<ActionStatus>, compose: Option<ComposeRefreshResult>) -> FakeDispatch {
    FakeDispatch::answering(move |options| {
        Ok(ActionResultPayload {
            operation_id: format!("op-{}", options.target_id),
            status: status.clone().unwrap_or(ActionStatus::Success),
            compose_refresh: compose.clone(),
            ..success(None)
        })
    })
}

/// What the agent answers a refresh it ran and observed, `digest` running (`refreshedResult`).
pub(super) fn refreshed(digest: &str) -> ComposeRefreshResult {
    ComposeRefreshResult {
        version: COMPOSE_REFRESH_RESULT_VERSION,
        determination: "refreshed".to_owned(),
        digest: if digest.is_empty() {
            String::new()
        } else {
            format!("nginx@{digest}")
        },
        instances: vec![ComposeInstanceResult {
            number: 1,
            refreshed: true,
            settled: true,
            ..ComposeInstanceResult::default()
        }],
        ..ComposeRefreshResult::default()
    }
}

/// The agent's own container, a full ID as the kernel names it.
const AGENT_CONTAINER: &str = "a9e1000000000000000000000000000000000000000000000000000000000001";

/// The Compose agent running as a second instance of the workload it would refresh.
async fn run_the_agent_in_the_workload(db: &SqlitePool) {
    compose::seed_instance(db, AGENT_CONTAINER, "running", IMAGE).await;
    sqlx::query("UPDATE agents SET self_identity = ? WHERE agent_id = ?")
        .bind(format!("container:{AGENT_CONTAINER}"))
        .bind(AGENT)
        .execute(db)
        .await
        .expect("name the agent's container");
}

/// The Compose agent as a build that predates `selfIdentity` leaves it.
async fn forget_self_identity(db: &SqlitePool) {
    sqlx::query("UPDATE agents SET self_identity = NULL WHERE agent_id = ?")
        .bind(AGENT)
        .execute(db)
        .await
        .expect("forget the agent's identity");
}

/// One case of `TestRunner_ComposeTargets`.
struct Case {
    name: &'static str,
    arrange: Option<fn(&SqlitePool) -> futures_util::future::BoxFuture<'_, ()>>,
    capability: Capability,
    session: &'static str,
    dry_run: bool,
    compose: Option<ComposeRefreshResult>,
    status: Option<ActionStatus>,
    result: &'static str,
    detail: &'static str,
    dispatched: bool,
}

impl Case {
    fn new(name: &'static str, result: &'static str) -> Self {
        Self {
            name,
            arrange: None,
            capability: capability(true),
            session: "session-1",
            dry_run: false,
            compose: None,
            status: None,
            result,
            detail: "",
            dispatched: false,
        }
    }
}

/// Go: `TestRunner_ComposeTargets`: every refusal is a skip with its reason, never a silent
/// omission, and the quarantine is the one a scheduler exists to respect.
#[tokio::test]
#[expect(
    clippy::too_many_lines,
    reason = "one case per condition, Go's table as it reads"
)]
async fn each_condition_decides_a_compose_target() {
    let cases = [
        Case {
            dispatched: true,
            ..Case::new("refreshed", "updated")
        },
        Case {
            dry_run: true,
            ..Case::new("a dry run never dispatches", "would_refresh")
        },
        Case {
            capability: capability(false),
            detail: "skipped: the pinned Compose plugin is not usable",
            ..Case::new("a project the node cannot refresh", "skipped")
        },
        Case {
            session: "session-old",
            detail: "skipped: this node's agent has not reported its Compose capability yet",
            ..Case::new("a report from a replaced connection", "skipped")
        },
        Case {
            compose: Some(ComposeRefreshResult {
                version: COMPOSE_REFRESH_RESULT_VERSION,
                determination: "refused".to_owned(),
                refusal: "instances-not-all-running".to_owned(),
                detail: "container abc123 is \"exited\"".to_owned(),
                ..ComposeRefreshResult::default()
            }),
            status: Some(ActionStatus::Failure),
            detail: "instances-not-all-running",
            dispatched: true,
            ..Case::new("a refresh the node refused", "skipped")
        },
        Case {
            compose: Some(ComposeRefreshResult {
                version: COMPOSE_REFRESH_RESULT_VERSION,
                determination: "unknown".to_owned(),
                cause: "forced-termination".to_owned(),
                quarantine: true,
                ..ComposeRefreshResult::default()
            }),
            status: Some(ActionStatus::Partial),
            detail: "forced-termination",
            dispatched: true,
            ..Case::new("an outcome nobody can account for", "failed")
        },
        Case {
            arrange: Some(|db| Box::pin(run_the_agent_in_the_workload(db))),
            detail: "runs Runhold itself",
            ..Case::new("a workload the agent itself runs in", "skipped")
        },
        Case {
            arrange: Some(|db| Box::pin(forget_self_identity(db))),
            detail: "skipped: agent too old to prove it is not refreshing itself",
            ..Case::new("an agent that never said what it runs as", "skipped")
        },
        Case {
            arrange: Some(|db| {
                Box::pin(compose::seed_instance(
                    db,
                    "cont-compose-2",
                    "exited",
                    IMAGE,
                ))
            }),
            detail: "not every instance is running",
            ..Case::new("a service with a stopped instance", "skipped")
        },
        Case {
            arrange: Some(|db| {
                Box::pin(compose::seed_instance(
                    db,
                    "cont-compose-2",
                    "running",
                    "nginx:2",
                ))
            }),
            detail: "different images",
            ..Case::new("instances that disagree about their image", "skipped")
        },
        Case {
            arrange: Some(|db| Box::pin(compose::delete_image_check(db))),
            detail: "no image check has resolved",
            ..Case::new("a workload no image check has resolved", "skipped")
        },
        Case {
            arrange: Some(|db| {
                Box::pin(compose::set_labels(
                    db,
                    r#"{"runhold.update":"monitor-only"}"#,
                ))
            }),
            detail: "monitor-only",
            ..Case::new("a workload the label policy says not to update", "skipped")
        },
        Case {
            arrange: Some(|db| Box::pin(compose::quarantine(db))),
            detail: "quarantined",
            ..Case::new("a quarantined target", "skipped")
        },
    ];
    for case in cases {
        let db = memory().await;
        seed_workload(&db).await;
        seed_capability(&db, &case.capability, "session-1").await;
        if let Some(arrange) = case.arrange {
            arrange(&db).await;
        }
        let dispatch = Arc::new(answering(case.status.clone(), case.compose.clone()));
        let runner = compose_runner(
            &db,
            Arc::new(FakeChecker::default()),
            Arc::clone(&dispatch),
            compose_jobs(false, true),
            case.session,
        );
        let report = runner
            .run(JOB_NAME_DIGEST_REFRESH, scheduled(case.dry_run))
            .await
            .unwrap_or_else(|error| panic!("{}: {error}", case.name));
        assert_eq!(
            report.targets.len(),
            1,
            "{}: {:?}",
            case.name,
            report.targets
        );
        let line = &report.targets[0];
        assert_eq!(line.target_type, "compose_service", "{}", case.name);
        assert_eq!(line.target_id, workload(), "{}", case.name);
        assert_eq!(line.result, case.result, "{}: {}", case.name, line.detail);
        assert_eq!(line.node, NODE, "{}", case.name);
        assert!(
            line.detail.contains(case.detail),
            "{}: detail {:?} should mention {:?}",
            case.name,
            line.detail,
            case.detail
        );
        assert_eq!(
            !dispatch.sent().is_empty(),
            case.dispatched,
            "{}: dispatched",
            case.name
        );
    }
}

/// Go: `TestRunner_ComposeTargetsAreOnlyEvaluatedWhenEnabled`: the job acts on the kinds it is
/// configured for and no other.
#[tokio::test]
async fn only_the_configured_kinds_are_evaluated() {
    for (name, swarm, compose, want) in [
        ("swarm only", true, false, vec!["svc-1".to_owned()]),
        ("compose only", false, true, vec![workload()]),
        (
            "both kinds",
            true,
            true,
            vec!["svc-1".to_owned(), workload()],
        ),
    ] {
        let db = memory().await;
        seed_service(&db, "svc-1", Some("agent-1"), None).await;
        seed_workload(&db).await;
        seed_capability(&db, &capability(true), "session-1").await;
        let runner = compose_runner(
            &db,
            Arc::new(FakeChecker::default()),
            Arc::new(FakeDispatch::succeeding()),
            compose_jobs(swarm, compose),
            "session-1",
        );
        let report = runner
            .run(JOB_NAME_DIGEST_REFRESH, scheduled(false))
            .await
            .expect("the run");
        let mut seen: Vec<String> = report
            .targets
            .iter()
            .map(|line| line.target_id.clone())
            .collect();
        seen.sort();
        let mut want = want;
        want.sort();
        assert_eq!(seen, want, "{name}");
    }
}

/// Go: `TestRunner_ComposeTargetSelector`: a target the selector excludes is not this job's
/// business, which is different from being skipped by it.
#[tokio::test]
async fn the_selector_scopes_the_compose_targets() {
    let tier = |value: &str| BTreeMap::from([("tier".to_owned(), value.to_owned())]);
    for (name, include, exclude, selected) in [
        ("no selector matches everything", None, None, true),
        (
            "an include the workload carries",
            Some(tier("web")),
            None,
            true,
        ),
        ("an include it does not", Some(tier("db")), None, false),
        ("an exclude it carries", None, Some(tier("web")), false),
    ] {
        let db = memory().await;
        seed_workload(&db).await;
        seed_capability(&db, &capability(true), "session-1").await;
        let mut jobs = compose_jobs(false, true);
        for job in &mut jobs {
            if job.job_type == JobType::DigestRefresh {
                if let Some(include) = &include {
                    job.targets
                        .compose_containers
                        .include_labels
                        .clone_from(include);
                }
                if let Some(exclude) = &exclude {
                    job.targets
                        .compose_containers
                        .exclude_labels
                        .clone_from(exclude);
                }
            }
        }
        let runner = compose_runner(
            &db,
            Arc::new(FakeChecker::default()),
            Arc::new(FakeDispatch::succeeding()),
            jobs,
            "session-1",
        );
        let report = runner
            .run(JOB_NAME_DIGEST_REFRESH, scheduled(false))
            .await
            .expect("the run");
        assert_eq!(
            report.targets.len() == 1,
            selected,
            "{name}: {:?}",
            report.targets
        );
    }
}

/// Go: `TestRunner_ComposeRefreshSettlesThroughTheSharedCompletion`: the scheduled path ends as
/// the manual one does, history with the bare observed digest, then a re-check whose running
/// digest is the observed one rather than the replaced container's.
#[tokio::test]
async fn a_scheduled_compose_refresh_settles_as_the_manual_one() {
    let db = memory().await;
    seed_workload(&db).await;
    seed_capability(&db, &capability(true), "session-settle").await;
    let checker = Arc::new(FakeChecker::default());
    let runner = compose_runner(
        &db,
        Arc::clone(&checker),
        Arc::new(answering(None, Some(refreshed(LANDED_DIGEST)))),
        compose_jobs(false, true),
        "session-settle",
    );
    runner
        .run(JOB_NAME_DIGEST_REFRESH, scheduled(false))
        .await
        .expect("the run");
    let runs = crate::db::repo::image_update_history::list_image_update_runs_by_target(
        &db,
        "compose_service",
        &workload(),
    )
    .await
    .expect("the history");
    assert_eq!(runs.len(), 1);
    assert_eq!(runs[0].new_digest.as_deref(), Some(LANDED_DIGEST));
    let rechecks = checker.rechecks.lock().expect("lock").clone();
    assert_eq!(rechecks.len(), 1);
    assert_eq!(rechecks[0].image_ref, IMAGE);
    assert_eq!(rechecks[0].running_digest, LANDED_DIGEST);
    for platform in &rechecks[0].platforms {
        assert_eq!(
            platform.running_digest, LANDED_DIGEST,
            "{:?}",
            platform.platform
        );
    }
}

/// The Compose agent's session as the hub sees it: absent when the run resolves its own
/// targets, live from then on, as an agent that connects mid-run is.
struct ConnectsAfterResolution(std::sync::atomic::AtomicBool);

impl crate::inventory::consumers::SessionSource for ConnectsAfterResolution {
    fn current_session_id(&self, agent_id: &str) -> Option<String> {
        let seen = self.0.swap(true, std::sync::atomic::Ordering::SeqCst);
        (seen && agent_id == AGENT).then(|| "session-1".to_owned())
    }

    fn cluster_authority_agent_id(&self) -> Option<String> {
        None
    }
}

/// An agent the run never judged is never sent a Compose refresh, even one whose stored row
/// names what it runs as: it connected after the resolution, so this run cannot know that the
/// session is the build that wrote that row.
#[tokio::test]
async fn an_agent_that_connected_after_the_resolution_is_not_sent_a_refresh() {
    let db = memory().await;
    seed_workload(&db).await;
    seed_capability(&db, &capability(true), "session-1").await;
    let dispatch = Arc::new(answering(None, None));
    let mut parts = runner_parts(
        &db,
        Arc::new(FakeChecker::default()) as Arc<dyn Checker>,
        Arc::clone(&dispatch) as Arc<dyn Dispatch>,
        compose_jobs(false, true),
    );
    parts.sessions = Some(Arc::new(ConnectsAfterResolution(
        std::sync::atomic::AtomicBool::new(false),
    )));
    let report = Runner::new(parts)
        .run(JOB_NAME_DIGEST_REFRESH, scheduled(false))
        .await
        .expect("the run");
    assert!(dispatch.sent().is_empty(), "nothing is sent");
    let line = &report.targets[0];
    assert_eq!(line.result, "skipped", "{}", line.detail);
    assert!(
        line.detail
            .contains("agent too old to prove it is not refreshing itself"),
        "{}",
        line.detail
    );
}

/// A controller that could not name its container may be a Compose container on this node: no
/// Compose refresh is sent while it cannot prove which one it is.
#[tokio::test]
async fn a_controller_that_cannot_name_its_container_refreshes_no_compose_workload() {
    let db = memory().await;
    seed_workload(&db).await;
    seed_capability(&db, &capability(true), "session-1").await;
    let dispatch = Arc::new(answering(None, None));
    let mut parts = runner_parts(
        &db,
        Arc::new(FakeChecker::default()) as Arc<dyn Checker>,
        Arc::clone(&dispatch) as Arc<dyn Dispatch>,
        compose_jobs(false, true),
    );
    let sessions = FakeSessions::default();
    sessions.set(AGENT, "session-1");
    parts.sessions = Some(Arc::new(sessions));
    parts.self_identity = runhold_protocol::selfid::SelfIdentity::Undetermined;
    let report = Runner::new(parts)
        .run(JOB_NAME_DIGEST_REFRESH, scheduled(false))
        .await
        .expect("the run");
    assert!(dispatch.sent().is_empty(), "nothing is sent");
    let line = &report.targets[0];
    assert_eq!(line.result, "skipped", "{}", line.detail);
    assert!(
        line.detail
            .contains("could not identify the container it runs in"),
        "{}",
        line.detail
    );
}
