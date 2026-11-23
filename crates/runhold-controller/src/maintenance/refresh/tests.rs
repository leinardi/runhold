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

use super::*;
use crate::image::checkmodel::REASON_UPDATE_DISABLED;
use crate::image::checkmodel::{STATE_CURRENT, STATE_UPDATE_AVAILABLE};
use crate::maintenance::testing::{FakeChecker, service};

fn check(state: &str, remote: &str) -> CheckResult {
    CheckResult {
        update_state: state.to_owned(),
        remote_digest: remote.to_owned(),
        ..CheckResult::default()
    }
}

/// Go: `TestRefresher_Evaluate_ClassificationTable`
#[tokio::test]
#[expect(
    clippy::too_many_lines,
    reason = "one row per class, Go's table as it reads"
)]
async fn every_check_maps_to_one_class() {
    let digest_only = CheckResult {
        failure_class: FAILURE_CLASS_DIGEST_ONLY_PINNED.to_owned(),
        ..check(STATE_PINNED, "")
    };
    let disabled = |remote: &str| CheckResult {
        reason: REASON_UPDATE_DISABLED.to_owned(),
        ..check(STATE_MONITOR, remote)
    };
    let cases = [
        (
            "update available",
            check(STATE_UPDATE_AVAILABLE, "sha256:new"),
            false,
            EligibilityClass::Eligible,
        ),
        (
            "no remote digest",
            check(STATE_UPDATE_AVAILABLE, ""),
            false,
            EligibilityClass::NoRemoteDigest,
        ),
        (
            "current",
            check(STATE_CURRENT, ""),
            false,
            EligibilityClass::NotEligible,
        ),
        (
            "digest-only pinned",
            digest_only,
            false,
            EligibilityClass::DigestOnlyPinned,
        ),
        (
            "digest-pinned",
            check(STATE_PINNED, ""),
            false,
            EligibilityClass::Pinned,
        ),
        (
            "semver-pinned",
            check(STATE_SEMVER_PINNED, ""),
            false,
            EligibilityClass::Pinned,
        ),
        (
            "semver-pinned override",
            check(STATE_SEMVER_PINNED, "sha256:new"),
            true,
            EligibilityClass::Eligible,
        ),
        (
            "monitor",
            check(STATE_MONITOR, ""),
            false,
            EligibilityClass::PolicyBlocked,
        ),
        (
            "disabled label",
            disabled(""),
            false,
            EligibilityClass::PolicyBlocked,
        ),
        (
            "disabled label override",
            disabled("sha256:new"),
            true,
            EligibilityClass::Eligible,
        ),
        (
            "monitor override",
            check(STATE_MONITOR, "sha256:new"),
            true,
            EligibilityClass::Eligible,
        ),
        (
            "auth failed override",
            check(STATE_AUTH_FAILED, ""),
            true,
            EligibilityClass::RegistryFailure,
        ),
        (
            "forbidden",
            check(STATE_FORBIDDEN, ""),
            false,
            EligibilityClass::RegistryFailure,
        ),
        (
            "registry error",
            check(STATE_REGISTRY_ERROR, ""),
            false,
            EligibilityClass::RegistryFailure,
        ),
        (
            "manifest mismatch",
            check(STATE_MANIFEST_MISMATCH, ""),
            false,
            EligibilityClass::RegistryFailure,
        ),
    ];
    for (name, result, override_policy, want) in cases {
        let checker = FakeChecker::answering([("svc-1", result)]);
        let evaluation = evaluate(
            &checker,
            &service("svc-1", Some("agent-1")),
            override_policy,
        )
        .await
        .unwrap_or_else(|error| panic!("{name}: {error}"));
        assert_eq!(evaluation.class, want, "{name}");
    }
}

/// Go: `TestRefresher_Evaluate_OverrideUsesCheckForce`
#[tokio::test]
async fn an_override_checks_with_force() {
    let checker = FakeChecker::answering([("svc-1", check(STATE_CURRENT, ""))]);
    let target = service("svc-1", Some("agent-1"));
    evaluate(&checker, &target, false).await.expect("evaluate");
    assert_eq!((checker.calls(), checker.force_calls()), (1, 0));
    evaluate(&checker, &target, true).await.expect("evaluate");
    assert_eq!((checker.calls(), checker.force_calls()), (2, 1));
}

/// Go: `TestRefresher_Evaluate_CheckerError_Propagates`
#[tokio::test]
async fn a_check_failure_is_the_evaluation_error() {
    let checker = FakeChecker {
        error: Some(CheckError::ListServices("registry unreachable".to_owned())),
        ..FakeChecker::default()
    };
    let error = evaluate(&checker, &service("svc-1", Some("agent-1")), false)
        .await
        .expect_err("the check failed");
    assert_eq!(
        error.to_string(),
        "check image \"nginx:latest\": list services: registry unreachable"
    );
}

/// Go: `TestRefresher_EvaluateImages_ClassifiesLikeAService`
#[tokio::test]
async fn images_classify_as_services_do() {
    let mut checker = FakeChecker::answering([
        ("ctr-pinned", check(STATE_SEMVER_PINNED, "")),
        ("ctr-stale", check(STATE_UPDATE_AVAILABLE, "sha256:new")),
    ]);
    checker.target_errors.insert(
        "ctr-broken".to_owned(),
        CheckError::ListServices("parse image ref".to_owned()),
    );
    let ids = ["ctr-pinned", "ctr-stale", "ctr-other", "ctr-broken"];
    let targets: Vec<CheckTarget> = ids
        .iter()
        .map(|id| CheckTarget {
            id: (*id).to_owned(),
            image_ref: "redis:7".to_owned(),
            ..CheckTarget::default()
        })
        .collect();
    let evaluations = evaluate_images(&checker, &targets).await;
    let classes: Vec<Option<EligibilityClass>> = evaluations
        .iter()
        .map(|evaluation| evaluation.as_ref().ok().map(|evaluation| evaluation.class))
        .collect();
    assert_eq!(
        classes,
        [
            Some(EligibilityClass::Pinned),
            Some(EligibilityClass::Eligible),
            Some(EligibilityClass::NotEligible),
            None
        ]
    );
    let error = evaluations[3]
        .as_ref()
        .expect_err("the check's own failure");
    assert!(error.to_string().ends_with("parse image ref"), "{error}");
    assert_eq!(checker.calls(), 0);
    assert_eq!(checker.image_checks.lock().expect("lock").len(), ids.len());
}
