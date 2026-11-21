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
//! `api/tasks/handler_test.go`, and the task bodies against a Go run.

use super::Handler;
use crate::api::testing::resources::{go_rows, resource_world};
use crate::api::testing::{assert_go_body, read, seed, split_target};
use crate::db::testing::memory;

/// Every list, filter, page and detail body is what Go wrote over the same rows: the consumer block
/// first, the removal verdicts, the stored JSON compacted with Go's escapes, the nulls and the 404.
#[tokio::test]
async fn tasks_bodies_are_gos() {
    let (db, _) = resource_world().await;
    let handler = Handler::new(db);
    let want = go_rows("tasks");
    assert!(!want.is_empty());
    for row in &want {
        let (path, query) = split_target(&row.path);
        let answer = match path.strip_prefix("/api/tasks/") {
            Some(id) => handler.get(id).await,
            None => handler.list(query).await,
        };
        assert_go_body(&read(answer).await, row);
    }
}

/// Go: `TestTasksList_Empty`
#[tokio::test]
async fn tasks_list_empty() {
    let answer = read(Handler::new(memory().await).list(None).await).await;
    assert_eq!(answer.status, 200, "{}", answer.body);
}

/// Go: `TestTasksGet_NotFound`
#[tokio::test]
async fn tasks_get_not_found() {
    let answer = read(Handler::new(memory().await).get("nope").await).await;
    assert_eq!(answer.status, 404, "{}", answer.body);
}

/// The task IDs of one list answer, in order.
async fn task_ids(handler: &Handler, query: &str) -> Vec<String> {
    let answer = read(handler.list(Some(query)).await).await;
    assert_eq!(answer.status, 200, "{query}: {}", answer.body);
    answer.json()["items"]
        .as_array()
        .expect("items")
        .iter()
        .map(|item| item["taskId"].as_str().expect("a task ID").to_owned())
        .collect()
}

/// camelCase and the older `snake_case` both filter, camelCase first, and the filters are
/// exclusive.
/// Go: `TestTasksList_FiltersAcceptBothSpellings`
#[tokio::test]
async fn tasks_list_filters_accept_both_spellings() {
    let db = memory().await;
    seed(
        &db,
        &[
            r"INSERT INTO services (service_id, name, mode, image_ref, collected_at) VALUES
             ('svc-a', '', '', 'nginx:1', ''), ('svc-b', '', '', 'nginx:1', '')",
            r"INSERT INTO nodes (node_id, hostname, role, availability, status, engine_version, os,
               arch) VALUES ('node-1', 'node-1.local', '', '', '', '', '', ''),
              ('node-2', 'node-2.local', '', '', '', '', '', '')",
            r"INSERT INTO tasks (task_id, service_id, node_id, slot, image_ref, current_state,
               desired_state, collected_at, version) VALUES
             ('task-a1', 'svc-a', 'node-1', 1, 'nginx:1', 'running', 'running', '2026-11-18T09:59:00Z', 1),
             ('task-b1', 'svc-b', 'node-2', 1, 'nginx:1', 'failed', 'running', '2026-11-18T09:59:00Z', 1)",
        ],
    )
    .await;
    let handler = Handler::new(db);
    for (query, want) in [
        ("serviceId=svc-a", "task-a1"),
        ("service_id=svc-a", "task-a1"),
        ("nodeId=node-2", "task-b1"),
        ("node_id=node-2", "task-b1"),
        ("currentState=failed", "task-b1"),
        ("current_state=failed", "task-b1"),
        ("serviceId=svc-a&service_id=svc-b", "task-a1"),
        ("serviceId=svc-a&nodeId=node-2", "task-a1"),
    ] {
        assert_eq!(task_ids(&handler, query).await, [want], "{query}");
    }
}

/// A service's list is every retained task: current tasks first, then by slot, then the newest
/// attempt first.
/// Go: `TestTasksList_ServiceHistoryIsOrdered`
#[tokio::test]
async fn tasks_list_service_history_is_ordered() {
    let db = memory().await;
    seed(
        &db,
        &[
            r"INSERT INTO services (service_id, name, mode, image_ref, collected_at) VALUES
             ('svc-a', '', '', 'nginx:1', '')",
            r"INSERT INTO tasks (task_id, service_id, slot, image_ref, current_state, desired_state,
               collected_at, version, started_at, finished_at) VALUES
             ('slot2-old', 'svc-a', 2, 'nginx:1', 'shutdown', 'shutdown', 'now', 1,
              '2026-01-01T00:00:00Z', '2026-01-01T01:00:00Z'),
             ('slot1-older', 'svc-a', 1, 'nginx:1', 'failed', 'shutdown', 'now', 1,
              '2026-01-01T00:00:00Z', '2026-01-01T00:10:00Z'),
             ('slot2-now', 'svc-a', 2, 'nginx:1', 'running', 'running', 'now', 1,
              '2026-01-01T01:00:00Z', NULL),
             ('slot1-old', 'svc-a', 1, 'nginx:1', 'shutdown', 'shutdown', 'now', 1,
              '2026-01-01T00:20:00Z', '2026-01-01T02:00:00Z'),
             ('slot1-now', 'svc-a', 1, 'nginx:1', 'running', 'running', 'now', 1,
              '2026-01-01T02:00:00Z', NULL)",
        ],
    )
    .await;
    assert_eq!(
        task_ids(&Handler::new(db), "serviceId=svc-a").await,
        [
            "slot1-now",
            "slot2-now",
            "slot1-old",
            "slot1-older",
            "slot2-old"
        ]
    );
}
