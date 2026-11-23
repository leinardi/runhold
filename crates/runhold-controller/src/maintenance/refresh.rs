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

//! Go's `internal/maintenance/refresh.go`, its evaluation half: a target's digest-refresh
//! eligibility, read from one check. `Apply`, `RecordDispatch` and `RecordSkip`, which dispatch
//! and record a refresh, are M5 phase 10's.

#[cfg(test)]
mod tests;

use futures_util::future::BoxFuture;

use super::model::EligibilityClass;
use crate::db::repo::services::Service;
use crate::image::check::{CheckError, CheckResult, Engine, ReleaseSummary, TargetCheck};
use crate::image::checkmodel::{
    CheckTarget, FAILURE_CLASS_DIGEST_ONLY_PINNED, STATE_AUTH_FAILED, STATE_FORBIDDEN,
    STATE_MANIFEST_MISMATCH, STATE_MONITOR, STATE_NO_CREDENTIAL, STATE_PINNED,
    STATE_REGISTRY_ERROR, STATE_SEMVER_PINNED, STATE_UPDATE_AVAILABLE,
};

/// What evaluates an image (`Checker`, the subset of `imagecheck.Engine` the runner uses).
pub trait Checker: Send + Sync {
    /// A service's check under its policy (`Check`).
    fn check<'call>(&'call self, service: &'call Service) -> BoxFuture<'call, TargetCheck>;
    /// A service's check with the policy gates bypassed (`CheckForce`).
    fn check_force<'call>(&'call self, service: &'call Service) -> BoxFuture<'call, TargetCheck>;
    /// Targets of any kind as one sweep, one answer per target in order (`CheckTargets`).
    fn check_targets<'call>(
        &'call self,
        targets: &'call [CheckTarget],
    ) -> BoxFuture<'call, Vec<TargetCheck>>;
}

impl Checker for Engine {
    fn check<'call>(&'call self, service: &'call Service) -> BoxFuture<'call, TargetCheck> {
        Box::pin(Engine::check(self, service))
    }

    fn check_force<'call>(&'call self, service: &'call Service) -> BoxFuture<'call, TargetCheck> {
        Box::pin(Engine::check_force(self, service))
    }

    fn check_targets<'call>(
        &'call self,
        targets: &'call [CheckTarget],
    ) -> BoxFuture<'call, Vec<TargetCheck>> {
        Box::pin(Engine::check_targets(self, targets))
    }
}

/// The release pass a scan run performs (`ReleaseChecker`). Its own trait, apart from
/// [`Checker`]: a refresh evaluates through `Checker` right before it mutates, and a tag list that
/// hangs or fails must never be able to delay or alter that answer.
pub trait ReleaseChecker: Send + Sync {
    /// Every tracked reference's release state (`CheckReleases`).
    fn check_releases(&self) -> BoxFuture<'_, Result<ReleaseSummary, CheckError>>;
}

impl ReleaseChecker for Engine {
    fn check_releases(&self) -> BoxFuture<'_, Result<ReleaseSummary, CheckError>> {
        Box::pin(Engine::check_releases(self))
    }
}

/// A target's classified eligibility (`Evaluation`).
#[derive(Debug, Clone)]
pub struct Evaluation {
    /// The check it was read from.
    pub check: CheckResult,
    /// What it allows.
    pub class: EligibilityClass,
}

/// Why a target could not be evaluated: its check failed (`check image %q: %w`).
#[derive(Debug, Clone, thiserror::Error)]
#[error("check image {}: {source}", runhold_protocol::go_text::quote(.image_ref))]
pub struct EvaluateError {
    /// The reference checked.
    pub image_ref: String,
    /// The check's own failure.
    pub source: CheckError,
}

/// A service's eligibility (`Refresher.Evaluate`). With `override_policy`, the semver-pinned
/// and monitor gates are bypassed through [`Checker::check_force`], as the manual endpoint's
/// override header asks; the scheduler never passes it.
///
/// # Errors
///
/// [`EvaluateError`] when the check itself failed.
pub async fn evaluate(
    checker: &dyn Checker,
    service: &Service,
    override_policy: bool,
) -> Result<Evaluation, EvaluateError> {
    let answer = if override_policy {
        checker.check_force(service).await
    } else {
        checker.check(service).await
    };
    if let Some(source) = answer.error {
        return Err(EvaluateError {
            image_ref: service.image_ref.clone(),
            source,
        });
    }
    let class = classify_check(&answer.result, override_policy);
    Ok(Evaluation {
        check: answer.result,
        class,
    })
}

/// Targets that are not Swarm services, checked as one sweep and classified as a service is,
/// without override (`Refresher.EvaluateImages`): one answer per target, in order.
pub async fn evaluate_images(
    checker: &dyn Checker,
    targets: &[CheckTarget],
) -> Vec<Result<Evaluation, EvaluateError>> {
    let checks = checker.check_targets(targets).await;
    checks
        .into_iter()
        .zip(targets)
        .map(|(answer, target)| {
            if let Some(source) = answer.error {
                return Err(EvaluateError {
                    image_ref: target.image_ref.clone(),
                    source,
                });
            }
            let class = classify_check(&answer.result, false);
            Ok(Evaluation {
                check: answer.result,
                class,
            })
        })
        .collect()
}

/// The eligibility one check gives a target, whatever its kind (`classifyCheck`).
#[must_use]
pub fn classify_check(check: &CheckResult, override_policy: bool) -> EligibilityClass {
    // Set by a forced check when the reference has no mutable tag: read before the state, whose
    // pinned would otherwise read as merely pinned.
    if check.failure_class == FAILURE_CLASS_DIGEST_ONLY_PINNED {
        return EligibilityClass::DigestOnlyPinned;
    }
    let class = classify_update_state(&check.update_state, override_policy);
    if class == EligibilityClass::Eligible && check.remote_digest.is_empty() {
        return EligibilityClass::NoRemoteDigest;
    }
    class
}

/// The eligibility an update state gives (`classifyUpdateState`).
#[must_use]
pub fn classify_update_state(state: &str, override_policy: bool) -> EligibilityClass {
    match state {
        STATE_UPDATE_AVAILABLE => EligibilityClass::Eligible,
        STATE_SEMVER_PINNED | STATE_MONITOR if override_policy => EligibilityClass::Eligible,
        STATE_PINNED | STATE_SEMVER_PINNED => EligibilityClass::Pinned,
        STATE_MONITOR => EligibilityClass::PolicyBlocked,
        STATE_AUTH_FAILED
        | STATE_FORBIDDEN
        | STATE_REGISTRY_ERROR
        | STATE_MANIFEST_MISMATCH
        | STATE_NO_CREDENTIAL => EligibilityClass::RegistryFailure,
        _ => EligibilityClass::NotEligible,
    }
}
