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
//! `api/networks`'s read tests, and its bodies against a Go run.

mod inspect;

use super::Handler;
use crate::api::testing::idle_reader;
use crate::api::testing::resources::{
    assert_metadata_only, go_bad_label_rows, go_rows, resource_world, seed_conformance_agent,
    sessionless_projector,
};
use crate::api::testing::{assert_go_body, read, seed, split_target};
use crate::db::testing::memory;

/// Every list, filter, page and detail body is what Go wrote over the same rows: the consumer block
/// first, the removal verdicts, the stored JSON compacted with Go's escapes, the nulls and the 404.
#[tokio::test]
async fn networks_bodies_are_gos() {
    let (db, projector) = resource_world().await;
    let handler = Handler::new(db.clone(), projector, idle_reader(&db));
    let want = go_rows("networks");
    assert!(!want.is_empty());
    for row in &want {
        let (path, query) = split_target(&row.path);
        let answer = match path.strip_prefix("/api/networks/") {
            Some(id) => handler.get(id).await,
            None => handler.list(query).await,
        };
        assert_go_body(&read(answer).await, row);
    }
}

/// Stored labels that do not parse fail the encoding, which the list and the detail answer 500,
/// as Go's.
#[tokio::test]
async fn a_network_whose_labels_do_not_parse_answers_500() {
    let db = memory().await;
    seed(
        &db,
        &[
            r#"INSERT INTO networks (network_id, name, driver, scope, labels, collected_at) VALUES
         ('net-x', 'x', 'bridge', 'local', '{"broken":', '')"#,
        ],
    )
    .await;
    let handler = Handler::new(db.clone(), sessionless_projector(&db), idle_reader(&db));
    let want = go_bad_label_rows("networks");
    assert_eq!(want.len(), 2);
    for row in &want {
        let answer = match row.path.strip_prefix("/api/networks/") {
            Some(id) => handler.get(id).await,
            None => handler.list(None).await,
        };
        assert_go_body(&read(answer).await, row);
    }
}

/// The read cases every removable kind shares; the removal cases arrive with the removal routes.
/// Go: `TestNetworks_Conformance`
#[tokio::test]
async fn networks_conformance_reads() {
    // ListEmpty.
    let db = memory().await;
    let handler = Handler::new(db.clone(), sessionless_projector(&db), idle_reader(&db));
    assert_eq!(read(handler.list(None).await).await.status, 200);
    // Get_NotFound.
    let answer = read(handler.get("nonexistent").await).await;
    assert_eq!(answer.status, 404, "{}", answer.body);
    // ListResponse_NoValueField.
    seed_conformance_agent(&db).await;
    seed(
        &db,
        &[
            r"INSERT INTO networks (network_id, agent_id, name, driver, scope, collected_at) VALUES
         ('net-1', 'agent-1', 'net-1', 'bridge', 'local', '2026-11-18T09:59:00Z')",
        ],
    )
    .await;
    assert_metadata_only(&read(handler.list(None).await).await, "networkId", "net-1");
}

/// The two answers are independent: with no live session the consumer answer is unknown, with a
/// reason and an empty list never null, while removal support is a driver and scope question.
/// Go: `TestNetworksList_CarriesConsumerAndRemovalFields`
#[tokio::test]
async fn networks_list_carries_consumer_and_removal_fields() {
    let db = memory().await;
    seed_conformance_agent(&db).await;
    seed(
        &db,
        &[r"INSERT INTO networks (network_id, agent_id, name, driver, scope, collected_at) VALUES
         ('net-ok', 'agent-1', 'app_backend', 'overlay', 'swarm', '2026-11-18T09:59:00Z'),
         ('net-plugin', 'agent-1', 'weave0', 'weaveworks/net-plugin', 'local', '2026-11-18T09:59:00Z'),
         ('net-gwbridge', 'agent-1', 'docker_gwbridge', 'bridge', 'local', '2026-11-18T09:59:00Z')"],
    )
    .await;
    let body = read(
        Handler::new(db.clone(), sessionless_projector(&db), idle_reader(&db))
            .list(None)
            .await,
    )
    .await
    .json();
    let items = body["items"].as_array().expect("items");
    let by_id = |id: &str| {
        items
            .iter()
            .find(|item| item["networkId"] == id)
            .unwrap_or_else(|| panic!("no {id}"))
    };
    let supported = by_id("net-ok");
    assert_eq!(supported["removalEligible"], true, "{supported}");
    assert!(supported["removalBlockedReason"].is_null(), "{supported}");
    let plugin = by_id("net-plugin");
    assert_eq!(plugin["removalEligible"], false, "{plugin}");
    assert!(
        plugin["removalBlockedReason"]
            .as_str()
            .is_some_and(|reason| !reason.is_empty())
    );
    let gwbridge = by_id("net-gwbridge");
    assert_eq!(gwbridge["removalEligible"], false, "{gwbridge}");
    assert!(
        gwbridge["removalBlockedReason"]
            .as_str()
            .is_some_and(|reason| reason.contains("Swarm gateway bridge")),
        "{gwbridge}"
    );
    for item in items {
        assert_eq!(item["safeToRemove"], "unknown", "{item}");
        assert!(
            item["unknownReason"]
                .as_str()
                .is_some_and(|reason| !reason.is_empty()),
            "{item}"
        );
        assert!(
            item["usedBy"].is_array(),
            "usedBy must be [], never null: {item}"
        );
    }
}
