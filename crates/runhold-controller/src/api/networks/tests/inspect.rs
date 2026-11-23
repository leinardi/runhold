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

//! The network inspect (`inspect_test.go`): a read through the unaudited path, routed by scope.

use super::Handler;
use crate::api::testing::resources::sessionless_projector;
use crate::api::testing::{
    FakePresence, answer_once, audit_rows, idle_reader, read, reader, served,
};
use crate::db::testing::memory;

/// A network of `agent-1`'s, with `scope` (`seedNetwork`).
async fn seed_network(db: &sqlx::SqlitePool, network_id: &str, scope: &str) {
    crate::hub::testing::enroll(db, "agent-1", "agent-1").await;
    sqlx::query(
        "INSERT INTO networks (network_id, agent_id, name, driver, scope, collected_at) \
         VALUES (?, 'agent-1', ?, 'bridge', ?, '2026-11-20T10:00:00Z')",
    )
    .bind(network_id)
    .bind(network_id)
    .bind(scope)
    .execute(db)
    .await
    .expect("seed network");
}

/// An inspect hands back what the daemon said through the unaudited path: no lease, no audit
/// row.
/// Go: `TestNetworksInspect_ReturnsTheDaemonDocumentUnaudited`
#[tokio::test]
async fn networks_inspect_returns_the_daemon_document_unaudited() {
    let db = memory().await;
    seed_network(&db, "net-1", "local").await;
    let (fixture, mut clients) = served(&db, &["agent-1"]).await;
    let asked = answer_once(clients.remove(0), br#"{"Name":"audit-net"}"#.to_vec());
    let handler = Handler::new(
        db.clone(),
        sessionless_projector(&db),
        reader(
            &db,
            fixture.hub.clone(),
            FakePresence::claimant("manager-1"),
        ),
    );
    let answer = read(handler.inspect("net-1").await).await;
    assert_eq!(
        (answer.status, answer.body.as_str()),
        (200, r#"{"Name":"audit-net"}"#)
    );
    let asked = asked.await.expect("the agent answered");
    assert_eq!(
        (asked.action.as_str(), asked.target_id.as_str()),
        ("inspect.network", "net-1")
    );
    assert_eq!(audit_rows(&db).await, 0);
}

/// Routing follows the scope, not the row's agent: a swarm-scoped network goes to the leader
/// claimant though nobody holds confirmed authority.
/// Go: `TestNetworksInspect_RoutesByScope`
#[tokio::test]
async fn networks_inspect_routes_by_scope() {
    for (network_id, scope, want) in [("net-local", "local", 0), ("net-overlay", "swarm", 1)] {
        let db = memory().await;
        seed_network(&db, network_id, scope).await;
        let (fixture, clients) = served(&db, &["agent-1", "manager-1"]).await;
        let mut asked: Vec<_> = clients
            .into_iter()
            .map(|client| answer_once(client, b"{}".to_vec()))
            .collect();
        let handler = Handler::new(
            db.clone(),
            sessionless_projector(&db),
            reader(
                &db,
                fixture.hub.clone(),
                FakePresence::claimant("manager-1"),
            ),
        );
        let answer = read(handler.inspect(network_id).await).await;
        assert_eq!(answer.status, 200, "{scope}: {}", answer.body);
        let other = asked.remove(1 - want);
        let asked = asked.remove(0);
        assert_eq!(
            asked.await.expect("the routed agent answered").target_id,
            network_id,
            "{scope}"
        );
        other.abort();
    }
}

/// Go: `TestNetworksInspect_UnknownNetworkIs404`
#[tokio::test]
async fn networks_inspect_unknown_network_is_404() {
    let db = memory().await;
    let handler = Handler::new(db.clone(), sessionless_projector(&db), idle_reader(&db));
    assert_eq!(read(handler.inspect("missing").await).await.status, 404);
}

/// With no connected agent claiming the Swarm leadership, a swarm-scoped network has no manager
/// to ask.
/// Go: `TestNetworksInspect_SwarmScopeWithoutManager`
#[tokio::test]
async fn networks_inspect_swarm_scope_without_manager() {
    let db = memory().await;
    seed_network(&db, "net-overlay", "swarm").await;
    let handler = Handler::new(db.clone(), sessionless_projector(&db), idle_reader(&db));
    let answer = read(handler.inspect("net-overlay").await).await;
    assert_eq!(
        (answer.status, answer.code()),
        (502, "no_manager".to_owned())
    );
}
