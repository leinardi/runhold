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

//! Go's `internal/maintenance/refresh.go` (split): a target's digest-refresh eligibility, read
//! from one check, here; the [`Refresher`] that dispatches and records a refresh, shared by the
//! manual routes and the scheduled job, in `apply`; the one completion every Compose refresh
//! runs in `settle`.
//!
//! Infrastructure-as-code safety: a Swarm refresh sends the agent the checked digest of the reference the service
//! already declares, and the agent re-pins the runtime digest only; the declared reference, its
//! tag and every other spec field stay as they are.

mod apply;
mod settle;

pub(crate) use apply::run_until;
#[cfg(test)]
mod tests;

use std::sync::Arc;

use clock::Clock;
use futures_util::future::BoxFuture;
use runhold_protocol::wire::ActionResultPayload;
use service_kit::tokio_util::sync::CancellationToken;
use sqlx::SqlitePool;

pub use self::apply::{Applied, ApplyError, ApplyResult, DIGEST_REFRESH_ACTION};
use super::model::EligibilityClass;
use crate::db::repo::services::Service;
use crate::dispatcher::{DispatchError, Dispatcher, Options, Origin, StopReason};
use crate::eventbus::Bus;
use crate::image::check::{
    CheckError, CheckResult, Engine, ReleaseSummary, SweepStops, TargetCheck, Unchecked,
};
use crate::image::checkmodel::{
    CheckTarget, FAILURE_CLASS_DIGEST_ONLY_PINNED, STATE_AUTH_FAILED, STATE_FORBIDDEN,
    STATE_MANIFEST_MISMATCH, STATE_MONITOR, STATE_NO_CREDENTIAL, STATE_PINNED,
    STATE_REGISTRY_ERROR, STATE_SEMVER_PINNED, STATE_UNKNOWN, STATE_UPDATE_AVAILABLE,
};
use crate::metrics::Recorder;

/// What evaluates an image (`Checker`, the subset of `imagecheck.Engine` the runner uses).
pub trait Checker: Send + Sync {
    /// A service's check under its policy (`Check`).
    fn check<'call>(&'call self, service: &'call Service) -> BoxFuture<'call, TargetCheck>;
    /// A service's check with the policy gates bypassed (`CheckForce`).
    fn check_force<'call>(&'call self, service: &'call Service) -> BoxFuture<'call, TargetCheck>;
    /// Targets of any kind as one sweep, one answer per target in order (`CheckTargets`), ended
    /// by `stops`: a target with no answer says why.
    fn check_targets<'call>(
        &'call self,
        targets: &'call [CheckTarget],
        stops: SweepStops<'call>,
    ) -> BoxFuture<'call, Vec<Result<TargetCheck, Unchecked>>>;
    /// Re-resolves a target after a refresh, keeping the last good check for any platform the
    /// registry fails for (`RecheckImage`).
    fn recheck_image<'call>(
        &'call self,
        target: &'call CheckTarget,
    ) -> BoxFuture<'call, TargetCheck>;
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
        stops: SweepStops<'call>,
    ) -> BoxFuture<'call, Vec<Result<TargetCheck, Unchecked>>> {
        Box::pin(Engine::check_targets_until(self, targets, stops))
    }

    fn recheck_image<'call>(
        &'call self,
        target: &'call CheckTarget,
    ) -> BoxFuture<'call, TargetCheck> {
        Box::pin(Engine::recheck_image(self, target))
    }
}

/// What a refresh or a prune dispatches through (`Dispatcher`, the subset of the dispatcher the
/// maintenance engines use), so a test can answer for the agent.
pub trait Dispatch: Send + Sync {
    /// Dispatches and waits for the settled answer (`Run`).
    fn run<'call>(
        &'call self,
        origin: Origin<'call>,
        options: Options,
    ) -> BoxFuture<'call, Result<ActionResultPayload, DispatchError>>;

    /// [`Dispatch::run`], given up once `cancel` fires (Go's dispatch on a cancelled context):
    /// [`DispatchError::NotSent`] when nothing was sent, [`DispatchError::Canceled`] once the
    /// request has left, whose operation goes on settling. A stand-in without a send of its own
    /// to watch stops waiting as soon as `cancel` fires.
    fn run_until<'call>(
        &'call self,
        origin: Origin<'call>,
        options: Options,
        cancel: &'call CancellationToken,
    ) -> BoxFuture<'call, Result<ActionResultPayload, DispatchError>> {
        Box::pin(async move {
            if cancel.is_cancelled() {
                return Err(DispatchError::NotSent);
            }
            tokio::select! {
                biased;
                () = cancel.cancelled() => Err(DispatchError::Canceled(StopReason::Canceled)),
                answer = self.run(origin, options) => answer,
            }
        })
    }
}

impl Dispatch for Dispatcher {
    fn run<'call>(
        &'call self,
        origin: Origin<'call>,
        options: Options,
    ) -> BoxFuture<'call, Result<ActionResultPayload, DispatchError>> {
        Box::pin(Dispatcher::run(self, origin, options))
    }

    fn run_until<'call>(
        &'call self,
        origin: Origin<'call>,
        options: Options,
        cancel: &'call CancellationToken,
    ) -> BoxFuture<'call, Result<ActionResultPayload, DispatchError>> {
        Box::pin(async move {
            // Cancelled before the dispatch: nothing is sent.
            if cancel.is_cancelled() {
                return Err(DispatchError::NotSent);
            }
            // The lease is taken whatever `cancel` does meanwhile, so the operation, not a race
            // with the cancellation, says whether its request left.
            self.begin(origin, options).await?.wait_until(cancel).await
        })
    }
}

/// Evaluates and applies same-reference digest refreshes (`Refresher`), shared by the manual
/// routes and the scheduled job so both behave alike. Cheap to clone.
#[derive(Clone)]
pub struct Refresher {
    inner: Arc<Inner>,
}

struct Inner {
    db: SqlitePool,
    checker: Arc<dyn Checker>,
    dispatch: Arc<dyn Dispatch>,
    bus: Option<Bus>,
    metrics: Arc<dyn Recorder>,
    clock: Arc<dyn Clock>,
}

impl std::fmt::Debug for Refresher {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        formatter.debug_struct("Refresher").finish_non_exhaustive()
    }
}

/// What a [`Refresher`] is built from (`NewRefresher`).
pub struct RefresherParts {
    /// The database the history rows go to.
    pub db: SqlitePool,
    /// What evaluates an image.
    pub checker: Arc<dyn Checker>,
    /// What sends a refresh to its agent.
    pub dispatch: Arc<dyn Dispatch>,
    /// The bus each outcome is announced on.
    pub bus: Option<Bus>,
    /// The refresh counters.
    pub metrics: Arc<dyn Recorder>,
    /// The clock the history rows are stamped with.
    pub clock: Arc<dyn Clock>,
}

impl Refresher {
    /// A refresher over `parts`.
    #[must_use]
    pub fn new(parts: RefresherParts) -> Self {
        Self {
            inner: Arc::new(Inner {
                db: parts.db,
                checker: parts.checker,
                dispatch: parts.dispatch,
                bus: parts.bus,
                metrics: parts.metrics,
                clock: parts.clock,
            }),
        }
    }

    /// What evaluates an image.
    #[must_use]
    pub fn checker(&self) -> &dyn Checker {
        self.inner.checker.as_ref()
    }

    /// What dispatches, for the Compose half of a run, which builds its own options.
    pub(crate) fn dispatch(&self) -> &dyn Dispatch {
        self.inner.dispatch.as_ref()
    }

    /// A service's eligibility ([`evaluate`] through this refresher's checker).
    ///
    /// # Errors
    ///
    /// [`EvaluateError`] when the check itself failed.
    pub async fn evaluate(
        &self,
        service: &Service,
        override_policy: bool,
    ) -> Result<Evaluation, EvaluateError> {
        evaluate(self.checker(), service, override_policy).await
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
/// without override (`Refresher.EvaluateImages`): one answer per target, in order, or why the
/// shutdown left it unchecked.
pub async fn evaluate_images(
    checker: &dyn Checker,
    targets: &[CheckTarget],
    stops: SweepStops<'_>,
) -> Vec<Result<Result<Evaluation, EvaluateError>, Unchecked>> {
    let checks = checker.check_targets(targets, stops).await;
    checks
        .into_iter()
        .zip(targets)
        .map(|(answer, target)| {
            let answer = answer?;
            if let Some(source) = answer.error {
                return Ok(Err(EvaluateError {
                    image_ref: target.image_ref.clone(),
                    source,
                }));
            }
            let class = classify_check(&answer.result, false);
            Ok(Ok(Evaluation {
                check: answer.result,
                class,
            }))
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
        // Read before the gates an override lifts: the override is a policy decision, and an
        // unknown digest is not policy.
        STATE_UNKNOWN => EligibilityClass::RunningDigestUnknown,
        STATE_SEMVER_PINNED | STATE_MONITOR if override_policy => EligibilityClass::Eligible,
        STATE_PINNED | STATE_SEMVER_PINNED => EligibilityClass::Pinned,
        STATE_MONITOR => EligibilityClass::PolicyBlocked,
        STATE_AUTH_FAILED
        | STATE_FORBIDDEN
        | STATE_REGISTRY_ERROR
        | STATE_MANIFEST_MISMATCH
        | STATE_NO_CREDENTIAL => EligibilityClass::RegistryFailure,
        // Current, a local image (no registry holds a copy, so no override reaches it), or a state
        // this build has no name for.
        _ => EligibilityClass::NotEligible,
    }
}
