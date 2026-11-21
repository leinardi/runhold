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

//! Every service body of a Go run over the same rows, byte for byte (the portgen program in the
//! commit body, over `testdata/services_seed.sql`).

use super::handler;
use crate::api::testing::{assert_go_body, go_bodies, read, split_target};
use crate::db::testing::memory;

const SEED: &str = include_str!("../../testdata/services_seed.sql");
const GO_BODIES: &str = include_str!("../../testdata/services_go_bodies.jsonl");

/// The list, the single gets and the timelines answer what Go answered over the same rows: the
/// image state, the release object under each service's policy, the forensics, the badges, every
/// lane of the timeline, the limit's edges and the 404s.
#[tokio::test]
async fn services_bodies_match_go() {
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
    let handler = handler(&db);
    let bodies = go_bodies(GO_BODIES);
    assert!(!bodies.is_empty());
    for want in &bodies {
        let (path, query) = split_target(&want.path);
        let rest = path.strip_prefix("/api/services").expect("a services path");
        let response = match rest.trim_start_matches('/').split_once('/') {
            _ if rest.is_empty() => handler.list(query).await,
            Some((id, "timeline")) => handler.timeline(id, query).await,
            Some(_) => panic!("unexpected path {path}"),
            None => handler.get(rest.trim_start_matches('/')).await,
        };
        assert_go_body(&read(response).await, want);
    }
}
