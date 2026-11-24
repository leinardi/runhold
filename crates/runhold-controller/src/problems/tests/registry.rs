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

//! `registry_test.go`.

use super::{
    TEST_IMAGE_REF, TEST_SERVICE_ID, ago, declared_image_service, failed_check, failed_refresh,
    find, has, kinds, options, resolved_ref,
};
use crate::db::stamp;
use crate::problems::{Kind, Snapshot, project};

/// The declared-image service with one failing check of `check_class`, and a refresh that failed
/// with `refresh_class` when there is one.
fn snapshot(check_class: &str, detail: &str, refresh_class: Option<&str>) -> Snapshot {
    let service = declared_image_service();
    let image_ref = resolved_ref(&service);
    assert_ne!(
        image_ref, service.image_ref,
        "the fixture must diverge: the resolved reference equals the declared one"
    );
    Snapshot {
        services: vec![service],
        image_checks: vec![failed_check(&image_ref, check_class, detail)],
        refresh_failures: refresh_class
            .map(|class| vec![failed_refresh("service", TEST_SERVICE_ID, class, ago(60))])
            .unwrap_or_default(),
        ..Snapshot::default()
    }
}

/// A registry failure a refresh failure on the same reference accounts for is one problem.
/// The fixture carries `runhold.declared-image`, which makes the two sides' keys diverge.
/// Go: `TestRegistryFailureSuppressedByEquivalentRefreshFailure`
#[test]
fn registry_failure_suppressed_by_equivalent_refresh_failure() {
    let found = project(&snapshot("auth", "unauthorized", Some("auth")), &options());
    assert!(
        !has(&found, Kind::RegistryAuthFailed),
        "{:?}",
        kinds(&found)
    );
    assert!(has(&found, Kind::ImageRefreshFailed));
}

/// A reference failing now for another reason than any refresh hit is its own problem.
/// Go: `TestRegistryFailureKeptWhenDifferentFromRefreshFailure`
#[test]
fn registry_failure_kept_when_different_from_refresh_failure() {
    let found = project(&snapshot("auth", "unauthorized", Some("tls")), &options());
    assert!(has(&found, Kind::RegistryAuthFailed), "{:?}", kinds(&found));
}

/// A refresh that failed for a reason of its own (`refresh_error`) accounts for no registry
/// state.
/// Go: `TestRegistryFailureKeptWhenRefreshFailedForItsOwnReason`
#[test]
fn registry_failure_kept_when_refresh_failed_for_its_own_reason() {
    let found = project(
        &snapshot("tls", "certificate expired", Some("refresh_error")),
        &options(),
    );
    assert!(
        has(&found, Kind::RegistryCheckFailed),
        "{:?}",
        kinds(&found)
    );
    assert!(has(&found, Kind::ImageRefreshFailed));
}

/// `digest_only_pinned` describes a reference with no mutable tag, not a registry failure.
/// Go: `TestDigestOnlyPinnedIsNotARegistryFailure`
#[test]
fn digest_only_pinned_is_not_a_registry_failure() {
    let found = project(&snapshot("digest_only_pinned", "", None), &options());
    assert!(
        !has(&found, Kind::RegistryCheckFailed) && !has(&found, Kind::RegistryAuthFailed),
        "{:?}",
        kinds(&found)
    );
}

/// Go: `TestNoCredentialIsAnAuthFailure`
#[test]
fn no_credential_is_an_auth_failure() {
    let snapshot = Snapshot {
        image_checks: vec![failed_check(TEST_IMAGE_REF, "no_credential", "")],
        ..Snapshot::default()
    };
    let problem = find(&project(&snapshot, &options()), Kind::RegistryAuthFailed);
    assert_eq!(problem.detail, "no registry credential configured");
}

/// Non-auth failures land on the generic kind, dated from the last check that worked.
/// Go: `TestRegistryCheckFailedKindAndSince`
#[test]
fn registry_check_failed_kind_and_since() {
    let snapshot = Snapshot {
        image_checks: vec![failed_check("nginx:latest", "rate_limited", "")],
        ..Snapshot::default()
    };
    let problem = find(&project(&snapshot, &options()), Kind::RegistryCheckFailed);
    assert_eq!(problem.detail, "registry check failed (registry-error)");
    assert_eq!(problem.since, stamp::rfc3339(ago(60)));
}
