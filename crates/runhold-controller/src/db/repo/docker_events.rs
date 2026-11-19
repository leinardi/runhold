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

//! The `docker_events` table (`internal/db/queries/docker_events.sql`,
//! `internal/db/queries_docker_events.go`): the persisted history of the Docker events agents
//! forward.

use std::collections::BTreeMap;

use jiff::Timestamp;
use runhold_protocol::go_json;
use sqlx::SqliteExecutor;

use crate::db::stamp::{self, StampError};

#[cfg(test)]
mod tests;

/// A Docker event to append (`InsertDockerEventParams`).
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct NewDockerEvent {
    /// The forwarding agent.
    pub agent_id: String,
    /// `container`, `service`, `network`, …
    pub event_type: String,
    /// `start`, `die`, `update`, …
    pub action: String,
    /// The actor's ID.
    pub actor_id: String,
    /// The actor's name.
    pub actor_name: String,
    /// The related service, for correlation; empty for none.
    pub service_id: String,
    /// The related container, for correlation; empty for none.
    pub container_id: String,
    /// `local` or `swarm`.
    pub scope: String,
    /// The allow-listed actor attributes.
    pub attributes: BTreeMap<String, String>,
    /// The daemon's event time.
    pub occurred_at: Timestamp,
    /// When the controller took it in.
    pub received_at: Timestamp,
}

/// A persisted Docker event (`db.DockerEvent`).
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct DockerEvent {
    /// The row ID.
    pub id: i64,
    /// The forwarding agent.
    pub agent_id: String,
    /// `container`, `service`, `network`, …
    pub event_type: String,
    /// `start`, `die`, `update`, …
    pub action: String,
    /// The actor's ID.
    pub actor_id: String,
    /// The actor's name.
    pub actor_name: String,
    /// The related service; the row may be gone.
    pub service_id: Option<String>,
    /// The related container; the row may be gone.
    pub container_id: Option<String>,
    /// `local` or `swarm`.
    pub scope: String,
    /// The allow-listed actor attributes; empty when none were stored.
    pub attributes: BTreeMap<String, String>,
    /// The daemon's event time.
    pub occurred_at: Timestamp,
    /// When the controller took it in.
    pub received_at: Timestamp,
}

/// Why an event could not be written or read.
#[derive(Debug, thiserror::Error)]
pub enum DockerEventError {
    /// A statement failed.
    #[error(transparent)]
    Query(#[from] sqlx::Error),
    /// The attributes could not be encoded or decoded.
    #[error("docker event attributes: {0}")]
    Attributes(#[from] serde_json::Error),
    /// A stored stamp did not parse.
    #[error(transparent)]
    Stamp(#[from] StampError),
}

/// Go's fixed-width `2006-01-02T15:04:05.000000000Z07:00` in UTC (`dockerEventTimeFormat`).
///
/// Never the trimmed RFC 3339 form: SQLite compares text byte by byte and `.` sorts before `Z`,
/// so `…:05.1Z` would sort before `…:05Z`, breaking both the order and the retention cutoff.
#[must_use]
pub fn event_time(at: Timestamp) -> String {
    crate::db::stamp::rfc3339_fixed_nanos(at)
}

/// Appends a Docker event to the history.
///
/// # Errors
///
/// [`DockerEventError`] when the attributes cannot be encoded or the insert fails.
pub async fn insert_docker_event(
    db: impl SqliteExecutor<'_>,
    event: &NewDockerEvent,
) -> Result<(), DockerEventError> {
    let attributes = if event.attributes.is_empty() {
        None
    } else {
        Some(go_json::to_string(&event.attributes)?)
    };
    let service_id = (!event.service_id.is_empty()).then_some(&event.service_id);
    let container_id = (!event.container_id.is_empty()).then_some(&event.container_id);
    let occurred_at = event_time(event.occurred_at);
    let received_at = event_time(event.received_at);
    sqlx::query!(
        "INSERT INTO docker_events (
             agent_id, type, action, actor_id, actor_name, service_id, container_id,
             scope, attributes_json, occurred_at, received_at
         ) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
        event.agent_id,
        event.event_type,
        event.action,
        event.actor_id,
        event.actor_name,
        service_id,
        container_id,
        event.scope,
        attributes,
        occurred_at,
        received_at,
    )
    .execute(db)
    .await?;
    Ok(())
}

/// The service's most recent events, newest first, at most `limit`.
///
/// # Errors
///
/// [`DockerEventError`] when the query fails or a stored row does not decode.
pub async fn list_docker_events_by_service(
    db: impl SqliteExecutor<'_>,
    service_id: &str,
    limit: i64,
) -> Result<Vec<DockerEvent>, DockerEventError> {
    let rows = sqlx::query_as!(
        Row,
        r#"SELECT id AS "id!", agent_id, type AS event_type, action, actor_id, actor_name,
                  service_id, container_id, scope, attributes_json, occurred_at, received_at
           FROM docker_events
           WHERE service_id = ?
           ORDER BY occurred_at DESC, id DESC
           LIMIT ?"#,
        service_id,
        limit,
    )
    .fetch_all(db)
    .await?;
    rows.into_iter().map(Row::into_event).collect()
}

/// The container's most recent events, newest first, at most `limit`.
///
/// # Errors
///
/// [`DockerEventError`] when the query fails or a stored row does not decode.
pub async fn list_docker_events_by_container(
    db: impl SqliteExecutor<'_>,
    container_id: &str,
    limit: i64,
) -> Result<Vec<DockerEvent>, DockerEventError> {
    let rows = sqlx::query_as!(
        Row,
        r#"SELECT id AS "id!", agent_id, type AS event_type, action, actor_id, actor_name,
                  service_id, container_id, scope, attributes_json, occurred_at, received_at
           FROM docker_events
           WHERE container_id = ?
           ORDER BY occurred_at DESC, id DESC
           LIMIT ?"#,
        container_id,
        limit,
    )
    .fetch_all(db)
    .await?;
    rows.into_iter().map(Row::into_event).collect()
}

/// Removes the events that occurred before `cutoff`.
///
/// # Errors
///
/// When the statement fails.
pub async fn delete_stale_docker_events(
    db: impl SqliteExecutor<'_>,
    cutoff: Timestamp,
) -> Result<(), sqlx::Error> {
    let cutoff = event_time(cutoff);
    sqlx::query!("DELETE FROM docker_events WHERE occurred_at < ?", cutoff)
        .execute(db)
        .await?;
    Ok(())
}

/// A stored row, as the query reads it.
struct Row {
    id: i64,
    agent_id: String,
    event_type: String,
    action: String,
    actor_id: String,
    actor_name: String,
    service_id: Option<String>,
    container_id: Option<String>,
    scope: String,
    attributes_json: Option<String>,
    occurred_at: String,
    received_at: String,
}

impl Row {
    fn into_event(self) -> Result<DockerEvent, DockerEventError> {
        let attributes = match self.attributes_json.as_deref() {
            // A stored `null` leaves the map empty, as Go's Unmarshal into a fresh map does.
            Some(encoded) => serde_json::from_str::<Option<BTreeMap<String, String>>>(encoded)?
                .unwrap_or_default(),
            None => BTreeMap::new(),
        };
        Ok(DockerEvent {
            id: self.id,
            agent_id: self.agent_id,
            event_type: self.event_type,
            action: self.action,
            actor_id: self.actor_id,
            actor_name: self.actor_name,
            service_id: self.service_id,
            container_id: self.container_id,
            scope: self.scope,
            attributes,
            occurred_at: stamp::parse(&self.occurred_at)?,
            received_at: stamp::parse(&self.received_at)?,
        })
    }
}
