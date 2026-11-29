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
//! `imagestate_test.go`.

use runhold_protocol::labels::Defaults;

use super::*;
use crate::image::checkmodel::{
    DecisionClass, REASON_RUNNING_DIGEST_UNKNOWN, RELEASE_STATUS_MINOR_AVAILABLE,
    STATE_AUTH_FAILED, STATE_UPDATE_AVAILABLE, decision_for_state,
};

const RUNNING_DIGEST: &str =
    "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa";
const REMOTE_DIGEST: &str =
    "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb";

fn checked(remote: &str) -> ImageCheck {
    ImageCheck {
        remote_digest: Some(remote.to_owned()),
        last_check_at: 1_700_000_000,
        last_success_at: Some(1_700_000_000),
        ..ImageCheck::default()
    }
}

fn current_check() -> ImageCheck {
    checked(RUNNING_DIGEST)
}

fn major_release() -> ImageReleaseCheck {
    ImageReleaseCheck {
        running_tag: "1.2.3".to_owned(),
        status: RELEASE_STATUS_MAJOR_AVAILABLE.to_owned(),
        latest_major: Some("2.0.0".to_owned()),
        ..ImageReleaseCheck::default()
    }
}

fn target(id: &str, image_ref: &str, running: &str, labels: &str) -> CheckTarget {
    CheckTarget {
        id: id.to_owned(),
        name: id.to_owned(),
        image_ref: image_ref.to_owned(),
        running_digest: running.to_owned(),
        labels: labels.to_owned(),
        ..CheckTarget::default()
    }
}

/// The D1 rule: a workload settled on its own reference is raised to major-available, and one
/// with something more actionable to say is not.
/// Go: `TestDeriveForTarget_MajorAvailableOverlay`
#[test]
fn derive_for_target_major_available_overlay() {
    let digest_pin = format!("nginx@{RUNNING_DIGEST}");
    let failed = ImageCheck {
        failure_class: Some("auth".to_owned()),
        last_check_at: 1_700_000_000,
        ..ImageCheck::default()
    };
    let minor = ImageReleaseCheck {
        running_tag: "1.2.3".to_owned(),
        status: RELEASE_STATUS_MINOR_AVAILABLE.to_owned(),
        ..ImageReleaseCheck::default()
    };
    let major = major_release();
    let cases = [
        (
            "current is raised",
            "nginx:stable",
            "",
            current_check(),
            Some(&major),
            STATE_MAJOR_AVAILABLE,
        ),
        (
            "a semver pin is raised",
            "nginx:1.2.3",
            "",
            current_check(),
            Some(&major),
            STATE_MAJOR_AVAILABLE,
        ),
        (
            "a digest pin is raised too",
            digest_pin.as_str(),
            "",
            current_check(),
            Some(&major),
            STATE_MAJOR_AVAILABLE,
        ),
        (
            "monitor-only is raised",
            "nginx:stable",
            r#"{"runhold.update":"monitor-only"}"#,
            current_check(),
            Some(&major),
            STATE_MAJOR_AVAILABLE,
        ),
        (
            "an available digest update outranks it",
            "nginx:stable",
            "",
            checked(REMOTE_DIGEST),
            Some(&major),
            STATE_UPDATE_AVAILABLE,
        ),
        (
            "a registry failure outranks it",
            "nginx:stable",
            "",
            failed,
            Some(&major),
            STATE_AUTH_FAILED,
        ),
        (
            "a target that turned release detection off is not raised",
            "nginx:stable",
            r#"{"runhold.release-check":"off"}"#,
            current_check(),
            Some(&major),
            STATE_CURRENT,
        ),
        (
            "a target with updates disabled is not raised",
            "nginx:stable",
            r#"{"runhold.update":"disabled"}"#,
            current_check(),
            Some(&major),
            STATE_MONITOR,
        ),
        (
            "a release status other than major-available changes nothing",
            "nginx:stable",
            "",
            current_check(),
            Some(&minor),
            STATE_CURRENT,
        ),
        (
            "no release row at all",
            "nginx:stable",
            "",
            current_check(),
            None,
            STATE_CURRENT,
        ),
    ];
    for (name, image_ref, labels, check, release, want) in cases {
        let target = target("svc-a", image_ref, RUNNING_DIGEST, labels);
        let got = derive_for_target(&target, Some(&check), release, &Defaults::default());
        assert_eq!(got.state, want, "{name}");
    }
}

/// The tooltip says which version runs, which exists, and that Runhold will not adopt it.
/// Go: `TestDeriveForTarget_MajorAvailableReasonNamesBothTags`
#[test]
fn derive_for_target_major_available_reason_names_both_tags() {
    let target = target("svc-a", "nginx:1.2.3", RUNNING_DIGEST, "");
    let got = derive_for_target(
        &target,
        Some(&current_check()),
        Some(&major_release()),
        &Defaults::default(),
    );
    assert_eq!(got.state, STATE_MAJOR_AVAILABLE);
    assert!(got.reason.contains("running 1.2.3"), "{}", got.reason);
    assert!(got.reason.contains("newer major 2.0.0"), "{}", got.reason);
    assert!(got.reason.contains("IaC"), "{}", got.reason);
}

/// Go: `TestDecisionForState_MajorAvailableIsInformational`
#[test]
fn decision_for_state_major_available_is_informational() {
    assert_eq!(
        decision_for_state(STATE_MAJOR_AVAILABLE, ""),
        DecisionClass::Informational
    );
}

/// A workload running either digest of the check, in either spelling, is current.
/// Go: `TestDeriveForTarget_EitherDigestOfTheCheckIsCurrent`
#[test]
fn derive_for_target_either_digest_of_the_check_is_current() {
    const INDEX_DIGEST: &str =
        "sha256:cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc";
    let check = ImageCheck {
        index_digest: Some(INDEX_DIGEST.to_owned()),
        ..checked(REMOTE_DIGEST)
    };
    let repo_digest = format!("localhost:5000/team/app@{INDEX_DIGEST}");
    let cases = [
        ("the platform manifest", REMOTE_DIGEST, STATE_CURRENT),
        ("the index", INDEX_DIGEST, STATE_CURRENT),
        (
            "the index as a repo digest",
            repo_digest.as_str(),
            STATE_CURRENT,
        ),
        ("another digest", RUNNING_DIGEST, STATE_UPDATE_AVAILABLE),
        // QA-172: an empty running digest was compared with nothing, so it is not an update.
        ("nothing known", "", STATE_UNKNOWN),
    ];
    for (name, running, want) in cases {
        let target = target("ctr-a", "localhost:5000/team/app:latest", running, "");
        let got = derive_for_target(&target, Some(&check), None, &Defaults::default());
        assert_eq!(got.state, want, "{name}");
    }
}

/// QA-172 (Q-1): a resolved check against a target whose running digest is unknown reads unknown,
/// with a reason saying nothing was compared, monitor-only included, and its decision is unknown.
#[test]
fn an_unknown_running_digest_reads_unknown() {
    for (name, labels) in [
        ("floating tag", ""),
        ("monitor-only", r#"{"runhold.update":"monitor"}"#),
    ] {
        let target = target("ctr-a", "busybox:latest", "", labels);
        let got = derive_for_target(
            &target,
            Some(&checked(REMOTE_DIGEST)),
            None,
            &Defaults::default(),
        );
        assert_eq!(got.state, STATE_UNKNOWN, "{name}");
        assert_eq!(got.reason, REASON_RUNNING_DIGEST_UNKNOWN, "{name}");
        assert_eq!(
            decision_for_state(got.state, &got.reason),
            DecisionClass::Unknown,
            "{name}"
        );
    }
}

/// labels.md's precedence: a digest pin, then disabled, then a semver pin, then monitor-only.
/// Go: `TestDeriveForTarget_LabelPrecedenceOverPins`
#[test]
fn derive_for_target_label_precedence_over_pins() {
    const DIGEST_REF: &str =
        "busybox@sha256:dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd";
    const DISABLED: &str = r#"{"runhold.update":"disabled"}"#;
    let cases = [
        (
            "disabled on a semver-pinned tag",
            "busybox:1.36",
            DISABLED,
            STATE_MONITOR,
            Some(REASON_UPDATE_DISABLED),
        ),
        (
            "disabled on a floating tag",
            "busybox:latest",
            DISABLED,
            STATE_MONITOR,
            Some(REASON_UPDATE_DISABLED),
        ),
        (
            "disabled on a digest pin",
            DIGEST_REF,
            DISABLED,
            STATE_PINNED,
            None,
        ),
        (
            "monitor-only on a semver-pinned tag",
            "busybox:1.36",
            r#"{"runhold.update":"monitor-only"}"#,
            STATE_SEMVER_PINNED,
            None,
        ),
        (
            "digest-refresh on a semver-pinned tag",
            "busybox:1.36",
            r#"{"runhold.update":"digest-refresh"}"#,
            STATE_SEMVER_PINNED,
            None,
        ),
        (
            "no label on a semver-pinned tag",
            "busybox:1.36",
            "",
            STATE_SEMVER_PINNED,
            None,
        ),
    ];
    for (name, image_ref, labels, want_state, want_reason) in cases {
        let target = target("svc-a", image_ref, RUNNING_DIGEST, labels);
        let got = derive_for_target(&target, Some(&current_check()), None, &Defaults::default());
        assert_eq!(got.state, want_state, "{name}");
        if let Some(want_reason) = want_reason {
            assert_eq!(got.reason, want_reason, "{name}");
        }
        assert_eq!(
            want_state == STATE_MONITOR,
            decision_for_state(got.state, &got.reason) == DecisionClass::Skipped,
            "{name}: disabled reads as skipped, and nothing else here does"
        );
    }
}
