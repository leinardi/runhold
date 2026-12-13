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

//! The digest checks (`engine.go`): the sweep, the targeted forms, the forced form and the one
//! target check every form runs.

use std::collections::HashMap;

use futures_util::StreamExt as _;
use futures_util::stream;
use runhold_protocol::image::{self, Ref};
use runhold_protocol::labels::{PolicySource, UpdatePolicy};
use service_kit::tokio_util::sync::CancellationToken;

use super::platform::{PlatformPass, platform_strings};
use super::target::{container_targets, question_key};
use super::{
    CHECK_CONCURRENCY, CheckError, CheckResult, Engine, Summary, SweepStops, TargetCheck,
    Unchecked, default_platform, policy_of,
};
use crate::db::repo::services::{self, Service};
use crate::image::checkmodel::{self, CheckTarget, DecisionClass};

/// What one check established about its resolved reference (`checkOutcome`): the platforms whose
/// rows it wrote, and whether that set may judge other rows obsolete.
#[derive(Debug, Clone, Default)]
pub(super) struct CheckOutcome {
    pub(super) resolved_ref: String,
    pub(super) platforms: Vec<String>,
    pub(super) authoritative: bool,
}

/// How one check persists what it learns (`checkOptions`).
#[derive(Debug, Clone, Copy, Default)]
pub(super) struct CheckOptions {
    /// Reconcile the resolved reference's obsolete rows right after the check.
    pub(super) reconcile_inline: bool,
    /// Persist nothing for a platform the registry failed for ([`Engine::recheck_image`]).
    pub(super) keep_last_good: bool,
}

/// The reason of a semver-pinned target.
/// A local image's answer. Nothing is persisted: the `image_checks` row under its reference
/// belongs to the registry, and a pulled image of the same name may own it.
fn local_image_result(mut result: CheckResult) -> CheckResult {
    checkmodel::STATE_LOCAL_IMAGE.clone_into(&mut result.update_state);
    checkmodel::REASON_LOCAL_IMAGE.clone_into(&mut result.reason);
    result.decision = Some(checkmodel::decision_for_state(
        &result.update_state,
        &result.reason,
    ));
    result
}

fn semver_reason(tag: &str) -> String {
    format!(
        "{} is a semver-pinned tag; same-reference digest refresh not applicable",
        runhold_protocol::go_text::quote(tag)
    )
}

/// The reason of a digest-pinned target.
const DIGEST_PINNED_REASON: &str = "image is digest-pinned with an immutable reference";

impl Engine {
    /// Every target the inventory tracks: each service, then each checkable container.
    pub(super) async fn tracked_targets(&self) -> Result<Vec<CheckTarget>, CheckError> {
        let svcs = services::list_services(&self.db)
            .await
            .map_err(|error| CheckError::ListServices(error.to_string()))?;
        let mut targets: Vec<CheckTarget> = svcs.iter().map(CheckTarget::from_service).collect();
        targets.extend(container_targets(&self.db, &self.defaults).await);
        Ok(targets)
    }

    /// Checks every tracked service and container concurrently and sums the answers
    /// (`CheckAll`); a registry failure is a result, never the sweep's error. Platform rows are
    /// reconciled once per resolved reference after every check has finished.
    ///
    /// # Errors
    ///
    /// The services could not be listed.
    pub async fn check_all(&self) -> Result<Summary, CheckError> {
        let targets = self.tracked_targets().await?;
        let (results, _) = self.sweep(&targets, true).await;
        let mut summary = Summary {
            checked: results.len(),
            ..Summary::default()
        };
        for result in &results {
            match result.update_state.as_str() {
                checkmodel::STATE_CURRENT => summary.current += 1,
                checkmodel::STATE_UPDATE_AVAILABLE => summary.update_available += 1,
                checkmodel::STATE_AUTH_FAILED => summary.auth_failed += 1,
                checkmodel::STATE_PINNED | checkmodel::STATE_SEMVER_PINNED => summary.pinned += 1,
                checkmodel::STATE_MONITOR => summary.monitor += 1,
                _ => {}
            }
        }
        summary.results = results;
        Ok(summary)
    }

    /// Checks `targets` as one sweep and answers one result per target, in order
    /// (`CheckTargets`): targets asking the same question are checked once, and nothing is
    /// reconciled.
    pub async fn check_targets(&self, targets: &[CheckTarget]) -> Vec<TargetCheck> {
        // Never stopped, so every target is checked.
        let never = CancellationToken::new();
        self.check_targets_until(
            targets,
            SweepStops {
                admission: &never,
                cutoff: &never,
            },
        )
        .await
        .into_iter()
        .flatten()
        .collect()
    }

    /// [`Engine::check_targets`], ended by `stops`: no check starts once the admission is
    /// cancelled, and one still waiting at the cutoff ends; each answers why it has no result,
    /// and every check that finished keeps its answer.
    pub async fn check_targets_until(
        &self,
        targets: &[CheckTarget],
        stops: SweepStops<'_>,
    ) -> Vec<Result<TargetCheck, Unchecked>> {
        let mut unique: Vec<CheckTarget> = Vec::new();
        let mut by_key: HashMap<String, usize> = HashMap::with_capacity(targets.len());
        let mut index = Vec::with_capacity(targets.len());
        for target in targets {
            let key = question_key(target, &self.defaults);
            let first = *by_key.entry(key).or_insert_with(|| {
                unique.push(target.clone());
                unique.len() - 1
            });
            index.push(first);
        }
        let done = self.sweep_until(&unique, Some(stops)).await;
        targets
            .iter()
            .zip(index)
            .map(|(target, first)| {
                let (result, _, error) = done[first].as_ref().map_err(|why| *why)?;
                let mut result = result.clone();
                result.service_id.clone_from(&target.id);
                result.service_name.clone_from(&target.name);
                Ok(TargetCheck {
                    result,
                    error: error.clone(),
                })
            })
            .collect()
    }

    /// Checks everything tracked whose reference has `image_ref`'s base reference, each under its
    /// own reference (`CheckByRef`); a check that fails outright is logged and still answers.
    ///
    /// # Errors
    ///
    /// The services could not be listed.
    pub async fn check_by_ref(&self, image_ref: &str) -> Result<Vec<CheckResult>, CheckError> {
        let targets = self.tracked_targets().await?;
        let row = image::base_ref_of(image_ref);
        let mut results = Vec::new();
        for target in &targets {
            if image::base_ref_of(&target.image_ref) != row {
                continue;
            }
            let TargetCheck { result, error } = self.check_image(target).await;
            if let Some(error) = error {
                tracing::warn!("target" = %target.id, err = %error, "image check by ref failed");
            }
            results.push(result);
        }
        Ok(results)
    }

    /// Checks one service (`Check`).
    ///
    /// A reference that does not parse is the answer's error, beside the partial result.
    pub async fn check(&self, service: &Service) -> TargetCheck {
        self.check_image(&CheckTarget::from_service(service)).await
    }

    /// Checks one target of any kind, reconciling its resolved reference inline (`CheckImage`).
    ///
    /// A reference that does not parse is the answer's error, beside the partial result.
    pub async fn check_image(&self, target: &CheckTarget) -> TargetCheck {
        let (result, _, error) = self
            .check_target(
                target,
                CheckOptions {
                    reconcile_inline: true,
                    ..CheckOptions::default()
                },
            )
            .await;
        TargetCheck { result, error }
    }

    /// Re-resolves a target after a refresh changed what it runs (`RecheckImage`): a platform
    /// the registry fails for persists nothing, so its last good row stands, and nothing is
    /// reconciled.
    ///
    /// A reference that does not parse is the answer's error, beside the partial result.
    pub async fn recheck_image(&self, target: &CheckTarget) -> TargetCheck {
        let (result, _, error) = self
            .check_target(
                target,
                CheckOptions {
                    keep_last_good: true,
                    ..CheckOptions::default()
                },
            )
            .await;
        TargetCheck { result, error }
    }

    /// Checks one service past the digest-pinned, semver-pinned and disabled gates
    /// (`CheckForce`).
    ///
    /// A reference that does not parse is the answer's error, beside the partial result.
    pub async fn check_force(&self, service: &Service) -> TargetCheck {
        self.check_image_force(&CheckTarget::from_service(service))
            .await
    }

    /// [`Engine::check_force`] for any target (`CheckImageForce`): the registry is asked even
    /// when a gate would stop the scheduled check, and the gate's state is restored on a
    /// successful aggregate so the caller knows which gate it passed.
    ///
    /// A reference that does not parse is the answer's error, beside the partial result.
    pub async fn check_image_force(&self, target: &CheckTarget) -> TargetCheck {
        self.metrics.record_image_scan();
        let mut result = self.base_result(target);
        let reference = match image::parse(&target.image_ref) {
            Ok(reference) => reference,
            Err(source) => {
                let error = CheckError::Parse {
                    image_ref: target.image_ref.clone(),
                    source,
                };
                return TargetCheck {
                    result,
                    error: Some(error),
                };
            }
        };
        let policy = policy_of(&target.labels, &self.defaults);
        result.policy_source = policy.update_source.as_str().to_owned();
        let (resolve_ref, resolved) =
            checkmodel::determine_resolve_ref_for_target(target, &policy, reference);
        result.resolved_ref = resolved;
        let not_label = policy.update_source != PolicySource::Label;
        let inferred = PolicySource::Inferred.as_str();
        // Forcing changes nothing for a local image: there is no registry copy to resolve.
        if target.local_image {
            return TargetCheck {
                result: local_image_result(result),
                error: None,
            };
        }
        let gate_state = if image::is_digest_pinned(&resolve_ref) && !resolve_ref.has_tag {
            if not_label {
                inferred.clone_into(&mut result.policy_source);
            }
            checkmodel::STATE_PINNED.clone_into(&mut result.update_state);
            checkmodel::FAILURE_CLASS_DIGEST_ONLY_PINNED.clone_into(&mut result.failure_class);
            "image is digest-pinned with no mutable tag; force refresh has no target"
                .clone_into(&mut result.reason);
            result.decision = Some(DecisionClass::Unsafe);
            let _persisted = self.persist_check(&result, &default_platform()).await;
            return TargetCheck {
                result,
                error: None,
            };
        } else if image::is_digest_pinned(&resolve_ref) {
            if not_label {
                inferred.clone_into(&mut result.policy_source);
            }
            DIGEST_PINNED_REASON.clone_into(&mut result.reason);
            Some(checkmodel::STATE_PINNED)
        } else if policy.update == UpdatePolicy::Disabled {
            checkmodel::REASON_UPDATE_DISABLED.clone_into(&mut result.reason);
            Some(checkmodel::STATE_MONITOR)
        } else if image::is_semver_pinned(&resolve_ref) {
            if not_label {
                inferred.clone_into(&mut result.policy_source);
            }
            result.reason = semver_reason(&resolve_ref.tag);
            Some(checkmodel::STATE_SEMVER_PINNED)
        } else {
            None
        };
        let (infos, platforms_authoritative) = self.platforms_for(target).await;
        let (mut aggregate, all_persisted) = self
            .resolve_platforms(&PlatformPass {
                target,
                policy: &policy,
                resolve_ref: &resolve_ref,
                infos: &infos,
                base: &result,
                keep_last_good: false,
            })
            .await;
        if platforms_authoritative && all_persisted {
            self.reconcile_platforms(
                &target.id,
                &aggregate.resolved_ref,
                &infos,
                result.checked_at.as_second(),
            )
            .await;
        }
        // An unknown running digest keeps its state: restoring the gate's would let the override
        // that lifts the gate refresh an image nobody compared.
        if let Some(gate) = gate_state
            && aggregate.failure_class.is_empty()
            && aggregate.update_state != checkmodel::STATE_UNKNOWN
        {
            gate.clone_into(&mut aggregate.update_state);
        }
        aggregate.decision = Some(checkmodel::decision_for_state(
            &aggregate.update_state,
            &aggregate.reason,
        ));
        TargetCheck {
            result: aggregate,
            error: None,
        }
    }

    /// Checks `targets` concurrently and answers each one's result and its own error
    /// (`sweep`); a `whole` sweep then reconciles platform rows once per resolved reference.
    pub(super) async fn sweep(
        &self,
        targets: &[CheckTarget],
        whole: bool,
    ) -> (Vec<CheckResult>, Vec<Option<CheckError>>) {
        // Captured before any check runs: only rows last written before the sweep began may go.
        let sweep_start = self.now().as_second();
        // Never stopped, so every target is checked.
        let done = self.sweep_until(targets, None).await;
        let mut results = Vec::with_capacity(done.len());
        let mut errors = Vec::with_capacity(done.len());
        let mut outcomes = Vec::with_capacity(done.len());
        for (result, outcome, error) in done.into_iter().flatten() {
            results.push(result);
            outcomes.push(outcome);
            errors.push(error);
        }
        if whole {
            for (resolved_ref, group) in super::platform::platform_groups_from_outcomes(&outcomes) {
                self.reconcile_platform_group(&resolved_ref, &group, sweep_start)
                    .await;
            }
        }
        (results, errors)
    }

    /// Checks `targets` concurrently, in order, ended by `stops`: the admission is read as each
    /// target leaves the queue, so a shutdown reaches the targets still waiting for a slot, and a
    /// check still waiting at the cutoff is dropped there, so the run can store its report.
    async fn sweep_until(
        &self,
        targets: &[CheckTarget],
        stops: Option<SweepStops<'_>>,
    ) -> Vec<Result<(CheckResult, CheckOutcome, Option<CheckError>), Unchecked>> {
        let checks: Vec<_> = targets
            .iter()
            .map(|target| async move {
                let check = self.check_target(target, CheckOptions::default());
                let checked = match stops {
                    None => check.await,
                    Some(stops) => {
                        if stops.admission.is_cancelled() {
                            return Err(Unchecked::NotStarted);
                        }
                        tokio::select! {
                            checked = check => checked,
                            () = stops.cutoff.cancelled() => return Err(Unchecked::Cut),
                        }
                    }
                };
                if let Some(error) = &checked.2 {
                    tracing::warn!("target" = %target.id, err = %error, "image check failed");
                }
                Ok(checked)
            })
            .collect();
        stream::iter(checks)
            .buffered(CHECK_CONCURRENCY)
            .collect()
            .await
    }

    /// A result naming the target, checked now, before anything is known.
    fn base_result(&self, target: &CheckTarget) -> CheckResult {
        CheckResult {
            service_id: target.id.clone(),
            service_name: target.name.clone(),
            image_ref: target.image_ref.clone(),
            resolved_ref: target.image_ref.clone(),
            checked_at: self.now(),
            ..CheckResult::default()
        }
    }

    /// The check every form runs (`checkTarget`): the three gates, each recording one
    /// default-platform row, else a resolution per platform.
    pub(super) async fn check_target(
        &self,
        target: &CheckTarget,
        options: CheckOptions,
    ) -> (CheckResult, CheckOutcome, Option<CheckError>) {
        self.metrics.record_image_scan();
        let mut result = self.base_result(target);
        let reference: Ref = match image::parse(&target.image_ref) {
            Ok(reference) => reference,
            Err(source) => {
                let outcome = CheckOutcome {
                    resolved_ref: result.resolved_ref.clone(),
                    ..CheckOutcome::default()
                };
                let error = CheckError::Parse {
                    image_ref: target.image_ref.clone(),
                    source,
                };
                return (result, outcome, Some(error));
            }
        };
        let policy = policy_of(&target.labels, &self.defaults);
        result.policy_source = policy.update_source.as_str().to_owned();
        let (resolve_ref, resolved) =
            checkmodel::determine_resolve_ref_for_target(target, &policy, reference);
        result.resolved_ref = resolved;
        let not_label = policy.update_source != PolicySource::Label;
        // A local image is answered before any pin or policy, and writes no row: no registry has
        // it, and the row under its reference may be a pulled image's real result.
        if target.local_image {
            let checked = local_image_result(result);
            return (checked, CheckOutcome::default(), None);
        }
        let gate = if image::is_digest_pinned(&resolve_ref) {
            if not_label {
                PolicySource::Inferred
                    .as_str()
                    .clone_into(&mut result.policy_source);
            }
            Some((checkmodel::STATE_PINNED, DIGEST_PINNED_REASON.to_owned()))
        } else if policy.update == UpdatePolicy::Disabled {
            // runhold.update=disabled outranks a semver-pinned tag (labels.md precedence).
            Some((
                checkmodel::STATE_MONITOR,
                checkmodel::REASON_UPDATE_DISABLED.to_owned(),
            ))
        } else if image::is_semver_pinned(&resolve_ref) {
            if not_label {
                PolicySource::Inferred
                    .as_str()
                    .clone_into(&mut result.policy_source);
            }
            Some((
                checkmodel::STATE_SEMVER_PINNED,
                semver_reason(&resolve_ref.tag),
            ))
        } else {
            None
        };
        if let Some((state, reason)) = gate {
            state.clone_into(&mut result.update_state);
            result.reason = reason;
            result.decision = Some(checkmodel::decision_for_state(state, &result.reason));
            let outcome = self.gated_outcome(&result, &default_platform()).await;
            return (result, outcome, None);
        }
        let (infos, platforms_authoritative) = self.platforms_for(target).await;
        let (checked, all_persisted) = self
            .resolve_platforms(&PlatformPass {
                target,
                policy: &policy,
                resolve_ref: &resolve_ref,
                infos: &infos,
                base: &result,
                keep_last_good: options.keep_last_good,
            })
            .await;
        let outcome = CheckOutcome {
            resolved_ref: checked.resolved_ref.clone(),
            platforms: platform_strings(&infos),
            authoritative: platforms_authoritative && all_persisted,
        };
        if options.reconcile_inline && outcome.authoritative {
            self.reconcile_platforms(
                &target.id,
                &checked.resolved_ref,
                &infos,
                result.checked_at.as_second(),
            )
            .await;
        }
        (checked, outcome, None)
    }

    /// Persists a gated target's one default-platform row and reports that platform
    /// (`gatedOutcome`).
    async fn gated_outcome(&self, result: &CheckResult, platform: &str) -> CheckOutcome {
        let persisted = self.persist_check(result, platform).await;
        CheckOutcome {
            resolved_ref: result.resolved_ref.clone(),
            platforms: vec![platform.to_owned()],
            authoritative: persisted.is_ok(),
        }
    }
}
