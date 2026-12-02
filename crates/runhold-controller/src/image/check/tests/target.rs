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

//! `target_test.go`.

use runhold_protocol::labels::compose;

use crate::db::repo::containers::{Container, UpsertContainer};
use crate::db::repo::image_checks::{ImageCheck, UpsertImageCheck};
use crate::db::testing::memory;
use crate::image::check::target::container_targets;
use crate::image::check::testing::{
    AMD64, ARM64, FakeRegistry, StepClock, check_rows, insert_compose_container, new_engine,
    seed_check, upsert_check, upsert_container,
};
use crate::image::checkmodel::{self, CheckTarget, DecisionClass, TargetPlatform};
use crate::image::registry::{Kind, RemoteDigest};
use crate::image::state::derive_for_target;
use runhold_protocol::labels::Defaults;

/// A label set as the inventory stores it, a JSON object.
fn labels(pairs: &[(&str, &str)]) -> String {
    let map: std::collections::BTreeMap<&str, &str> = pairs.iter().copied().collect();
    serde_json::to_string(&map).expect("labels encode")
}

fn remote(digest: &str) -> RemoteDigest {
    RemoteDigest {
        digest: digest.to_owned(),
        ..RemoteDigest::default()
    }
}

/// A container row as the inventory would hand it to [`CheckTarget::from_container`].
fn container(id: &str, name: &str, digest: Option<&str>, os: &str, arch: &str) -> Container {
    Container {
        container_id: id.to_owned(),
        name: name.to_owned(),
        image_ref: "nginx:latest".to_owned(),
        image_digest: digest.map(str::to_owned),
        platform_os: (!os.is_empty()).then(|| os.to_owned()),
        platform_arch: (!arch.is_empty()).then(|| arch.to_owned()),
        ..Container::default()
    }
}

/// Go: `TestCheckImage_ComposeTargetIsCheckedOnItsOwnPlatform`
/// A container is resolved on the platform it reported, not the default one, and its row is
/// keyed by that platform under the resolved reference, exactly as a service's.
#[tokio::test]
async fn check_image_compose_target_is_checked_on_its_own_platform() {
    let db = memory().await;
    let registry = FakeRegistry::per_platform(
        [(ARM64.to_owned(), Ok(remote("sha256:arm")))].into(),
        Ok(remote("sha256:amd")),
    );
    let engine = new_engine(&db, registry, &StepClock::new());
    let target = CheckTarget::from_container(&container(
        "ctr-1",
        "media-web-1",
        Some("sha256:running"),
        "linux",
        "arm64",
    ));

    let checked = engine.check_image(&target).await;

    assert!(checked.error.is_none(), "{:?}", checked.error);
    assert_eq!(
        checked.result.platform, ARM64,
        "the container's own platform"
    );
    assert_eq!(checked.result.remote_digest, "sha256:arm");
    assert_eq!(
        checked.result.update_state,
        checkmodel::STATE_UPDATE_AVAILABLE
    );
    let rows = check_rows(&db, "nginx:latest").await;
    assert_eq!(
        rows.iter()
            .map(|row| row.platform.as_str())
            .collect::<Vec<_>>(),
        [ARM64],
        "one row for the container's platform"
    );
}

/// Go: `TestCheckImage_ContainerOnTheIndexDigestIsCurrent`
/// A container whose `RepoDigests` entry names the index the tag names now is current.
#[tokio::test]
async fn check_image_container_on_the_index_digest_is_current() {
    let db = memory().await;
    let registry = FakeRegistry::answering(RemoteDigest {
        digest: "sha256:platform".to_owned(),
        index_digest: "sha256:index".to_owned(),
        ..RemoteDigest::default()
    });
    let engine = new_engine(&db, registry, &StepClock::new());
    let target = CheckTarget::from_container(&container(
        "ctr-index",
        "media-web-1",
        Some("nginx@sha256:index"),
        "linux",
        "amd64",
    ));

    let checked = engine.check_image(&target).await;

    assert!(checked.error.is_none(), "{:?}", checked.error);
    assert_eq!(checked.result.update_state, checkmodel::STATE_CURRENT);
}

/// Go: `TestCheckImage_ComposeTargetWithNoPlatformFallsBackWithoutClaimingAuthority`
/// A container whose platform is not reported yet is checked on the default platform, and its
/// target claims no complete platform set.
#[tokio::test]
async fn check_image_compose_target_with_no_platform_falls_back_without_claiming_authority() {
    let db = memory().await;
    let engine = new_engine(
        &db,
        FakeRegistry::answering(remote("sha256:new")),
        &StepClock::new(),
    );
    let target = CheckTarget::from_container(&container("ctr-2", "media-api-1", None, "", ""));
    assert!(
        target.platforms.is_empty() && !target.platforms_complete,
        "{target:?}: no platform set and no claim of completeness"
    );

    let checked = engine.check_image(&target).await;

    assert!(checked.error.is_none(), "{:?}", checked.error);
    assert_eq!(checked.result.platform, AMD64, "the default fallback");
}

/// Go: `TestReconciliation_UnionsComposeTargetsSoNeitherKindDeletesTheOther`
/// The sibling union reconciliation trusts includes what Compose containers run, so a service
/// sweep never deletes a container's row.
#[tokio::test]
async fn reconciliation_unions_compose_targets_so_neither_kind_deletes_the_other() {
    let db = memory().await;
    insert_compose_container(&db, "ctr-amd64", "nginx:latest", "linux", "amd64", "").await;
    let engine = new_engine(
        &db,
        FakeRegistry::answering(RemoteDigest::default()),
        &StepClock::new(),
    );

    let (shared, complete) = engine
        .shared_resolved_ref_platforms("", "nginx:latest")
        .await;

    assert!(complete, "the union is complete with every platform known");
    assert!(
        shared.contains(AMD64),
        "union {shared:?} lacks the container's platform"
    );
}

/// Go: `TestReconciliation_AComposeTargetWithNoPlatformMakesTheUnionUntrustworthy`
/// A container of unknown platform makes the union incomplete, so nothing is deleted for it.
#[tokio::test]
async fn reconciliation_a_compose_target_with_no_platform_makes_the_union_untrustworthy() {
    let db = memory().await;
    insert_compose_container(&db, "ctr-unknown", "nginx:latest", "", "", "").await;
    let engine = new_engine(
        &db,
        FakeRegistry::answering(RemoteDigest::default()),
        &StepClock::new(),
    );

    let (_, complete) = engine
        .shared_resolved_ref_platforms("", "nginx:latest")
        .await;

    assert!(
        !complete,
        "a union over a container of unknown platform is incomplete"
    );
}

/// Go: `TestCheckImage_AComposeTargetLeavesASiblingsRowAlone`
/// Checking a project's arm64 container keeps the amd64 row its sibling container owns.
#[tokio::test]
async fn check_image_a_compose_target_leaves_a_siblings_row_alone() {
    let db = memory().await;
    insert_compose_container(&db, "ctr-amd64", "nginx:latest", "linux", "amd64", "").await;
    insert_compose_container(&db, "ctr-arm64", "nginx:latest", "linux", "arm64", "").await;
    seed_check(&db, "nginx:latest", AMD64, 1).await;
    let engine = new_engine(
        &db,
        FakeRegistry::answering(remote("sha256:new")),
        &StepClock::new(),
    );
    let target = CheckTarget::from_container(&Container {
        compose_project: Some("media".to_owned()),
        compose_service: Some("web".to_owned()),
        ..container("ctr-arm64", "media-web-2", None, "linux", "arm64")
    });

    let checked = engine.check_image(&target).await;

    assert!(checked.error.is_none(), "{:?}", checked.error);
    let rows = check_rows(&db, "nginx:latest").await;
    assert_eq!(rows.len(), 2, "both platforms kept: {rows:?}");
}

/// Go: `TestContainerTargets_CollapsesReplicasOfOneImage`
/// Replicas of one image on one platform are one target, whatever per-instance labels they carry.
#[tokio::test]
async fn container_targets_collapses_replicas_of_one_image() {
    let db = memory().await;
    for name in ["media-web-1", "media-web-2", "media-web-3"] {
        let hash = format!("{name}-hash");
        let labels = labels(&[
            (compose::PROJECT, "media"),
            (compose::CONTAINER_NUMBER, name),
            (compose::CONFIG_HASH, &hash),
        ]);
        insert_compose_container(&db, name, "nginx:latest", "linux", "amd64", &labels).await;
    }
    let engine = new_engine(
        &db,
        FakeRegistry::answering(RemoteDigest::default()),
        &StepClock::new(),
    );

    let targets = container_targets(&db, engine.defaults()).await;

    assert_eq!(targets.len(), 1, "one image on one platform: {targets:?}");
}

/// Go: `TestContainerTargets_KeepsTargetsThatAskDifferentQuestions`
/// Two platforms and a declared-image override are three questions.
#[tokio::test]
async fn container_targets_keeps_targets_that_ask_different_questions() {
    let db = memory().await;
    insert_compose_container(&db, "amd", "nginx:latest", "linux", "amd64", "").await;
    insert_compose_container(&db, "arm", "nginx:latest", "linux", "arm64", "").await;
    let labels = labels(&[
        (compose::PROJECT, "media"),
        ("runhold.declared-image", "nginx:mainline"),
    ]);
    insert_compose_container(&db, "declared", "nginx:latest", "linux", "amd64", &labels).await;
    let engine = new_engine(
        &db,
        FakeRegistry::answering(RemoteDigest::default()),
        &StepClock::new(),
    );

    let targets = container_targets(&db, engine.defaults()).await;

    assert_eq!(targets.len(), 3, "one per distinct question: {targets:?}");
}

/// Go: `TestContainerTargets_AnswersForStandaloneContainersToo`
/// A container with no Compose labels still declares a reference, and is a target.
#[tokio::test]
async fn container_targets_answers_for_standalone_containers_too() {
    let db = memory().await;
    upsert_container(
        &db,
        &UpsertContainer {
            container_id: "solo".to_owned(),
            name: "solo".to_owned(),
            image_ref: "nginx:latest".to_owned(),
            status: "running".to_owned(),
            ..UpsertContainer::default()
        },
    )
    .await;
    let engine = new_engine(
        &db,
        FakeRegistry::answering(RemoteDigest::default()),
        &StepClock::new(),
    );

    let targets = container_targets(&db, engine.defaults()).await;

    assert_eq!(
        targets
            .iter()
            .map(|target| target.id.as_str())
            .collect::<Vec<_>>(),
        ["solo"]
    );
}

/// Go: `TestContainerTargets_SkipsAContainerRunningAnImageNobodyCanName`
/// A reference that is an image ID, full, short or the container's own, names nothing a
/// registry could answer for, and is no target.
#[tokio::test]
async fn container_targets_skips_a_container_running_an_image_nobody_can_name() {
    const IMAGE_ID: &str =
        "sha256:0e901e68141fd02f237cf63eb842529f8a9500636a9b5efa9b5b6a02b9ee1e14";
    let db = memory().await;
    let cases = [
        ("by-id", IMAGE_ID, None),
        ("by-short-id", "0e901e68141f", None),
        ("matching", IMAGE_ID, Some(IMAGE_ID)),
    ];
    for (id, image_ref, image_id) in cases {
        upsert_container(
            &db,
            &UpsertContainer {
                container_id: id.to_owned(),
                name: id.to_owned(),
                image_ref: image_ref.to_owned(),
                image_id: image_id.map(str::to_owned),
                status: "running".to_owned(),
                ..UpsertContainer::default()
            },
        )
        .await;
    }
    let engine = new_engine(
        &db,
        FakeRegistry::answering(RemoteDigest::default()),
        &StepClock::new(),
    );

    let targets = container_targets(&db, engine.defaults()).await;

    assert!(
        targets.is_empty(),
        "none names a pullable image: {targets:?}"
    );
}

/// Go: `TestContainerTargets_SkipsWhatTheServicePathAlreadyAnswers`
/// A `docker compose run` one-off and a Swarm task's container are no container targets.
#[tokio::test]
async fn container_targets_skips_what_the_service_path_already_answers() {
    let db = memory().await;
    let labels = labels(&[(compose::PROJECT, "media"), (compose::ONE_OFF, "True")]);
    insert_compose_container(&db, "oneoff", "nginx:latest", "linux", "amd64", &labels).await;
    upsert_container(
        &db,
        &UpsertContainer {
            container_id: "swarm-task".to_owned(),
            name: "swarm-task".to_owned(),
            image_ref: "nginx:latest".to_owned(),
            status: "running".to_owned(),
            compose_project: Some("media".to_owned()),
            compose_service: Some("web".to_owned()),
            swarm_task_id: Some("task-1".to_owned()),
            ..UpsertContainer::default()
        },
    )
    .await;
    let engine = new_engine(
        &db,
        FakeRegistry::answering(RemoteDigest::default()),
        &StepClock::new(),
    );

    let targets = container_targets(&db, engine.defaults()).await;

    assert!(targets.is_empty(), "{targets:?}");
}

/// A target running `(platform, digest)` pairs, its own running digest unknown, so a platform
/// without a digest has nothing to fall back to.
fn platforms_target(platforms: &[(&str, &str, &str)]) -> CheckTarget {
    CheckTarget {
        id: "ctr-multi".to_owned(),
        name: "multi".to_owned(),
        image_ref: "nginx:latest".to_owned(),
        platforms: platforms
            .iter()
            .map(|(os, arch, digest)| TargetPlatform {
                platform: runhold_protocol::platform::Platform {
                    os: (*os).to_owned(),
                    arch: (*arch).to_owned(),
                    variant: String::new(),
                },
                running_digest: (*digest).to_owned(),
            })
            .collect(),
        platforms_complete: true,
        ..CheckTarget::default()
    }
}

/// QA-172 (Q-1): the fold of the returned result. A platform whose running digest is unknown
/// reads unknown alone, and beside an update-available or a current sibling the image reads
/// unknown too, never masked; the reason names every platform's own outcome, so a real update
/// elsewhere is still said. The decision is unknown.
#[tokio::test]
async fn an_unknown_platform_reads_unknown_and_is_never_masked() {
    let unknown = "running digest unknown, nothing compared";
    for (name, platforms, reason) in [
        (
            "alone",
            vec![("linux", "arm64", "")],
            checkmodel::REASON_RUNNING_DIGEST_UNKNOWN.to_owned(),
        ),
        (
            "beside update-available",
            vec![("linux", "amd64", "sha256:old"), ("linux", "arm64", "")],
            format!("linux/amd64: update available; linux/arm64: {unknown}"),
        ),
        (
            "beside current",
            vec![("linux", "amd64", "sha256:new"), ("linux", "arm64", "")],
            format!("linux/amd64: current; linux/arm64: {unknown}"),
        ),
        (
            "first, beside update-available",
            vec![("linux", "arm64", ""), ("linux", "amd64", "sha256:old")],
            format!("linux/arm64: {unknown}; linux/amd64: update available"),
        ),
    ] {
        let db = memory().await;
        let engine = new_engine(
            &db,
            FakeRegistry::answering(remote("sha256:new")),
            &StepClock::new(),
        );

        let checked = engine.check_image(&platforms_target(&platforms)).await;

        assert!(checked.error.is_none(), "{name}: {:?}", checked.error);
        assert_eq!(
            checked.result.update_state,
            checkmodel::STATE_UNKNOWN,
            "{name}"
        );
        assert_eq!(checked.result.reason, reason, "{name}");
        assert_eq!(
            checked.result.decision,
            Some(DecisionClass::Unknown),
            "{name}"
        );
    }
}

/// A container of `herdquay:local` as the agent reports it: `repo_digests` is what the image
/// inspect answered, `None` when no inspect answered.
fn local_build(container_id: &str, repo_digests: Option<&str>) -> UpsertContainer {
    UpsertContainer {
        container_id: container_id.to_owned(),
        name: container_id.to_owned(),
        image_ref: "herdquay:local".to_owned(),
        status: "running".to_owned(),
        platform_os: Some("linux".to_owned()),
        platform_arch: Some("amd64".to_owned()),
        repo_digests_json: repo_digests.map(str::to_owned),
        ..UpsertContainer::default()
    }
}

/// An image the agent inspected and found with no repo digest was built or loaded locally: no
/// registry is asked about it, so a registry that would refuse the request is never reached and
/// no failure is recorded.
#[tokio::test]
async fn a_local_image_never_asks_the_registry() {
    let db = memory().await;
    upsert_container(&db, &local_build("local", Some("[]"))).await;
    let registry = FakeRegistry::failing(Kind::NoCredential, "no credential");
    let engine = new_engine(&db, registry.clone(), &StepClock::new());

    let targets = container_targets(&db, engine.defaults()).await;
    assert!(targets[0].local_image, "{targets:?}");
    let checked = engine.check_targets(&targets).await;

    assert_eq!(registry.calls(), 0, "the registry was asked");
    let result = &checked[0].result;
    assert_eq!(result.update_state, checkmodel::STATE_LOCAL_IMAGE);
    assert_eq!(result.reason, checkmodel::REASON_LOCAL_IMAGE);
    assert_eq!(result.failure_class, "");
    assert_eq!(result.decision, Some(DecisionClass::Informational));
}

/// Digests nobody reported are not "no digests": a container whose image inspect did not answer
/// is checked as before, and the registry's refusal is its answer.
#[tokio::test]
async fn an_image_with_unknown_digests_is_still_checked() {
    let db = memory().await;
    upsert_container(&db, &local_build("unknown", None)).await;
    let registry = FakeRegistry::failing(Kind::NoCredential, "no credential");
    let engine = new_engine(&db, registry.clone(), &StepClock::new());

    let targets = container_targets(&db, engine.defaults()).await;
    assert!(!targets[0].local_image, "{targets:?}");
    let checked = engine.check_targets(&targets).await;

    assert!(registry.calls() > 0, "the registry was not asked");
    assert_eq!(
        checked[0].result.update_state,
        checkmodel::STATE_NO_CREDENTIAL
    );
}

/// A local build and a pulled image of one name are two questions: folding them would either
/// skip the pulled one's check or send the local one to the registry.
#[tokio::test]
async fn a_local_build_and_a_pulled_image_of_one_name_are_two_targets() {
    let db = memory().await;
    upsert_container(&db, &local_build("local", Some("[]"))).await;
    upsert_container(
        &db,
        &local_build("pulled", Some(r#"["herdquay@sha256:aaa"]"#)),
    )
    .await;
    let engine = new_engine(
        &db,
        FakeRegistry::answering(RemoteDigest::default()),
        &StepClock::new(),
    );

    let targets = container_targets(&db, engine.defaults()).await;

    assert_eq!(
        targets
            .iter()
            .map(|target| (target.id.as_str(), target.local_image))
            .collect::<Vec<_>>(),
        [("local", true), ("pulled", false)]
    );
}

/// The read side derives the same state: a local image reads local-image even over a failure a
/// check recorded before the agent reported its digests.
#[test]
fn a_local_image_derives_local_image_over_a_recorded_failure() {
    let target = CheckTarget {
        image_ref: "herdquay:local".to_owned(),
        local_image: true,
        ..CheckTarget::default()
    };
    let failed = ImageCheck {
        failure_class: Some(checkmodel::FAILURE_CLASS_NO_CREDENTIAL.to_owned()),
        ..ImageCheck::default()
    };

    let derived = derive_for_target(&target, Some(&failed), None, &Defaults::default());

    assert_eq!(derived.state, checkmodel::STATE_LOCAL_IMAGE);
    assert_eq!(derived.reason, checkmodel::REASON_LOCAL_IMAGE);
}

/// A local check writes nothing: the row under its reference is a registry's answer, here a pulled
/// image's failure, and a local check landing after it must not clear it or its onset.
#[tokio::test]
async fn a_local_check_leaves_the_reference_row_alone() {
    let db = memory().await;
    upsert_container(&db, &local_build("local", Some("[]"))).await;
    upsert_check(
        &db,
        &UpsertImageCheck {
            image_ref: "herdquay:local".to_owned(),
            platform: AMD64.to_owned(),
            failure_class: Some(checkmodel::FAILURE_CLASS_NO_CREDENTIAL.to_owned()),
            remote_digest: Some("sha256:old".to_owned()),
            last_check_at: 1_700_000_000,
            ..UpsertImageCheck::default()
        },
    )
    .await;
    let before = check_rows(&db, "herdquay:local").await;
    let engine = new_engine(
        &db,
        FakeRegistry::answering(RemoteDigest::default()),
        &StepClock::new(),
    );

    let targets = container_targets(&db, engine.defaults()).await;
    engine.check_targets(&targets).await;

    assert_eq!(check_rows(&db, "herdquay:local").await, before);
}

/// A local container is checked against no registry, so its platform keeps no row of the
/// reference alive: the union a pulled sibling's recheck reconciles against leaves it out.
#[tokio::test]
async fn reconciliation_leaves_out_a_local_containers_platform() {
    let db = memory().await;
    upsert_container(
        &db,
        &local_build("pulled", Some(r#"["herdquay@sha256:aaa"]"#)),
    )
    .await;
    upsert_container(
        &db,
        &UpsertContainer {
            platform_arch: Some("arm64".to_owned()),
            ..local_build("local", Some("[]"))
        },
    )
    .await;
    let engine = new_engine(
        &db,
        FakeRegistry::answering(RemoteDigest::default()),
        &StepClock::new(),
    );

    let (shared, complete) = engine
        .shared_resolved_ref_platforms("", "herdquay:local")
        .await;

    assert!(complete, "{shared:?}");
    assert!(shared.contains(AMD64), "{shared:?}");
    assert!(
        !shared.contains(ARM64),
        "the local arm64 platform counted: {shared:?}"
    );
}

/// `local-image` is scoped to Compose services and standalone containers: a Swarm service is
/// checked as its spec declares it, even when its task container reports a local image.
#[tokio::test]
async fn a_swarm_service_is_checked_whatever_its_task_container_reports() {
    use crate::db::repo::services;
    use crate::image::check::testing::insert_service;

    let db = memory().await;
    insert_service(&db, "svc-local", "herdquay:local", "", "").await;
    upsert_container(
        &db,
        &UpsertContainer {
            swarm_service_id: Some("svc-local".to_owned()),
            swarm_task_id: Some("task-1".to_owned()),
            ..local_build("task-ctr", Some("[]"))
        },
    )
    .await;
    let registry = FakeRegistry::failing(Kind::NoCredential, "no credential");
    let engine = new_engine(&db, registry.clone(), &StepClock::new());

    assert!(
        container_targets(&db, engine.defaults()).await.is_empty(),
        "a task container is no target of its own"
    );
    let service = services::get_service_by_id(&db, "svc-local")
        .await
        .expect("read the service")
        .expect("the service");
    let checked = engine.check(&service).await;

    assert!(registry.calls() > 0, "the registry was not asked");
    assert_eq!(checked.result.update_state, checkmodel::STATE_NO_CREDENTIAL);
}
