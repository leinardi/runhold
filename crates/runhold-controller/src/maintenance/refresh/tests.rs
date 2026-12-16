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

use super::*;

mod settle;
use crate::image::checkmodel::REASON_UPDATE_DISABLED;
use crate::image::checkmodel::{STATE_CURRENT, STATE_UPDATE_AVAILABLE};
use crate::maintenance::testing::{FakeChecker, service};

fn check(state: &str, remote: &str) -> CheckResult {
    CheckResult {
        update_state: state.to_owned(),
        remote_digest: remote.to_owned(),
        ..CheckResult::default()
    }
}

/// Go: `TestRefresher_Evaluate_ClassificationTable`
#[tokio::test]
#[expect(
    clippy::too_many_lines,
    reason = "one row per class, Go's table as it reads"
)]
async fn every_check_maps_to_one_class() {
    let digest_only = CheckResult {
        failure_class: FAILURE_CLASS_DIGEST_ONLY_PINNED.to_owned(),
        ..check(STATE_PINNED, "")
    };
    let disabled = |remote: &str| CheckResult {
        reason: REASON_UPDATE_DISABLED.to_owned(),
        ..check(STATE_MONITOR, remote)
    };
    let cases = [
        (
            "update available",
            check(STATE_UPDATE_AVAILABLE, "sha256:new"),
            false,
            EligibilityClass::Eligible,
        ),
        (
            "no remote digest",
            check(STATE_UPDATE_AVAILABLE, ""),
            false,
            EligibilityClass::NoRemoteDigest,
        ),
        (
            "current",
            check(STATE_CURRENT, ""),
            false,
            EligibilityClass::NotEligible,
        ),
        (
            "digest-only pinned",
            digest_only,
            false,
            EligibilityClass::DigestOnlyPinned,
        ),
        (
            "digest-pinned",
            check(STATE_PINNED, ""),
            false,
            EligibilityClass::Pinned,
        ),
        (
            "semver-pinned",
            check(STATE_SEMVER_PINNED, ""),
            false,
            EligibilityClass::Pinned,
        ),
        (
            "semver-pinned override",
            check(STATE_SEMVER_PINNED, "sha256:new"),
            true,
            EligibilityClass::Eligible,
        ),
        (
            "monitor",
            check(STATE_MONITOR, ""),
            false,
            EligibilityClass::PolicyBlocked,
        ),
        (
            "disabled label",
            disabled(""),
            false,
            EligibilityClass::PolicyBlocked,
        ),
        (
            "disabled label override",
            disabled("sha256:new"),
            true,
            EligibilityClass::Eligible,
        ),
        (
            "monitor override",
            check(STATE_MONITOR, "sha256:new"),
            true,
            EligibilityClass::Eligible,
        ),
        (
            "auth failed override",
            check(STATE_AUTH_FAILED, ""),
            true,
            EligibilityClass::RegistryFailure,
        ),
        (
            "forbidden",
            check(STATE_FORBIDDEN, ""),
            false,
            EligibilityClass::RegistryFailure,
        ),
        (
            "registry error",
            check(STATE_REGISTRY_ERROR, ""),
            false,
            EligibilityClass::RegistryFailure,
        ),
        (
            "manifest mismatch",
            check(STATE_MANIFEST_MISMATCH, ""),
            false,
            EligibilityClass::RegistryFailure,
        ),
        // QA-172 (Q-1): fails closed, and the override does not lift it.
        (
            "running digest unknown",
            check(crate::image::checkmodel::STATE_UNKNOWN, "sha256:new"),
            false,
            EligibilityClass::RunningDigestUnknown,
        ),
        (
            "running digest unknown override",
            check(crate::image::checkmodel::STATE_UNKNOWN, "sha256:new"),
            true,
            EligibilityClass::RunningDigestUnknown,
        ),
    ];
    for (name, result, override_policy, want) in cases {
        let checker = FakeChecker::answering([("svc-1", result)]);
        let evaluation = evaluate(
            &checker,
            &service("svc-1", Some("agent-1")),
            override_policy,
        )
        .await
        .unwrap_or_else(|error| panic!("{name}: {error}"));
        assert_eq!(evaluation.class, want, "{name}");
    }
}

/// Go: `TestRefresher_Evaluate_OverrideUsesCheckForce`
#[tokio::test]
async fn an_override_checks_with_force() {
    let checker = FakeChecker::answering([("svc-1", check(STATE_CURRENT, ""))]);
    let target = service("svc-1", Some("agent-1"));
    evaluate(&checker, &target, false).await.expect("evaluate");
    assert_eq!((checker.calls(), checker.force_calls()), (1, 0));
    evaluate(&checker, &target, true).await.expect("evaluate");
    assert_eq!((checker.calls(), checker.force_calls()), (2, 1));
}

/// Go: `TestRefresher_Evaluate_CheckerError_Propagates`
#[tokio::test]
async fn a_check_failure_is_the_evaluation_error() {
    let checker = FakeChecker {
        error: Some(CheckError::ListServices("registry unreachable".to_owned())),
        ..FakeChecker::default()
    };
    let error = evaluate(&checker, &service("svc-1", Some("agent-1")), false)
        .await
        .expect_err("the check failed");
    assert_eq!(
        error.to_string(),
        "check image \"nginx:latest\": list services: registry unreachable"
    );
}

/// Go: `TestRefresher_EvaluateImages_ClassifiesLikeAService`
#[tokio::test]
async fn images_classify_as_services_do() {
    let mut checker = FakeChecker::answering([
        ("ctr-pinned", check(STATE_SEMVER_PINNED, "")),
        ("ctr-stale", check(STATE_UPDATE_AVAILABLE, "sha256:new")),
    ]);
    checker.target_errors.insert(
        "ctr-broken".to_owned(),
        CheckError::ListServices("parse image ref".to_owned()),
    );
    let ids = ["ctr-pinned", "ctr-stale", "ctr-other", "ctr-broken"];
    let targets: Vec<CheckTarget> = ids
        .iter()
        .map(|id| CheckTarget {
            id: (*id).to_owned(),
            image_ref: "redis:7".to_owned(),
            ..CheckTarget::default()
        })
        .collect();
    let never = service_kit::tokio_util::sync::CancellationToken::new();
    let stops = crate::image::check::SweepStops {
        admission: &never,
        cutoff: &never,
    };
    let evaluations: Vec<_> = evaluate_images(&checker, &targets, stops)
        .await
        .into_iter()
        .map(|evaluation| evaluation.expect("nothing stops the sweep"))
        .collect();
    let classes: Vec<Option<EligibilityClass>> = evaluations
        .iter()
        .map(|evaluation| evaluation.as_ref().ok().map(|evaluation| evaluation.class))
        .collect();
    assert_eq!(
        classes,
        [
            Some(EligibilityClass::Pinned),
            Some(EligibilityClass::Eligible),
            Some(EligibilityClass::NotEligible),
            None
        ]
    );
    let error = evaluations[3]
        .as_ref()
        .expect_err("the check's own failure");
    assert!(error.to_string().ends_with("parse image ref"), "{error}");
    assert_eq!(checker.calls(), 0);
    assert_eq!(checker.image_checks.lock().expect("lock").len(), ids.len());
}

/// An eligible evaluation of `sha256:new`.
fn eligible() -> Evaluation {
    Evaluation {
        check: check(STATE_UPDATE_AVAILABLE, "sha256:new"),
        class: EligibilityClass::Eligible,
    }
}

/// A refresher over a fresh database dispatching through `dispatch`, announcing on `bus`.
async fn applying(
    dispatch: crate::maintenance::testing::FakeDispatch,
    bus: Option<crate::eventbus::Bus>,
) -> (
    sqlx::SqlitePool,
    Refresher,
    std::sync::Arc<crate::maintenance::testing::FakeDispatch>,
) {
    let db = crate::db::testing::memory().await;
    let dispatch = std::sync::Arc::new(dispatch);
    let refresher = Refresher::new(RefresherParts {
        db: db.clone(),
        checker: std::sync::Arc::new(FakeChecker::default()),
        dispatch: std::sync::Arc::clone(&dispatch) as std::sync::Arc<dyn Dispatch>,
        bus,
        metrics: std::sync::Arc::new(crate::metrics::Noop),
        clock: crate::hub::testing::test_clock(),
    });
    (db, refresher, dispatch)
}

/// A manual caller, as the route's.
fn roberto() -> Origin<'static> {
    Origin::Caller(crate::dispatcher::Caller {
        actor: "roberto".to_owned(),
        trigger: crate::audit::Trigger::Manual,
        run_id: String::new(),
    })
}

/// The one event `events` holds now.
fn only_event(events: &mut crate::eventbus::Subscription) -> crate::eventbus::EventType {
    events.try_recv().expect("an announcement").event_type
}

/// Go: `TestRefresher_Apply_Success`: the dispatch, `applied` with the new digest, and the
/// announcement.
#[tokio::test]
async fn an_applied_refresh_records_and_announces_it() {
    let bus = crate::eventbus::Bus::new();
    let mut events = bus.subscribe();
    let (_db, refresher, dispatch) = applying(
        crate::maintenance::testing::FakeDispatch::succeeding(),
        Some(bus),
    )
    .await;
    let applied = refresher
        .apply(
            roberto(),
            &service("svc-1", Some("agent-1")),
            &eligible(),
            "roberto",
        )
        .await;
    assert!(applied.error.is_none(), "{:?}", applied.error);
    assert_eq!(applied.result.outcome, "applied");
    assert_eq!(applied.result.new_digest, "sha256:new");
    let sent = dispatch.sent();
    assert_eq!(sent.len(), 1);
    assert_eq!(
        sent[0].action,
        runhold_protocol::wire::ActionType::ServiceDigestRefreshPinned
    );
    assert_eq!(sent[0].params["digest"], "sha256:new");
    assert_eq!(
        sent[0].params["expected_ref"], "docker.io/library/nginx:latest",
        "pinned to the reference the evaluation checked"
    );
    assert_eq!(
        sent[0].params["expected_old_digest"], "",
        "a spec that pinned no digest is expected to pin none"
    );
    assert_eq!(
        sent[0].intent_params,
        Some(crate::db::repo::action_lifecycle::IntentParams {
            digest: "sha256:new".to_owned(),
            expected_ref: "docker.io/library/nginx:latest".to_owned(),
        }),
        "the intent keeps what was asked, against the normalized spec reference"
    );
    assert_eq!(
        only_event(&mut events),
        crate::eventbus::EventType::DigestRefreshApplied
    );
}

/// Go: `TestRefresher_Apply_DispatcherError_RecordsFailedOutcome`: the dispatch's own error is
/// the apply's, the outcome `failed` with no digest, announced as a failure.
#[tokio::test]
async fn a_dispatch_error_is_a_failed_refresh() {
    let bus = crate::eventbus::Bus::new();
    let mut events = bus.subscribe();
    let (_db, refresher, _) = applying(
        crate::maintenance::testing::FakeDispatch::answering(|_| {
            Err(crate::dispatcher::DispatchError::Store(
                "agent unreachable".to_owned(),
            ))
        }),
        Some(bus),
    )
    .await;
    let applied = refresher
        .apply(
            roberto(),
            &service("svc-1", Some("agent-1")),
            &eligible(),
            "roberto",
        )
        .await;
    let error = applied.error.expect("the dispatch failed");
    assert!(matches!(
        error.source,
        crate::dispatcher::DispatchError::Store(_)
    ));
    assert_eq!(
        error.to_string(),
        "dispatch digest refresh for service \"svc-1\": agent unreachable"
    );
    assert_eq!(applied.result.outcome, "failed");
    assert_eq!(applied.result.new_digest, "");
    assert_eq!(
        only_event(&mut events),
        crate::eventbus::EventType::DigestRefreshFailed
    );
}

/// Go: `TestRefresher_Apply_AgentReportedFailure_RecordsFailedOutcome`
#[tokio::test]
async fn an_agent_failure_is_a_failed_refresh() {
    let (_db, refresher, _) = applying(
        crate::maintenance::testing::FakeDispatch::answering(|_| {
            Ok(ActionResultPayload {
                status: runhold_protocol::wire::ActionStatus::Failure,
                ..crate::maintenance::testing::success(None)
            })
        }),
        None,
    )
    .await;
    let applied = refresher
        .apply(
            roberto(),
            &service("svc-1", Some("agent-1")),
            &eligible(),
            "roberto",
        )
        .await;
    assert!(applied.error.is_none());
    assert_eq!(applied.result.outcome, "failed");
    assert_eq!(applied.result.new_digest, "");
}

/// Go: `TestRefresher_Apply_AgentTimeout_RecordsTimeoutOutcome`: an agent that stopped answering
/// says nothing about whether the mutation ran, so the history row says `timeout` and records no
/// digest.
#[tokio::test]
async fn an_agent_timeout_is_a_timeout_with_no_digest() {
    let (db, refresher, _) = applying(
        crate::maintenance::testing::FakeDispatch::answering(|_| {
            Err(crate::dispatcher::DispatchError::AgentTimeout)
        }),
        None,
    )
    .await;
    let applied = refresher
        .apply(
            roberto(),
            &service("svc-1", Some("agent-1")),
            &eligible(),
            "roberto",
        )
        .await;
    assert_eq!(
        applied.result.outcome,
        crate::maintenance::model::OUTCOME_TIMEOUT
    );
    let runs = crate::db::repo::image_update_history::list_image_update_runs_by_target(
        &db, "service", "svc-1",
    )
    .await
    .expect("the history");
    assert_eq!(runs.len(), 1);
    assert_eq!(runs[0].outcome, crate::maintenance::model::OUTCOME_TIMEOUT);
    assert_eq!(runs[0].new_digest, None, "no digest for an unknown outcome");
}

/// A run cancelled before its refresh is dispatched sends nothing and records nothing: no
/// `timeout` row for a refresh that never left, which the problems list would show.
#[tokio::test]
async fn a_refresh_cancelled_before_its_dispatch_records_nothing() {
    let (db, refresher, dispatch) = applying(
        crate::maintenance::testing::FakeDispatch::succeeding(),
        None,
    )
    .await;
    let cancel = service_kit::tokio_util::sync::CancellationToken::new();
    cancel.cancel();
    let applied = refresher
        .apply_until(
            roberto(),
            &service("svc-1", Some("agent-1")),
            &eligible(),
            "roberto",
            &cancel,
            false,
        )
        .await;
    assert!(dispatch.sent().is_empty(), "nothing is sent");
    assert!(
        matches!(
            applied.error.as_ref().map(|error| &error.source),
            Some(crate::dispatcher::DispatchError::NotSent)
        ),
        "{:?}",
        applied.error
    );
    let runs = crate::db::repo::image_update_history::list_image_update_runs_by_target(
        &db, "service", "svc-1",
    )
    .await
    .expect("the history");
    assert!(runs.is_empty(), "{runs:?}");
}

/// A dispatcher answering a Compose result of `determination`, `status` and `exit_code`.
fn compose_answer(
    status: runhold_protocol::wire::ActionStatus,
    exit_code: i64,
) -> crate::maintenance::testing::FakeDispatch {
    crate::maintenance::testing::FakeDispatch::answering(move |_| {
        Ok(ActionResultPayload {
            status: status.clone(),
            compose_refresh: Some(runhold_protocol::wire::ComposeRefreshResult {
                version: runhold_protocol::wire::COMPOSE_REFRESH_RESULT_VERSION,
                determination: "unchanged".to_owned(),
                exit_code,
                ..runhold_protocol::wire::ComposeRefreshResult::default()
            }),
            ..crate::maintenance::testing::success(None)
        })
    })
}

/// Go: `TestRefresher_Apply_ComposeNothingToDo_RecordsSkipped`: a success whose terminal state
/// says nothing changed is `skipped`, announced as one.
#[tokio::test]
async fn an_unchanged_compose_answer_is_skipped() {
    let bus = crate::eventbus::Bus::new();
    let mut events = bus.subscribe();
    let (_db, refresher, _) = applying(
        compose_answer(runhold_protocol::wire::ActionStatus::Success, 0),
        Some(bus),
    )
    .await;
    let applied = refresher
        .apply(
            roberto(),
            &service("svc-1", Some("agent-1")),
            &eligible(),
            "roberto",
        )
        .await;
    assert!(applied.error.is_none());
    assert_eq!(
        applied.result.outcome,
        crate::maintenance::model::OUTCOME_SKIPPED
    );
    assert_eq!(applied.result.new_digest, "");
    assert_eq!(
        only_event(&mut events),
        crate::eventbus::EventType::DigestRefreshSkipped
    );
}

/// Go: `TestRefresher_Apply_ComposeUnchangedAfterAFailedCommand_RecordsFailed`: the same
/// determination after a failed command is the proof it changed nothing.
#[tokio::test]
async fn an_unchanged_compose_answer_after_a_failed_command_is_failed() {
    let (_db, refresher, _) = applying(
        compose_answer(runhold_protocol::wire::ActionStatus::Failure, 1),
        None,
    )
    .await;
    let applied = refresher
        .apply(
            roberto(),
            &service("svc-1", Some("agent-1")),
            &eligible(),
            "roberto",
        )
        .await;
    assert_eq!(
        applied.result.outcome,
        crate::maintenance::model::OUTCOME_FAILED
    );
}

/// Go: `TestRefresher_RecordSkip_InsertsSkippedHistoryRow`
#[tokio::test]
async fn a_recorded_skip_is_one_skipped_row() {
    let (db, refresher, dispatch) = applying(
        crate::maintenance::testing::FakeDispatch::succeeding(),
        None,
    )
    .await;
    let evaluation = Evaluation {
        check: CheckResult::default(),
        class: EligibilityClass::NoRemoteDigest,
    };
    refresher
        .record_skip(&service("svc-1", Some("agent-1")), &evaluation, "scheduler")
        .await
        .expect("record the skip");
    let runs = crate::db::repo::image_update_history::list_image_update_runs_by_target(
        &db, "service", "svc-1",
    )
    .await
    .expect("the history");
    assert_eq!(runs.len(), 1);
    assert_eq!(runs[0].outcome, "skipped");
    assert!(dispatch.sent().is_empty(), "a skip never dispatches");
}
