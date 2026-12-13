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

//! The queries, one module per table (`internal/db/queries_*.go` and `internal/db/queries/*.sql`),
//! each moved by the phase whose code first calls it (decision 10 of the M4 plan).
//!
//! A query of one statement takes any executor (`impl SqliteExecutor`), so it runs on the pool
//! or inside a caller's transaction; one of several statements that must commit together opens its
//! own transaction on the pool, or takes the caller's connection when it runs inside one. Every
//! stamp is a parameter, never read from a clock here (finding 106).
//!
//! A list of IDs (Go's `NOT IN (?, ?, …)`, one placeholder per entry) is one parameter here, a JSON
//! array the statement reads with `json_each` (`id_list`), so every statement stays compile
//! checked; Go's own swarm-network prune already reads its list that way.

pub mod action_lifecycle;
pub mod agent_node_bindings;
pub mod agent_telemetry;
pub mod agents;
pub mod audit_events;
pub mod compose_declarations;
pub mod configs;
pub mod containers;
pub mod docker_events;
pub mod image_checks;
pub mod image_release_checks;
pub mod image_tag_lists;
pub mod image_update_history;
pub mod inventory_coverage;
pub mod networks;
pub mod nodes;
pub mod notification_dispatches;
pub mod ops_history;
pub mod ops_recovery;
pub mod ops_workset;
pub mod registry_host_backoff;
pub mod resource_tombstones;
pub mod secrets;
pub mod service_update_transitions;
pub mod services;
pub mod tasks;
pub mod volumes;

/// `ids` as the JSON array a statement reads back with `json_each`. An empty list is `[]`: a
/// `NOT IN` over it excludes nothing, as Go's empty `keep` kept nothing.
///
/// # Errors
///
/// [`sqlx::Error::Encode`] when the list cannot be encoded, which a list of strings never is.
pub(crate) fn id_list(ids: &[String]) -> Result<String, sqlx::Error> {
    serde_json::to_string(ids).map_err(|error| sqlx::Error::Encode(Box::new(error)))
}

/// Inserts an enrolled agent, for a test whose rows reference one: the agents queries move with a
/// later phase, so the row is written directly.
#[cfg(test)]
pub(crate) async fn seed_agent(db: &sqlx::SqlitePool, agent_id: &str) {
    sqlx::query(
        "INSERT INTO agents (agent_id, token_hash, hostname, os, arch, engine_version, swarm_role,
                             enrolled_at)
         VALUES (?, 'not-a-credential', ?, 'linux', 'amd64', '27.0.0', 'manager',
                 '2026-01-01T00:00:00Z')",
    )
    .bind(agent_id)
    .bind(format!("{agent_id}-host"))
    .execute(db)
    .await
    .expect("seed agent");
}
