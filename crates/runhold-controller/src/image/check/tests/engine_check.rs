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

//! `engine_check_test.go`.

use std::sync::Arc;
use std::sync::atomic::{AtomicBool, Ordering};

use clock::Clock as _;
use runhold_protocol::image;
use runhold_protocol::labels::{Defaults, PolicySource, UpdatePolicy};
use runhold_protocol::platform::Platform;
use sqlx::SqlitePool;

use crate::db::repo::image_checks::{UpsertImageCheck, get_image_check};
use crate::db::repo::tasks::{UpsertTask, upsert_task_rows};
use crate::db::testing::memory;
use crate::image::check::platform::{PlatformInfo, PlatformPass};
use crate::image::check::testing::{
    AMD64, ARM64, Answer, BlockingRegistry, FakeRegistry, NOW, PerRegistry, RefreshOnList,
    StepClock, check_row, fetch_service, insert_node, insert_node_and_task, insert_service,
    insert_service_declared, insert_task, new_engine, new_engine_with, seed_check, upsert_check,
};
use crate::image::check::{CheckResult, Engine, Registry, SweepStops, Unchecked, policy_of};
use crate::image::checkmodel::{self, CheckTarget, DecisionClass, TargetPlatform};
use crate::image::registry::{self, Kind, RemoteDigest};

fn remote(digest: &str) -> RemoteDigest {
    RemoteDigest {
        digest: digest.to_owned(),
        ..RemoteDigest::default()
    }
}

fn failure(kind: Kind) -> Answer {
    Err(registry::Error::for_tests(kind, "registry failure"))
}

/// A registry answering every platform with an empty success, Go's zero `fakeRegistryClient`.
fn empty_registry() -> Arc<FakeRegistry> {
    Arc::new(FakeRegistry::default())
}

/// Checks the service `service_id` as stored, asserting the check itself did not fail.
/// A running digest for a service whose test is about a gate or a resolution, not about an unknown
/// running digest (QA-172), so its comparison is made.
const RUNNING: &str = "sha256:1111111111111111111111111111111111111111111111111111111111111111";

async fn check_service(engine: &Engine, db: &SqlitePool, service_id: &str) -> CheckResult {
    let checked = engine.check(&fetch_service(db, service_id).await).await;
    assert!(
        checked.error.is_none(),
        "check {service_id}: {:?}",
        checked.error
    );
    checked.result
}

/// Go: `TestCheck`
/// The pinned, monitor and disabled gates each give their state and decision, a disabled label
/// outranking a semver-looking tag and a digest pin outranking the label.
#[tokio::test]
async fn check() {
    const DIGEST_PIN: &str =
        "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa";
    const MONITOR: &str = r#"{"runhold.update":"monitor-only"}"#;
    const DISABLED: &str = r#"{"runhold.update":"disabled"}"#;
    struct Gate {
        name: &'static str,
        image_ref: String,
        labels: &'static str,
        registry: Arc<FakeRegistry>,
        state: &'static str,
        decision: DecisionClass,
    }
    let cases = [
        Gate {
            name: "SemverPinned",
            image_ref: "nginx:1.27.0".to_owned(),
            labels: "",
            registry: empty_registry(),
            state: checkmodel::STATE_SEMVER_PINNED,
            decision: DecisionClass::Blocked,
        },
        Gate {
            name: "DigestPinned",
            image_ref: format!("nginx@{DIGEST_PIN}"),
            labels: "",
            registry: empty_registry(),
            state: checkmodel::STATE_PINNED,
            decision: DecisionClass::Unsafe,
        },
        Gate {
            // A new remote digest still reads monitor under a monitor-only label.
            name: "MonitorLabel",
            image_ref: "nginx:latest".to_owned(),
            labels: MONITOR,
            registry: FakeRegistry::answering(remote("sha256:new")),
            state: checkmodel::STATE_MONITOR,
            decision: DecisionClass::Informational,
        },
        Gate {
            // The disabled reason makes the decision skipped, not informational.
            name: "DisabledLabel",
            image_ref: "nginx:latest".to_owned(),
            labels: DISABLED,
            registry: empty_registry(),
            state: checkmodel::STATE_MONITOR,
            decision: DecisionClass::Skipped,
        },
        Gate {
            // labels.md: the label in force outranks a tag that looks semver-pinned.
            name: "DisabledLabelOnSemverPinnedTag",
            image_ref: "busybox:1.36".to_owned(),
            labels: DISABLED,
            registry: empty_registry(),
            state: checkmodel::STATE_MONITOR,
            decision: DecisionClass::Skipped,
        },
        Gate {
            // The reference names one manifest whatever the label says.
            name: "DisabledLabelOnDigestPin",
            image_ref: format!("busybox@{DIGEST_PIN}"),
            labels: DISABLED,
            registry: empty_registry(),
            state: checkmodel::STATE_PINNED,
            decision: DecisionClass::Unsafe,
        },
        Gate {
            name: "MonitorLabelOnSemverPinnedTag",
            image_ref: "busybox:1.36".to_owned(),
            labels: MONITOR,
            registry: empty_registry(),
            state: checkmodel::STATE_SEMVER_PINNED,
            decision: DecisionClass::Blocked,
        },
    ];
    for case in cases {
        let db = memory().await;
        insert_service(&db, "svc", &case.image_ref, RUNNING, case.labels).await;
        let engine = new_engine(&db, case.registry, &StepClock::new());

        let result = check_service(&engine, &db, "svc").await;

        assert_eq!(result.update_state, case.state, "{}: state", case.name);
        assert_eq!(
            result.decision,
            Some(case.decision),
            "{}: decision",
            case.name
        );
    }
}

/// Go: `TestCheck_AuthFailed`
/// A refused credential is the auth-failed state, the auth class and an unknown decision.
#[tokio::test]
async fn check_auth_failed() {
    let db = memory().await;
    insert_service(&db, "svc-auth", "nginx:latest", "sha256:old", "").await;
    let engine = new_engine(
        &db,
        FakeRegistry::failing(Kind::AuthFailed, "401"),
        &StepClock::new(),
    );

    let result = check_service(&engine, &db, "svc-auth").await;

    assert_eq!(result.update_state, checkmodel::STATE_AUTH_FAILED);
    assert_eq!(result.failure_class, checkmodel::FAILURE_CLASS_AUTH);
    assert_eq!(result.decision, Some(DecisionClass::Unknown));
}

/// Go: `TestCheck_NoCredential`
/// A host with no credential is the no-credential state, and the reason names the host.
#[tokio::test]
async fn check_no_credential() {
    let db = memory().await;
    insert_service(
        &db,
        "svc-no-cred",
        "ghcr.io/org/app:latest",
        "sha256:old",
        "",
    )
    .await;
    let engine = new_engine(
        &db,
        FakeRegistry::failing(Kind::NoCredential, "no credential"),
        &StepClock::new(),
    );

    let result = check_service(&engine, &db, "svc-no-cred").await;

    assert_eq!(result.update_state, checkmodel::STATE_NO_CREDENTIAL);
    assert_eq!(
        result.failure_class,
        checkmodel::FAILURE_CLASS_NO_CREDENTIAL
    );
    assert_eq!(result.decision, Some(DecisionClass::Unknown));
    assert!(
        result.reason.contains("ghcr.io"),
        "reason {:?} names the host",
        result.reason
    );
}

/// Go: `TestCheck_ConcurrentServicesSameDeclaredRef_DifferentOverrides_NoCrossContamination`
/// Two services declaring one reference but overriding it to different registries persist
/// independent rows keyed by their resolved references (images.md §9.10.2).
#[tokio::test]
async fn check_concurrent_services_same_declared_ref_different_overrides_no_cross_contamination() {
    const CREDENTIALED: &str = "sha256:credentialedsuccess0000000000000000000000";
    let db = memory().await;
    insert_service(
        &db,
        "svc-a",
        "nginx:latest",
        RUNNING,
        r#"{"runhold.declared-image":"ghcr.io/org/app-a:latest"}"#,
    )
    .await;
    insert_service(
        &db,
        "svc-b",
        "nginx:latest",
        RUNNING,
        r#"{"runhold.declared-image":"ghcr.io/org/app-b:latest"}"#,
    )
    .await;
    let clock = StepClock::new();
    // Opposite outcomes: A's registry has no credential, B's accepts a matched one.
    let engine_a = new_engine(
        &db,
        FakeRegistry::failing(Kind::NoCredential, "no credential"),
        &clock,
    );
    let engine_b = new_engine(&db, FakeRegistry::answering(remote(CREDENTIALED)), &clock);

    let result_a = check_service(&engine_a, &db, "svc-a").await;
    let result_b = check_service(&engine_b, &db, "svc-b").await;

    assert_eq!(result_a.update_state, checkmodel::STATE_NO_CREDENTIAL);
    assert_eq!(result_b.update_state, checkmodel::STATE_UPDATE_AVAILABLE);
    let row_a = check_row(&db, "ghcr.io/org/app-a:latest", &result_a.platform)
        .await
        .expect("row A");
    assert_eq!(
        row_a.failure_class.as_deref(),
        Some(checkmodel::FAILURE_CLASS_NO_CREDENTIAL)
    );
    assert_eq!(row_a.remote_digest, None, "A never succeeded");
    let row_b = check_row(&db, "ghcr.io/org/app-b:latest", &result_b.platform)
        .await
        .expect("row B");
    assert_eq!(row_b.anonymous, 0, "a credentialed success");
    assert_eq!(row_b.remote_digest.as_deref(), Some(CREDENTIALED));
    assert_eq!(row_b.failure_class, None, "B never failed");
}

/// Go: `TestCheck_AnonymousSuccess_SetsAnonymousFlag`
/// A success without a matched credential is anonymous, in the result and the row.
#[tokio::test]
async fn check_anonymous_success_sets_anonymous_flag() {
    const DIGEST: &str = "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb";
    let db = memory().await;
    insert_service(&db, "svc-anon", "nginx:latest", "sha256:old", "").await;
    let registry = FakeRegistry::answering(RemoteDigest {
        anonymous: true,
        ..remote(DIGEST)
    });
    let engine = new_engine(&db, registry, &StepClock::new());

    let result = check_service(&engine, &db, "svc-anon").await;

    assert!(result.anonymous);
    let row = check_row(&db, "nginx:latest", &result.platform)
        .await
        .expect("the row");
    assert_eq!(row.anonymous, 1, "persisted anonymous");
}

/// Go: `TestCheck_Current`
/// A running digest the tag still names is current, an informational decision.
#[tokio::test]
async fn check_current() {
    const DIGEST: &str = "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb";
    let db = memory().await;
    insert_service(&db, "svc-current", "nginx:latest", DIGEST, "").await;
    let engine = new_engine(
        &db,
        FakeRegistry::answering(remote(DIGEST)),
        &StepClock::new(),
    );

    let result = check_service(&engine, &db, "svc-current").await;

    assert_eq!(result.update_state, checkmodel::STATE_CURRENT);
    assert_eq!(result.decision, Some(DecisionClass::Informational));
}

/// Go: `TestCheck_UpdateAvailable`
/// A tag naming a newer digest has an update, an allowed decision.
#[tokio::test]
async fn check_update_available() {
    let db = memory().await;
    insert_service(&db, "svc-update", "nginx:latest", "sha256:old", "").await;
    let engine = new_engine(
        &db,
        FakeRegistry::answering(remote("sha256:new")),
        &StepClock::new(),
    );

    let result = check_service(&engine, &db, "svc-update").await;

    assert_eq!(result.update_state, checkmodel::STATE_UPDATE_AVAILABLE);
    assert_eq!(result.decision, Some(DecisionClass::Allowed));
}

/// Go: `TestCheck_DeclaredImageRef_DigestPinned`
/// A spec that pinned `tag@digest` makes the floating service digest-pinned, resolved under the
/// declared reference, and the registry is not asked.
#[tokio::test]
async fn check_declared_image_ref_digest_pinned() {
    const DECLARED: &str =
        "nginx:latest@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa";
    let db = memory().await;
    insert_service_declared(&db, "svc-decl-pin", "nginx:latest", DECLARED, "", "").await;
    let registry = FakeRegistry::failing(Kind::AuthFailed, "401");
    let engine = new_engine(
        &db,
        Arc::clone(&registry) as Arc<dyn Registry>,
        &StepClock::new(),
    );

    let result = check_service(&engine, &db, "svc-decl-pin").await;

    assert_eq!(result.update_state, checkmodel::STATE_PINNED);
    assert_eq!(result.resolved_ref, DECLARED);
    assert_eq!(registry.calls(), 0, "a digest pin asks no registry");
}

/// Go: `TestCheck_DeclaredImage_Label`
/// `runhold.declared-image` redirects the resolution, and its digest is compared as usual.
#[tokio::test]
async fn check_declared_image_label() {
    const LABEL_REF: &str = "ghcr.io/org/img:stable";
    const DIGEST: &str = "sha256:cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc";
    let db = memory().await;
    insert_service(
        &db,
        "svc-label-ref",
        "nginx:latest",
        DIGEST,
        r#"{"runhold.declared-image":"ghcr.io/org/img:stable"}"#,
    )
    .await;
    let engine = new_engine(
        &db,
        FakeRegistry::answering(remote(DIGEST)),
        &StepClock::new(),
    );

    let result = check_service(&engine, &db, "svc-label-ref").await;

    assert_eq!(result.resolved_ref, LABEL_REF);
    assert_eq!(result.update_state, checkmodel::STATE_CURRENT);
}

/// Go: `TestCheck_PlatformNoLongerRunning_ReconciledAway`
/// Once a service has left a platform, the next check deletes that platform's old row, so a
/// stale failure there stops outranking the platform it still runs.
#[tokio::test]
async fn check_platform_no_longer_running_reconciled_away() {
    const SVC: &str = "svc-platform-migrate";
    const DIGEST: &str = "sha256:cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc";
    let db = memory().await;
    insert_service(&db, SVC, "nginx:latest", DIGEST, "").await;
    insert_node_and_task(&db, "node-arm64", "task-arm64", SVC, "arm64", "").await;
    insert_node_and_task(&db, "node-amd64", "task-amd64", SVC, "amd64", "").await;
    let registry = FakeRegistry::per_platform(
        [
            (AMD64.to_owned(), Ok(remote(DIGEST))),
            (ARM64.to_owned(), failure(Kind::NoCredential)),
        ]
        .into(),
        Ok(RemoteDigest::default()),
    );
    let engine = new_engine(&db, registry, &StepClock::new());

    let first = check_service(&engine, &db, SVC).await;
    assert_eq!(
        first.update_state,
        checkmodel::STATE_NO_CREDENTIAL,
        "the setup: arm64 fails"
    );

    // The service migrates off arm64: Swarm removed the replica and its task aged out.
    sqlx::query("DELETE FROM tasks WHERE task_id = 'task-arm64'")
        .execute(&db)
        .await
        .expect("drop the arm64 task");
    // Real scans are minutes apart; a row from this same second would rightly count as fresh.
    upsert_check(
        &db,
        &UpsertImageCheck {
            image_ref: "nginx:latest".to_owned(),
            platform: ARM64.to_owned(),
            failure_class: Some(checkmodel::FAILURE_CLASS_NO_CREDENTIAL.to_owned()),
            failure_detail: Some("no credential".to_owned()),
            last_check_at: NOW - 3600,
            ..UpsertImageCheck::default()
        },
    )
    .await;

    let second = check_service(&engine, &db, SVC).await;

    assert_eq!(
        second.update_state,
        checkmodel::STATE_CURRENT,
        "arm64's stale failure outlived the migration"
    );
    assert!(check_row(&db, "nginx:latest", ARM64).await.is_none());
}

/// Go: `TestCheck_SharedResolvedRef_DisjointPlatforms_NoCrossDeletion`
/// Two services sharing a reference on disjoint platforms keep each other's rows, in either
/// order: reconciliation unions what siblings run.
#[tokio::test]
async fn check_shared_resolved_ref_disjoint_platforms_no_cross_deletion() {
    const SHARED: &str = "nginx:latest";
    const DIGEST: &str = "sha256:eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee";
    let db = memory().await;
    insert_service(&db, "svc-shared-amd64", SHARED, DIGEST, "").await;
    insert_node_and_task(
        &db,
        "node-shared-amd64",
        "task-shared-amd64",
        "svc-shared-amd64",
        "amd64",
        DIGEST,
    )
    .await;
    insert_service(&db, "svc-shared-arm64", SHARED, DIGEST, "").await;
    insert_node_and_task(
        &db,
        "node-shared-arm64",
        "task-shared-arm64",
        "svc-shared-arm64",
        "arm64",
        DIGEST,
    )
    .await;
    let clock = StepClock::new();
    let engine = new_engine(&db, FakeRegistry::answering(remote(DIGEST)), &clock);

    // Each check a minute apart, so only the sibling union keeps the other service's row.
    for order in [
        ["svc-shared-amd64", "svc-shared-arm64"],
        ["svc-shared-arm64", "svc-shared-amd64"],
    ] {
        for service in order {
            clock.advance(60);
            check_service(&engine, &db, service).await;
        }
        assert!(
            check_row(&db, SHARED, AMD64).await.is_some(),
            "{order:?}: amd64 row"
        );
        assert!(
            check_row(&db, SHARED, ARM64).await.is_some(),
            "{order:?}: arm64 row"
        );
    }
}

/// Go: `TestCheck_SharedResolvedRef_SiblingDiscoveryIncomplete_SkipsReconciliation`
/// A sibling whose platforms cannot be inferred makes discovery incomplete, and nothing is
/// deleted for the reference.
#[tokio::test]
async fn check_shared_resolved_ref_sibling_discovery_incomplete_skips_reconciliation() {
    const SHARED: &str = "nginx:latest";
    const DIGEST: &str = "sha256:ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff";
    let db = memory().await;
    insert_service(&db, "svc-primary", SHARED, DIGEST, "").await;
    insert_node_and_task(
        &db,
        "node-primary",
        "task-primary",
        "svc-primary",
        "amd64",
        DIGEST,
    )
    .await;
    // No running tasks yet: its platforms cannot be inferred.
    insert_service(&db, "svc-sibling", SHARED, "", "").await;
    // Older than the check, so the fence alone would not keep it: only the skipped
    // reconciliation does.
    seed_check(&db, SHARED, ARM64, NOW - 3600).await;
    let engine = new_engine(
        &db,
        FakeRegistry::answering(remote(DIGEST)),
        &StepClock::new(),
    );

    check_service(&engine, &db, "svc-primary").await;

    assert!(
        check_row(&db, SHARED, ARM64).await.is_some(),
        "the arm64 row survives incomplete sibling discovery"
    );
}

/// Go: `TestResolvePerPlatform_PersistFailure_ReportsNotAllPersisted`
/// A platform row that fails to write reports not-all-persisted, the signal that keeps a failed
/// write from passing for evidence that a platform is obsolete.
#[tokio::test]
async fn resolve_per_platform_persist_failure_reports_not_all_persisted() {
    const DIGEST: &str = "sha256:1111111111111111111111111111111111111111111111111111111111111111";
    let db = memory().await;
    insert_service(&db, "svc-persist-fail", "nginx:latest", DIGEST, "").await;
    let service = fetch_service(&db, "svc-persist-fail").await;
    let clock = StepClock::new();
    let engine = new_engine(&db, FakeRegistry::answering(remote(DIGEST)), &clock);
    let reference = image::parse(&service.image_ref).expect("the reference parses");
    let policy = policy_of("", engine.defaults());
    let (resolve_ref, resolved) = checkmodel::determine_resolve_ref(&service, &policy, reference);
    let base = CheckResult {
        service_id: service.service_id.clone(),
        service_name: service.name.clone(),
        image_ref: service.image_ref.clone(),
        resolved_ref: resolved,
        checked_at: clock.now(),
        ..CheckResult::default()
    };
    let infos = [PlatformInfo {
        platform: Platform {
            os: "linux".to_owned(),
            arch: "amd64".to_owned(),
            variant: String::new(),
        },
        running_digest: DIGEST.to_owned(),
    }];
    let target = CheckTarget::from_service(&service);
    // Every write now fails while reads keep working.
    sqlx::query("PRAGMA query_only = ON")
        .execute(&db)
        .await
        .expect("enable query_only");

    let (_, all_persisted) = engine
        .resolve_platforms(&PlatformPass {
            target: &target,
            policy: &policy,
            resolve_ref: &resolve_ref,
            infos: &infos,
            base: &base,
            keep_last_good: false,
        })
        .await;

    assert!(!all_persisted, "the upsert failed");
}

/// Go: `TestPersistCheck_UpsertFailure_ReturnsError`
/// `persist_check` returns the upsert's failure rather than only logging it.
#[tokio::test]
async fn persist_check_upsert_failure_returns_error() {
    let db = memory().await;
    let clock = StepClock::new();
    let engine = new_engine(&db, empty_registry(), &clock);
    sqlx::query("PRAGMA query_only = ON")
        .execute(&db)
        .await
        .expect("enable query_only");
    let result = CheckResult {
        resolved_ref: "nginx:latest".to_owned(),
        checked_at: clock.now(),
        ..CheckResult::default()
    };

    let persisted = engine.persist_check(&result, AMD64).await;

    assert!(persisted.is_err(), "the upsert failed");
}

/// Go: `TestCheckAll_OneRegistryFailureDoesNotDisturbAnother`
/// One registry failing in a sweep leaves another registry's success, result and row, its own
/// (images.md §9.10.3).
#[tokio::test]
async fn check_all_one_registry_failure_does_not_disturb_another() {
    let db = memory().await;
    insert_service(&db, "svc-ok", "ghcr.io/acme/good:latest", "sha256:old", "").await;
    insert_service(&db, "svc-fail", "quay.io/acme/bad:latest", "sha256:old", "").await;
    let registry = PerRegistry::new(
        [
            (
                "ghcr.io".to_owned(),
                Ok(remote("sha256:newgood00000000000000000000000000000")),
            ),
            ("quay.io".to_owned(), failure(Kind::AuthFailed)),
        ]
        .into(),
    );
    let engine = new_engine(&db, registry, &StepClock::new());

    let summary = engine.check_all().await.expect("the sweep");

    let result = |id: &str| {
        summary
            .results
            .iter()
            .find(|result| result.service_id == id)
            .unwrap_or_else(|| panic!("a result for {id}: {:?}", summary.results))
    };
    let ok = result("svc-ok");
    assert_eq!(
        ok.update_state,
        checkmodel::STATE_UPDATE_AVAILABLE,
        "svc-ok is unaffected"
    );
    assert_eq!(ok.failure_class, "");
    assert_eq!(
        result("svc-fail").update_state,
        checkmodel::STATE_AUTH_FAILED
    );
    let ok_row = check_row(&db, "ghcr.io/acme/good:latest", AMD64)
        .await
        .expect("svc-ok's row");
    assert!(
        ok_row
            .remote_digest
            .is_some_and(|digest| !digest.is_empty())
    );
    assert_eq!(ok_row.failure_class, None);
    let fail_row = check_row(&db, "quay.io/acme/bad:latest", AMD64)
        .await
        .expect("svc-fail's row");
    assert_eq!(
        fail_row.failure_class.as_deref(),
        Some(checkmodel::FAILURE_CLASS_AUTH)
    );
}

/// Go: `TestCheckAll_SharedResolvedRef_DisjointPlatforms_NoCrossDeletion`
/// The sweep's once-per-reference reconciliation keeps both rows of two services sharing a
/// reference on disjoint platforms.
#[tokio::test]
async fn check_all_shared_resolved_ref_disjoint_platforms_no_cross_deletion() {
    const SHARED: &str = "nginx:latest";
    const DIGEST: &str = "sha256:aaaabbbbccccddddeeeeffffaaaabbbbccccddddeeeeffffaaaabbbbccccdddd";
    let db = memory().await;
    insert_service(&db, "svc-all-amd64", SHARED, DIGEST, "").await;
    insert_node_and_task(
        &db,
        "node-all-amd64",
        "task-all-amd64",
        "svc-all-amd64",
        "amd64",
        DIGEST,
    )
    .await;
    insert_service(&db, "svc-all-arm64", SHARED, DIGEST, "").await;
    insert_node_and_task(
        &db,
        "node-all-arm64",
        "task-all-arm64",
        "svc-all-arm64",
        "arm64",
        DIGEST,
    )
    .await;
    let engine = new_engine(
        &db,
        FakeRegistry::answering(remote(DIGEST)),
        &StepClock::new(),
    );

    engine.check_all().await.expect("the sweep");

    assert!(check_row(&db, SHARED, AMD64).await.is_some(), "amd64 row");
    assert!(check_row(&db, SHARED, ARM64).await.is_some(), "arm64 row");
}

/// Go: `TestCheckAll_PlatformNoLongerRunning_ReconciledAway`
/// The sweep still deletes a row for a platform nothing runs, last written before it began.
#[tokio::test]
async fn check_all_platform_no_longer_running_reconciled_away() {
    const SVC: &str = "svc-checkall-migrate";
    const DIGEST: &str = "sha256:0000111122223333444455556666777788889999aaaabbbbccccddddeeee00";
    let db = memory().await;
    insert_service(&db, SVC, "nginx:latest", DIGEST, "").await;
    insert_node_and_task(
        &db,
        "node-checkall-amd64",
        "task-checkall-amd64",
        SVC,
        "amd64",
        DIGEST,
    )
    .await;
    seed_check(&db, "nginx:latest", ARM64, NOW - 3600).await;
    let engine = new_engine(
        &db,
        FakeRegistry::answering(remote(DIGEST)),
        &StepClock::new(),
    );

    engine.check_all().await.expect("the sweep");

    assert!(
        check_row(&db, "nginx:latest", ARM64).await.is_none(),
        "the stale arm64 row is reconciled away"
    );
}

/// Go: `TestCheck_PartialPlatformInference_SkipsReconciliation`
/// A running task on a node whose platform is not collected yet makes the inferred set partial,
/// and the row of the platform it may run survives.
#[tokio::test]
async fn check_partial_platform_inference_skips_reconciliation() {
    const SVC: &str = "svc-partial-infer";
    const DIGEST: &str = "sha256:2222222222222222222222222222222222222222222222222222222222222222";
    let db = memory().await;
    insert_service(&db, SVC, "nginx:latest", DIGEST, "").await;
    insert_node_and_task(
        &db,
        "node-partial-amd64",
        "task-partial-amd64",
        SVC,
        "amd64",
        DIGEST,
    )
    .await;
    insert_node(&db, "node-partial-unknown", "", "").await;
    insert_task(
        &db,
        "task-partial-unknown",
        SVC,
        Some("node-partial-unknown"),
        "",
    )
    .await;
    seed_check(&db, "nginx:latest", ARM64, NOW - 3600).await;
    let engine = new_engine(
        &db,
        FakeRegistry::answering(remote(DIGEST)),
        &StepClock::new(),
    );

    check_service(&engine, &db, SVC).await;

    assert!(
        check_row(&db, "nginx:latest", ARM64).await.is_some(),
        "the arm64 row survives an unresolved task"
    );
}

/// Go: `TestInferPlatforms_UnresolvableTask_ReportsIncomplete`
/// A running task whose node cannot be resolved flips completeness without failing inference.
#[tokio::test]
async fn infer_platforms_unresolvable_task_reports_incomplete() {
    const SVC: &str = "svc-infer-complete";
    let db = memory().await;
    insert_service(&db, SVC, "nginx:latest", "", "").await;
    insert_node_and_task(
        &db,
        "node-infer-amd64",
        "task-infer-amd64",
        SVC,
        "amd64",
        "",
    )
    .await;
    let engine = new_engine(&db, empty_registry(), &StepClock::new());

    let (infos, complete) = engine.infer_platforms(SVC).await.expect("inference");
    assert!(complete, "every task resolvable");
    assert_eq!(infos.len(), 1);

    insert_task(&db, "task-infer-nonode", SVC, None, "").await;

    let (_, complete) = engine
        .infer_platforms(SVC)
        .await
        .expect("inference after a node-less task");
    assert!(!complete, "a running task with no node");
}

/// Go: `TestCheckAll_GatedService_KeepsItsDefaultPlatformRow`
/// A digest-pinned service on arm64 writes the default-platform row, and its own sweep keeps it.
#[tokio::test]
async fn check_all_gated_service_keeps_its_default_platform_row() {
    const SVC: &str = "svc-gated-arm64";
    const PINNED: &str =
        "nginx@sha256:3333333333333333333333333333333333333333333333333333333333333333";
    let db = memory().await;
    insert_service(&db, SVC, PINNED, "", "").await;
    insert_node_and_task(
        &db,
        "node-gated-arm64",
        "task-gated-arm64",
        SVC,
        "arm64",
        "",
    )
    .await;
    let engine = new_engine(&db, empty_registry(), &StepClock::new());

    engine.check_all().await.expect("the sweep");

    assert!(
        check_row(&db, PINNED, AMD64).await.is_some(),
        "the gated service's default-platform row survives its own sweep"
    );
}

/// Go: `TestCheck_GatedSibling_KeepsItsDefaultPlatformRow`
/// A floating service's reconciliation counts a gated sibling by the default-platform row it
/// writes, not by the platform it runs.
#[tokio::test]
async fn check_gated_sibling_keeps_its_default_platform_row() {
    const SHARED: &str = "nginx:latest";
    const DIGEST: &str = "sha256:5555555555555555555555555555555555555555555555555555555555555555";
    let db = memory().await;
    insert_service(&db, "svc-floating", SHARED, DIGEST, "").await;
    insert_node_and_task(
        &db,
        "node-floating-arm64",
        "task-floating-arm64",
        "svc-floating",
        "arm64",
        DIGEST,
    )
    .await;
    // Update-disabled: one linux/amd64 row although it too runs on arm64.
    insert_service(
        &db,
        "svc-gated",
        SHARED,
        DIGEST,
        r#"{"runhold.update":"disabled"}"#,
    )
    .await;
    insert_node_and_task(
        &db,
        "node-gated-arm64b",
        "task-gated-arm64b",
        "svc-gated",
        "arm64",
        DIGEST,
    )
    .await;
    let clock = StepClock::new();
    let engine = new_engine(&db, FakeRegistry::answering(remote(DIGEST)), &clock);

    check_service(&engine, &db, "svc-gated").await;
    // A minute later, so the gated row is older than the floating check.
    clock.advance(60);
    check_service(&engine, &db, "svc-floating").await;

    assert!(
        check_row(&db, SHARED, AMD64).await.is_some(),
        "the gated sibling's default-platform row survives"
    );
    assert!(
        check_row(&db, SHARED, ARM64).await.is_some(),
        "the floating service's row"
    );
}

/// Go: `TestReconcile_RowRefreshedBetweenListAndDelete_NotDeleted`
/// A row stale when reconciliation lists it but refreshed before the delete survives with the
/// refreshed state: the delete re-checks `last_check_at` itself.
#[tokio::test]
async fn reconcile_row_refreshed_between_list_and_delete_not_deleted() {
    const SVC: &str = "svc-toctou";
    const DIGEST: &str = "sha256:6666666666666666666666666666666666666666666666666666666666666666";
    let db = memory().await;
    insert_service(&db, SVC, "nginx:latest", DIGEST, "").await;
    insert_node_and_task(
        &db,
        "node-toctou-amd64",
        "task-toctou-amd64",
        SVC,
        "amd64",
        DIGEST,
    )
    .await;
    // Stale when listed, and no service runs arm64.
    seed_check(&db, "nginx:latest", ARM64, NOW - 3600).await;
    let clock = StepClock::new();
    let engine = new_engine(&db, FakeRegistry::answering(remote(DIGEST)), &clock);
    let refreshed = Arc::new(AtomicBool::new(false));
    engine.hooks().refresh_on_list(RefreshOnList {
        image_ref: "nginx:latest".to_owned(),
        platform: ARM64.to_owned(),
        at: clock.second(),
        refreshed: Arc::clone(&refreshed),
    });

    engine.check_all().await.expect("the sweep");

    assert!(
        refreshed.load(Ordering::SeqCst),
        "the concurrent refresh never ran: the test never reached its race"
    );
    let row = check_row(&db, "nginx:latest", ARM64)
        .await
        .expect("the refreshed row survives");
    assert_eq!(
        row.remote_digest.as_deref(),
        Some("sha256:refreshedconcurrently")
    );
}

/// Go: `TestCheckAll_ConcurrentlyWrittenRow_NotDeleted`
/// A row written while a sweep runs, for a platform outside its union, survives: the sweep-start
/// fence keeps every row touched since the sweep began.
#[tokio::test]
async fn check_all_concurrently_written_row_not_deleted() {
    const SVC: &str = "svc-fence";
    const DIGEST: &str = "sha256:4444444444444444444444444444444444444444444444444444444444444444";
    let db = memory().await;
    insert_service(&db, SVC, "nginx:latest", DIGEST, "").await;
    insert_node_and_task(
        &db,
        "node-fence-amd64",
        "task-fence-amd64",
        SVC,
        "amd64",
        DIGEST,
    )
    .await;
    let clock = StepClock::new();
    let registry = BlockingRegistry::new(remote(DIGEST));
    let engine = new_engine(&db, Arc::clone(&registry) as Arc<dyn Registry>, &clock);

    let (swept, ()) = tokio::join!(engine.check_all(), async {
        // The sweep is parked inside its one resolution.
        registry.entered.notified().await;
        seed_check(&db, "nginx:latest", ARM64, clock.second()).await;
        registry.release.add_permits(1);
    });

    swept.expect("the sweep");
    assert!(
        check_row(&db, "nginx:latest", ARM64).await.is_some(),
        "a row written during the sweep survives it"
    );
}

/// Go: `TestCheck_MultiPlatform`
/// A multi-platform service aggregates to its most actionable platform, each platform compared
/// against the digest its own tasks run.
#[tokio::test]
async fn check_multi_platform() {
    const DIGEST_D: &str =
        "sha256:dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd";
    const DIGEST_E: &str =
        "sha256:eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee";
    const DIGEST_F: &str =
        "sha256:ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff";
    const DIGEST_AMD: &str =
        "sha256:1111111111111111111111111111111111111111111111111111111111111111";
    const DIGEST_ARM: &str =
        "sha256:2222222222222222222222222222222222222222222222222222222222222222";
    struct Case {
        name: &'static str,
        service_digest: &'static str,
        /// The running digest of the amd64 task, then the arm64 one.
        task_digests: [&'static str; 2],
        amd64: Answer,
        arm64: Answer,
        state: &'static str,
    }
    let cases = [
        Case {
            // Auth-failed outranks current.
            name: "WorstStateWins",
            service_digest: DIGEST_D,
            task_digests: ["", ""],
            amd64: Ok(remote(DIGEST_D)),
            arm64: failure(Kind::AuthFailed),
            state: checkmodel::STATE_AUTH_FAILED,
        },
        Case {
            // Update-available outranks current.
            name: "UpdateAvailableWins",
            service_digest: DIGEST_E,
            task_digests: ["", ""],
            amd64: Ok(remote(DIGEST_E)),
            arm64: Ok(remote(DIGEST_F)),
            state: checkmodel::STATE_UPDATE_AVAILABLE,
        },
        Case {
            // arm64 runs its own digest; compared against the service's it would read as an
            // update.
            name: "PerPlatformDigest",
            service_digest: DIGEST_AMD,
            task_digests: [DIGEST_AMD, DIGEST_ARM],
            amd64: Ok(remote(DIGEST_AMD)),
            arm64: Ok(remote(DIGEST_ARM)),
            state: checkmodel::STATE_CURRENT,
        },
    ];
    for case in cases {
        let db = memory().await;
        insert_service(&db, "svc-multi", "nginx:latest", case.service_digest, "").await;
        insert_node_and_task(
            &db,
            "node-amd64",
            "task-amd64",
            "svc-multi",
            "amd64",
            case.task_digests[0],
        )
        .await;
        insert_node_and_task(
            &db,
            "node-arm64",
            "task-arm64",
            "svc-multi",
            "arm64",
            case.task_digests[1],
        )
        .await;
        let registry = FakeRegistry::per_platform(
            [
                (AMD64.to_owned(), case.amd64),
                (ARM64.to_owned(), case.arm64),
            ]
            .into(),
            Ok(RemoteDigest::default()),
        );
        let engine = new_engine(&db, registry, &StepClock::new());

        let result = check_service(&engine, &db, "svc-multi").await;

        assert_eq!(result.update_state, case.state, "{}", case.name);
    }
}

/// Go: `TestCheck_ConfigDefaultPolicy_SourceReportedAsConfig`
/// A controller-wide monitor-only default applies to an unlabelled service and reports its source
/// as config.
#[tokio::test]
async fn check_config_default_policy_source_reported_as_config() {
    let db = memory().await;
    insert_service(&db, "svc-cfg-default", "nginx:latest", "sha256:old", "").await;
    let defaults = Defaults {
        update: UpdatePolicy::MonitorOnly,
        ..Defaults::default()
    };
    let engine = new_engine_with(
        &db,
        FakeRegistry::answering(remote("sha256:new")),
        &StepClock::new(),
        defaults,
    );

    let result = check_service(&engine, &db, "svc-cfg-default").await;

    assert_eq!(result.update_state, checkmodel::STATE_MONITOR);
    assert_eq!(result.policy_source, PolicySource::Config.as_str());
}

/// Go: `TestUpsertImageCheck_SuccessThenFailure_PreservesSuccessFields`
/// A failed check after a success keeps the digests and the last success, and records the failure.
#[tokio::test]
async fn upsert_image_check_success_then_failure_preserves_success_fields() {
    const IMAGE_REF: &str = "nginx:latest";
    let db = memory().await;
    upsert_check(
        &db,
        &UpsertImageCheck {
            image_ref: IMAGE_REF.to_owned(),
            platform: AMD64.to_owned(),
            remote_digest: Some("sha256:success1111".to_owned()),
            index_digest: Some("sha256:index1111".to_owned()),
            last_check_at: NOW,
            last_success_at: Some(NOW),
            ..UpsertImageCheck::default()
        },
    )
    .await;
    upsert_check(
        &db,
        &UpsertImageCheck {
            image_ref: IMAGE_REF.to_owned(),
            platform: AMD64.to_owned(),
            failure_class: Some("auth".to_owned()),
            failure_detail: Some("registry returned 401".to_owned()),
            last_check_at: NOW + 60,
            ..UpsertImageCheck::default()
        },
    )
    .await;

    let row = get_image_check(&db, IMAGE_REF, AMD64)
        .await
        .expect("read the check")
        .expect("the row");

    assert_eq!(row.remote_digest.as_deref(), Some("sha256:success1111"));
    assert_eq!(row.index_digest.as_deref(), Some("sha256:index1111"));
    assert_eq!(row.last_success_at, Some(NOW));
    assert_eq!(row.failure_class.as_deref(), Some("auth"));
    assert_eq!(row.last_check_at, NOW + 60);
}

/// Go: `TestUpsertImageCheck_AnonymousLifecycle`
/// `anonymous` is set by an anonymous success, kept through a failure and cleared by a
/// credentialed success (images.md §9.10.2).
#[tokio::test]
async fn upsert_image_check_anonymous_lifecycle() {
    const IMAGE_REF: &str = "ghcr.io/org/app:latest";
    let db = memory().await;
    let anonymous = |db: SqlitePool| async move {
        get_image_check(&db, IMAGE_REF, AMD64)
            .await
            .expect("read the check")
            .expect("the row")
            .anonymous
    };
    let success = |digest: &str, at: i64, anonymous: bool| UpsertImageCheck {
        image_ref: IMAGE_REF.to_owned(),
        platform: AMD64.to_owned(),
        remote_digest: Some(digest.to_owned()),
        last_check_at: at,
        last_success_at: Some(at),
        anonymous,
        ..UpsertImageCheck::default()
    };

    upsert_check(&db, &success("sha256:anon1111", NOW, true)).await;
    assert_eq!(anonymous(db.clone()).await, 1, "after an anonymous success");

    upsert_check(
        &db,
        &UpsertImageCheck {
            image_ref: IMAGE_REF.to_owned(),
            platform: AMD64.to_owned(),
            failure_class: Some("transport".to_owned()),
            failure_detail: Some("connection reset".to_owned()),
            last_check_at: NOW + 60,
            // Meaningless on a failed check: ignored, not applied.
            anonymous: false,
            ..UpsertImageCheck::default()
        },
    )
    .await;
    assert_eq!(
        anonymous(db.clone()).await,
        1,
        "a failure keeps the last success's flag"
    );

    upsert_check(&db, &success("sha256:cred2222", NOW + 120, false)).await;
    assert_eq!(
        anonymous(db.clone()).await,
        0,
        "a credentialed success clears it"
    );
}

/// Go: `TestCheckTargets_AsksEachQuestionOnce`
/// Targets asking the same question are one registry call, each still answered in order under
/// its own identity, and one that does not parse carries its own error.
#[tokio::test]
async fn check_targets_asks_each_question_once() {
    const RUNNING: &str = "sha256:running0000000000000000000000000000000000000000000000000000000";
    const OTHER: &str = "sha256:other000000000000000000000000000000000000000000000000000000000";
    let db = memory().await;
    let registry = FakeRegistry::failing(Kind::AuthFailed, "401");
    let engine = new_engine(
        &db,
        Arc::clone(&registry) as Arc<dyn Registry>,
        &StepClock::new(),
    );
    let target = |id: &str, digest: &str| CheckTarget {
        id: id.to_owned(),
        name: id.to_owned(),
        image_ref: "ghcr.io/acme/app:latest".to_owned(),
        running_digest: digest.to_owned(),
        platforms: vec![TargetPlatform {
            platform: Platform {
                os: "linux".to_owned(),
                arch: "amd64".to_owned(),
                variant: String::new(),
            },
            running_digest: digest.to_owned(),
        }],
        platforms_complete: true,
        ..CheckTarget::default()
    };
    let targets = [
        target("ctr-a", RUNNING),
        target("ctr-b", RUNNING),
        target("ctr-c", OTHER),
        CheckTarget {
            id: "ctr-bad".to_owned(),
            image_ref: "::not a ref::".to_owned(),
            ..CheckTarget::default()
        },
    ];

    let checks = engine.check_targets(&targets).await;

    assert_eq!(checks.len(), targets.len());
    for (checked, id) in checks.iter().zip(["ctr-a", "ctr-b", "ctr-c"]) {
        assert_eq!(checked.result.service_id, id);
        assert!(checked.error.is_none(), "{id}: {:?}", checked.error);
        assert_eq!(
            checked.result.update_state,
            checkmodel::STATE_AUTH_FAILED,
            "{id}"
        );
    }
    assert_eq!(checks[3].result.service_id, "ctr-bad");
    assert!(checks[3].error.is_some(), "ctr-bad carries its parse error");
    // ctr-a and ctr-b are one question; ctr-c runs another digest.
    assert_eq!(registry.calls(), 2);
}

/// A stop starts no check still queued behind the sweep's concurrency: the checks already running
/// finish and answer, and each one that had not started answers `None`.
#[tokio::test]
async fn check_targets_until_starts_no_check_after_the_stop() {
    const DIGEST: &str = "sha256:abababababababababababababababababababababababababababababababab";
    let db = memory().await;
    let registry = BlockingRegistry::new(remote(DIGEST));
    let engine = new_engine(
        &db,
        Arc::clone(&registry) as Arc<dyn Registry>,
        &StepClock::new(),
    );
    // One more distinct question than the sweep runs at once.
    let targets: Vec<CheckTarget> = (0..=crate::image::check::CHECK_CONCURRENCY)
        .map(|index| CheckTarget {
            id: format!("ctr-{index}"),
            name: format!("ctr-{index}"),
            image_ref: format!("ghcr.io/acme/app{index}:latest"),
            running_digest: RUNNING.to_owned(),
            platforms: vec![TargetPlatform {
                platform: Platform {
                    os: "linux".to_owned(),
                    arch: "amd64".to_owned(),
                    variant: String::new(),
                },
                running_digest: RUNNING.to_owned(),
            }],
            platforms_complete: true,
            ..CheckTarget::default()
        })
        .collect();
    let stop = service_kit::tokio_util::sync::CancellationToken::new();
    let never = service_kit::tokio_util::sync::CancellationToken::new();

    let sweep = engine.check_targets_until(
        &targets,
        SweepStops {
            admission: &stop,
            cutoff: &never,
        },
    );
    let release = async {
        registry.entered.notified().await;
        stop.cancel();
        registry.release.add_permits(targets.len());
    };
    let (checks, ()) = tokio::join!(sweep, release);

    let started = checks.iter().filter(|check| check.is_ok()).count();
    assert_eq!(
        started,
        crate::image::check::CHECK_CONCURRENCY,
        "{checks:?}"
    );
    assert!(
        matches!(checks.last(), Some(Err(Unchecked::NotStarted))),
        "{checks:?}"
    );
}

/// The cutoff ends the checks still waiting on the registry, so a scan never holds its report
/// past the shutdown's budget; each says it was cut off.
#[tokio::test]
async fn check_targets_until_ends_waiting_checks_at_the_cutoff() {
    const DIGEST: &str = "sha256:cdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcd";
    let db = memory().await;
    // Never released: every check would wait for good.
    let registry = BlockingRegistry::new(remote(DIGEST));
    let engine = new_engine(
        &db,
        Arc::clone(&registry) as Arc<dyn Registry>,
        &StepClock::new(),
    );
    let targets: Vec<CheckTarget> = (0..2)
        .map(|index| CheckTarget {
            id: format!("ctr-{index}"),
            name: format!("ctr-{index}"),
            image_ref: format!("ghcr.io/acme/cut{index}:latest"),
            running_digest: RUNNING.to_owned(),
            platforms: vec![TargetPlatform {
                platform: Platform {
                    os: "linux".to_owned(),
                    arch: "amd64".to_owned(),
                    variant: String::new(),
                },
                running_digest: RUNNING.to_owned(),
            }],
            platforms_complete: true,
            ..CheckTarget::default()
        })
        .collect();
    let never = service_kit::tokio_util::sync::CancellationToken::new();
    let cutoff = service_kit::tokio_util::sync::CancellationToken::new();

    let sweep = engine.check_targets_until(
        &targets,
        SweepStops {
            admission: &never,
            cutoff: &cutoff,
        },
    );
    let cut = async {
        registry.entered.notified().await;
        cutoff.cancel();
    };
    let (checks, ()) = tokio::time::timeout(std::time::Duration::from_secs(5), async {
        tokio::join!(sweep, cut)
    })
    .await
    .expect("the cutoff ends the sweep");

    assert!(
        checks
            .iter()
            .all(|check| matches!(check, Err(Unchecked::Cut))),
        "{checks:?}"
    );
}

/// Go: `TestCheckTargets_LeavesOtherPlatformsRowsAlone`
/// A partial sweep reconciles nothing: a service's row on a platform none of its targets runs
/// survives.
#[tokio::test]
async fn check_targets_leaves_other_platforms_rows_alone() {
    const REF: &str = "ghcr.io/acme/app:latest";
    let db = memory().await;
    upsert_check(
        &db,
        &UpsertImageCheck {
            image_ref: REF.to_owned(),
            platform: ARM64.to_owned(),
            remote_digest: Some("sha256:servicearm64".to_owned()),
            last_check_at: NOW - 3600,
            last_success_at: Some(NOW - 3600),
            ..UpsertImageCheck::default()
        },
    )
    .await;
    let engine = new_engine(
        &db,
        FakeRegistry::answering(remote("sha256:remote")),
        &StepClock::new(),
    );

    engine
        .check_targets(&[CheckTarget {
            id: "ctr-amd64".to_owned(),
            image_ref: REF.to_owned(),
            platforms: vec![TargetPlatform {
                platform: Platform {
                    os: "linux".to_owned(),
                    arch: "amd64".to_owned(),
                    variant: String::new(),
                },
                running_digest: String::new(),
            }],
            platforms_complete: true,
            ..CheckTarget::default()
        }])
        .await;

    assert!(
        check_row(&db, REF, ARM64).await.is_some(),
        "the service's arm64 row"
    );
    assert!(
        check_row(&db, REF, AMD64).await.is_some(),
        "the container's own amd64 row"
    );
}

/// Go: `TestCheckByRef_ChecksEverySpellingOfTheImage`
/// Checking a base reference checks a `tag@digest` service under its own reference, and not a
/// service on another tag.
#[tokio::test]
async fn check_by_ref_checks_every_spelling_of_the_image() {
    const DIGEST: &str = "sha256:bbbb000000000000000000000000000000000000000000000000000000000000";
    let stack_ref = format!("ghcr.io/acme/app:stable@{DIGEST}");
    let db = memory().await;
    insert_service(&db, "svc-stack", &stack_ref, DIGEST, "").await;
    insert_service(&db, "svc-other-tag", "ghcr.io/acme/app:edge", DIGEST, "").await;
    let engine = new_engine(
        &db,
        FakeRegistry::answering(remote(DIGEST)),
        &StepClock::new(),
    );

    let results = engine
        .check_by_ref("ghcr.io/acme/app:stable")
        .await
        .expect("check by ref");

    assert_eq!(
        results
            .iter()
            .map(|result| result.service_id.as_str())
            .collect::<Vec<_>>(),
        ["svc-stack"]
    );
    assert_eq!(
        results[0].image_ref, stack_ref,
        "the service's own reference"
    );
}

/// Go: `TestCheckForce_DisabledOutranksASemverPin`
/// A forced check restores the gate the scheduled check reports: disabled on a semver-looking
/// tag is the disabled gate, monitor-only stays the pin, and both carry the forced resolution.
#[tokio::test]
async fn check_force_disabled_outranks_a_semver_pin() {
    const REMOTE: &str = "sha256:eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee";
    let cases = [
        (
            "disabled",
            r#"{"runhold.update":"disabled"}"#,
            checkmodel::STATE_MONITOR,
        ),
        (
            "monitor_only",
            r#"{"runhold.update":"monitor-only"}"#,
            checkmodel::STATE_SEMVER_PINNED,
        ),
    ];
    for (name, labels, state) in cases {
        let db = memory().await;
        insert_service(&db, "svc-force", "busybox:1.36", RUNNING, labels).await;
        let engine = new_engine(
            &db,
            FakeRegistry::answering(remote(REMOTE)),
            &StepClock::new(),
        );

        let checked = engine
            .check_force(&fetch_service(&db, "svc-force").await)
            .await;

        assert!(checked.error.is_none(), "{name}: {:?}", checked.error);
        assert_eq!(checked.result.update_state, state, "{name}");
        assert_eq!(
            checked.result.remote_digest, REMOTE,
            "{name}: the forced resolution"
        );
    }
}

/// QA-172 (Q-1): a forced check lifts the semver-pin and monitor-only gates, never an unknown
/// running digest. The gate's state is not restored over it, and the refresh refuses it with the
/// override.
#[tokio::test]
async fn check_force_keeps_an_unknown_running_digest() {
    for (name, image_ref, labels) in [
        ("semver pin", "busybox:1.36", ""),
        (
            "monitor-only",
            "busybox:latest",
            r#"{"runhold.update":"monitor-only"}"#,
        ),
        ("floating", "busybox:latest", ""),
    ] {
        let db = memory().await;
        insert_service(&db, "svc-force", image_ref, "", labels).await;
        let engine = new_engine(
            &db,
            FakeRegistry::answering(remote("sha256:new")),
            &StepClock::new(),
        );

        let checked = engine
            .check_force(&fetch_service(&db, "svc-force").await)
            .await;

        assert!(checked.error.is_none(), "{name}: {:?}", checked.error);
        assert_eq!(
            checked.result.update_state,
            checkmodel::STATE_UNKNOWN,
            "{name}"
        );
        assert_eq!(
            crate::maintenance::refresh::classify_check(&checked.result, true),
            crate::maintenance::model::EligibilityClass::RunningDigestUnknown,
            "{name}: refused even with the override"
        );
    }
}

/// A stopped task of `service_id` on `node_id` with no slot, as a global service's old task
/// stays listed after Swarm replaced it.
async fn insert_stopped_task(
    db: &SqlitePool,
    task_id: &str,
    service_id: &str,
    node_id: &str,
    digest: &str,
) {
    let row = UpsertTask {
        task_id: task_id.to_owned(),
        service_id: Some(service_id.to_owned()),
        node_id: Some(node_id.to_owned()),
        image_ref: "nginx:latest".to_owned(),
        image_digest: Some(digest.to_owned()),
        current_state: "failed".to_owned(),
        desired_state: "shutdown".to_owned(),
        collected_at: "2026-01-01T00:00:00Z".to_owned(),
        ..UpsertTask::default()
    };
    upsert_task_rows(db, &row)
        .await
        .expect("upsert stopped task");
}

const GLOBAL_OLD: &str = "sha256:0101010101010101010101010101010101010101010101010101010101010101";
const GLOBAL_LIVE: &str = "sha256:0202020202020202020202020202020202020202020202020202020202020202";

/// A global service whose node still lists the task Swarm replaced reads the digest of the task
/// it runs now: its slotless tasks are one group per node, not one each, so the old task (first
/// by ID) no longer reports an update that is already running.
#[tokio::test]
async fn check_global_service_compares_the_task_it_runs() {
    const SVC: &str = "svc-global-current";
    let db = memory().await;
    insert_service(&db, SVC, "nginx:latest", GLOBAL_LIVE, "").await;
    insert_node(&db, "node-global", "linux", "amd64").await;
    insert_stopped_task(&db, "task-a-old", SVC, "node-global", GLOBAL_OLD).await;
    insert_task(&db, "task-b-live", SVC, Some("node-global"), GLOBAL_LIVE).await;
    let engine = new_engine(
        &db,
        FakeRegistry::answering(remote(GLOBAL_LIVE)),
        &StepClock::new(),
    );

    let current = crate::db::repo::tasks::list_current_tasks_by_service(&db, SVC)
        .await
        .expect("current tasks");
    let ids: Vec<&str> = current.iter().map(|task| task.task_id.as_str()).collect();
    assert_eq!(ids, ["task-b-live"], "one current task per node");
    let result = check_service(&engine, &db, SVC).await;

    assert_eq!(
        result.update_state,
        checkmodel::STATE_CURRENT,
        "{}",
        result.reason
    );
}

/// A platform's running digest comes from a task Swarm still runs, ahead of a node left with
/// only a stopped one: here the stopped task sorts first by ID, on another node of the same
/// platform.
#[tokio::test]
async fn infer_platforms_prefers_a_running_task_over_a_stopped_one() {
    const SVC: &str = "svc-global-live-first";
    let db = memory().await;
    insert_service(&db, SVC, "nginx:latest", GLOBAL_LIVE, "").await;
    insert_node(&db, "node-gone", "linux", "amd64").await;
    insert_stopped_task(&db, "task-a-gone", SVC, "node-gone", GLOBAL_OLD).await;
    insert_node_and_task(&db, "node-live", "task-b-live", SVC, "amd64", GLOBAL_LIVE).await;
    let engine = new_engine(&db, empty_registry(), &StepClock::new());

    let (infos, _) = engine.infer_platforms(SVC).await.expect("inference");

    assert_eq!(infos.len(), 1, "one platform");
    assert_eq!(infos[0].running_digest, GLOBAL_LIVE);
}
