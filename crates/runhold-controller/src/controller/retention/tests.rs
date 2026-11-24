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

use std::sync::atomic::{AtomicUsize, Ordering};

use super::*;
use crate::db::testing::memory;
use crate::hub::testing::wait_for;

/// `startSweep`: the first sweep runs at once, then one per interval, until the stop.
#[tokio::test(start_paused = true)]
async fn a_sweep_runs_at_once_then_on_its_interval() {
    let sweeps = Arc::new(AtomicUsize::new(0));
    let stop = CancellationToken::new();
    let counted = Arc::clone(&sweeps);
    let task = tokio::spawn(sweep_until(
        Duration::from_secs(60),
        stop.clone(),
        move || {
            counted.fetch_add(1, Ordering::SeqCst);
            async {}
        },
    ));

    wait_for(Duration::from_secs(1), "the first sweep", || {
        sweeps.load(Ordering::SeqCst) == 1
    })
    .await;
    tokio::time::sleep(Duration::from_secs(150)).await;
    assert_eq!(sweeps.load(Ordering::SeqCst), 3);

    stop.cancel();
    task.await.expect("the sweep ends on its stop");
}

/// Each table's sweep reaches its delete (`pruneDockerEvents`, `pruneTasks`,
/// `pruneServiceUpdateTransitions`, `pruneNotificationDispatches`): on an empty database each
/// succeeds.
#[tokio::test]
async fn every_table_prunes() {
    let db = memory().await;
    let cutoff: Timestamp = "2026-11-24T00:00:00Z".parse().expect("a timestamp");
    for table in [
        Table::DockerEvents,
        Table::Tasks,
        Table::ServiceUpdateTransitions,
        Table::NotificationDispatches,
    ] {
        if let Err(error) = table.prune(&db, cutoff).await {
            panic!("{}: {error}", table.failure());
        }
    }
}

/// `DeleteStaleServiceUpdateTransitions`: a transition older than the cutoff goes, a newer one
/// stays.
#[tokio::test]
async fn the_rollout_history_keeps_what_is_recent() {
    let db = memory().await;
    for at in ["2026-11-01T00:00:00Z", "2026-11-20T00:00:00Z"] {
        service_update_transitions::insert_service_update_transition(
            &db,
            &service_update_transitions::InsertServiceUpdateTransition {
                service_id: "svc-1".to_owned(),
                state: "paused".to_owned(),
                previous_state: "updating".to_owned(),
                message: String::new(),
                occurred_at: at.parse().expect("a timestamp"),
            },
        )
        .await
        .expect("a transition");
    }

    Table::ServiceUpdateTransitions
        .prune(&db, "2026-11-10T00:00:00Z".parse().expect("a timestamp"))
        .await
        .expect("a prune");

    let left =
        service_update_transitions::list_service_update_transitions_by_service(&db, "svc-1", 10)
            .await
            .expect("the transitions");
    assert_eq!(left.len(), 1);
}
