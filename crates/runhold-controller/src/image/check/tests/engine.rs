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

//! `engine_test.go`.

use runhold_protocol::labels::{Policy, UpdatePolicy};

use crate::db::repo::image_checks::UpsertImageCheck;
use crate::db::testing::memory;
use crate::image::check::compute_state;
use crate::image::check::testing::{
    AMD64, FakeRegistry, NOW, StepClock, check_row, fetch_service, insert_node_and_task,
    insert_service, new_engine, upsert_check,
};
use crate::image::checkmodel;
use crate::image::registry::{self, Kind, RemoteDigest};

fn remote(digest: &str) -> RemoteDigest {
    RemoteDigest {
        digest: digest.to_owned(),
        ..RemoteDigest::default()
    }
}

/// Go: `TestComputeState_MonitorPolicy`
/// A monitor-only policy reports monitor whatever the registry says.
#[test]
fn compute_state_monitor_policy() {
    let policy = Policy {
        update: UpdatePolicy::MonitorOnly,
        ..Policy::default()
    };
    let (state, _) = compute_state(&policy, "sha256:old", &remote("sha256:abc"), "nginx:latest");
    assert_eq!(state, checkmodel::STATE_MONITOR);
}

/// Go: `TestComputeState_Current`
/// A running digest equal to the remote one is current.
#[test]
fn compute_state_current() {
    const DIGEST: &str = "sha256:aaaa";
    let (state, _) = compute_state(&Policy::default(), DIGEST, &remote(DIGEST), "nginx:latest");
    assert_eq!(state, checkmodel::STATE_CURRENT);
}

/// Go: `TestComputeState_IndexDigestIsCurrent`
/// A running digest naming the manifest list, in any spelling, is the image the tag names.
#[test]
fn compute_state_index_digest_is_current() {
    let remote = RemoteDigest {
        digest: "sha256:platform".to_owned(),
        index_digest: "sha256:index".to_owned(),
        ..RemoteDigest::default()
    };
    for running in [
        "sha256:index",
        "registry.example/app@sha256:index",
        "app@sha256:platform",
    ] {
        let (state, _) = compute_state(&Policy::default(), running, &remote, "app:latest");
        assert_eq!(state, checkmodel::STATE_CURRENT, "running {running:?}");
    }
    let (state, _) = compute_state(&Policy::default(), "sha256:other", &remote, "app:latest");
    assert_eq!(
        state,
        checkmodel::STATE_UPDATE_AVAILABLE,
        "an unrelated running digest"
    );
}

/// Go: `TestComputeState_UpdateAvailable`
/// A running digest the remote one differs from has an update.
#[test]
fn compute_state_update_available() {
    let (state, _) = compute_state(
        &Policy::default(),
        "sha256:old",
        &remote("sha256:new"),
        "nginx:latest",
    );
    assert_eq!(state, checkmodel::STATE_UPDATE_AVAILABLE);
}

/// Go: `TestComputeState_NoRunningDigest_UpdateAvailable`, changed by Q-1 (QA-172): an unknown
/// running digest is never current, and never update-available either, since nothing was
/// compared; it reads unknown under any policy, monitor-only included, so a forced check that
/// lifts the policy cannot read it as refreshable.
#[test]
fn compute_state_no_running_digest_is_unknown() {
    let monitor = Policy {
        update: runhold_protocol::labels::UpdatePolicy::MonitorOnly,
        ..Policy::default()
    };
    for policy in [Policy::default(), monitor] {
        let (state, reason) = compute_state(&policy, "", &remote("sha256:new"), "nginx:latest");
        assert_eq!(state, checkmodel::STATE_UNKNOWN, "{policy:?}");
        assert_eq!(reason, checkmodel::REASON_RUNNING_DIGEST_UNKNOWN);
    }
}

/// Go: `TestClassifyFailure`
/// Each registry sentinel maps to its persisted failure class.
#[test]
fn classify_failure() {
    let cases = [
        (Kind::AuthFailed, "auth"),
        (Kind::Forbidden, "forbidden"),
        (Kind::NotFound, "not_found"),
        (Kind::RateLimited, "rate_limited"),
        (Kind::Tls, "tls"),
        (Kind::ManifestMismatch, "manifest_mismatch"),
    ];
    for (kind, want) in cases {
        let error = registry::Error::for_tests(kind, "registry failure");
        assert_eq!(
            crate::image::check::classify_failure(&error),
            want,
            "{kind:?}"
        );
    }
}

/// Go: `TestCheck_KernelArchNodeChecksTheOCIPlatform`
/// A node reporting the kernel's `x86_64` is checked as `linux/amd64`, and the row an older
/// scan wrote under the kernel name is reconciled away.
#[tokio::test]
async fn check_kernel_arch_node_checks_the_oci_platform() {
    const SVC: &str = "svc-kernel-arch";
    const DIGEST: &str = "sha256:dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd";
    let db = memory().await;
    insert_service(&db, SVC, "nginx:latest", DIGEST, "").await;
    insert_node_and_task(&db, "node-kernel", "task-kernel", SVC, "x86_64", DIGEST).await;
    insert_node_and_task(&db, "node-oci", "task-oci", SVC, "amd64", DIGEST).await;
    upsert_check(
        &db,
        &UpsertImageCheck {
            image_ref: "nginx:latest".to_owned(),
            platform: "linux/x86_64".to_owned(),
            failure_class: Some(checkmodel::FAILURE_CLASS_MANIFEST_MISMATCH.to_owned()),
            failure_detail: Some("no manifest for linux/x86_64".to_owned()),
            last_check_at: NOW - 3600,
            ..UpsertImageCheck::default()
        },
    )
    .await;
    let registry = FakeRegistry::per_platform(
        [(AMD64.to_owned(), Ok(remote(DIGEST)))].into(),
        Err(registry::Error::for_tests(
            Kind::Other,
            "no manifest for this platform",
        )),
    );
    let engine = new_engine(&db, registry, &StepClock::new());

    let checked = engine.check(&fetch_service(&db, SVC).await).await;

    assert!(checked.error.is_none(), "{:?}", checked.error);
    assert_eq!(checked.result.update_state, checkmodel::STATE_CURRENT);
    assert!(check_row(&db, "nginx:latest", AMD64).await.is_some());
    assert!(
        check_row(&db, "nginx:latest", "linux/x86_64")
            .await
            .is_none(),
        "the kernel-named row is reconciled away"
    );
}
