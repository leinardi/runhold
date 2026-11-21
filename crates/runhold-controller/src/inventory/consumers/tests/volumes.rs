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
//! Volumes: owner-scoped coverage and the reclaim algorithm (`volumes_test.go`).

use runhold_protocol::labels::KEY_PRUNE_PROTECT;

use super::*;
use crate::inventory::consumers::Safety;

/// An hour past the reclaim window.
fn just_over() -> SignedDuration {
    reclaim_after() + SignedDuration::from_hours(1)
}

/// The stored last-used stamp of `name` on agent A.
async fn last_seen_used_at(world: &World, name: &str) -> Option<String> {
    volume_rows::get_volume_by_name_and_agent(&world.db, name, AGENT_A)
        .await
        .expect("get volume")
        .expect("the volume exists")
        .last_seen_used_at
}

/// A delayed snapshot must not rewind a volume's last-used stamp.
/// Go: `TestMarkVolumeUsed_NeverMovesBackwards`
#[tokio::test]
async fn mark_volume_used_never_moves_backwards() {
    let world = World::new().await;
    world.add_agent(AGENT_A, "online", SESS_A).await;
    world
        .add_volume(
            "vol-monotonic",
            AGENT_A,
            Some(world.ago(just_over())),
            Some(world.now),
            None,
        )
        .await;
    let older = stamp::rfc3339(world.ago(reclaim_after() * 2));
    volume_rows::mark_volume_used(&world.db, "vol-monotonic", AGENT_A, &older)
        .await
        .expect("mark volume used");
    assert_eq!(
        last_seen_used_at(&world, "vol-monotonic").await,
        Some(world.stamp())
    );

    let forward = stamp::rfc3339(
        world
            .now
            .checked_add(SignedDuration::from_hours(1))
            .expect("a timestamp"),
    );
    volume_rows::mark_volume_used(&world.db, "vol-monotonic", AGENT_A, &forward)
        .await
        .expect("mark volume used forward");
    assert_eq!(
        last_seen_used_at(&world, "vol-monotonic").await,
        Some(forward)
    );
}

/// Another node being offline says nothing about this node's volume.
/// Go: `TestProject_VolumeCoverageIsOwnerScoped`
#[tokio::test]
async fn volume_coverage_is_owner_scoped() {
    let world = World::new().await;
    world.add_agent(AGENT_A, "online", SESS_A).await;
    world.add_agent(AGENT_B, "offline", "").await;
    world
        .cover(
            AGENT_A,
            SESS_A,
            &[InventoryKind::Container, InventoryKind::Volume],
        )
        .await;
    let first_seen = Some(world.ago(just_over()));
    world
        .add_volume("vol-a", AGENT_A, first_seen, None, None)
        .await;
    world
        .add_volume("vol-b", AGENT_B, first_seen, None, None)
        .await;
    let projection = world.project().await;
    let got = volume(&projection, "vol-a", AGENT_A);
    assert_eq!(
        got.verdict.safe_to_remove,
        Safety::Safe,
        "{}",
        got.verdict.unknown_reason
    );
    let got = volume(&projection, "vol-b", AGENT_B);
    assert_eq!(got.verdict.safe_to_remove, Safety::Unknown);
    assert!(
        !got.reclaim_candidate,
        "unknown is never a reclaim candidate"
    );
}

/// Go: `TestProject_VolumeMountMakesItInUse`
#[tokio::test]
async fn volume_mount_makes_it_in_use() {
    let world = World::new().await;
    world.add_agent(AGENT_A, "online", SESS_A).await;
    world
        .cover(
            AGENT_A,
            SESS_A,
            &[InventoryKind::Container, InventoryKind::Volume],
        )
        .await;
    world
        .add_volume(
            "vol-mounted",
            AGENT_A,
            Some(world.ago(just_over())),
            Some(world.now),
            None,
        )
        .await;
    let mount = MountRef {
        destination: "/data".to_owned(),
        ..volume_mount("vol-mounted")
    };
    world
        .add_container("ctr-db", "db", AGENT_A, None, Some(&[mount]))
        .await;
    let projection = world.project().await;
    let got = volume(&projection, "vol-mounted", AGENT_A);
    assert_eq!(got.verdict.safe_to_remove, Safety::InUse);
    assert!(
        !got.reclaim_candidate,
        "an in-use volume is never a reclaim candidate"
    );
}

/// A bind mount names no volume.
/// Go: `TestProject_BindMountsDoNotConsumeVolumes`
#[tokio::test]
async fn bind_mounts_do_not_consume_volumes() {
    let world = World::new().await;
    world.add_agent(AGENT_A, "online", SESS_A).await;
    world
        .cover(
            AGENT_A,
            SESS_A,
            &[InventoryKind::Container, InventoryKind::Volume],
        )
        .await;
    world
        .add_volume(
            "vol-untouched",
            AGENT_A,
            Some(world.ago(just_over())),
            None,
            None,
        )
        .await;
    let bind = MountRef {
        mount_type: "bind".to_owned(),
        destination: "/etc/localtime".to_owned(),
        ..MountRef::default()
    };
    world
        .add_container("ctr-bind", "bind", AGENT_A, None, Some(&[bind]))
        .await;
    let projection = world.project().await;
    assert_eq!(
        volume(&projection, "vol-untouched", AGENT_A)
            .verdict
            .safe_to_remove,
        Safety::Safe
    );
}

/// Go: `TestProject_ReclaimCandidateBoundaries`
#[tokio::test]
async fn reclaim_candidate_boundaries() {
    let just_under = reclaim_after() - SignedDuration::from_hours(1);
    // (name, observed ago, last used ago (None: never), protected, want)
    let cases = [
        (
            "observed long enough, never used",
            just_over(),
            None,
            false,
            true,
        ),
        (
            "observed long enough, unused long enough",
            just_over(),
            Some(just_over()),
            false,
            true,
        ),
        (
            "only just discovered, never seen in use",
            just_under,
            None,
            false,
            false,
        ),
        (
            "observed long enough but used recently",
            just_over(),
            Some(just_under),
            false,
            false,
        ),
        ("protected", just_over(), None, true, false),
    ];
    for (name, observed_ago, last_used_ago, protected, want) in cases {
        let world = World::new().await;
        world.add_agent(AGENT_A, "online", SESS_A).await;
        world
            .cover(
                AGENT_A,
                SESS_A,
                &[InventoryKind::Container, InventoryKind::Volume],
            )
            .await;
        let labels: Option<&[(&str, &str)]> = protected.then_some(&[(KEY_PRUNE_PROTECT, "true")]);
        let last_used = last_used_ago.map(|ago| world.ago(ago));
        world
            .add_volume(
                "vol-x",
                AGENT_A,
                Some(world.ago(observed_ago)),
                last_used,
                labels,
            )
            .await;
        let projection = world.project().await;
        let got = volume(&projection, "vol-x", AGENT_A);
        assert_eq!(
            got.reclaim_candidate, want,
            "{name}: safety {:?}, protected {}",
            got.verdict.safe_to_remove, got.protected
        );
    }
}

/// A row with no observation age is never guessed one.
/// Go: `TestProject_VolumeWithNoFirstSeenAtIsNotReclaimable`
#[tokio::test]
async fn volume_with_no_first_seen_at_is_not_reclaimable() {
    let world = World::new().await;
    world.add_agent(AGENT_A, "online", SESS_A).await;
    world
        .cover(
            AGENT_A,
            SESS_A,
            &[InventoryKind::Container, InventoryKind::Volume],
        )
        .await;
    world
        .add_volume("vol-legacy", AGENT_A, None, None, None)
        .await;
    let projection = world.project().await;
    let got = volume(&projection, "vol-legacy", AGENT_A);
    assert_eq!(got.verdict.safe_to_remove, Safety::Safe, "precondition");
    assert!(!got.reclaim_candidate);
}
