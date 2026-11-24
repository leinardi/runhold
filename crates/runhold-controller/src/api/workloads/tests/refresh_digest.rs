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
//! `POST /api/workloads/{id}/refresh-digest`'s refusals before any read (`workloads_test.go`).

use super::*;
use crate::db::testing::memory;
use crate::inventory::workload_id;

/// `POST /api/workloads/{id}/refresh-digest` on a handler with no dispatcher
/// (`postRefreshDigest`).
async fn post(db: &SqlitePool, id: &str) -> Read {
    read(handler(db).refresh_digest(None, id).await).await
}

/// Go: `TestRefreshDigestRejectsANonComposeTarget`: a Swarm service has its own route and a
/// standalone container no declaration to land a digest in, so neither is rerouted.
#[tokio::test]
async fn a_non_compose_target_is_refused() {
    let db = memory().await;
    for (name, id) in [
        ("a Swarm service", "svc-1".to_owned()),
        (
            "a standalone container",
            workload_id::standalone("agent-1", "cont-1"),
        ),
        ("not an identity at all", "cmp_not-base64".to_owned()),
    ] {
        let answer = post(&db, &id).await;
        assert_eq!(answer.status, 400, "{name}: {}", answer.body);
        assert_eq!(answer.code(), "unsupported_target", "{name}");
    }
}

/// Go: `TestRefreshDigestNeedsADispatcher`: a controller that cannot run anything on a node says
/// so rather than accepting an operation that would never happen.
#[tokio::test]
async fn a_refresh_needs_a_dispatcher() {
    let db = memory().await;
    let answer = post(&db, &workload_id::compose("agent-1", "media", "web")).await;
    assert_eq!(answer.status, 503, "{}", answer.body);
    assert_eq!(answer.code(), "no_dispatcher");
}
