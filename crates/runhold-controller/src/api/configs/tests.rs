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
//! `api/configs`'s read tests, and its bodies against a Go run.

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
async fn configs_bodies_are_gos() {
    let (db, projector) = resource_world().await;
    let handler = Handler::new(db.clone(), projector, idle_reader(&db));
    let want = go_rows("configs");
    assert!(!want.is_empty());
    for row in &want {
        let (path, query) = split_target(&row.path);
        let answer = match path.strip_prefix("/api/configs/") {
            Some(id) => handler.get(id).await,
            None => handler.list(query).await,
        };
        assert_go_body(&read(answer).await, row);
    }
}

/// Stored labels that do not parse fail the encoding, which the list and the detail answer 500,
/// as Go's.
#[tokio::test]
async fn a_config_whose_labels_do_not_parse_answers_500() {
    let db = memory().await;
    seed(
        &db,
        &[r"INSERT INTO configs (config_id, name, labels, collected_at) VALUES ('cfg-x', 'x', 'nope', '')"],
    )
    .await;
    let handler = Handler::new(db.clone(), sessionless_projector(&db), idle_reader(&db));
    let want = go_bad_label_rows("configs");
    assert_eq!(want.len(), 2);
    for row in &want {
        let answer = match row.path.strip_prefix("/api/configs/") {
            Some(id) => handler.get(id).await,
            None => handler.list(None).await,
        };
        assert_go_body(&read(answer).await, row);
    }
}

/// The read cases every removable kind shares; the removal cases arrive with the removal routes.
/// Go: `TestConfigs_Conformance`
#[tokio::test]
async fn configs_conformance_reads() {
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
            r"INSERT INTO configs (config_id, agent_id, name, collected_at) VALUES
         ('cfg-1', 'agent-1', 'cfg-1', '2026-11-18T09:59:00Z')",
        ],
    )
    .await;
    assert_metadata_only(&read(handler.list(None).await).await, "configId", "cfg-1");
}
