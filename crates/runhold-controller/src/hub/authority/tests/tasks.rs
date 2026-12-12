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

//! The confirmed leader's task lists removing the unfinished tasks Swarm no longer lists.

use std::time::Duration;

use runhold_protocol::wire::{InventoryKind, InventorySnapshotPayload, TaskRecord};

use super::raw_snapshot;
use crate::db::repo::tasks::{UpsertTask, upsert_task_rows};
use crate::eventbus::EventType;
use crate::hub::inventory::test_support::{
    drain_events, next_event, row_exists, service, snapshot, write_snapshot,
};
use crate::hub::testing::{Client, Fixture, Options, setup, sync_session, write};

/// A running task record collected at `collected_at`.
fn running(task_id: &str, collected_at: &str) -> TaskRecord {
    TaskRecord {
        task_id: task_id.to_owned(),
        current_state: "running".to_owned(),
        desired_state: "running".to_owned(),
        image_ref: "nginx:latest".to_owned(),
        version: 2,
        collected_at: collected_at.to_owned(),
        ..TaskRecord::default()
    }
}

/// A leader-claiming task update (`send_task_update`'s kinds) listing `task_ids` and no services.
fn tasks_snapshot(collected_at: &str, task_ids: &[&str]) -> InventorySnapshotPayload {
    let mut payload = snapshot(
        &[InventoryKind::Task, InventoryKind::Service],
        collected_at,
        true,
    );
    payload.services = Some(Vec::new());
    payload.tasks = Some(
        task_ids
            .iter()
            .map(|task_id| running(task_id, collected_at))
            .collect(),
    );
    payload
}

/// Sends `payload` and waits until it was handled.
async fn send(
    fixture: &Fixture,
    client: &mut Client,
    payload: &InventorySnapshotPayload,
    id: &str,
) {
    write_snapshot(client, payload, id).await;
    sync_session(&fixture.hub, client).await;
}

/// Sends one leader task list per time in `times`, each listing `task_ids`.
async fn send_lists(fixture: &Fixture, client: &mut Client, times: &[&str], task_ids: &[&str]) {
    for at in times {
        let payload = tasks_snapshot(at, task_ids);
        send(fixture, client, &payload, &format!("tasks-leader-{at}")).await;
    }
}

/// Seeds a task row in `state` directly, as an earlier snapshot left it.
async fn seed_task(fixture: &Fixture, task_id: &str, state: &str) {
    let row = UpsertTask {
        task_id: task_id.to_owned(),
        image_ref: "nginx:latest".to_owned(),
        current_state: state.to_owned(),
        desired_state: state.to_owned(),
        version: 1,
        collected_at: "2026-01-01T00:00:00Z".to_owned(),
        ..UpsertTask::default()
    };
    upsert_task_rows(&fixture.db, &row).await.unwrap();
}

async fn task_exists(fixture: &Fixture, task_id: &str) -> bool {
    row_exists(&fixture.db, "tasks", "task_id", task_id).await
}

/// A running task Swarm dropped from its list while the controller was not looking stays counted
/// as a replica unless the confirmed leader's lists remove it; a finished one stays as history.
#[tokio::test]
async fn confirmed_leader_task_lists_prune_vanished_unfinished_tasks() {
    let fixture = setup(Options::default()).await;
    seed_task(&fixture, "task-ghost", "running").await;
    seed_task(&fixture, "task-history", "shutdown").await;
    let mut client = fixture.dial(fixture.agent_id).await;

    send_lists(
        &fixture,
        &mut client,
        &["2026-01-01T00:01:00Z"],
        &["task-live"],
    )
    .await;
    assert!(task_exists(&fixture, "task-live").await);
    assert!(
        task_exists(&fixture, "task-ghost").await,
        "an unconfirmed candidate's list must not prune tasks"
    );

    send_lists(
        &fixture,
        &mut client,
        &["2026-01-01T00:02:00Z"],
        &["task-live"],
    )
    .await;
    assert!(
        task_exists(&fixture, "task-ghost").await,
        "one confirmed omission must not prune: the task may be newer than the list"
    );

    send_lists(
        &fixture,
        &mut client,
        &["2026-01-01T00:03:00Z"],
        &["task-live"],
    )
    .await;
    assert!(
        !task_exists(&fixture, "task-ghost").await,
        "a second confirmed omission in a row must prune the task"
    );
    assert!(
        task_exists(&fixture, "task-history").await,
        "a finished task is history, left to task retention"
    );
    assert!(task_exists(&fixture, "task-live").await);
}

/// Another manager, its clock behind the leader's, reports a task created after the leader took
/// its list, and that list arrives after the report: comparing the two clocks would call the task
/// older than the list and remove it for good. One omission only marks it, and the next list,
/// which holds it, clears the mark.
#[tokio::test]
async fn task_newer_than_a_leader_list_survives_a_skewed_follower_clock() {
    let fixture = setup(Options::default()).await;
    let mut client = fixture.dial(fixture.agent_id).await;
    send_lists(
        &fixture,
        &mut client,
        &["2026-01-01T00:10:00Z", "2026-01-01T00:10:30Z"],
        &[],
    )
    .await;

    // Tasks the sender does not claim as a kind: upserted, outside the authority decision.
    let mut follower = snapshot(&[], "2026-01-01T00:09:01Z", false);
    follower.tasks = Some(vec![running("task-new", "2026-01-01T00:09:01Z")]);
    send(&fixture, &mut client, &follower, "tasks-skewed-follower").await;
    assert!(task_exists(&fixture, "task-new").await, "precondition");

    send_lists(&fixture, &mut client, &["2026-01-01T00:10:45Z"], &[]).await;
    assert!(
        task_exists(&fixture, "task-new").await,
        "a leader list taken before the task existed must not remove it"
    );

    send_lists(
        &fixture,
        &mut client,
        &["2026-01-01T00:11:00Z"],
        &["task-new"],
    )
    .await;
    send_lists(&fixture, &mut client, &["2026-01-01T00:11:30Z"], &[]).await;
    assert!(
        task_exists(&fixture, "task-new").await,
        "a list holding the task clears its mark, so the next omission is a first one again"
    );
}

#[tokio::test]
async fn non_leader_task_lists_never_prune_tasks() {
    let fixture = setup(Options::default()).await;
    seed_task(&fixture, "task-ghost", "running").await;
    let mut client = fixture.dial(fixture.agent_id).await;
    for at in [
        "2026-01-01T00:01:00Z",
        "2026-01-01T00:02:00Z",
        "2026-01-01T00:03:00Z",
    ] {
        let mut payload = tasks_snapshot(at, &["task-live"]);
        payload.is_leader = false;
        send(
            &fixture,
            &mut client,
            &payload,
            &format!("tasks-follower-{at}"),
        )
        .await;
    }
    assert!(
        task_exists(&fixture, "task-ghost").await,
        "a non-leader's task list must never prune"
    );
}

/// A follower's list taken before Swarm dropped the task, delivered after the leader's prune,
/// must not put the ghost replica back; the confirmed leader's own list still can.
#[tokio::test]
async fn pruned_task_comes_back_only_through_the_confirmed_leader() {
    let fixture = setup(Options::default()).await;
    seed_task(&fixture, "task-ghost", "running").await;
    let mut client = fixture.dial(fixture.agent_id).await;
    send_lists(
        &fixture,
        &mut client,
        &[
            "2026-01-01T00:01:00Z",
            "2026-01-01T00:02:00Z",
            "2026-01-01T00:03:00Z",
        ],
        &["task-live"],
    )
    .await;
    assert!(
        !task_exists(&fixture, "task-ghost").await,
        "precondition: pruned"
    );

    let mut delayed = tasks_snapshot("2026-01-01T00:04:00Z", &["task-ghost", "task-live"]);
    delayed.is_leader = false;
    send(&fixture, &mut client, &delayed, "tasks-delayed-follower").await;
    assert!(
        !task_exists(&fixture, "task-ghost").await,
        "the tombstone must keep a delayed follower list from inserting the task back"
    );

    // The follower list demoted the session: two claims confirm it again.
    send_lists(
        &fixture,
        &mut client,
        &["2026-01-01T00:05:00Z", "2026-01-01T00:06:00Z"],
        &["task-ghost", "task-live"],
    )
    .await;
    assert!(
        task_exists(&fixture, "task-ghost").await,
        "a confirmed leader list holding the task is Swarm's word that it exists"
    );
}

/// A declared task kind with no task array would read as "no tasks" and mark or prune every
/// unfinished task: the snapshot is refused before the authority decision.
#[tokio::test]
async fn null_task_array_is_refused_without_pruning() {
    let fixture = setup(Options::default()).await;
    let mut client = fixture.dial(fixture.agent_id).await;
    send_lists(
        &fixture,
        &mut client,
        &["2026-01-01T00:01:00Z", "2026-01-01T00:02:00Z"],
        &["task-kept", "task-live"],
    )
    .await;

    for at in ["2026-01-01T00:03:00Z", "2026-01-01T00:04:00Z"] {
        let mut malformed = tasks_snapshot(at, &[]);
        malformed.tasks = None;
        let raw = runhold_protocol::go_json::to_string(&malformed).unwrap();
        assert!(
            raw.contains(r#""tasks":null"#),
            "precondition: the payload carries \"tasks\":null, got {raw}"
        );
        write(
            &mut client,
            &raw_snapshot(&format!("tasks-null-{at}"), &raw),
        )
        .await;
        sync_session(&fixture.hub, &mut client).await;
    }
    assert!(
        task_exists(&fixture, "task-kept").await,
        "a null task array must not prune"
    );

    send_lists(
        &fixture,
        &mut client,
        &["2026-01-01T00:05:00Z", "2026-01-01T00:06:00Z"],
        &["task-live"],
    )
    .await;
    assert!(
        !task_exists(&fixture, "task-kept").await,
        "precondition: the session was a confirmed leader all along"
    );
}

/// A complete task list prunes even when no other kind comes with it.
#[tokio::test]
async fn task_only_lists_from_the_confirmed_leader_prune() {
    let fixture = setup(Options::default()).await;
    seed_task(&fixture, "task-ghost", "running").await;
    let mut client = fixture.dial(fixture.agent_id).await;
    for at in [
        "2026-01-01T00:01:00Z",
        "2026-01-01T00:02:00Z",
        "2026-01-01T00:03:00Z",
    ] {
        let mut payload = snapshot(&[InventoryKind::Task], at, true);
        payload.tasks = Some(vec![running("task-live", at)]);
        send(&fixture, &mut client, &payload, &format!("tasks-only-{at}")).await;
    }
    assert!(
        !task_exists(&fixture, "task-ghost").await,
        "a task-only list must reach the authority decision and prune"
    );
}

/// Empty lists that prune a service's last running task report the drop.
#[tokio::test]
async fn pruning_the_last_running_task_publishes_the_replica_drop() {
    let fixture = setup(Options {
        with_bus: true,
        ..Options::default()
    })
    .await;
    let mut subscription = fixture.bus.as_ref().unwrap().subscribe();
    let mut client = fixture.dial(fixture.agent_id).await;
    let with_tasks = |collected_at: &str, task_ids: &[&str]| {
        let mut payload = snapshot(
            &[InventoryKind::Task, InventoryKind::Service],
            collected_at,
            true,
        );
        let mut record = service("svc-pruned-task", "svc-pruned-task", collected_at);
        record.replicas_desired = 1;
        record.version = 1;
        payload.services = Some(vec![record]);
        payload.tasks = Some(
            task_ids
                .iter()
                .map(|task_id| TaskRecord {
                    service_id: "svc-pruned-task".to_owned(),
                    ..running(task_id, collected_at)
                })
                .collect(),
        );
        payload
    };
    for (at, task_ids) in [
        ("2026-01-01T00:01:00Z", &["task-1"][..]),
        ("2026-01-01T00:02:00Z", &["task-1"][..]),
        ("2026-01-01T00:03:00Z", &[][..]),
    ] {
        send(
            &fixture,
            &mut client,
            &with_tasks(at, task_ids),
            &format!("tasks-{at}"),
        )
        .await;
    }
    drain_events(&mut subscription).await;

    write_snapshot(
        &mut client,
        &with_tasks("2026-01-01T00:04:00Z", &[]),
        "tasks-empty",
    )
    .await;
    let event = next_event(
        &mut subscription,
        EventType::ServiceStatusChanged,
        Duration::from_secs(2),
    )
    .await
    .expect("a service.status_changed event for the pruned task");
    assert_eq!(event["serviceId"], "svc-pruned-task");
    assert_eq!(event["status"], "0/1");
    assert_eq!(event["previousStatus"], "1/1");
}
