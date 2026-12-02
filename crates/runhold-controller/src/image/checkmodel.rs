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
//! The image-check vocabulary (`imagecheck/checkmodel`): the update states, failure classes,
//! release statuses and decision classes, and the check target with the reference it resolves.
//! The strings are wire values, persisted and rendered as they are.

#[cfg(test)]
mod tests;

use runhold_protocol::image::{self, Ref};
use runhold_protocol::labels::{self, Policy};
use runhold_protocol::platform::Platform;

use crate::db::repo::containers::Container;
use crate::db::repo::services::Service;

/// The reference is a digest-only pin with no mutable tag to resolve
/// (`FailureClassDigestOnlyPinned`): it describes the reference, not a failure to reach the
/// registry.
pub const FAILURE_CLASS_DIGEST_ONLY_PINNED: &str = "digest_only_pinned";
/// The registry refused the credential (401).
pub const FAILURE_CLASS_AUTH: &str = "auth";
/// The credential lacks pull permission (403).
pub const FAILURE_CLASS_FORBIDDEN: &str = "forbidden";
/// No manifest for the node's platform.
pub const FAILURE_CLASS_MANIFEST_MISMATCH: &str = "manifest_mismatch";
/// The repository or tag does not exist (404).
pub const FAILURE_CLASS_NOT_FOUND: &str = "not_found";
/// The registry's rate limit (429).
pub const FAILURE_CLASS_RATE_LIMITED: &str = "rate_limited";
/// The registry's certificate is not trusted.
pub const FAILURE_CLASS_TLS: &str = "tls";
/// The registry could not be reached.
pub const FAILURE_CLASS_TRANSPORT: &str = "transport";
/// An anonymous request was refused and no credential is configured for the host.
pub const FAILURE_CLASS_NO_CREDENTIAL: &str = "no_credential";

/// The repository publishes nothing newer than the running tag.
pub const RELEASE_STATUS_NONE: &str = "none";
/// A newer patch release exists.
pub const RELEASE_STATUS_PATCH_AVAILABLE: &str = "patch-available";
/// A newer minor release exists.
pub const RELEASE_STATUS_MINOR_AVAILABLE: &str = "minor-available";
/// A newer major release exists.
pub const RELEASE_STATUS_MAJOR_AVAILABLE: &str = "major-available";
/// The running tag is not a version this scheme reads; a fact, not a failure.
pub const RELEASE_STATUS_SCHEME_NOT_UNDERSTOOD: &str = "scheme-not-understood";
/// Runhold could not find out; distinct from none, which asserts there is nothing newer.
pub const RELEASE_STATUS_CHECK_FAILED: &str = "check-failed";
/// The reference names a digest and no tag.
pub const RELEASE_STATUS_DIGEST_PINNED: &str = "digest-pinned";
/// Derived per target at projection time and never persisted: one reference can be used by
/// targets whose policies disagree.
pub const RELEASE_STATUS_DISABLED: &str = "disabled";

/// The running digest is the one the tag names now.
pub const STATE_CURRENT: &str = "current";
/// The tag names a newer digest than the one running.
pub const STATE_UPDATE_AVAILABLE: &str = "update-available";
/// A digest-only pin: force refresh has no target.
pub const STATE_PINNED: &str = "pinned";
/// A semver-shaped tag: force refresh resolves the tag.
pub const STATE_SEMVER_PINNED: &str = "semver-pinned";
/// Status shown, updates never triggered.
pub const STATE_MONITOR: &str = "monitor";
/// The registry refused the credential.
pub const STATE_AUTH_FAILED: &str = "auth-failed";
/// The credential lacks pull permission.
pub const STATE_FORBIDDEN: &str = "forbidden";
/// Any other registry failure.
pub const STATE_REGISTRY_ERROR: &str = "registry-error";
/// No manifest for the platform.
pub const STATE_MANIFEST_MISMATCH: &str = "manifest-mismatch";
/// Current on its own tag, with a newer major release: informational only, since adopting a new
/// major changes declared intent, which Runhold never does.
pub const STATE_MAJOR_AVAILABLE: &str = "major-available";
/// No credential is configured for the host that refused an anonymous request.
pub const STATE_NO_CREDENTIAL: &str = "no-credential";
/// The running digest could not be read (an image with no `RepoDigests`), so nothing was
/// compared: neither current nor update-available can be claimed (Q-1, QA-172).
pub const STATE_UNKNOWN: &str = "unknown";
/// Built or loaded locally: the agent inspected the image and it has no repo digest, so it never
/// came from a registry and no registry is asked about it.
pub const STATE_LOCAL_IMAGE: &str = "local-image";

/// The reason a local image gives.
pub const REASON_LOCAL_IMAGE: &str =
    "built or loaded locally and never pulled from a registry, so there is nothing to compare";

/// The reason an unknown running digest gives.
pub const REASON_RUNNING_DIGEST_UNKNOWN: &str =
    "running digest could not be read, so nothing was compared";

/// The reason stored when `runhold.update=disabled` turns checks off (`ReasonUpdateDisabled`).
pub const REASON_UPDATE_DISABLED: &str = "update checks disabled by runhold.update=disabled label";

/// The policy decision for an image check (`DecisionClass`, the §9.6 taxonomy).
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
pub enum DecisionClass {
    /// A same-reference digest refresh was dispatched; set by the action layer only.
    Applied,
    /// Auto-refresh is allowed and has not run yet.
    Allowed,
    /// Policy prevents the update.
    Blocked,
    /// No update action is available.
    Informational,
    /// A registry error prevented a decision.
    Unknown,
    /// Update checks are disabled.
    Skipped,
    /// A digest-only pin: force refresh has no target.
    Unsafe,
}

impl DecisionClass {
    /// The wire text.
    #[must_use]
    pub const fn as_str(self) -> &'static str {
        match self {
            Self::Applied => "applied",
            Self::Allowed => "allowed",
            Self::Blocked => "blocked",
            Self::Informational => "informational",
            Self::Unknown => "unknown",
            Self::Skipped => "skipped",
            Self::Unsafe => "unsafe",
        }
    }
}

/// The decision an update state implies (`DecisionForState`); never [`DecisionClass::Applied`],
/// which only the action layer sets.
#[must_use]
pub fn decision_for_state(state: &str, reason: &str) -> DecisionClass {
    match state {
        STATE_MONITOR if reason == REASON_UPDATE_DISABLED => DecisionClass::Skipped,
        STATE_CURRENT | STATE_MAJOR_AVAILABLE | STATE_MONITOR | STATE_LOCAL_IMAGE => {
            DecisionClass::Informational
        }
        STATE_UPDATE_AVAILABLE => DecisionClass::Allowed,
        STATE_PINNED => DecisionClass::Unsafe,
        STATE_SEMVER_PINNED => DecisionClass::Blocked,
        _ => DecisionClass::Unknown,
    }
}

/// Whether the digest a workload runs is the one the latest check resolved
/// (`RunningIsCurrent`): either the platform manifest or the index above it, each compared bare.
/// An empty running digest is never current.
#[must_use]
pub fn running_is_current(running: &str, remote_digest: &str, index_digest: &str) -> bool {
    let bare = image::digest_of(running);
    if bare.is_empty() {
        return false;
    }
    let remote = image::digest_of(remote_digest);
    if !remote.is_empty() && bare == remote {
        return true;
    }
    let index = image::digest_of(index_digest);
    !index.is_empty() && bare == index
}

/// The state and reason of comparing the running digest with a resolved one, the one rule the
/// live check and the cached read share: unknown when the running digest is empty, since an
/// empty digest matches nothing and reading that as "differs" would claim an update nobody
/// compared; current when it matches either digest; update-available otherwise.
#[must_use]
pub fn compare_running(
    running: &str,
    remote_digest: &str,
    index_digest: &str,
    image_ref: &str,
) -> (&'static str, String) {
    if image::digest_of(running).is_empty() {
        return (STATE_UNKNOWN, REASON_RUNNING_DIGEST_UNKNOWN.to_owned());
    }
    if running_is_current(running, remote_digest, index_digest) {
        return (
            STATE_CURRENT,
            "running digest matches the remote platform or index digest; image is up to date"
                .to_owned(),
        );
    }
    (
        STATE_UPDATE_AVAILABLE,
        format!(
            "{} is a floating tag; remote digest differs from running digest",
            runhold_protocol::go_text::quote(image_ref)
        ),
    )
}

/// The update state of a classified failure, `None` for a class the registry classifier never
/// assigns (`FailureStateOK`): `image_update_history.failure_class` also carries the refresh
/// layer's own outcomes, and a caller deciding whether a registry fails skips those.
#[must_use]
pub fn failure_state_ok(failure_class: &str) -> Option<&'static str> {
    match failure_class {
        FAILURE_CLASS_NO_CREDENTIAL => Some(STATE_NO_CREDENTIAL),
        FAILURE_CLASS_AUTH => Some(STATE_AUTH_FAILED),
        FAILURE_CLASS_FORBIDDEN => Some(STATE_FORBIDDEN),
        FAILURE_CLASS_MANIFEST_MISMATCH => Some(STATE_MANIFEST_MISMATCH),
        FAILURE_CLASS_NOT_FOUND
        | FAILURE_CLASS_RATE_LIMITED
        | FAILURE_CLASS_TLS
        | FAILURE_CLASS_TRANSPORT => Some(STATE_REGISTRY_ERROR),
        _ => None,
    }
}

/// [`failure_state_ok`] for display: anything unmapped reads as a registry error
/// (`FailureState`).
#[must_use]
pub fn failure_state(failure_class: &str) -> &'static str {
    failure_state_ok(failure_class).unwrap_or(STATE_REGISTRY_ERROR)
}

/// The operator-facing explanation of a classified failure (`FailureReason`); `host` is named by
/// the no-credential reason only, so its fix is obvious (images.md §9.10.2).
#[must_use]
pub fn failure_reason(failure_class: &str, host: &str) -> String {
    match failure_class {
        FAILURE_CLASS_NO_CREDENTIAL => {
            format!(
                "no credential configured for {}",
                runhold_protocol::go_text::quote(host)
            )
        }
        FAILURE_CLASS_AUTH => "registry auth failed (401)".to_owned(),
        FAILURE_CLASS_FORBIDDEN => "registry token lacks pull permission (403)".to_owned(),
        FAILURE_CLASS_NOT_FOUND => "repository or tag not found in registry (404)".to_owned(),
        FAILURE_CLASS_RATE_LIMITED => "registry rate limit reached (429)".to_owned(),
        FAILURE_CLASS_TLS => "registry certificate not trusted (TLS error)".to_owned(),
        FAILURE_CLASS_MANIFEST_MISMATCH => "no image found for this node's platform".to_owned(),
        _ => "registry connection failed".to_owned(),
    }
}

/// One platform a target runs on, with the digest it runs there (`TargetPlatform`).
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct TargetPlatform {
    /// The platform.
    pub platform: Platform,
    /// The digest running on it.
    pub running_digest: String,
}

/// Anything whose image can be checked against a registry (`CheckTarget`): a Swarm service, a
/// Compose service or a standalone container.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct CheckTarget {
    /// The target's ID in results, events and logs.
    pub id: String,
    /// Its display name.
    pub name: String,
    /// The reference it declares.
    pub image_ref: String,
    /// The digest it runs, empty when unknown; the fallback when a platform carries none.
    pub running_digest: String,
    /// The spec-level declared-image override, empty when none; `runhold.declared-image`
    /// outranks it.
    pub declared_ref: String,
    /// The label set as stored.
    pub labels: String,
    /// The platform set to check, used as given; empty means the engine infers it from the
    /// target's Swarm tasks.
    pub platforms: Vec<TargetPlatform>,
    /// Whether `platforms` covers everything the target runs, which gates reconciliation.
    pub platforms_complete: bool,
    /// The agent inspected the image and found no repo digest: a local build or load, which no
    /// registry is asked about. False when the digests are unknown.
    pub local_image: bool,
}

impl CheckTarget {
    /// The target of a Swarm service, its platforms left to inference (`TargetFromService`).
    #[must_use]
    pub fn from_service(service: &Service) -> Self {
        Self {
            id: service.service_id.clone(),
            name: service.name.clone(),
            image_ref: service.image_ref.clone(),
            running_digest: service.image_digest.clone().unwrap_or_default(),
            declared_ref: service_declared_ref(service),
            labels: service.labels.clone().unwrap_or_default(),
            ..Self::default()
        }
    }

    /// The target of one container (`TargetFromContainer`): its one collected platform is the
    /// whole truth about it, and its digest is carried bare, the spelling a task and a registry
    /// check use. A container whose platform was not collected supplies none.
    #[must_use]
    pub fn from_container(container: &Container) -> Self {
        let running = image::digest_of(container.image_digest.as_deref().unwrap_or_default());
        let mut target = Self {
            id: container.container_id.clone(),
            name: container.name.clone(),
            image_ref: container.image_ref.clone(),
            running_digest: running.to_owned(),
            labels: container.labels.clone().unwrap_or_default(),
            local_image: has_no_repo_digests(container),
            ..Self::default()
        };
        let os = container.platform_os.as_deref().unwrap_or_default();
        let arch = container.platform_arch.as_deref().unwrap_or_default();
        if !os.is_empty() && !arch.is_empty() {
            target.platforms = vec![TargetPlatform {
                platform: Platform {
                    os: os.to_owned(),
                    arch: arch.to_owned(),
                    variant: String::new(),
                },
                running_digest: running.to_owned(),
            }];
            target.platforms_complete = true;
        }
        target
    }
}

/// Whether the agent reported the container's image with an empty repo digest list (an image
/// never pulled from a registry). NULL is "not known", and so is a value that does not parse.
#[must_use]
pub fn has_no_repo_digests(container: &Container) -> bool {
    container
        .repo_digests_json
        .as_deref()
        .and_then(|stored| serde_json::from_str::<Vec<String>>(stored).ok())
        .is_some_and(|digests| digests.is_empty())
}

/// Whether a workload backed by `containers` runs a local image: it has instances, and every one
/// is local. One pulled instance is enough for the registry to hold the image.
#[must_use]
pub fn all_local<'row>(mut containers: impl Iterator<Item = &'row Container>) -> bool {
    let mut any = false;
    let all = containers.all(|container| {
        any = true;
        has_no_repo_digests(container)
    });
    any && all
}

/// The reference a service declares (`serviceDeclaredRef`): `docker stack deploy` pins the digest
/// into the spec and keeps what the file wrote in `com.docker.stack.image`, which is the
/// declaration when it names no digest and the same image the spec runs; otherwise the spec
/// stands.
fn service_declared_ref(service: &Service) -> String {
    let spec = service.declared_image_ref.clone().unwrap_or_default();
    let stack_image = labels::decode_null_json(service.labels.as_deref())
        .and_then(|labels| labels.get(labels::stack::IMAGE).cloned())
        .unwrap_or_default();
    if stack_image.is_empty() {
        return spec;
    }
    let Ok(stack_ref) = image::parse(&stack_image) else {
        return spec;
    };
    if stack_ref.has_digest {
        return spec;
    }
    let running = if spec.is_empty() {
        service.image_ref.as_str()
    } else {
        spec.as_str()
    };
    match image::parse(running) {
        Ok(spec_ref) if image::base_ref(&spec_ref) == image::base_ref(&stack_ref) => stack_image,
        _ => spec,
    }
}

/// The reference to resolve a service's digest against, with its text (`DetermineResolveRef`):
/// `runhold.declared-image`, then the declared reference, then what it runs.
#[must_use]
pub fn determine_resolve_ref(
    service: &Service,
    policy: &Policy,
    default_ref: Ref,
) -> (Ref, String) {
    determine_resolve_ref_for_target(&CheckTarget::from_service(service), policy, default_ref)
}

/// [`determine_resolve_ref`] for any target (`DetermineResolveRefForTarget`). A label that does
/// not parse is logged and skipped, never a failure.
#[must_use]
pub fn determine_resolve_ref_for_target(
    target: &CheckTarget,
    policy: &Policy,
    default_ref: Ref,
) -> (Ref, String) {
    if !policy.declared_image.is_empty() {
        match image::parse(&policy.declared_image) {
            Ok(label_ref) => return (label_ref, policy.declared_image.clone()),
            Err(err) => tracing::warn!(
                "target" = %target.id,
                declared = %policy.declared_image,
                err = %err,
                "runhold.declared-image label could not be parsed; falling back to ImageRef",
            ),
        }
    }
    if !target.declared_ref.is_empty()
        && let Ok(declared) = image::parse(&target.declared_ref)
    {
        return (declared, target.declared_ref.clone());
    }
    (default_ref, target.image_ref.clone())
}
