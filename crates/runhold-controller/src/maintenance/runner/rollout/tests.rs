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
//! Reading a refreshed service's rollout, and the line it gives.

use super::*;

const OLD: &str = "registry.example/app:1@sha256:1111111111111111111111111111111111111111111111111111111111111111";
const NEW: &str = "registry.example/app:1@sha256:2222222222222222222222222222222222222222222222222222222222222222";

fn tracked(floor: Option<i64>) -> Tracked {
    Tracked {
        floor,
        old: ImageId::of(OLD),
        new: ImageId::of(NEW),
        foreign: false,
        dispatch: Dispatched::Applied,
    }
}

fn row(version: i64, declared: &str, previous: Option<&str>, state: Option<&str>) -> Service {
    Service {
        service_id: "svc-1".to_owned(),
        version,
        declared_image_ref: Some(declared.to_owned()),
        previous_image: previous.map(str::to_owned),
        update_state: state.map(str::to_owned),
        ..Service::default()
    }
}

/// With the written version, each state of the refresh's own rollout reads as its verdict.
#[test]
fn each_state_with_a_floor() {
    let refresh = tracked(Some(10));
    let cases = [
        (
            row(11, NEW, Some(OLD), Some("updating")),
            Step::Wait("the rollout is under way"),
        ),
        // A rollback still replaces tasks: the slot stays held.
        (
            row(12, OLD, Some(NEW), Some("rollback_started")),
            Step::Wait("the rollout is under way"),
        ),
        (
            row(11, NEW, Some(OLD), None),
            Step::Wait("the rollout is under way"),
        ),
        (
            row(11, NEW, Some(OLD), Some("completed")),
            Step::Done(Verdict::Completed),
        ),
        (
            row(11, NEW, Some(OLD), Some("paused")),
            Step::Done(Verdict::Paused),
        ),
        // A fast rollback seen only once it was over.
        (
            row(13, OLD, Some(NEW), Some("rollback_completed")),
            Step::Done(Verdict::RolledBack),
        ),
        (
            row(13, OLD, None, Some("rollback_paused")),
            Step::Done(Verdict::RolledBack),
        ),
        (
            row(11, OLD, Some(NEW), Some("completed")),
            Step::Done(Verdict::Unconfirmed(SUPERSEDED)),
        ),
        // Paused with another previous image: not this refresh's pause.
        (
            row(
                11,
                NEW,
                Some(
                    "registry.example/app:0@sha256:0000000000000000000000000000000000000000000000000000000000000000",
                ),
                Some("paused"),
            ),
            Step::Done(Verdict::Unconfirmed(MISMATCHED)),
        ),
    ];
    for (service, wanted) in cases {
        assert_eq!(
            rollout_step(&refresh, Some(&service)),
            wanted,
            "{service:?}"
        );
    }
}

/// A rollback whose previous image is neither the refresh's: not this refresh's rollback.
#[test]
fn a_rollback_from_a_third_image_is_unconfirmed() {
    let other = "registry.example/app:0@sha256:0000000000000000000000000000000000000000000000000000000000000000";
    for state in ["rollback_completed", "rollback_paused"] {
        assert_eq!(
            rollout_step(
                &tracked(Some(10)),
                Some(&row(13, OLD, Some(other), Some(state)))
            ),
            Step::Done(Verdict::Unconfirmed(MISMATCHED)),
            "{state}"
        );
    }
}

/// A row from before the written version says nothing about this rollout.
#[test]
fn a_stale_row_is_ignored() {
    let refresh = tracked(Some(10));
    for version in [9, 10] {
        let stale = row(version, OLD, None, Some("completed"));
        assert!(
            matches!(rollout_step(&refresh, Some(&stale)), Step::Wait(_)),
            "{version}"
        );
    }
}

/// Another update, seen while the refresh's rollout runs, is recorded, and whatever terminal
/// state follows is not this refresh's: a superseding deploy that pauses or rolls back included.
#[test]
fn another_update_is_never_attributed() {
    let refresh = tracked(Some(10));
    let other = "registry.example/app:2@sha256:3333333333333333333333333333333333333333333333333333333333333333";
    assert_eq!(
        rollout_step(&refresh, Some(&row(11, other, Some(NEW), Some("updating")))),
        Step::Foreign
    );
    let foreign = Tracked {
        foreign: true,
        ..refresh.clone()
    };
    assert!(matches!(
        rollout_step(&foreign, Some(&row(12, other, Some(NEW), Some("updating")))),
        Step::Wait(_)
    ));
    for state in ["paused", "rollback_completed", "completed"] {
        assert_eq!(
            rollout_step(&foreign, Some(&row(13, NEW, Some(OLD), Some(state)))),
            Step::Done(Verdict::Unconfirmed(FOREIGN)),
            "{state}: sticky once seen"
        );
        assert_eq!(
            rollout_step(&refresh, Some(&row(13, other, Some(NEW), Some(state)))),
            Step::Done(Verdict::Unconfirmed(FOREIGN)),
            "{state}: seen at the end"
        );
    }
}

/// The digest the refresh asked for under another tag is another update, not this one.
#[test]
fn the_requested_digest_under_another_tag_is_foreign() {
    let moved = row(
        11,
        "registry.example/app:other@sha256:2222222222222222222222222222222222222222222222222222222222222222",
        Some(OLD),
        Some("updating"),
    );
    assert_eq!(
        rollout_step(&tracked(Some(10)), Some(&moved)),
        Step::Foreign
    );
}

/// A rollback to an old image the spec never pinned: compared as a reference, it is the old one.
#[test]
fn a_rollback_to_an_unpinned_image() {
    let refresh = Tracked {
        old: ImageId::of("app:stable"),
        new: ImageId::of(
            "app:stable@sha256:2222222222222222222222222222222222222222222222222222222222222222",
        ),
        ..tracked(Some(10))
    };
    let rolled_back = row(
        12,
        "docker.io/library/app:stable",
        Some("app:stable@sha256:2222222222222222222222222222222222222222222222222222222222222222"),
        Some("rollback_completed"),
    );
    assert_eq!(
        rollout_step(&refresh, Some(&rolled_back)),
        Step::Done(Verdict::RolledBack)
    );
    assert_eq!(ImageId::of("app:stable").digest, None);
}

/// Without the written version only a completed rollout of the new image is believed; a row still
/// on the old image waits, so an old agent's unchanged row ends at the timeout.
#[test]
fn each_state_without_a_floor() {
    let refresh = tracked(None);
    assert_eq!(
        rollout_step(&refresh, Some(&row(5, NEW, Some(OLD), Some("completed")))),
        Step::Done(Verdict::Completed)
    );
    assert!(matches!(
        rollout_step(&refresh, Some(&row(5, OLD, None, Some("completed")))),
        Step::Wait(_)
    ));
    assert!(matches!(
        rollout_step(&refresh, Some(&row(5, NEW, Some(OLD), Some("updating")))),
        Step::Wait(_)
    ));
    for state in ["paused", "rollback_paused"] {
        assert_eq!(
            rollout_step(&refresh, Some(&row(5, NEW, Some(OLD), Some(state)))),
            Step::Done(Verdict::Unconfirmed(NO_FLOOR)),
            "{state}"
        );
    }
}

/// A service removed during its rollout is over.
#[test]
fn a_removed_service_is_gone() {
    assert_eq!(
        rollout_step(&tracked(Some(1)), None),
        Step::Done(Verdict::Gone)
    );
}

/// The line of an applied dispatch is the rollout's; an ambiguous dispatch's own line stands,
/// the rollout appended, so a lost answer never reads as updated.
#[test]
fn rollout_lines() {
    let applied = Dispatched::Applied;
    let timed_out = Verdict::TimedOut {
        after: Duration::from_secs(600),
        state: Some("updating".to_owned()),
    };
    let cases = [
        (Verdict::Completed, "updated", "refreshed to new digest"),
        (Verdict::RolledBack, "failed", "the rollout rolled back"),
        (Verdict::Paused, "failed", "the rollout paused on a failure"),
        (
            Verdict::Unconfirmed(SUPERSEDED),
            "failed",
            "rollout unconfirmed: superseded by another update",
        ),
        (
            Verdict::Gone,
            "failed",
            "the service was removed during its rollout",
        ),
        (
            timed_out.clone(),
            "failed",
            "rollout not finished within 10 minutes (updating)",
        ),
    ];
    for (verdict, result, detail) in cases {
        assert_eq!(
            rollout_line(&applied, &verdict),
            (result.to_owned(), detail.to_owned()),
            "{verdict:?}"
        );
    }
    let ambiguous = Dispatched::Ambiguous {
        result: "failed".to_owned(),
        detail: "outcome unknown".to_owned(),
    };
    assert_eq!(
        rollout_line(&ambiguous, &Verdict::Completed),
        (
            "failed".to_owned(),
            "outcome unknown; rollout then completed".to_owned()
        )
    );
    assert_eq!(
        rollout_line(
            &ambiguous,
            &Verdict::TimedOut {
                after: Duration::from_secs(90),
                state: None
            }
        )
        .1,
        "outcome unknown; rollout then not finished within 90 seconds (no update state)"
    );
}

/// A digest that does not validate is no digest: the whole text is the reference, so two such
/// images still compare, as text.
#[test]
fn an_invalid_digest_is_compared_as_text() {
    let id = ImageId::of("registry.example/app:1@sha256:1111");
    assert_eq!(id.reference, "registry.example/app:1@sha256:1111");
    assert_eq!(id.digest, None);
    assert_ne!(id, ImageId::of("registry.example/app:1@sha256:2222"));
}
