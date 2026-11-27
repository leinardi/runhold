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
 *
 */

//! What the action and removal tests share: an admin caller, the auditors (one that records, one
//! whose store is down), the projector that answers `safe`, the accepted and refused bodies, and
//! the removal cases every removable kind shares (`resourceremovetest`'s `Remove_*`).

use std::future::Future;
use std::sync::Arc;

use http::header::LOCATION;
use sqlx::SqlitePool;

use super::resources::projector;
use super::{FakePresence, Read, answer_once, audit_rows, idle_hub, read, reader, served};
use crate::api::common::inspect::Reader;
use crate::api::common::{Mutation, ProtectLabel, Response};
use crate::audit::Auditor;
use crate::auth::identity::{Identity, Role, Source};
use crate::db::stamp;
use crate::db::testing::memory;
use crate::hub::testing::test_clock;
use crate::inventory::consumers::Projector;
use crate::inventory::consumers::testing::FakeSessions;

/// The agent every removal fixture belongs to, live and holding cluster authority in
/// [`safe_projector`] (`resourceremovetest.AgentID`).
pub(crate) const AGENT: &str = "agent-1";

/// The session [`safe_projector`]'s coverage is recorded under (`coveredSession`).
const COVERED_SESSION: &str = "session-covered";

/// The label blob that makes a removal an override (`protectLabels`).
pub(crate) const PROTECTED: &str = r#"{"runhold.prune.protect":"true"}"#;

/// The admin the tests act as (`newAdminCtx`).
pub(crate) fn admin() -> Identity {
    Identity {
        actor: "test-admin".to_owned(),
        role: Role::Admin,
        source: Source::ApiToken,
    }
}

/// `identity`'s action, honoring the protect label.
pub(crate) const fn honoring(identity: &Identity) -> Mutation<'_> {
    Mutation {
        identity: Some(identity),
        protect: ProtectLabel::Honor,
    }
}

/// `identity`'s action, overriding the protect label (`X-Runhold-Override: true`).
pub(crate) const fn overriding(identity: &Identity) -> Mutation<'_> {
    Mutation {
        identity: Some(identity),
        protect: ProtectLabel::Override,
    }
}

/// An auditor writing to `db` (`audittest.Recorder`, the rows read back from the database).
pub(crate) fn auditor(db: &SqlitePool) -> Auditor {
    Auditor::new(db.clone(), None, None)
}

/// An auditor whose store is down: every write fails (`Recorder{FailWith: …}`).
pub(crate) async fn failing_auditor() -> Auditor {
    let closed = memory().await;
    closed.close().await;
    Auditor::new(closed, None, None)
}

/// Enrolls `agent_id` as an online manager (`resourceremovetest.seed`'s agent).
pub(crate) async fn enroll_manager(db: &SqlitePool, agent_id: &str) {
    crate::hub::testing::enroll(db, agent_id, agent_id).await;
    sqlx::query("UPDATE agents SET swarm_role = 'manager', status = 'online' WHERE agent_id = ?")
        .bind(agent_id)
        .execute(db)
        .await
        .expect("the agent is a manager");
}

/// A projector answering `safe` for what [`AGENT`] owns (`SafeProjector`): its complete
/// coverage of every kind recorded under the session it is live on, and the cluster authority it
/// holds. The agent must be enrolled.
pub(crate) async fn safe_projector(db: &SqlitePool) -> Projector {
    let now = stamp::rfc3339(test_clock().now());
    for kind in [
        "container",
        "service",
        "network",
        "volume",
        "config",
        "secret",
    ] {
        sqlx::query(
            "INSERT INTO inventory_coverage (agent_id, kind, session_id, generation, complete, \
             collected_at) VALUES (?, ?, ?, 1, 1, ?)",
        )
        .bind(AGENT)
        .bind(kind)
        .bind(COVERED_SESSION)
        .bind(&now)
        .execute(db)
        .await
        .expect("seed coverage");
    }
    // Every agent publishes its Compose declarations; this one's are complete and empty.
    sqlx::query(
        "INSERT INTO compose_declaration_coverage (agent_id, session_id, generation, complete, \
         collected_at, updated_at) VALUES (?, ?, 1, 1, ?, ?)",
    )
    .bind(AGENT)
    .bind(COVERED_SESSION)
    .bind(&now)
    .bind(&now)
    .execute(db)
    .await
    .expect("seed compose declarations");
    let sessions = Arc::new(FakeSessions::default());
    sessions.set(AGENT, COVERED_SESSION);
    sessions.set_authority(AGENT);
    projector(db, sessions)
}

/// A reader whose router sees `presence` and whose hub no agent connects to: a dispatch it lets
/// through fails to reach anyone.
pub(crate) fn unreachable_reader(db: &SqlitePool, presence: FakePresence) -> Reader {
    reader(db, idle_hub(db), presence)
}

/// The rows of `action` in the audit log, oldest first: their target, node and actor.
pub(crate) async fn audited(
    db: &SqlitePool,
    action: &str,
) -> Vec<(String, Option<String>, String)> {
    sqlx::query_as(
        "SELECT target_id, node_id, actor FROM audit_events WHERE action = ? ORDER BY id",
    )
    .bind(action)
    .fetch_all(db)
    .await
    .expect("the audit log reads")
}

/// A 202 for an action handed to an agent, field by field and with its `Location`
/// (`apitest.RequireActionAccepted`): its operation.
pub(crate) async fn assert_accepted(response: Response, message: &str) -> String {
    let location = response
        .headers()
        .get(LOCATION)
        .and_then(|value| value.to_str().ok())
        .unwrap_or_default()
        .to_owned();
    let answer = read(response).await;
    assert_eq!(answer.status, 202, "{}", answer.body);
    let body = answer.json();
    let operation_id = body["operationId"].as_str().unwrap_or_default().to_owned();
    assert!(
        !operation_id.is_empty(),
        "the 202 names no operation: {body}"
    );
    assert_eq!(body["status"], "accepted", "{body}");
    assert_eq!(body["message"], message, "{body}");
    assert_eq!(location, format!("/api/audit/{operation_id}"));
    operation_id
}

/// An error answer of `status` with `code` and `message` (`apitest.RequireActionFailure`).
pub(crate) fn assert_refused(answer: &Read, status: u16, code: &str, message: &str) {
    assert_eq!(answer.status, status, "{}", answer.body);
    let body = answer.json();
    assert_eq!(
        (body["code"].as_str(), body["message"].as_str()),
        (Some(code), Some(message)),
        "{body}"
    );
}

/// One removable kind, as [`removal_conformance`] drives it (`resourceremovetest.Kind`).
pub(crate) trait RemovalKind {
    /// The kind's handlers.
    type Handler;
    /// The prefix of the seeded IDs (`IDPrefix`).
    const ID_PREFIX: &'static str;
    /// The removal's audited action.
    const ACTION: &'static str;
    /// Whether the kind lives in the Raft store, so its removal needs a confirmed manager.
    const MANAGER_ONLY: bool;

    /// The handlers over `db`, recording no override.
    fn handler(db: &SqlitePool, projector: Projector, reader: Reader) -> Self::Handler;

    /// `handler` recording overrides with `auditor`.
    fn with_auditor(handler: Self::Handler, auditor: Auditor) -> Self::Handler;

    /// Seeds one resource `id` owned by [`AGENT`], with `labels`.
    fn seed(db: &SqlitePool, id: &str, labels: Option<&str>) -> impl Future<Output = ()>;

    /// Removes `id` as `mutation` asks.
    fn remove(
        handler: &Self::Handler,
        mutation: Mutation<'_>,
        id: &str,
    ) -> impl Future<Output = Response>;

    /// The target an override event names for `id` (`AuditTargetID`).
    fn audit_target(id: &str) -> String {
        id.to_owned()
    }
}

/// `K`'s handlers over `db`, recording overrides with `auditor` when one is given.
fn handler_for<K: RemovalKind>(
    db: &SqlitePool,
    projector: Projector,
    reader: Reader,
    auditor: Option<Auditor>,
) -> K::Handler {
    let handler = K::handler(db, projector, reader);
    match auditor {
        Some(auditor) => K::with_auditor(handler, auditor),
        None => handler,
    }
}

/// The removal cases every removable kind shares (`resourceremovetest.Run`'s `Remove_*`).
pub(crate) async fn removal_conformance<K: RemovalKind>() {
    refused_removals::<K>().await;
    protect_label_removals::<K>().await;
}

/// `Remove_NotFound`, `Remove_UnknownSafetyIsRefused` and, for a Raft-store kind, the two
/// refusals without a confirmed manager.
async fn refused_removals<K: RemovalKind>() {
    let admin = admin();
    let authority = || FakePresence::authority(AGENT);

    // Remove_NotFound.
    let db = memory().await;
    enroll_manager(&db, AGENT).await;
    let handler = handler_for::<K>(
        &db,
        super::resources::sessionless_projector(&db),
        unreachable_reader(&db, authority()),
        None,
    );
    let answer = read(K::remove(&handler, honoring(&admin), "nonexistent").await).await;
    assert_eq!(answer.status, 404, "Remove_NotFound: {}", answer.body);

    // Remove_UnknownSafetyIsRefused: no session evidence, so the answer is unknown, which is not
    // a weaker safe.
    let db = memory().await;
    enroll_manager(&db, AGENT).await;
    let id = format!("{}-1", K::ID_PREFIX);
    K::seed(&db, &id, None).await;
    let handler = handler_for::<K>(
        &db,
        super::resources::sessionless_projector(&db),
        unreachable_reader(&db, authority()),
        None,
    );
    let answer = read(K::remove(&handler, honoring(&admin), &id).await).await;
    assert_eq!(
        (answer.status, answer.code()),
        (409, "safety_unknown".to_owned()),
        "Remove_UnknownSafetyIsRefused"
    );
    assert_eq!(
        audit_rows(&db).await,
        0,
        "a refused removal reached an agent"
    );

    if K::MANAGER_ONLY {
        // Remove_WithoutAConfirmedManagerIsRefused, then
        // Remove_WithAnUnconfirmedClaimantIsRefused: the claim a read accepts is not enough.
        for presence in [FakePresence::default(), FakePresence::claimant(AGENT)] {
            let db = memory().await;
            enroll_manager(&db, AGENT).await;
            K::seed(&db, &id, None).await;
            let handler = handler_for::<K>(
                &db,
                safe_projector(&db).await,
                unreachable_reader(&db, presence.clone()),
                None,
            );
            let answer = read(K::remove(&handler, honoring(&admin), &id).await).await;
            assert_eq!(
                (answer.status, answer.code()),
                (502, "no_manager".to_owned()),
                "{presence:?}"
            );
            assert_eq!(
                audit_rows(&db).await,
                0,
                "an unroutable removal reached an agent"
            );
        }
    }
}

/// `Remove_ProtectedWithoutOverrideIsRefused` and `Remove_OverrideIsAudited`.
async fn protect_label_removals<K: RemovalKind>() {
    let admin = admin();
    let authority = || FakePresence::authority(AGENT);
    // Remove_ProtectedWithoutOverrideIsRefused: and a refusal records no override.
    let db = memory().await;
    enroll_manager(&db, AGENT).await;
    let protected_id = format!("{}-protected", K::ID_PREFIX);
    K::seed(&db, &protected_id, Some(PROTECTED)).await;
    let handler = handler_for::<K>(
        &db,
        safe_projector(&db).await,
        unreachable_reader(&db, authority()),
        Some(auditor(&db)),
    );
    let answer = read(K::remove(&handler, honoring(&admin), &protected_id).await).await;
    assert_eq!(
        (answer.status, answer.code()),
        (409, "protected".to_owned()),
        "Remove_ProtectedWithoutOverrideIsRefused"
    );
    assert_eq!(
        audit_rows(&db).await,
        0,
        "a refused removal recorded something"
    );

    // Remove_OverrideIsAudited: the override leaves exactly one prune.protect_override event.
    let db = memory().await;
    enroll_manager(&db, AGENT).await;
    let (fixture, mut clients) = served(&db, &[AGENT]).await;
    let asked = answer_once(clients.remove(0), Vec::new());
    let override_id = format!("{}-override", K::ID_PREFIX);
    K::seed(&db, &override_id, Some(PROTECTED)).await;
    let handler = handler_for::<K>(
        &db,
        safe_projector(&db).await,
        reader(&db, fixture.hub.clone(), authority()),
        Some(auditor(&db)),
    );
    let answer = read(K::remove(&handler, overriding(&admin), &override_id).await).await;
    assert_eq!(
        answer.status, 202,
        "Remove_OverrideIsAudited: {}",
        answer.body
    );
    assert_eq!(asked.await.expect("the agent answered").action, K::ACTION);
    let overrides = audited(&db, "prune.protect_override").await;
    assert_eq!(overrides.len(), 1, "{overrides:?}");
    assert_eq!(overrides[0].0, K::audit_target(&override_id));
}
