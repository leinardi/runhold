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

//! `POST /api/services/{id}/refresh-digest` (`actions_test.go`'s `TestRefreshDigest_*` and
//! `TestRefreshHistory_Decision_Applied`).

use std::sync::Arc;

use runhold_protocol::labels::Defaults;
use sqlx::SqlitePool;

use super::super::Handler;
use crate::api::testing::actions::{admin, honoring, overriding, unreachable_reader};
use crate::api::testing::{FakePresence, answer_once, read, reader, served};
use crate::db::repo::image_update_history::list_image_update_runs_by_target;
use crate::db::testing::memory;
use crate::hub::testing::{self, test_clock};
use crate::image::check::CheckResult;
use crate::image::checkmodel::{
    FAILURE_CLASS_DIGEST_ONLY_PINNED, REASON_RUNNING_DIGEST_UNKNOWN, STATE_AUTH_FAILED,
    STATE_FORBIDDEN, STATE_MANIFEST_MISMATCH, STATE_MONITOR, STATE_PINNED, STATE_REGISTRY_ERROR,
    STATE_SEMVER_PINNED, STATE_UNKNOWN, STATE_UPDATE_AVAILABLE,
};
use crate::maintenance::refresh::{Checker, Dispatch};
use crate::maintenance::testing::{FakeChecker, FakeDispatch, refresher};

/// Seeds `service_id` on `agent_id`'s node, running `digest` (`setupActionDBWithDigest`).
async fn seed(db: &SqlitePool, agent_id: &str, service_id: &str, digest: &str) {
    testing::enroll(db, agent_id, "test-host").await;
    sqlx::query(
        "INSERT INTO services (service_id, agent_id, name, mode, image_ref, image_digest, \
         collected_at) VALUES (?, ?, ?, 'replicated', 'nginx:latest', ?, '2026-11-20T10:00:00Z')",
    )
    .bind(service_id)
    .bind(agent_id)
    .bind(service_id)
    .bind(digest)
    .execute(db)
    .await
    .expect("seed service");
}

/// A checker answering `result` for every service (`fakeImageChecker`).
fn answering(service_id: &'static str, result: CheckResult) -> Arc<dyn Checker> {
    Arc::new(FakeChecker::answering([(service_id, result)]))
}

/// A check of `state` resolving `remote`.
fn check(state: &str, remote: &str) -> CheckResult {
    CheckResult {
        update_state: state.to_owned(),
        remote_digest: remote.to_owned(),
        ..CheckResult::default()
    }
}

/// The handlers over `db`, checking with `checker` and dispatching through `dispatch`, nobody
/// reachable for anything else.
fn handler(db: &SqlitePool, checker: Arc<dyn Checker>, dispatch: Arc<dyn Dispatch>) -> Handler {
    Handler::new(
        db.clone(),
        Defaults::default(),
        unreachable_reader(db, FakePresence::no_sessions()),
        test_clock(),
    )
    .with_refresher(refresher(db, checker, dispatch))
}

/// The handlers over `db` dispatching to `agent_id`'s live session, which answers one success.
async fn live(
    db: &SqlitePool,
    agent_id: &str,
    checker: Arc<dyn Checker>,
) -> (Handler, crate::hub::testing::Fixture) {
    let (fixture, mut clients) = served(db, &[agent_id]).await;
    let _answered = answer_once(clients.remove(0), Vec::new());
    let dispatcher = crate::api::testing::dispatcher(db, fixture.hub.clone());
    let handler = Handler::new(
        db.clone(),
        Defaults::default(),
        reader(db, fixture.hub.clone(), FakePresence::no_sessions()),
        test_clock(),
    )
    .with_refresher(refresher(db, checker, Arc::new(dispatcher)));
    (handler, fixture)
}

/// Go: `TestRefreshDigest_HappyPath`
#[tokio::test]
async fn an_eligible_service_is_refreshed() {
    let db = memory().await;
    seed(
        &db,
        "agent-refresh-happy",
        "svc-refresh-happy",
        "sha256:old",
    )
    .await;
    let (handler, _fixture) = live(
        &db,
        "agent-refresh-happy",
        answering(
            "svc-refresh-happy",
            check(STATE_UPDATE_AVAILABLE, "sha256:new"),
        ),
    )
    .await;
    let answer = read(
        handler
            .refresh_digest(honoring(&admin()), "svc-refresh-happy")
            .await,
    )
    .await;
    assert_eq!(answer.status, 202, "{}", answer.body);
}

/// Go: `TestRefreshDigest_RegistryFailure_NeverOverrideEligible`: a registry failure is never
/// lifted by the override.
#[tokio::test]
async fn a_registry_failure_is_never_override_eligible() {
    for state in [
        STATE_AUTH_FAILED,
        STATE_FORBIDDEN,
        STATE_REGISTRY_ERROR,
        STATE_MANIFEST_MISMATCH,
    ] {
        let db = memory().await;
        seed(&db, "agent-1", "svc-1", "sha256:old").await;
        let result = CheckResult {
            failure_class: state.to_owned(),
            ..check(state, "")
        };
        let handler = handler(
            &db,
            answering("svc-1", result),
            Arc::new(FakeDispatch::succeeding()),
        );
        let identity = admin();
        for with_override in [false, true] {
            let mutation = if with_override {
                overriding(&identity)
            } else {
                honoring(&identity)
            };
            let answer = read(handler.refresh_digest(mutation, "svc-1").await).await;
            assert_eq!(answer.status, 409, "{state} override={with_override}");
            assert_eq!(answer.code(), "not_override_eligible", "{state}");
        }
    }
}

/// Go: `TestRefreshDigest_Override_Pinned_Dispatched` and
/// `TestRefreshDigest_Override_Monitor_Dispatched`: the override's forced check lifts the
/// semver-pinned and monitor gates, and the refresh is dispatched.
#[tokio::test]
async fn an_override_dispatches_past_the_policy_gates() {
    for state in [STATE_SEMVER_PINNED, STATE_MONITOR] {
        let db = memory().await;
        seed(&db, "agent-1", "svc-1", "sha256:old").await;
        let (handler, _fixture) = live(
            &db,
            "agent-1",
            answering("svc-1", check(state, "sha256:forced")),
        )
        .await;
        let answer = read(handler.refresh_digest(overriding(&admin()), "svc-1").await).await;
        assert_eq!(answer.status, 202, "{state}: {}", answer.body);
    }
}

/// QA-172 (Q-1): a service whose running digest could not be read is refused, with and without
/// the override, saying nothing was compared. Nothing is dispatched and, as for every refusal
/// before dispatch, nothing is recorded: no history row, no audit row.
#[tokio::test]
async fn an_unknown_running_digest_is_refused_even_with_override() {
    for with_override in [false, true] {
        let db = memory().await;
        seed(&db, "agent-1", "svc-1", "").await;
        let result = CheckResult {
            reason: REASON_RUNNING_DIGEST_UNKNOWN.to_owned(),
            ..check(STATE_UNKNOWN, "sha256:new")
        };
        let dispatch = Arc::new(FakeDispatch::succeeding());
        let handler = handler(
            &db,
            answering("svc-1", result),
            Arc::clone(&dispatch) as Arc<dyn Dispatch>,
        );
        let identity = admin();
        let mutation = if with_override {
            overriding(&identity)
        } else {
            honoring(&identity)
        };
        let answer = read(handler.refresh_digest(mutation, "svc-1").await).await;
        assert_eq!(answer.status, 409, "override={with_override}");
        assert_eq!(answer.code(), "running_digest_unknown");
        assert!(
            answer.body.contains(REASON_RUNNING_DIGEST_UNKNOWN),
            "{}",
            answer.body
        );
        assert!(dispatch.sent().is_empty(), "override={with_override}");
        let runs = list_image_update_runs_by_target(&db, "service", "svc-1")
            .await
            .expect("the history");
        assert!(runs.is_empty(), "override={with_override}: {runs:?}");
        let audited: i64 = sqlx::query_scalar("SELECT COUNT(*) FROM audit_events")
            .fetch_one(&db)
            .await
            .expect("count audit rows");
        assert_eq!(audited, 0, "override={with_override}");
    }
}

/// Go: `TestRefreshDigest_Override_DigestOnlyPinned_Rejected`
#[tokio::test]
async fn a_digest_only_pin_has_no_target_even_with_override() {
    let db = memory().await;
    seed(&db, "agent-1", "svc-1", "sha256:running").await;
    let result = CheckResult {
        failure_class: FAILURE_CLASS_DIGEST_ONLY_PINNED.to_owned(),
        ..check(STATE_PINNED, "")
    };
    let dispatch = Arc::new(FakeDispatch::succeeding());
    let handler = handler(
        &db,
        answering("svc-1", result),
        Arc::clone(&dispatch) as Arc<dyn Dispatch>,
    );
    let answer = read(handler.refresh_digest(overriding(&admin()), "svc-1").await).await;
    assert_eq!(answer.status, 409);
    assert_eq!(answer.code(), "digest_only_pinned");
    assert!(dispatch.sent().is_empty());
}

/// Go: `TestRefreshDigest_FailureClass_PropagatedToHistory`: an overridden monitor service whose
/// registry could not resolve a digest is skipped, its check's failure class kept in history.
#[tokio::test]
async fn a_skip_keeps_the_check_s_failure_class() {
    let db = memory().await;
    seed(&db, "agent-1", "svc-1", "sha256:running").await;
    let result = CheckResult {
        failure_class: "registry_timeout".to_owned(),
        ..check(STATE_MONITOR, "")
    };
    let handler = handler(
        &db,
        answering("svc-1", result),
        Arc::new(FakeDispatch::succeeding()),
    );
    let answer = read(handler.refresh_digest(overriding(&admin()), "svc-1").await).await;
    assert_eq!(answer.status, 409);
    assert_eq!(answer.code(), "no_remote_digest");
    let runs = list_image_update_runs_by_target(&db, "service", "svc-1")
        .await
        .expect("the history");
    assert_eq!(runs.len(), 1);
    assert_eq!(runs[0].failure_class.as_deref(), Some("registry_timeout"));
}

/// Go: `TestRefreshHistory_Decision_Applied`: the applied refresh's history row, filed under the
/// generic identity with `serviceId` beside it.
#[tokio::test]
async fn an_applied_refresh_reads_as_applied_in_its_history() {
    let db = memory().await;
    seed(&db, "agent-1", "svc-1", "sha256:old").await;
    let (handler, _fixture) = live(
        &db,
        "agent-1",
        answering("svc-1", check(STATE_UPDATE_AVAILABLE, "sha256:new")),
    )
    .await;
    let answer = read(handler.refresh_digest(honoring(&admin()), "svc-1").await).await;
    assert_eq!(answer.status, 202, "{}", answer.body);
    let history = read(handler.refresh_history("svc-1").await).await;
    let item = &history.json()["items"][0];
    assert_eq!(item["targetType"], "service", "{item}");
    assert_eq!(item["targetId"], "svc-1", "{item}");
    assert_eq!(item["serviceId"], "svc-1", "{item}");
    assert!(
        item["targetName"]
            .as_str()
            .is_some_and(|name| !name.is_empty()),
        "{item}"
    );
    assert_eq!(item["outcome"], "applied", "{item}");
    assert_eq!(item["decision"], "applied", "{item}");
}

/// Go: `TestRefreshDigest_Pinned_KeepsItsAnswers`: a semver pin is a gate the override lifts, a
/// digest pin has no tag to follow, and neither dispatches.
#[tokio::test]
async fn a_pinned_service_keeps_its_answers() {
    for (state, code) in [
        (STATE_SEMVER_PINNED, "policy_blocked"),
        (STATE_PINNED, "not_eligible"),
    ] {
        let db = memory().await;
        seed(&db, "agent-1", "svc-1", "sha256:running").await;
        let dispatch = Arc::new(FakeDispatch::succeeding());
        let handler = handler(
            &db,
            answering("svc-1", check(state, "")),
            Arc::clone(&dispatch) as Arc<dyn Dispatch>,
        );
        let answer = read(handler.refresh_digest(honoring(&admin()), "svc-1").await).await;
        assert_eq!(answer.status, 409, "{state}");
        assert_eq!(answer.code(), code, "{state}");
        assert!(dispatch.sent().is_empty(), "{state}");
    }
}

/// A service redeployed since its check is refused by the agent's pin: a 409 naming it, never a
/// 500, since nothing was sent to the engine.
#[tokio::test]
async fn a_service_redeployed_since_its_check_is_a_conflict() {
    let db = memory().await;
    seed(
        &db,
        "agent-refresh-moved",
        "svc-refresh-moved",
        "sha256:old",
    )
    .await;
    let (fixture, mut clients) = served(&db, &["agent-refresh-moved"]).await;
    let _refused = crate::api::testing::fail_once(
        clients.remove(0),
        runhold_protocol::wire::ErrorCode::SpecChanged,
        "spec image changed",
    );
    let dispatcher = crate::api::testing::dispatcher(&db, fixture.hub.clone());
    let handler = Handler::new(
        db.clone(),
        Defaults::default(),
        reader(&db, fixture.hub.clone(), FakePresence::no_sessions()),
        test_clock(),
    )
    .with_refresher(refresher(
        &db,
        answering(
            "svc-refresh-moved",
            check(STATE_UPDATE_AVAILABLE, "sha256:new"),
        ),
        Arc::new(dispatcher),
    ));
    let answer = read(
        handler
            .refresh_digest(honoring(&admin()), "svc-refresh-moved")
            .await,
    )
    .await;
    assert_eq!(answer.status, 409, "{}", answer.body);
    assert!(answer.body.contains("spec_changed"), "{}", answer.body);
}
