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

//! QA-191: a Swarm service's RUNNING digests come from its running tasks, apart from the update
//! state, which compares the declared digest with the registry, and from Docker's rollout state.

use super::*;
use crate::db::testing::memory;

const OLD: &str = "sha256:old";
const NEW: &str = "sha256:new";
const NEWER: &str = "sha256:newer";

/// A task of `svc-1` on `node-1` running `api:stable` at `digest`, in `current`.
fn task<'seed>(id: &'seed str, current: &'seed str, digest: &'seed str) -> TaskSeed<'seed> {
    TaskSeed {
        id,
        service_id: "svc-1",
        node_id: "node-1",
        image: "api:stable",
        current,
        desired: "running",
        digest,
        ..TaskSeed::default()
    }
}

/// `api` declared on `spec` in `rollout`, its tasks `tasks`, and the registry serving `remote`.
async fn api(spec: &str, rollout: &str, tasks: &[TaskSeed<'_>], remote: &str) -> Value {
    let db = memory().await;
    seed_agent(&db, "online").await;
    seed_node(&db, "node-1", "agent-1-host").await;
    let running = tasks
        .iter()
        .filter(|task| task.current == "running")
        .count();
    seed_service(
        &db,
        &ServiceSeed {
            id: "svc-1",
            name: "api",
            image: "api:stable",
            desired: 2,
            running: i64::try_from(running).expect("a count"),
            rollout,
            digest: spec,
            ..ServiceSeed::default()
        },
    )
    .await;
    for seed in tasks {
        seed_task(&db, seed).await;
    }
    sqlx::query(
        "INSERT INTO image_checks (image_ref, platform, remote_digest, last_check_at, \
         last_success_at) VALUES ('api:stable', 'linux/amd64', ?, 100, 100)",
    )
    .bind(remote)
    .execute(&db)
    .await
    .expect("seed the check");
    by_name(&list(&db, "").await)["api"].clone()
}

fn digests(workload: &Value) -> Value {
    workload
        .get("runningDigests")
        .cloned()
        .unwrap_or(Value::Null)
}

/// An old task still running while the new one is pending: RUNNING is the old digest and the
/// rollout is under way, whatever the update state reads.
#[tokio::test]
async fn an_old_task_running_beside_a_pending_one_reads_the_old_digest() {
    let workload = api(
        NEW,
        "updating",
        &[task("t-old", "running", OLD), task("t-new", "pending", NEW)],
        NEW,
    )
    .await;
    assert_eq!(
        digests(&workload),
        serde_json::json!([{"digest": OLD, "count": 1}])
    );
    assert_eq!(workload["rolloutState"], "updating");
}

/// A stop-first rolling update as Swarm reports it: the old task is already desired shutdown
/// while it still runs, and the new one is pending. RUNNING is still the old digest.
#[tokio::test]
async fn an_old_task_desired_shutdown_but_running_reads_the_old_digest() {
    let workload = api(
        NEW,
        "updating",
        &[
            TaskSeed {
                desired: "shutdown",
                ..task("t-old", "running", OLD)
            },
            task("t-new", "pending", NEW),
        ],
        NEW,
    )
    .await;
    assert_eq!(
        digests(&workload),
        serde_json::json!([{"digest": OLD, "count": 1}])
    );
    assert_eq!(workload["rolloutState"], "updating");
}

/// Old and new tasks both running (start-first), the old one already desired shutdown: both digests, each with its count.
#[tokio::test]
async fn old_and_new_tasks_running_list_both_digests() {
    let workload = api(
        NEW,
        "updating",
        &[
            TaskSeed {
                desired: "shutdown",
                ..task("t-old", "running", OLD)
            },
            task("t-new-1", "running", NEW),
            task("t-new-2", "running", NEW),
        ],
        NEW,
    )
    .await;
    assert_eq!(
        digests(&workload),
        serde_json::json!([{"digest": NEW, "count": 2}, {"digest": OLD, "count": 1}])
    );
    assert_eq!(workload["rolloutState"], "updating");
}

/// Settled on the declared digest with the registry unchanged: current, no rollout.
#[tokio::test]
async fn a_settled_service_on_the_registry_digest_is_current() {
    let workload = api(
        NEW,
        "completed",
        &[task("t-1", "running", NEW), task("t-2", "running", NEW)],
        NEW,
    )
    .await;
    assert_eq!(
        digests(&workload),
        serde_json::json!([{"digest": NEW, "count": 2}])
    );
    assert_eq!(workload["updateState"], "current");
    assert_eq!(workload["rolloutState"], "completed");
}

/// Settled on the declared digest while the registry moved on: still update-available, no
/// rollout under way.
#[tokio::test]
async fn a_settled_service_behind_the_registry_is_update_available() {
    let workload = api(
        NEW,
        "completed",
        &[task("t-1", "running", NEW), task("t-2", "running", NEW)],
        NEWER,
    )
    .await;
    assert_eq!(
        digests(&workload),
        serde_json::json!([{"digest": NEW, "count": 2}])
    );
    assert_eq!(workload["updateState"], "update-available");
    assert_eq!(workload["rolloutState"], "completed");
}

/// No task running: no RUNNING digest at all, rather than the spec's under that name.
#[tokio::test]
async fn no_running_task_lists_no_running_digest() {
    let workload = api(NEW, "", &[task("t-new", "pending", NEW)], NEW).await;
    assert!(digests(&workload).is_null(), "{workload}");
}
