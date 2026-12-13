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

//! The inventory readiness signal (maintenance.md §10.14): only a complete service and task list
//! from the confirmed authority, stored, advances it; a change of authority clears it.

use runhold_protocol::wire::{InventoryKind, InventorySnapshotPayload};

use super::{send_services, versioned};
use crate::hub::authority::{InventoryReadiness, is_fresh};
use crate::hub::inventory::test_support::{snapshot, write_snapshot};
use crate::hub::testing::{Client, Fixture, Options, setup, sync_session, wait_session_gone};

/// A leader's snapshot of complete service and task lists, one service in it.
fn full(collected_at: &str, version: i64) -> InventorySnapshotPayload {
    let mut payload = snapshot(
        &[InventoryKind::Service, InventoryKind::Task],
        collected_at,
        true,
    );
    payload.services = Some(vec![versioned("svc-a", version, collected_at)]);
    payload.tasks = Some(Vec::new());
    payload
}

async fn send(
    fixture: &Fixture,
    client: &mut Client,
    payload: &InventorySnapshotPayload,
    id: &str,
) {
    write_snapshot(client, payload, id).await;
    sync_session(&fixture.hub, client).await;
}

#[tokio::test]
async fn only_a_confirmed_complete_service_and_task_list_advances_the_mark() {
    let fixture = setup(Options::default()).await;
    let baseline = fixture.hub.mark_baseline();
    let mut client = fixture.dial(fixture.agent_id).await;

    // The first claim is not confirmed yet: it may upsert, never prune, so it proves nothing.
    send(
        &fixture,
        &mut client,
        &full("2026-01-01T00:01:00Z", 1),
        "first",
    )
    .await;
    assert_eq!(fixture.hub.current_mark(), None);

    send(
        &fixture,
        &mut client,
        &full("2026-01-01T00:02:00Z", 2),
        "second",
    )
    .await;
    let mark = fixture
        .hub
        .current_mark()
        .expect("a confirmed full list marks");
    assert!(is_fresh(Some(&mark), baseline));

    // A service-only list and a task-only list are each half the picture.
    let after_full = fixture.hub.mark_baseline();
    send_services(
        &fixture,
        &mut client,
        "2026-01-01T00:03:00Z",
        vec![versioned("svc-a", 3, "2026-01-01T00:03:00Z")],
        "services-only",
    )
    .await;
    let mut tasks_only = snapshot(&[InventoryKind::Task], "2026-01-01T00:04:00Z", true);
    tasks_only.tasks = Some(Vec::new());
    send(&fixture, &mut client, &tasks_only, "tasks-only").await;
    assert!(
        !is_fresh(fixture.hub.current_mark().as_ref(), after_full),
        "a partial list advanced the mark"
    );

    send(
        &fixture,
        &mut client,
        &full("2026-01-01T00:05:00Z", 4),
        "third",
    )
    .await;
    assert!(is_fresh(fixture.hub.current_mark().as_ref(), after_full));
}

#[tokio::test]
async fn losing_authority_clears_the_mark() {
    let fixture = setup(Options::default()).await;
    let mut client = fixture.dial(fixture.agent_id).await;
    send(
        &fixture,
        &mut client,
        &full("2026-01-01T00:01:00Z", 1),
        "first",
    )
    .await;
    send(
        &fixture,
        &mut client,
        &full("2026-01-01T00:02:00Z", 2),
        "second",
    )
    .await;
    assert!(fixture.hub.current_mark().is_some());

    // Demoted: its own non-leader report ends its authority, and with it its marks.
    let mut demoted = full("2026-01-01T00:03:00Z", 3);
    demoted.is_leader = false;
    send(&fixture, &mut client, &demoted, "demoted").await;
    assert_eq!(fixture.hub.current_mark(), None);

    // Back as leader and confirmed, then gone: the session's end clears it too.
    send(
        &fixture,
        &mut client,
        &full("2026-01-01T00:04:00Z", 4),
        "again-1",
    )
    .await;
    send(
        &fixture,
        &mut client,
        &full("2026-01-01T00:05:00Z", 5),
        "again-2",
    )
    .await;
    assert!(fixture.hub.current_mark().is_some());
    drop(client);
    wait_session_gone(&fixture.hub, fixture.agent_id).await;
    assert_eq!(fixture.hub.current_mark(), None);
}

#[test]
fn freshness_needs_a_mark_newer_than_the_baseline() {
    use crate::hub::authority::InventoryMark;
    let mark = InventoryMark {
        session_id: "s".to_owned(),
        tasks: std::sync::Arc::default(),
        services: std::sync::Arc::default(),
        seq: 5,
    };
    assert!(is_fresh(Some(&mark), 4));
    assert!(!is_fresh(Some(&mark), 5));
    assert!(!is_fresh(None, 0));
}

/// A write under way reads as unsettled, and one that has ended, failed or not, counts once: a
/// reader comparing two readings sees any write that overlapped its look.
#[tokio::test]
async fn an_inventory_write_under_way_is_not_settled() {
    let fixture = setup(Options::default()).await;
    let before = fixture.hub.settled_writes().expect("no write at rest");
    let writing = fixture.hub.begin_inventory_write();
    assert_eq!(fixture.hub.settled_writes(), None);
    drop(writing);
    assert_eq!(fixture.hub.settled_writes(), Some(before + 1));
}

/// Storing a snapshot is one inventory write: the steps hold it from the first row to the last.
#[tokio::test]
async fn a_stored_snapshot_counts_as_one_inventory_write() {
    let fixture = setup(Options::default()).await;
    let before = fixture.hub.settled_writes().expect("no write at rest");
    let mut client = fixture.dial(fixture.agent_id).await;
    send(
        &fixture,
        &mut client,
        &full("2026-01-01T00:01:00Z", 1),
        "first",
    )
    .await;
    assert_eq!(fixture.hub.settled_writes(), Some(before + 1));
}

/// A partial service list from the session that published the mark changes the rows the mark
/// stood for, so it clears the mark: the gate never pairs that newer service state with the
/// older complete task view.
#[tokio::test]
async fn a_partial_list_from_the_marking_session_clears_the_mark() {
    let fixture = setup(Options::default()).await;
    let mut client = fixture.dial(fixture.agent_id).await;
    send(
        &fixture,
        &mut client,
        &full("2026-01-01T00:01:00Z", 1),
        "first",
    )
    .await;
    send(
        &fixture,
        &mut client,
        &full("2026-01-01T00:02:00Z", 2),
        "second",
    )
    .await;
    assert!(
        fixture.hub.current_mark().is_some(),
        "a confirmed full list marks"
    );

    let mut partial = snapshot(&[InventoryKind::Service], "2026-01-01T00:03:00Z", true);
    partial.services = Some(vec![versioned("svc-a", 3, "2026-01-01T00:03:00Z")]);
    send(&fixture, &mut client, &partial, "partial").await;
    assert_eq!(fixture.hub.current_mark(), None);
}

/// A snapshot from the marking session that fails after storing a service row leaves no mark over
/// that row: the clear runs before the first write, so a gate waits for the next complete
/// inventory rather than pair the newer service with the older task listing.
#[tokio::test]
async fn a_snapshot_that_fails_partway_leaves_no_mark() {
    let fixture = setup(Options::default()).await;
    let mut client = fixture.dial(fixture.agent_id).await;
    send(
        &fixture,
        &mut client,
        &full("2026-01-01T00:01:00Z", 1),
        "first",
    )
    .await;
    send(
        &fixture,
        &mut client,
        &full("2026-01-01T00:02:00Z", 2),
        "second",
    )
    .await;
    assert!(
        fixture.hub.current_mark().is_some(),
        "a confirmed full list marks"
    );

    // The service row is stored, then the task step fails.
    sqlx::query(
        "CREATE TRIGGER refuse_tasks BEFORE INSERT ON tasks BEGIN \
         SELECT RAISE(ABORT, 'refused'); END",
    )
    .execute(&fixture.db)
    .await
    .expect("refuse task rows");
    let mut failing = full("2026-01-01T00:03:00Z", 3);
    failing.tasks = Some(vec![runhold_protocol::wire::TaskRecord {
        task_id: "t-new".to_owned(),
        service_id: "svc-a".to_owned(),
        ..Default::default()
    }]);
    send(&fixture, &mut client, &failing, "failing").await;
    let stored: i64 = sqlx::query_scalar("SELECT version FROM services WHERE service_id = 'svc-a'")
        .fetch_one(&fixture.db)
        .await
        .expect("the service row");
    assert_eq!(stored, 3, "the service row was stored before the failure");
    assert_eq!(fixture.hub.current_mark(), None);
}

/// A partial list from the marking session clears the current mark, not the published one: what
/// that complete inventory listed is still a true report of its moment for a reader that judges
/// from the listing and checks the authority itself.
#[tokio::test]
async fn a_partial_list_keeps_the_published_mark() {
    let fixture = setup(Options::default()).await;
    let published = fixture.hub.subscribe_published_marks();
    let mut client = fixture.dial(fixture.agent_id).await;
    send(
        &fixture,
        &mut client,
        &full("2026-01-01T00:01:00Z", 1),
        "first",
    )
    .await;
    send(
        &fixture,
        &mut client,
        &full("2026-01-01T00:02:00Z", 2),
        "second",
    )
    .await;
    let mark = fixture
        .hub
        .current_mark()
        .expect("a confirmed full list marks");

    send_services(
        &fixture,
        &mut client,
        "2026-01-01T00:03:00Z",
        vec![versioned("svc-a", 3, "2026-01-01T00:03:00Z")],
        "services-only",
    )
    .await;

    assert_eq!(fixture.hub.current_mark(), None);
    assert_eq!(published.borrow().as_ref(), Some(&mark));
    assert!(fixture.hub.holds_authority(&mark.session_id));
}

/// A step after the services and tasks that fails does not hold back the mark: the services and
/// tasks it vouches for are stored, and a container row says nothing about them.
#[tokio::test]
async fn a_failed_container_row_still_marks_the_stored_services_and_tasks() {
    let fixture = setup(Options::default()).await;
    let mut client = fixture.dial(fixture.agent_id).await;
    send(
        &fixture,
        &mut client,
        &full("2026-01-01T00:01:00Z", 1),
        "first",
    )
    .await;
    send(
        &fixture,
        &mut client,
        &full("2026-01-01T00:02:00Z", 2),
        "second",
    )
    .await;
    let baseline = fixture.hub.mark_baseline();

    sqlx::query(
        "CREATE TRIGGER refuse_containers BEFORE INSERT ON containers BEGIN \
         SELECT RAISE(ABORT, 'refused'); END",
    )
    .execute(&fixture.db)
    .await
    .expect("refuse container rows");
    let mut failing = full("2026-01-01T00:03:00Z", 3);
    failing.containers = Some(vec![runhold_protocol::wire::ContainerRecord {
        container_id: "c-new".to_owned(),
        ..Default::default()
    }]);
    send(&fixture, &mut client, &failing, "failing").await;

    let containers: i64 = sqlx::query_scalar("SELECT COUNT(*) FROM containers")
        .fetch_one(&fixture.db)
        .await
        .expect("the containers");
    assert_eq!(containers, 0, "the container step failed");
    assert!(
        is_fresh(fixture.hub.current_mark().as_ref(), baseline),
        "the stored services and tasks marked"
    );
}
