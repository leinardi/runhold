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

//! Release detection (`release.go`): each tracked reference's repository is listed once per TTL,
//! the running tag compared with what it publishes, the answer persisted, and newly detected
//! releases announced. Nothing here reads or writes `image_checks`, and no digest check waits on
//! a tag list.

mod publish;
mod tags;

use std::collections::{HashMap, HashSet};
use std::time::Duration;

use futures_util::StreamExt as _;
use futures_util::stream;
use jiff::Timestamp;
use runhold_protocol::go_json;
use runhold_protocol::image::{self, Ref};
use runhold_protocol::labels::{ReleaseCheckPolicy, UpdatePolicy};
use runhold_protocol::registry::hostnorm;
use serde::Serialize;

pub use self::publish::release_exceeds_watermark;
use self::tags::TagListing;
use super::target::container_targets;
use super::{CHECK_CONCURRENCY, CheckError, Engine, policy_of};
use crate::db::repo::image_release_checks::{self, ImageReleaseCheck, UpsertImageReleaseCheck};
use crate::db::repo::services;
use crate::image::checkmodel::{self, CheckTarget};
use crate::image::semver_tag::{self, Candidate, Kind};

/// The most candidates one row carries, the newest first (`maxReleaseCandidates`).
const MAX_RELEASE_CANDIDATES: usize = 20;

/// The tag-list TTL when nothing configured one (`defaultReleaseCheckInterval`).
const DEFAULT_RELEASE_CHECK_INTERVAL: Duration = Duration::from_hours(6);

/// How long a repository whose listing failed is left alone (`releaseFailureRetry`).
const RELEASE_FAILURE_RETRY: Duration = Duration::from_mins(30);

/// `major`: the major watermark's kind (`db.ReleaseKindMajor`).
pub const RELEASE_KIND_MAJOR: &str = "major";

/// `minor_patch`: the minor and patch watermark's kind (`db.ReleaseKindMinorPatch`).
pub const RELEASE_KIND_MINOR_PATCH: &str = "minor_patch";

/// One tag newer than the running one (`ReleaseCandidate`).
#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
pub struct ReleaseCandidate {
    /// The tag.
    pub tag: String,
    /// `patch`, `minor` or `major`.
    pub kind: String,
}

/// What release detection found for one running reference (`ReleaseResult`).
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct ReleaseResult {
    /// The resolved reference.
    pub image_ref: String,
    /// `<canonical host>/<repository>`.
    pub repository: String,
    /// The running tag.
    pub running_tag: String,
    /// One of the `RELEASE_STATUS_*` values.
    pub status: String,
    /// The newest patch release.
    pub latest_patch: String,
    /// The newest minor release.
    pub latest_minor: String,
    /// The newest major release.
    pub latest_major: String,
    /// The newer tags, newest first, at most twenty; `None` is Go's nil list.
    pub candidates: Option<Vec<ReleaseCandidate>>,
    /// This attempt.
    pub checked_at: Timestamp,
    /// When the answer reported was fetched: carried forward by a failed pass; `None` when
    /// nothing ever succeeded.
    pub last_success_at: Option<Timestamp>,
    /// The listing's failure class.
    pub failure_class: String,
    /// Its detail.
    pub failure_detail: String,
}

impl ReleaseResult {
    /// The row this result is stored as (`Row`), so a fresh and a stored answer reach the
    /// projection by one route.
    #[must_use]
    pub fn row(&self) -> ImageReleaseCheck {
        let upsert = self.upsert();
        ImageReleaseCheck {
            image_ref: upsert.image_ref,
            repository: upsert.repository,
            running_tag: upsert.running_tag,
            status: upsert.status,
            latest_patch: upsert.latest_patch,
            latest_minor: upsert.latest_minor,
            latest_major: upsert.latest_major,
            candidates_json: upsert.candidates_json,
            checked_at: upsert.checked_at,
            last_success_at: upsert.last_success_at,
            failure_class: upsert.failure_class,
            failure_detail: upsert.failure_detail,
            notified_major: None,
            notified_minor_patch: None,
        }
    }

    /// The candidates as stored: never `null` (`candidatesJSON`).
    fn candidates_json(&self) -> String {
        let empty = Vec::new();
        go_json::to_string(self.candidates.as_ref().unwrap_or(&empty))
            .unwrap_or_else(|_| "[]".to_owned())
    }

    fn upsert(&self) -> UpsertImageReleaseCheck {
        UpsertImageReleaseCheck {
            image_ref: self.image_ref.clone(),
            repository: self.repository.clone(),
            running_tag: self.running_tag.clone(),
            status: self.status.clone(),
            latest_patch: nullable(&self.latest_patch),
            latest_minor: nullable(&self.latest_minor),
            latest_major: nullable(&self.latest_major),
            candidates_json: self.candidates_json(),
            checked_at: self.checked_at.as_second(),
            last_success_at: self.last_success_at.map(Timestamp::as_second),
            failure_class: nullable(&self.failure_class),
            failure_detail: nullable(&self.failure_detail),
        }
    }
}

/// `nullableTag`: empty is `NULL`.
fn nullable(value: &str) -> Option<String> {
    (!value.is_empty()).then(|| value.to_owned())
}

/// The aggregate of one release pass (`ReleaseSummary`).
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct ReleaseSummary {
    /// Every reference answered.
    pub checked: usize,
    /// Those with a newer major.
    pub major_available: usize,
    /// Those with a newer minor.
    pub minor_available: usize,
    /// Those with a newer patch.
    pub patch_available: usize,
    /// Those with nothing newer.
    pub none: usize,
    /// Those whose tag is not a version.
    pub scheme_not_understood: usize,
    /// Those digest-pinned.
    pub digest_pinned: usize,
    /// Those whose listing failed.
    pub failed: usize,
    /// Every result.
    pub results: Vec<ReleaseResult>,
}

/// One workload running a reference a newer release exists for (`ReleaseTargetRef`).
#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
pub struct ReleaseTargetRef {
    /// The target's ID.
    pub id: String,
    /// Its name.
    pub name: String,
}

/// One entry of the `release.detected` payload (`ReleaseEvent`).
#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct ReleaseEvent {
    /// The reference.
    pub image_ref: String,
    /// Its repository.
    pub repository: String,
    /// [`RELEASE_KIND_MAJOR`] or [`RELEASE_KIND_MINOR_PATCH`].
    pub kind: String,
    /// The running tag.
    pub running_tag: String,
    /// The release announced.
    pub latest_tag: String,
    /// The workloads running the reference.
    pub targets: Vec<ReleaseTargetRef>,
}

/// One reference the pass answers for (`releaseWork`).
#[derive(Debug, Clone)]
struct ReleaseWork {
    reference: Ref,
    ref_text: String,
    repository: String,
    running_tag: String,
    /// The running tag is a version the scheme reads; otherwise nothing is listed for it.
    versioned: bool,
    targets: Vec<ReleaseTargetRef>,
}

/// The tag list's key (`repositoryKey`): the canonical host makes two spellings one repository.
fn repository_key(reference: &Ref) -> String {
    let host =
        hostnorm::normalize(&reference.registry).unwrap_or_else(|_| reference.registry.clone());
    format!("{host}/{}", reference.repository)
}

impl Engine {
    /// A full digest sweep followed by a release pass (`Sweep`): only the digest sweep's error
    /// is returned; a release failure is logged and answers an empty summary.
    ///
    /// # Errors
    ///
    /// The digest sweep's.
    pub async fn sweep_all(&self) -> Result<(super::Summary, ReleaseSummary), CheckError> {
        let summary = self.check_all().await?;
        match self.check_releases().await {
            Ok(releases) => Ok((summary, releases)),
            Err(error) => {
                tracing::warn!(err = %error, "release check failed");
                Ok((summary, ReleaseSummary::default()))
            }
        }
    }

    /// Looks for newer releases of every tracked reference (`CheckReleases`); with no tag lister
    /// it answers an empty summary.
    ///
    /// # Errors
    ///
    /// The services could not be listed.
    pub async fn check_releases(&self) -> Result<ReleaseSummary, CheckError> {
        if self.tag_lister.is_none() {
            return Ok(ReleaseSummary::default());
        }
        let works = self.release_work(None).await?;
        // Captured before any check: only rows last checked before the pass began may go.
        let pass_start = self.now().as_second();
        let previous = self.previous_release_checks(None).await;
        let results = self.run_release_pass(&works, &previous, false).await;
        let tracked: Vec<String> = works.iter().map(|work| work.ref_text.clone()).collect();
        if let Err(error) =
            image_release_checks::delete_image_release_checks_not_in(&self.db, &tracked, pass_start)
                .await
        {
            tracing::warn!(err = %error, "reconcile release checks failed");
        }
        self.publish_release_detections(&works, &results, &previous)
            .await;
        Ok(release_summary(results))
    }

    /// Checks only `refs`, the targeted forms' references (`CheckReleasesForRefs`): `force`
    /// bypasses the TTL and the retry delay but not host backoff, and nothing is reconciled.
    ///
    /// # Errors
    ///
    /// The services could not be listed.
    pub async fn check_releases_for_refs(
        &self,
        refs: &[String],
        force: bool,
    ) -> Result<Vec<ReleaseResult>, CheckError> {
        if self.tag_lister.is_none() || refs.is_empty() {
            return Ok(Vec::new());
        }
        let wanted: HashSet<&str> = refs.iter().map(String::as_str).collect();
        let works = self.release_work(Some(&wanted)).await?;
        let previous = self.previous_release_checks(Some(refs)).await;
        let results = self.run_release_pass(&works, &previous, force).await;
        self.publish_release_detections(&works, &results, &previous)
            .await;
        Ok(results)
    }

    /// The references to answer for, deduplicated across targets (`releaseWork`): a local
    /// image, or a target whose release policy is off or whose update policy is disabled, asks
    /// for nothing, and
    /// `only` keeps the references it names.
    async fn release_work(
        &self,
        only: Option<&HashSet<&str>>,
    ) -> Result<Vec<ReleaseWork>, CheckError> {
        let svcs = services::list_services(&self.db)
            .await
            .map_err(|error| CheckError::ListServices(error.to_string()))?;
        let mut targets: Vec<CheckTarget> = svcs.iter().map(CheckTarget::from_service).collect();
        targets.extend(container_targets(&self.db, &self.defaults).await);
        let mut order: Vec<String> = Vec::new();
        let mut by_ref: HashMap<String, ReleaseWork> = HashMap::with_capacity(targets.len());
        for target in &targets {
            let Ok(parsed) = image::parse(&target.image_ref) else {
                continue;
            };
            let policy = policy_of(&target.labels, &self.defaults);
            // A local image's tag names nothing in the registry its reference points at.
            if target.local_image
                || policy.release_check == ReleaseCheckPolicy::Off
                || policy.update == UpdatePolicy::Disabled
            {
                continue;
            }
            let (resolve_ref, resolved) =
                checkmodel::determine_resolve_ref_for_target(target, &policy, parsed);
            if only.is_some_and(|wanted| !wanted.contains(resolved.as_str())) {
                continue;
            }
            let work = by_ref.entry(resolved.clone()).or_insert_with(|| {
                order.push(resolved.clone());
                let versioned =
                    resolve_ref.has_tag && semver_tag::parse(&resolve_ref.tag).is_some();
                ReleaseWork {
                    repository: repository_key(&resolve_ref),
                    running_tag: resolve_ref.tag.clone(),
                    reference: resolve_ref,
                    ref_text: resolved.clone(),
                    versioned,
                    targets: Vec::new(),
                }
            });
            work.targets.push(ReleaseTargetRef {
                id: target.id.clone(),
                name: target.name.clone(),
            });
        }
        Ok(order
            .into_iter()
            .filter_map(|resolved| by_ref.remove(&resolved))
            .collect())
    }

    /// Lists each repository once and answers every reference into it (`runReleasePass`), up to
    /// four repositories at a time; a repository that cannot be listed is its references' answer.
    async fn run_release_pass(
        &self,
        works: &[ReleaseWork],
        previous: &HashMap<String, ImageReleaseCheck>,
        force: bool,
    ) -> Vec<ReleaseResult> {
        let mut results: Vec<Option<ReleaseResult>> = vec![None; works.len()];
        let mut repositories: Vec<String> = Vec::new();
        let mut members: HashMap<String, Vec<usize>> = HashMap::new();
        for (index, work) in works.iter().enumerate() {
            // A reference posing no version question lists nothing on its account.
            if !work.versioned {
                let result = compute_release(
                    work,
                    &TagListing::default(),
                    previous.get(&work.ref_text),
                    self.now(),
                );
                self.persist_release(&result).await;
                self.metrics.record_release_check();
                results[index] = Some(result);
                continue;
            }
            members
                .entry(work.repository.clone())
                .or_insert_with(|| {
                    repositories.push(work.repository.clone());
                    Vec::new()
                })
                .push(index);
        }
        let passes: Vec<_> = repositories
            .iter()
            .map(|repository| {
                let indexes = members.get(repository).cloned().unwrap_or_default();
                async move {
                    let Some(&first) = indexes.first() else {
                        return Vec::new();
                    };
                    let listing = self
                        .tags_for_repository(repository, &works[first], force)
                        .await;
                    let mut answered = Vec::with_capacity(indexes.len());
                    for index in indexes {
                        let work = &works[index];
                        let result = compute_release(
                            work,
                            &listing,
                            previous.get(&work.ref_text),
                            self.now(),
                        );
                        self.persist_release(&result).await;
                        self.metrics.record_release_check();
                        answered.push((index, result));
                    }
                    answered
                }
            })
            .collect();
        let answered: Vec<Vec<(usize, ReleaseResult)>> = stream::iter(passes)
            .buffer_unordered(CHECK_CONCURRENCY)
            .collect()
            .await;
        for (index, result) in answered.into_iter().flatten() {
            results[index] = Some(result);
        }
        results.into_iter().map(Option::unwrap_or_default).collect()
    }

    /// Writes detection's half of the row (`persistRelease`); a failure is logged.
    async fn persist_release(&self, result: &ReleaseResult) {
        if let Err(error) =
            image_release_checks::upsert_image_release_check(&self.db, &result.upsert()).await
        {
            tracing::warn!(
                "imageRef" = %result.image_ref,
                err = %error,
                "persist release check failed",
            );
        }
    }

    /// The rows as they stood before this pass, by reference (`previousReleaseChecks`): the whole
    /// table for a full pass, the named references for a targeted one.
    async fn previous_release_checks(
        &self,
        refs: Option<&[String]>,
    ) -> HashMap<String, ImageReleaseCheck> {
        let Some(refs) = refs else {
            return match image_release_checks::list_image_release_checks(&self.db).await {
                Ok(rows) => rows
                    .into_iter()
                    .map(|row| (row.image_ref.clone(), row))
                    .collect(),
                Err(error) => {
                    tracing::warn!(err = %error, "read previous release checks failed");
                    HashMap::new()
                }
            };
        };
        let mut previous = HashMap::with_capacity(refs.len());
        for image_ref in refs {
            match image_release_checks::get_image_release_check(&self.db, image_ref).await {
                Ok(Some(row)) => {
                    previous.insert(image_ref.clone(), row);
                }
                Ok(None) => {}
                Err(error) => tracing::warn!(
                    "imageRef" = %image_ref,
                    err = %error,
                    "read previous release check failed",
                ),
            }
        }
        previous
    }
}

/// One reference's release status from its repository's tags (`computeRelease`). Whether the
/// reference poses a version question is decided before anything about the registry.
fn compute_release(
    work: &ReleaseWork,
    listing: &TagListing,
    previous: Option<&ImageReleaseCheck>,
    checked_at: Timestamp,
) -> ReleaseResult {
    let mut result = ReleaseResult {
        image_ref: work.ref_text.clone(),
        repository: work.repository.clone(),
        running_tag: work.running_tag.clone(),
        checked_at,
        last_success_at: tags::success_timestamp(listing, previous, checked_at),
        failure_class: listing.failure_class.clone(),
        failure_detail: listing.failure_detail.clone(),
        ..ReleaseResult::default()
    };
    let settled = |result: &mut ReleaseResult, status: &str| {
        status.clone_into(&mut result.status);
        result.failure_class.clear();
        result.failure_detail.clear();
        result.last_success_at = Some(checked_at);
    };
    if !work.reference.has_tag {
        settled(&mut result, checkmodel::RELEASE_STATUS_DIGEST_PINNED);
        return result;
    }
    if !work.versioned {
        settled(
            &mut result,
            checkmodel::RELEASE_STATUS_SCHEME_NOT_UNDERSTOOD,
        );
        return result;
    }
    // Nothing to compare and a failure to explain: "could not find out", not "nothing newer".
    if listing.tags.is_empty() && listing.failed() {
        checkmodel::RELEASE_STATUS_CHECK_FAILED.clone_into(&mut result.status);
        return result;
    }
    let candidates = semver_tag::candidates(&work.running_tag, &listing.tags).unwrap_or_default();
    checkmodel::RELEASE_STATUS_NONE.clone_into(&mut result.status);
    if !candidates.is_empty() {
        let mut listed: Vec<ReleaseCandidate> = candidates
            .iter()
            .map(|candidate| ReleaseCandidate {
                tag: candidate.tag.clone(),
                kind: candidate.kind.as_str().to_owned(),
            })
            .collect();
        listed.truncate(MAX_RELEASE_CANDIDATES);
        result.candidates = Some(listed);
    }
    result.latest_patch = latest_tag_of_kind(&candidates, Kind::Patch);
    result.latest_minor = latest_tag_of_kind(&candidates, Kind::Minor);
    result.latest_major = latest_tag_of_kind(&candidates, Kind::Major);
    let status = if !result.latest_major.is_empty() {
        checkmodel::RELEASE_STATUS_MAJOR_AVAILABLE
    } else if !result.latest_minor.is_empty() {
        checkmodel::RELEASE_STATUS_MINOR_AVAILABLE
    } else if !result.latest_patch.is_empty() {
        checkmodel::RELEASE_STATUS_PATCH_AVAILABLE
    } else {
        checkmodel::RELEASE_STATUS_NONE
    };
    status.clone_into(&mut result.status);
    result
}

fn latest_tag_of_kind(candidates: &[Candidate], kind: Kind) -> String {
    semver_tag::latest(candidates, kind)
        .map(|latest| latest.tag)
        .unwrap_or_default()
}

/// The counts of a pass (`releaseSummary`).
fn release_summary(results: Vec<ReleaseResult>) -> ReleaseSummary {
    let mut summary = ReleaseSummary {
        checked: results.len(),
        ..ReleaseSummary::default()
    };
    for result in &results {
        match result.status.as_str() {
            checkmodel::RELEASE_STATUS_MAJOR_AVAILABLE => summary.major_available += 1,
            checkmodel::RELEASE_STATUS_MINOR_AVAILABLE => summary.minor_available += 1,
            checkmodel::RELEASE_STATUS_PATCH_AVAILABLE => summary.patch_available += 1,
            checkmodel::RELEASE_STATUS_NONE => summary.none += 1,
            checkmodel::RELEASE_STATUS_SCHEME_NOT_UNDERSTOOD => summary.scheme_not_understood += 1,
            checkmodel::RELEASE_STATUS_DIGEST_PINNED => summary.digest_pinned += 1,
            checkmodel::RELEASE_STATUS_CHECK_FAILED => summary.failed += 1,
            _ => {}
        }
    }
    summary.results = results;
    summary
}
