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
//! `failure_test.go` and `target_test.go`.

use runhold_protocol::image;
use runhold_protocol::labels::{self, Defaults, Policy};

use super::*;

const MAPPED: &[&str] = &[
    "auth",
    "forbidden",
    "manifest_mismatch",
    "not_found",
    "rate_limited",
    "tls",
    "transport",
    "no_credential",
];

/// Go: `TestFailureState`
#[test]
fn failure_state_maps_every_class() {
    let cases = [
        ("auth", STATE_AUTH_FAILED),
        ("forbidden", STATE_FORBIDDEN),
        ("manifest_mismatch", STATE_MANIFEST_MISMATCH),
        ("not_found", STATE_REGISTRY_ERROR),
        ("rate_limited", STATE_REGISTRY_ERROR),
        ("tls", STATE_REGISTRY_ERROR),
        ("transport", STATE_REGISTRY_ERROR),
        ("no_credential", STATE_NO_CREDENTIAL),
    ];
    for (class, want) in cases {
        assert_eq!(failure_state(class), want, "{class}");
    }
}

/// A class the classifier never assigns is unmapped, so a reader of the history column can tell
/// a registry classification from the refresh layer's own outcomes.
/// Go: `TestFailureStateOK`
#[test]
fn failure_state_ok_tells_mapped_from_unmapped() {
    for class in MAPPED {
        assert_eq!(
            failure_state_ok(class),
            Some(failure_state(class)),
            "{class}"
        );
    }
    for class in [
        "",
        "refresh_error",
        "no_remote_digest",
        "compose_pull_failed",
        FAILURE_CLASS_DIGEST_ONLY_PINNED,
    ] {
        assert_eq!(failure_state_ok(class), None, "{class}");
    }
}

/// Go: `TestFailureReason_NonEmpty`
#[test]
fn failure_reason_non_empty() {
    for class in MAPPED {
        assert!(
            !failure_reason(class, "registry.example.com").is_empty(),
            "{class}"
        );
    }
}

/// Go: `TestFailureReason_NoCredentialNamesHost`
#[test]
fn failure_reason_no_credential_names_host() {
    let reason = failure_reason(FAILURE_CLASS_NO_CREDENTIAL, "ghcr.io");
    assert_eq!(reason, "no credential configured for \"ghcr.io\"");
}

fn must_parse(reference: &str) -> image::Ref {
    image::parse(reference).unwrap_or_else(|err| panic!("parse {reference:?}: {err}"))
}

/// Go: `TestDetermineResolveRefForTarget_KeepsTheServicePrecedence`
#[test]
fn determine_resolve_ref_for_target_keeps_the_service_precedence() {
    const RUNNING: &str = "nginx:latest";
    const DECLARED: &str = "nginx:1.28";
    const LABELED: &str = "nginx:1.29";
    let target = |declared: &str| CheckTarget {
        image_ref: RUNNING.to_owned(),
        declared_ref: declared.to_owned(),
        ..CheckTarget::default()
    };
    let label = |declared: &str| Policy {
        declared_image: declared.to_owned(),
        ..Policy::default()
    };
    let cases = [
        (
            "nothing overrides what the target runs",
            target(""),
            Policy::default(),
            RUNNING,
        ),
        (
            "a spec-level declared reference outranks it",
            target(DECLARED),
            Policy::default(),
            DECLARED,
        ),
        (
            "the label outranks both",
            target(DECLARED),
            label(LABELED),
            LABELED,
        ),
        (
            "an unparseable label falls back rather than failing",
            target(""),
            label("::not a ref::"),
            RUNNING,
        ),
    ];
    for (name, target, policy, want) in cases {
        let default_ref = must_parse(&target.image_ref);
        let (_, resolved) = determine_resolve_ref_for_target(&target, &policy, default_ref);
        assert_eq!(resolved, want, "{name}");
    }
}

/// A container's repo digest is carried bare, on the target and its platform alike.
/// Go: `TestTargetFromContainer_RunsTheBareDigest`
#[test]
fn target_from_container_runs_the_bare_digest() {
    const DIGEST: &str = "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef";
    let target = CheckTarget::from_container(&Container {
        container_id: "ctr-1".to_owned(),
        image_ref: "localhost:5000/team/app:latest".to_owned(),
        image_digest: Some(format!("localhost:5000/team/app@{DIGEST}")),
        platform_os: Some("linux".to_owned()),
        platform_arch: Some("amd64".to_owned()),
        ..Container::default()
    });
    assert_eq!(target.running_digest, DIGEST);
    assert_eq!(target.platforms.len(), 1, "{:?}", target.platforms);
    assert_eq!(target.platforms[0].running_digest, DIGEST);
}

/// Go: `TestRunningIsCurrent`
#[test]
fn running_is_current_cases() {
    const REMOTE: &str = "sha256:platform";
    const INDEX: &str = "sha256:index";
    let cases = [
        ("platform manifest", REMOTE, INDEX, true),
        ("index", INDEX, INDEX, true),
        ("repo digest of the index", "app@sha256:index", INDEX, true),
        ("single-arch, no index", REMOTE, "", true),
        ("different digest", "sha256:other", INDEX, false),
        ("nothing running", "", INDEX, false),
        (
            "empty index never matches an empty running digest",
            "",
            "",
            false,
        ),
    ];
    for (name, running, index, want) in cases {
        assert_eq!(running_is_current(running, REMOTE, index), want, "{name}");
    }
}

/// `com.docker.stack.image` is the declaration when it names no digest and the image the spec
/// runs; `runhold.declared-image` outranks it.
/// Go: `TestTargetFromService_StackLabelDeclaresTheTag`
#[test]
fn target_from_service_stack_label_declares_the_tag() {
    const DIGEST: &str = "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef";
    let spec = format!("nginx:1.27@{DIGEST}");
    let cases = [
        (
            "a stack label without a digest makes the service floating",
            r#"{"com.docker.stack.image":"nginx:1.27"}"#.to_owned(),
            "nginx:1.27".to_owned(),
            false,
        ),
        (
            "a stack label with a digest stays pinned",
            format!(r#"{{"com.docker.stack.image":"nginx:1.27@{DIGEST}"}}"#),
            spec.clone(),
            true,
        ),
        (
            "a stack label naming another image stays pinned",
            r#"{"com.docker.stack.image":"nginx:1.28"}"#.to_owned(),
            spec.clone(),
            true,
        ),
        (
            "a stack label naming the image in another spelling still declares it",
            r#"{"com.docker.stack.image":"docker.io/library/nginx:1.27"}"#.to_owned(),
            "docker.io/library/nginx:1.27".to_owned(),
            false,
        ),
        (
            "runhold.declared-image outranks the stack label",
            r#"{"com.docker.stack.image":"nginx:1.27","runhold.declared-image":"registry.example/mirror/nginx:1.27"}"#.to_owned(),
            "registry.example/mirror/nginx:1.27".to_owned(),
            false,
        ),
        ("no stack label leaves the spec's pin", "{}".to_owned(), spec.clone(), true),
    ];
    for (name, labels_json, want_resolved, want_pinned) in cases {
        let target = CheckTarget::from_service(&Service {
            service_id: "svc-1".to_owned(),
            image_ref: "nginx:1.27".to_owned(),
            image_digest: Some(DIGEST.to_owned()),
            declared_image_ref: Some(spec.clone()),
            labels: Some(labels_json.clone()),
            ..Service::default()
        });
        let policy = labels::read(
            &labels::decode_json(&labels_json).unwrap_or_default(),
            &Defaults::default(),
        );
        let (resolve_ref, resolved) =
            determine_resolve_ref_for_target(&target, &policy, must_parse(&target.image_ref));
        assert_eq!(resolved, want_resolved, "{name}");
        assert_eq!(image::is_digest_pinned(&resolve_ref), want_pinned, "{name}");
    }
}
