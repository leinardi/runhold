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

//! `api/networks`'s removal (`remove_test.go`, `override_test.go`) and the cases every
//! removable kind shares.

use sqlx::SqlitePool;

use super::super::Handler;
use crate::api::common::inspect::Reader;
use crate::api::common::{Mutation, Response};
use crate::api::testing::actions::{
    AGENT, PROTECTED, RemovalKind, admin, audited, auditor, enroll_manager, failing_auditor,
    honoring, overriding, removal_conformance, safe_projector, unreachable_reader,
};
use crate::api::testing::resources::sessionless_projector;
use crate::api::testing::{FakePresence, answer_once, audit_rows, read, reader, served};
use crate::audit::Auditor;
use crate::db::stamp;
use crate::db::testing::memory;
use crate::hub::testing::test_clock;
use crate::inventory::consumers::Projector;

/// Networks as the shared removal cases drive them.
struct Networks;

impl RemovalKind for Networks {
    type Handler = Handler;
    const ID_PREFIX: &'static str = "net";
    const ACTION: &'static str = "network.remove";
    const MANAGER_ONLY: bool = false;

    fn handler(
        db: &SqlitePool,
        projector: Projector,
        reader: Reader,
        auditor: Option<Auditor>,
    ) -> Handler {
        let handler = Handler::new(db.clone(), projector, reader);
        match auditor {
            Some(auditor) => handler.with_auditor(auditor),
            None => handler,
        }
    }

    async fn seed(db: &SqlitePool, id: &str, labels: Option<&str>) {
        sqlx::query(
            "INSERT INTO networks (network_id, agent_id, name, driver, scope, labels, \
             collected_at) VALUES (?1, ?2, ?1, 'bridge', 'local', ?3, ?4)",
        )
        .bind(id)
        .bind(AGENT)
        .bind(labels)
        .bind(stamp::rfc3339(test_clock().now()))
        .execute(db)
        .await
        .expect("seed the network");
    }

    async fn remove(handler: &Handler, mutation: Mutation<'_>, id: &str) -> Response {
        handler.remove(mutation, id).await
    }
}

/// The node the fixture networks' agent is bound to (`networkNodeID`).
const NODE: &str = "node-1";

/// Seeds network `id` of [`AGENT`] named `name`, of `driver` at `scope` (`seedNetwork`).
async fn seed_network(db: &SqlitePool, id: &str, name: &str, driver: &str, scope: &str) {
    seed_labelled(db, id, name, driver, scope, None).await;
}

async fn seed_labelled(
    db: &SqlitePool,
    id: &str,
    name: &str,
    driver: &str,
    scope: &str,
    labels: Option<&str>,
) {
    sqlx::query(
        "INSERT INTO networks (network_id, agent_id, name, driver, scope, labels, collected_at) \
         VALUES (?, ?, ?, ?, ?, ?, ?)",
    )
    .bind(id)
    .bind(AGENT)
    .bind(name)
    .bind(driver)
    .bind(scope)
    .bind(labels)
    .bind(stamp::rfc3339(test_clock().now()))
    .execute(db)
    .await
    .expect("seed the network");
}

/// A protected local bridge network (`seedProtectedNetwork`).
async fn seed_protected(db: &SqlitePool, id: &str) {
    seed_labelled(db, id, "protected-net", "bridge", "local", Some(PROTECTED)).await;
}

/// Binds [`AGENT`] to [`NODE`] (`bindAgentToNode`).
async fn bind_agent_to_node(db: &SqlitePool) {
    sqlx::query(
        "INSERT INTO nodes (node_id, agent_id, hostname, role, availability, status, \
         engine_version, os, arch) VALUES (?, ?, 'node-1', 'manager', 'active', 'ready', \
         '27.0.0', 'linux', 'amd64')",
    )
    .bind(NODE)
    .bind(AGENT)
    .execute(db)
    .await
    .expect("bind the agent to its node");
}

/// Establishes a Swarm for the consumer projection: a config can only exist in one
/// (`seedSwarmEvidence`).
async fn seed_swarm_evidence(db: &SqlitePool) {
    sqlx::query(
        "INSERT INTO configs (config_id, agent_id, name, collected_at) \
         VALUES ('cfg-swarm-evidence', ?, 'swarm-evidence', ?)",
    )
    .bind(AGENT)
    .bind(stamp::rfc3339(test_clock().now()))
    .execute(db)
    .await
    .expect("seed the config");
}

/// The handlers over `db` with nobody to dispatch to.
fn unreachable(db: &SqlitePool, projector: Projector, presence: FakePresence) -> Handler {
    Handler::new(db.clone(), projector, unreachable_reader(db, presence))
}

/// The removal cases every removable kind shares.
/// Go: `TestNetworks_Conformance`
#[tokio::test]
async fn networks_conformance_removals() {
    removal_conformance::<Networks>().await;
}

/// The allowlist answer comes first, because it is about the kind of object, not its usage:
/// removing one of Docker's predefined networks would only fail on the node.
/// Go: `TestNetworksRemove_IneligibleIsRefusedBeforeSafety`
#[tokio::test]
async fn networks_remove_ineligible_is_refused_before_safety() {
    let db = memory().await;
    enroll_manager(&db, AGENT).await;
    seed_network(&db, "net-bridge", "bridge", "bridge", "local").await;
    let handler = unreachable(
        &db,
        sessionless_projector(&db),
        FakePresence::authority(AGENT),
    );
    let answer = read(handler.remove(honoring(&admin()), "net-bridge").await).await;
    assert_eq!(
        (answer.status, answer.code()),
        (409, "removal_unsupported".to_owned())
    );
    assert_eq!(audit_rows(&db).await, 0);
}

/// The protect label blocks a removal, and before the consumer answer: it is a decision the
/// resource's owner already made, whoever uses it now.
/// Go: `TestNetworksRemove_ProtectedLabelBlocks`
#[tokio::test]
async fn networks_remove_protected_label_blocks() {
    let db = memory().await;
    enroll_manager(&db, AGENT).await;
    seed_protected(&db, "net-protected").await;
    let handler = unreachable(
        &db,
        sessionless_projector(&db),
        FakePresence::authority(AGENT),
    );
    let answer = read(handler.remove(honoring(&admin()), "net-protected").await).await;
    assert_eq!(
        (answer.status, answer.code()),
        (409, "protected".to_owned())
    );
    assert_eq!(audit_rows(&db).await, 0);
}

/// The leader claim an inspect accepts is not enough for a removal: a swarm-scope network is not
/// removed on an unconfirmed manager's say-so.
/// Go: `TestNetworksRemove_SwarmScopeRefusesAnUnconfirmedClaimant`
#[tokio::test]
async fn networks_remove_swarm_scope_refuses_an_unconfirmed_claimant() {
    let db = memory().await;
    enroll_manager(&db, AGENT).await;
    seed_network(&db, "net-overlay", "app_overlay", "overlay", "swarm").await;
    // The removal must get past the safety gate for the routing to be what refuses it.
    seed_swarm_evidence(&db).await;
    let handler = unreachable(
        &db,
        safe_projector(&db).await,
        FakePresence::claimant(AGENT),
    );
    let answer = read(handler.remove(honoring(&admin()), "net-overlay").await).await;
    assert_eq!(
        (answer.status, answer.code()),
        (502, "no_manager".to_owned()),
        "{}",
        answer.body
    );
    assert_eq!(audit_rows(&db).await, 0);
}

/// A local network's removal, and an override of its label, is recorded under its node; a
/// Swarm-scoped one under none, since it exists on the whole cluster.
/// Go: `TestNetworksRemove_AuditNamesTheNode`
#[tokio::test]
async fn networks_remove_audit_names_the_node() {
    for (scope, driver, protected, want_node) in [
        ("local", "bridge", false, Some(NODE)),
        ("local", "bridge", true, Some(NODE)),
        ("swarm", "overlay", false, None),
    ] {
        let db = memory().await;
        enroll_manager(&db, AGENT).await;
        let network_id = format!("net-{scope}");
        if protected {
            seed_protected(&db, &network_id).await;
        } else {
            seed_network(&db, &network_id, "app-net", driver, scope).await;
        }
        bind_agent_to_node(&db).await;
        if scope == "swarm" {
            seed_swarm_evidence(&db).await;
        }
        let (fixture, mut clients) = served(&db, &[AGENT]).await;
        let asked = answer_once(clients.remove(0), Vec::new());
        let handler = Handler::new(
            db.clone(),
            safe_projector(&db).await,
            reader(&db, fixture.hub.clone(), FakePresence::authority(AGENT)),
        )
        .with_auditor(auditor(&db));
        let admin = admin();
        let mutation = if protected {
            overriding(&admin)
        } else {
            honoring(&admin)
        };
        let answer = read(handler.remove(mutation, &network_id).await).await;
        assert_eq!(answer.status, 202, "{scope} {protected}: {}", answer.body);
        assert_eq!(
            asked.await.expect("the agent answered").action,
            "network.remove"
        );
        let want_node = want_node.map(str::to_owned);
        let removals = audited(&db, "network.remove").await;
        assert_eq!(removals.len(), 1, "{removals:?}");
        assert_eq!(removals[0].1, want_node, "{scope} {protected}");
        if protected {
            let overrides = audited(&db, "prune.protect_override").await;
            assert_eq!(overrides.len(), 1, "{overrides:?}");
            assert_eq!(overrides[0].1, want_node);
        }
    }
}

/// An override is only an override once the removal it authorizes goes ahead: one refused for
/// unknown safety, the common case, records nothing.
/// Go: `TestNetworksRemove_RefusedOverrideRecordsNothing`
#[tokio::test]
async fn networks_remove_refused_override_records_nothing() {
    let db = memory().await;
    enroll_manager(&db, AGENT).await;
    seed_protected(&db, "net-refused").await;
    let handler = unreachable(
        &db,
        sessionless_projector(&db),
        FakePresence::authority(AGENT),
    )
    .with_auditor(auditor(&db));
    let answer = read(handler.remove(overriding(&admin()), "net-refused").await).await;
    assert_eq!(
        answer.code(),
        "safety_unknown",
        "the override must not bypass the safety gate"
    );
    assert_eq!(audit_rows(&db).await, 0);
}

/// The override is permitted because it is recorded: when the record cannot be written, nothing
/// is removed.
/// Go: `TestNetworksRemove_UnrecordableOverrideRefusesRemoval`
#[tokio::test]
async fn networks_remove_unrecordable_override_refuses_removal() {
    let db = memory().await;
    enroll_manager(&db, AGENT).await;
    seed_protected(&db, "net-unrecordable").await;
    let handler = unreachable(
        &db,
        safe_projector(&db).await,
        FakePresence::authority(AGENT),
    )
    .with_auditor(failing_auditor().await);
    let answer = read(
        handler
            .remove(overriding(&admin()), "net-unrecordable")
            .await,
    )
    .await;
    assert_eq!(answer.status, 500, "{}", answer.body);
    assert_eq!(
        audit_rows(&db).await,
        0,
        "an unrecordable override removed something"
    );
}

/// A removal that never touched the label records no override.
/// Go: `TestNetworksRemove_NoOverrideRecordsNothing`
#[tokio::test]
async fn networks_remove_no_override_records_nothing() {
    let db = memory().await;
    enroll_manager(&db, AGENT).await;
    seed_network(&db, "net-plain", "plain-net", "bridge", "local").await;
    let (fixture, mut clients) = served(&db, &[AGENT]).await;
    let _asked = answer_once(clients.remove(0), Vec::new());
    let handler = Handler::new(
        db.clone(),
        safe_projector(&db).await,
        reader(&db, fixture.hub.clone(), FakePresence::authority(AGENT)),
    )
    .with_auditor(auditor(&db));
    let answer = read(handler.remove(honoring(&admin()), "net-plain").await).await;
    assert_eq!(answer.status, 202, "{}", answer.body);
    assert!(audited(&db, "prune.protect_override").await.is_empty());
}
