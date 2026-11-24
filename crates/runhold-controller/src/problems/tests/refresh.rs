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

//! `refresh_test.go`.

use super::{
    TEST_AGENT_ID, TEST_DIGEST, TEST_IMAGE_REF, TEST_OLD_DIGEST, TEST_SERVICE_ID, ago,
    failed_refresh, find, has, now, options, resolved_ref, service, successful_check, text,
};
use runhold_protocol::labels::Defaults;

use crate::db::repo::containers::Container;
use crate::db::repo::image_update_history::LastAppliedRefresh;
use crate::db::stamp;
use crate::image::checkmodel::CheckTarget;
use crate::image::state;
use crate::inventory::workload_id;
use crate::problems::{Kind, Snapshot, project};

/// A snapshot of [`service`] at `digest` with a successful check and one failed refresh an hour
/// ago.
fn failing_service(digest: &str, failure_class: &str) -> Snapshot {
    let service = service(digest);
    Snapshot {
        image_checks: vec![successful_check(&resolved_ref(&service))],
        services: vec![service],
        refresh_failures: vec![failed_refresh(
            "service",
            TEST_SERVICE_ID,
            failure_class,
            ago(60),
        )],
        ..Snapshot::default()
    }
}

/// A failure whose target is still on the old digest is unresolved.
/// Go: `TestRefreshFailureUnresolvedIsReported`
#[test]
fn refresh_failure_unresolved_is_reported() {
    let found = project(&failing_service(TEST_OLD_DIGEST, "transport"), &options());
    let problem = find(&found, Kind::ImageRefreshFailed);
    assert_eq!(
        (problem.target_type.as_str(), problem.target_id.as_str()),
        ("service", TEST_SERVICE_ID)
    );
    assert_eq!(problem.since, stamp::rfc3339(ago(60)), "the run's start");
}

/// How a recorded failure of a still-existing service is resolved, or kept, by later applied
/// runs and by the target's current check.
/// Go: `TestRefreshFailure`
#[test]
fn refresh_failure() {
    let applied = |target_type: &str, at: jiff::Timestamp| {
        vec![LastAppliedRefresh {
            target_type: target_type.to_owned(),
            target_id: TEST_SERVICE_ID.to_owned(),
            last_applied_at: at.as_second(),
        }]
    };
    let cases = [
        // A later applied run for the same target means a refresh has since landed.
        (
            "ResolvedByLaterAppliedRun",
            TEST_OLD_DIGEST,
            applied("service", ago(1)),
            false,
        ),
        // An earlier applied run resolves nothing: the failure happened after it.
        (
            "NotResolvedByEarlierAppliedRun",
            TEST_OLD_DIGEST,
            applied("service", ago(120)),
            true,
        ),
        // A Compose target's applied run must not resolve a Swarm service's failure.
        (
            "NotResolvedByOtherTargetType",
            TEST_OLD_DIGEST,
            applied("compose_service", now()),
            true,
        ),
        // A check reading current resolves the failure however the target got there.
        ("ResolvedWhenCheckIsCurrent", TEST_DIGEST, Vec::new(), false),
    ];
    for (name, digest, last_applied, reported) in cases {
        let snapshot = Snapshot {
            last_applied,
            ..failing_service(digest, "transport")
        };
        assert_eq!(
            has(&project(&snapshot, &options()), Kind::ImageRefreshFailed),
            reported,
            "{name}"
        );
    }
}

/// A target that no longer exists has no state left to be wrong.
/// Go: `TestRefreshFailureResolvedWhenTargetGone`
#[test]
fn refresh_failure_resolved_when_target_gone() {
    let snapshot = Snapshot {
        refresh_failures: vec![failed_refresh("service", "removed", "transport", ago(60))],
        ..Snapshot::default()
    };
    assert!(!has(
        &project(&snapshot, &options()),
        Kind::ImageRefreshFailed
    ));
}

/// A target type this module cannot resolve keeps its failure: silence is not evidence.
/// Go: `TestRefreshFailureUnknownTargetTypeIsKept`
#[test]
fn refresh_failure_unknown_target_type_is_kept() {
    let snapshot = Snapshot {
        refresh_failures: vec![failed_refresh("something_else", "x", "transport", ago(60))],
        ..Snapshot::default()
    };
    assert!(has(
        &project(&snapshot, &options()),
        Kind::ImageRefreshFailed
    ));
}

/// Compose targets resolve through their workload ID back to one of their containers.
/// Go: `TestComposeRefreshFailureResolvesThroughContainers`
#[test]
fn compose_refresh_failure_resolves_through_containers() {
    let target_id = workload_id::compose(TEST_AGENT_ID, "media", "web");
    let container = Container {
        container_id: "c1".to_owned(),
        agent_id: text(TEST_AGENT_ID),
        name: "media-web-1".to_owned(),
        image_ref: TEST_IMAGE_REF.to_owned(),
        image_digest: text(TEST_DIGEST),
        status: "running".to_owned(),
        compose_project: text("media"),
        compose_service: text("web"),
        ..Container::default()
    };
    let image_ref = state::resolved_ref_for_target(
        &CheckTarget::from_container(&container),
        &Defaults::default(),
    );
    let mut snapshot = Snapshot {
        containers: vec![container],
        image_checks: vec![successful_check(&image_ref)],
        refresh_failures: vec![failed_refresh(
            "compose_service",
            &target_id,
            "transport",
            ago(60),
        )],
        ..Snapshot::default()
    };
    assert!(
        !has(&project(&snapshot, &options()), Kind::ImageRefreshFailed),
        "a Compose target running the current digest must resolve its failure"
    );

    // With no container left for that project and service, the workload is gone.
    snapshot.containers.clear();
    snapshot.image_checks.clear();
    assert!(
        !has(&project(&snapshot, &options()), Kind::ImageRefreshFailed),
        "a Compose workload with no containers left is gone"
    );
}

/// Only the newest run per target is reported.
/// Go: `TestRefreshFailuresDedupedByTarget`
#[test]
fn refresh_failures_deduped_by_target() {
    let mut snapshot = failing_service(TEST_OLD_DIGEST, "transport");
    let mut older = failed_refresh("service", TEST_SERVICE_ID, "tls", ago(120));
    older.id = "run0".to_owned();
    snapshot.refresh_failures.push(older);
    let count = project(&snapshot, &options())
        .iter()
        .filter(|problem| problem.kind == Kind::ImageRefreshFailed)
        .count();
    assert_eq!(count, 1);
}

/// Outcomes that are not failures must not be announced as failures.
/// Go: `TestRefreshOutcomeWording`
#[test]
fn refresh_outcome_wording() {
    let cases = [
        (
            "timeout",
            "refresh outcome unknown \u{2014} it may or may not have taken effect",
        ),
        (
            "partial",
            "refresh partially applied \u{2014} some instances refreshed and some did not",
        ),
    ];
    for (outcome, want) in cases {
        let mut snapshot = failing_service(TEST_OLD_DIGEST, "");
        snapshot.refresh_failures[0].outcome = outcome.to_owned();
        let problem = find(&project(&snapshot, &options()), Kind::ImageRefreshFailed);
        assert_eq!(problem.detail, want, "{outcome}");
    }
}
