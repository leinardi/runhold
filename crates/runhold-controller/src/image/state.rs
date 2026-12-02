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
//! The update state a surface derives from a cached check (`imagestate`), the same way the engine
//! derives it as it checks, for a Swarm service and a container alike.

#[cfg(test)]
mod tests;

use runhold_protocol::image::{self, Ref};
use runhold_protocol::labels::{
    self, Defaults, Policy, PolicySource, ReleaseCheckPolicy, UpdatePolicy,
};

use super::checkmodel::{
    self, CheckTarget, REASON_LOCAL_IMAGE, REASON_UPDATE_DISABLED, RELEASE_STATUS_MAJOR_AVAILABLE,
    STATE_CURRENT, STATE_LOCAL_IMAGE, STATE_MAJOR_AVAILABLE, STATE_MONITOR, STATE_PINNED,
    STATE_SEMVER_PINNED, STATE_UNKNOWN,
};
use crate::db::repo::image_checks::ImageCheck;
use crate::db::repo::image_release_checks::ImageReleaseCheck;
use crate::db::repo::services::Service;

/// A derived update state (`Derive`'s three results). Every field is empty when nothing can be
/// determined yet.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct Derived {
    /// One of the `STATE_*` values, or empty.
    pub state: &'static str,
    /// Where the update policy came from.
    pub policy_source: String,
    /// The operator-facing reason.
    pub reason: String,
}

/// The check row that drives display when a reference has several platform rows
/// (`WorstCheck`): any failure outranks a success, the latest attempt among failures, the latest
/// success among successes.
#[must_use]
pub fn worst_check(checks: &[ImageCheck]) -> Option<&ImageCheck> {
    let mut worst_failure: Option<&ImageCheck> = None;
    let mut best_success: Option<&ImageCheck> = None;
    for check in checks {
        if check
            .failure_class
            .as_deref()
            .is_some_and(|class| !class.is_empty())
        {
            if worst_failure.is_none_or(|worst| check.last_check_at > worst.last_check_at) {
                worst_failure = Some(check);
            }
            continue;
        }
        if let Some(success_at) = check.last_success_at
            && best_success.is_none_or(|best| Some(success_at) > best.last_success_at)
        {
            best_success = Some(check);
        }
    }
    worst_failure.or(best_success)
}

/// The label policy a target's stored labels declare.
fn policy_of(target: &CheckTarget, defaults: &Defaults) -> Policy {
    labels::read(
        &labels::decode_json(&target.labels).unwrap_or_default(),
        defaults,
    )
}

/// The reference the engine resolved and keyed the service's check rows under
/// (`ResolvedImageRef`).
#[must_use]
pub fn resolved_image_ref(service: &Service, defaults: &Defaults) -> String {
    resolved_ref_for_target(&CheckTarget::from_service(service), defaults)
}

/// [`resolved_image_ref`] for any target (`ResolvedRefForTarget`).
#[must_use]
pub fn resolved_ref_for_target(target: &CheckTarget, defaults: &Defaults) -> String {
    let parsed = image::parse(&target.image_ref).unwrap_or_default();
    checkmodel::determine_resolve_ref_for_target(target, &policy_of(target, defaults), parsed).1
}

/// A service's update state from its latest check and release row (`Derive`).
#[must_use]
pub fn derive(
    service: &Service,
    check: Option<&ImageCheck>,
    release: Option<&ImageReleaseCheck>,
    defaults: &Defaults,
) -> Derived {
    derive_for_target(
        &CheckTarget::from_service(service),
        check,
        release,
        defaults,
    )
}

/// [`derive()`] for any target (`DeriveForTarget`). The release row can only raise a settled
/// state to major-available ([`major_available_overlay`]); it never hides a failure, a pin or an
/// available digest update.
#[must_use]
pub fn derive_for_target(
    target: &CheckTarget,
    check: Option<&ImageCheck>,
    release: Option<&ImageReleaseCheck>,
    defaults: &Defaults,
) -> Derived {
    let derived = derive_update_state(target, check, defaults);
    let policy = policy_of(target, defaults);
    match major_available_overlay(derived.state, release, &policy) {
        Some(reason) => Derived {
            state: STATE_MAJOR_AVAILABLE,
            reason,
            ..derived
        },
        None => derived,
    }
}

/// The D1 rule (`MajorAvailableOverlay`): a target settled on its own reference whose repository
/// publishes a newer major reads major-available, unless its own policy turned release detection
/// or updates off. `Some` is the overlay's reason; the Images tab applies the same rule.
#[must_use]
pub fn major_available_overlay(
    state: &str,
    release: Option<&ImageReleaseCheck>,
    policy: &Policy,
) -> Option<String> {
    let release = release.filter(|release| release.status == RELEASE_STATUS_MAJOR_AVAILABLE)?;
    if policy.release_check == ReleaseCheckPolicy::Off || policy.update == UpdatePolicy::Disabled {
        return None;
    }
    if !matches!(
        state,
        STATE_CURRENT | STATE_MONITOR | STATE_SEMVER_PINNED | STATE_PINNED
    ) {
        return None;
    }
    Some(format!(
        "running {}; newer major {} exists \u{2014} informational; adopt via IaC",
        release.running_tag,
        release.latest_major.as_deref().unwrap_or_default(),
    ))
}

/// The digest-side derivation (`deriveUpdateState`), in the label precedence: a local image, a
/// digest pin, then
/// `runhold.update=disabled`, then a semver pin, then a recorded failure, then monitor-only, then
/// the digest comparison. Pins classify the effective resolved reference, not the base one.
fn derive_update_state(
    target: &CheckTarget,
    check: Option<&ImageCheck>,
    defaults: &Defaults,
) -> Derived {
    let parsed = image::parse(&target.image_ref);
    let policy = policy_of(target, defaults);
    let source = policy.update_source.as_str().to_owned();
    let derived = |state, policy_source, reason: &str| Derived {
        state,
        policy_source,
        reason: reason.to_owned(),
    };
    if target.local_image {
        return derived(STATE_LOCAL_IMAGE, source, REASON_LOCAL_IMAGE);
    }
    let resolve_ref = parsed.as_ref().ok().map(|parsed| {
        checkmodel::determine_resolve_ref_for_target(target, &policy, parsed.clone()).0
    });
    if resolve_ref.as_ref().is_some_and(image::is_digest_pinned) {
        return derived(
            STATE_PINNED,
            pin_policy_source(&policy, source),
            "image is digest-pinned with an immutable reference",
        );
    }
    if policy.update == UpdatePolicy::Disabled {
        return derived(STATE_MONITOR, source, REASON_UPDATE_DISABLED);
    }
    if let Some(resolve_ref) = resolve_ref
        .as_ref()
        .filter(|reference| image::is_semver_pinned(reference))
    {
        let reason = format!(
            "{} is a semver-pinned tag; same-reference digest refresh not applicable",
            runhold_protocol::go_text::quote(&resolve_ref.tag),
        );
        return derived(
            STATE_SEMVER_PINNED,
            pin_policy_source(&policy, source),
            &reason,
        );
    }
    if let Some(class) = check
        .and_then(|check| check.failure_class.as_deref())
        .filter(|class| !class.is_empty())
    {
        let parsed = parsed.unwrap_or_default();
        return check_failure_state(target, &policy, parsed, class, source);
    }
    let compared = check.map(|check| check_digest_state(target, check));
    // As the live check reads it: an unknown running digest outranks monitor-only.
    if let Some((STATE_UNKNOWN, reason)) = &compared {
        return derived(STATE_UNKNOWN, source, reason);
    }
    if policy.update == UpdatePolicy::MonitorOnly {
        return derived(
            STATE_MONITOR,
            source,
            "monitor-only policy; showing status without updating",
        );
    }
    let Some((state, reason)) = compared else {
        return derived("", source, "");
    };
    Derived {
        state,
        policy_source: source,
        reason,
    }
}

/// A pin reads as inferred unless an explicit `runhold.update` label set the policy
/// (`pinPolicySource`).
fn pin_policy_source(policy: &Policy, source: String) -> String {
    if policy.update_source == PolicySource::Label {
        source
    } else {
        PolicySource::Inferred.as_str().to_owned()
    }
}

/// A resolved check against the running digest, by either of its digests
/// (`checkDigestState`, through [`checkmodel::compare_running`]); empty when the check never
/// resolved one.
fn check_digest_state(target: &CheckTarget, check: &ImageCheck) -> (&'static str, String) {
    let remote = check.remote_digest.as_deref().unwrap_or_default();
    if remote.is_empty() {
        return ("", String::new());
    }
    checkmodel::compare_running(
        &target.running_digest,
        remote,
        check.index_digest.as_deref().unwrap_or_default(),
        &target.image_ref,
    )
}

/// A recorded failure's state and reason, the host resolved the way the engine resolved it
/// (`checkFailureState`), so a no-credential reason names the registry actually checked.
fn check_failure_state(
    target: &CheckTarget,
    policy: &Policy,
    parsed: Ref,
    failure_class: &str,
    policy_source: String,
) -> Derived {
    let (resolve_ref, _) = checkmodel::determine_resolve_ref_for_target(target, policy, parsed);
    Derived {
        state: checkmodel::failure_state(failure_class),
        policy_source,
        reason: checkmodel::failure_reason(failure_class, &resolve_ref.registry),
    }
}
