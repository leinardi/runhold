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

use runhold_protocol::labels::{Policy, PolicySource, ReleaseCheckPolicy, UpdatePolicy};

use super::*;
use crate::image::checkmodel::RELEASE_STATUS_MAJOR_AVAILABLE;

/// A stored detection that found a newer major (`majorRow`).
fn major_row() -> ImageReleaseCheck {
    ImageReleaseCheck {
        image_ref: "nginx:1.2.3".to_owned(),
        repository: "index.docker.io/library/nginx".to_owned(),
        running_tag: "1.2.3".to_owned(),
        status: RELEASE_STATUS_MAJOR_AVAILABLE.to_owned(),
        latest_major: Some("2.0.0".to_owned()),
        candidates_json: r#"[{"tag":"2.0.0","kind":"major"}]"#.to_owned(),
        checked_at: 1_700_000_000,
        last_success_at: Some(1_700_000_000),
        ..ImageReleaseCheck::default()
    }
}

fn policy(release: ReleaseCheckPolicy, source: PolicySource, update: UpdatePolicy) -> Policy {
    Policy {
        update,
        release_check: release,
        release_check_source: source,
        ..Policy::default()
    }
}

/// Go: `TestBuild_ReportsThePolicyOfTheTargetAsking`
#[test]
fn build_reports_the_policy_of_the_target_asking() {
    let cases = [
        (
            "a target on the built-in default sees the detection",
            policy(
                ReleaseCheckPolicy::Semver,
                PolicySource::Default,
                UpdatePolicy::Unspecified,
            ),
            RELEASE_STATUS_MAJOR_AVAILABLE,
            "default",
        ),
        (
            "a target whose label turned it off is told disabled",
            policy(
                ReleaseCheckPolicy::Off,
                PolicySource::Label,
                UpdatePolicy::Unspecified,
            ),
            RELEASE_STATUS_DISABLED,
            "label",
        ),
        (
            "a target with updates disabled is told disabled too",
            policy(
                ReleaseCheckPolicy::Semver,
                PolicySource::Config,
                UpdatePolicy::Disabled,
            ),
            RELEASE_STATUS_DISABLED,
            "config",
        ),
        (
            "a monitor-only target still sees the detection",
            policy(
                ReleaseCheckPolicy::Semver,
                PolicySource::Config,
                UpdatePolicy::MonitorOnly,
            ),
            RELEASE_STATUS_MAJOR_AVAILABLE,
            "config",
        ),
    ];
    let row = major_row();
    for (name, policy, status, source) in cases {
        let view = build(Some(&row), &policy);
        assert_eq!(view.status, status, "{name}");
        assert_eq!(view.policy_source, source, "{name}");
        assert_ne!(view.policy_source, SOURCE_MIXED, "{name}");
    }
}

/// Go: `TestBuild_CarriesTheDetectionDetail`
#[test]
fn build_carries_the_detection_detail() {
    let row = major_row();
    let view = build(
        Some(&row),
        &policy(
            ReleaseCheckPolicy::Semver,
            PolicySource::Default,
            UpdatePolicy::Unspecified,
        ),
    );
    assert_eq!(view.latest_major.as_deref(), Some("2.0.0"));
    assert_eq!(
        view.latest_minor, None,
        "an absent kind is absent, not an empty string"
    );
    assert_eq!(view.running_tag, "1.2.3");
    let candidates = view.candidates.expect("a stored list");
    assert_eq!(candidates.len(), 1);
    assert_eq!(candidates[0].tag, "2.0.0");
    assert_eq!(view.checked_at.as_deref(), Some("2023-11-14T22:13:20Z"));
}

/// Go: `TestBuild_WithoutARowReportsNone`
#[test]
fn build_without_a_row_reports_none() {
    let view = build(
        None,
        &policy(
            ReleaseCheckPolicy::Semver,
            PolicySource::Default,
            UpdatePolicy::Unspecified,
        ),
    );
    assert_eq!(view.status, RELEASE_STATUS_NONE);
    assert_eq!(
        view.candidates,
        Some(Vec::new()),
        "an empty list is an answer; null is not"
    );
}

/// Go: `TestAggregate_FoldsAcrossUsers`
#[test]
fn aggregate_folds_across_users() {
    let unspecified = || UpdatePolicy::Unspecified;
    let cases = [
        (
            "one user off, one on the default",
            vec![
                policy(ReleaseCheckPolicy::Off, PolicySource::Label, unspecified()),
                policy(
                    ReleaseCheckPolicy::Semver,
                    PolicySource::Default,
                    unspecified(),
                ),
            ],
            RELEASE_STATUS_MAJOR_AVAILABLE,
            "default",
        ),
        (
            "active users whose policies came from different places",
            vec![
                policy(
                    ReleaseCheckPolicy::Semver,
                    PolicySource::Label,
                    unspecified(),
                ),
                policy(
                    ReleaseCheckPolicy::Semver,
                    PolicySource::Config,
                    unspecified(),
                ),
            ],
            RELEASE_STATUS_MAJOR_AVAILABLE,
            SOURCE_MIXED,
        ),
        (
            "every user has turned it off",
            vec![
                policy(ReleaseCheckPolicy::Off, PolicySource::Label, unspecified()),
                policy(
                    ReleaseCheckPolicy::Semver,
                    PolicySource::Label,
                    UpdatePolicy::Disabled,
                ),
            ],
            RELEASE_STATUS_DISABLED,
            "label",
        ),
        (
            "active users that agree report that source",
            vec![
                policy(
                    ReleaseCheckPolicy::Semver,
                    PolicySource::Config,
                    unspecified(),
                ),
                policy(
                    ReleaseCheckPolicy::Semver,
                    PolicySource::Config,
                    unspecified(),
                ),
            ],
            RELEASE_STATUS_MAJOR_AVAILABLE,
            "config",
        ),
        (
            "no users at all",
            Vec::new(),
            RELEASE_STATUS_MAJOR_AVAILABLE,
            "default",
        ),
    ];
    let row = major_row();
    for (name, policies, status, source) in cases {
        let view = aggregate(Some(&row), &policies);
        assert_eq!(view.status, status, "{name}");
        assert_eq!(view.policy_source, source, "{name}");
    }
}

/// Go: `TestAggregate_DisabledFoldAlsoReportsMixed`
#[test]
fn aggregate_disabled_fold_also_reports_mixed() {
    let row = major_row();
    let view = aggregate(
        Some(&row),
        &[
            policy(
                ReleaseCheckPolicy::Off,
                PolicySource::Label,
                UpdatePolicy::Unspecified,
            ),
            policy(
                ReleaseCheckPolicy::Off,
                PolicySource::Config,
                UpdatePolicy::Unspecified,
            ),
        ],
    );
    assert_eq!(view.status, RELEASE_STATUS_DISABLED);
    assert_eq!(view.policy_source, SOURCE_MIXED);
}

/// The stored list decodes as Go's `json.Unmarshal` reads it into `[]Candidate`; the answers are
/// Go's `decodeCandidates` on the same inputs (the portgen program in the commit body).
#[test]
fn candidates_decode_as_go_reads_them() {
    let candidate = |tag: &str, kind: &str| Candidate {
        tag: tag.to_owned(),
        kind: kind.to_owned(),
    };
    let cases = [
        ("", Some(Vec::new())),
        ("null", None),
        ("{}", Some(Vec::new())),
        ("not json", Some(Vec::new())),
        (r#"[{"tag":1}]"#, Some(Vec::new())),
        ("[null]", Some(vec![Candidate::default()])),
        (
            r#"[{"TAG":"a","Kind":"x","kind":"y"}]"#,
            Some(vec![candidate("a", "y")]),
        ),
        (
            r#"[{"tag":"a","tag":null,"\u212aind":"k","extra":[1]}]"#,
            Some(vec![candidate("a", "k")]),
        ),
        (r#"[{"tag":"a"}] trailing"#, Some(Vec::new())),
        (
            r#"[{"ta\u017fg":"s"},{"tag":"b","kind":"minor"}]"#,
            Some(vec![Candidate::default(), candidate("b", "minor")]),
        ),
    ];
    for (raw, want) in cases {
        assert_eq!(decode_candidates(raw), want, "{raw}");
    }
}
