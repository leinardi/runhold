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

//! Every workload body of a Go run over the same rows, byte for byte (the portgen program in the
//! commit body, over `testdata/workloads_seed.sql`, with agent-1 and agent-4 connected and no
//! declaration authority).

use std::sync::Arc;

use runhold_protocol::labels::Defaults;

use super::super::Handler;
use crate::api::testing::{assert_go_body, go_bodies, read, split_target};
use crate::db::testing::memory;
use crate::inventory::consumers::testing::FakeSessions;

const SEED: &str = include_str!("../../testdata/workloads_seed.sql");
const GO_BODIES: &str = include_str!("../../testdata/workloads_go_bodies.jsonl");

/// The list under every chip, filter, search, sort and page, and the single gets of each kind,
/// answer what Go answered over the same rows, but for the three workloads with no running digest:
/// Go read them update-available, and they now read unknown, with no drift flag and out of
/// Updates available (QA-172). A Swarm service also lists its running tasks' digests, which Go
/// did not (QA-191).
#[tokio::test]
async fn workloads_bodies_match_go() {
    let db = memory().await;
    for statement in SEED.split(";\n").filter(|part| !part.trim().is_empty()) {
        let statement: String = statement
            .lines()
            .filter(|line| !line.starts_with("--"))
            .collect::<Vec<_>>()
            .join("\n");
        sqlx::query(sqlx::AssertSqlSafe(statement.clone()))
            .execute(&db)
            .await
            .unwrap_or_else(|error| panic!("seed: {error}\n{statement}"));
    }
    let sessions = FakeSessions::default();
    sessions.set("agent-1", "session-1");
    sessions.set("agent-4", "session-4");
    let handler = Handler::new(
        db.clone(),
        Defaults::default(),
        None,
        Some(Arc::new(sessions)),
        crate::hub::testing::test_clock(),
    );
    let bodies = go_bodies(GO_BODIES);
    assert!(!bodies.is_empty());
    for want in &bodies {
        let (path, query) = split_target(&want.path);
        let response = match path.strip_prefix("/api/workloads/") {
            Some(id) => handler.get(id).await,
            None => handler.list(query).await,
        };
        assert_go_body(&read(response).await, want);
    }
}
