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

use jiff::{SignedDuration, Timestamp};
use sqlx::SqlitePool;

use super::*;
use crate::db::testing::memory;

fn at(text: &str) -> Timestamp {
    text.parse().expect("a test timestamp")
}

fn actions(events: &[DockerEvent]) -> Vec<&str> {
    events.iter().map(|event| event.action.as_str()).collect()
}

/// Go: `TestDockerEvents_InsertListAndPrune`
#[tokio::test]
async fn insert_list_and_prune() {
    let pool = memory().await;
    let now = at("2026-11-18T10:00:00Z");
    let recent = NewDockerEvent {
        agent_id: "agent-1".to_owned(),
        event_type: "container".to_owned(),
        action: "die".to_owned(),
        actor_id: "cnt-1".to_owned(),
        actor_name: "web.1.abc".to_owned(),
        service_id: "svc-1".to_owned(),
        container_id: "cnt-1".to_owned(),
        scope: "local".to_owned(),
        attributes: [("exitCode", "137"), ("image", "nginx:1.27")]
            .into_iter()
            .map(|(key, value)| (key.to_owned(), value.to_owned()))
            .collect(),
        occurred_at: now,
        received_at: now,
    };
    insert_docker_event(&pool, &recent).await.unwrap();
    let stale = NewDockerEvent {
        action: "start".to_owned(),
        occurred_at: now - SignedDuration::from_hours(48),
        ..recent.clone()
    };
    insert_docker_event(&pool, &stale).await.unwrap();

    let by_service = list_docker_events_by_service(&pool, "svc-1", 10)
        .await
        .unwrap();
    assert_eq!(actions(&by_service), ["die", "start"], "newest first");
    assert_eq!(by_service[0].attributes, recent.attributes);
    assert_eq!(by_service[0].occurred_at, now);
    assert_eq!(by_service[0].service_id.as_deref(), Some("svc-1"));

    let by_container = list_docker_events_by_container(&pool, "cnt-1", 1)
        .await
        .unwrap();
    assert_eq!(by_container.len(), 1, "the limit applies");

    delete_stale_docker_events(&pool, now - SignedDuration::from_hours(24))
        .await
        .unwrap();
    assert_eq!(
        actions(
            &list_docker_events_by_service(&pool, "svc-1", 10)
                .await
                .unwrap()
        ),
        ["die"]
    );
}

async fn insert(pool: &SqlitePool, action: &str, occurred_at: Timestamp) {
    insert_docker_event(
        pool,
        &NewDockerEvent {
            agent_id: "agent-1".to_owned(),
            event_type: "container".to_owned(),
            action: action.to_owned(),
            actor_id: "cnt-1".to_owned(),
            service_id: "svc-order".to_owned(),
            occurred_at,
            received_at: occurred_at,
            ..NewDockerEvent::default()
        },
    )
    .await
    .unwrap();
}

/// Go: `TestDockerEvents_SubSecondOrderingAndCutoff`
#[tokio::test]
async fn sub_second_ordering_and_cutoff() {
    let pool = memory().await;
    let cutoff = at("2026-01-01T12:00:00Z");
    insert(&pool, "at-cutoff", cutoff).await;
    insert(
        &pool,
        "after-cutoff",
        cutoff + SignedDuration::from_millis(100),
    )
    .await;
    insert(
        &pool,
        "before-cutoff",
        cutoff - SignedDuration::from_secs(1),
    )
    .await;

    let listed = list_docker_events_by_service(&pool, "svc-order", 10)
        .await
        .unwrap();
    assert_eq!(
        actions(&listed),
        ["after-cutoff", "at-cutoff", "before-cutoff"]
    );
    // No service attributes stored: NULL, and no correlation to a container.
    assert!(listed[0].attributes.is_empty());
    assert_eq!(listed[0].container_id, None);

    delete_stale_docker_events(&pool, cutoff).await.unwrap();
    assert_eq!(
        actions(
            &list_docker_events_by_service(&pool, "svc-order", 10)
                .await
                .unwrap()
        ),
        ["after-cutoff", "at-cutoff"]
    );
}

/// The stored form is Go's fixed-width layout and Go's JSON (a portgen run of
/// `InsertDockerEvent`).
#[tokio::test]
async fn the_stored_row_is_what_go_writes() {
    let pool = memory().await;
    insert_docker_event(
        &pool,
        &NewDockerEvent {
            agent_id: "agent-1".to_owned(),
            event_type: "container".to_owned(),
            action: "die".to_owned(),
            actor_id: "cnt-1".to_owned(),
            attributes: [("name", "a<b"), ("exitCode", "1")]
                .into_iter()
                .map(|(key, value)| (key.to_owned(), value.to_owned()))
                .collect(),
            occurred_at: at("2026-01-01T12:00:00.1Z"),
            received_at: at("2026-01-01T12:00:00Z"),
            ..NewDockerEvent::default()
        },
    )
    .await
    .unwrap();

    let stored: (Option<String>, Option<String>, String, String) = sqlx::query_as(
        "SELECT service_id, attributes_json, occurred_at, received_at FROM docker_events",
    )
    .fetch_one(&pool)
    .await
    .unwrap();

    assert_eq!(
        stored,
        (
            None,
            Some(r#"{"exitCode":"1","name":"a\u003cb"}"#.to_owned()),
            "2026-01-01T12:00:00.100000000Z".to_owned(),
            "2026-01-01T12:00:00.000000000Z".to_owned(),
        )
    );
}
