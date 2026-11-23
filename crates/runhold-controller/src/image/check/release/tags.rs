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

//! The tag-list cache release detection reads (`tagsForRepository` and its helpers).

use std::time::Duration;

use jiff::{SignedDuration, Timestamp};
use runhold_protocol::go_json;

use super::{DEFAULT_RELEASE_CHECK_INTERVAL, RELEASE_FAILURE_RETRY, ReleaseWork};
use crate::db::repo::image_release_checks::ImageReleaseCheck;
use crate::db::repo::image_tag_lists::{self, ImageTagList};
use crate::image::check::{Engine, classify_failure};
use crate::image::checkmodel;
use crate::image::registry;

/// What one repository's listing produced (`tagListing`): the tags to compare against, and the
/// failure to report when they are not a fresh answer. A failure with a stored list yields both.
#[derive(Debug, Clone, Default)]
pub(super) struct TagListing {
    pub(super) tags: Vec<String>,
    pub(super) failure_class: String,
    pub(super) failure_detail: String,
}

impl TagListing {
    pub(super) fn failed(&self) -> bool {
        !self.failure_class.is_empty()
    }
}

/// When the answer being reported was fetched (`successTimestamp`): now when this pass produced
/// it, the stored success when it did not.
pub(super) fn success_timestamp(
    listing: &TagListing,
    previous: Option<&ImageReleaseCheck>,
    checked_at: Timestamp,
) -> Option<Timestamp> {
    if !listing.failed() {
        return Some(checked_at);
    }
    previous
        .and_then(|row| row.last_success_at)
        .map(|seconds| Timestamp::from_second(seconds).unwrap_or(Timestamp::UNIX_EPOCH))
}

/// `time.Unix(seconds, 0)`.
fn at_second(seconds: i64) -> Timestamp {
    Timestamp::from_second(seconds).unwrap_or(Timestamp::UNIX_EPOCH)
}

/// The cached tags and whether they are inside the TTL (`reusableTags`); a list that does not
/// decode is no list.
fn reusable_tags(row: &ImageTagList, now: Timestamp, ttl: Duration) -> (Vec<String>, bool) {
    let Some(stored) = row.tags_json.as_deref() else {
        return (Vec::new(), false);
    };
    // Go's decoder reads `null` as no list and a `null` element as an empty tag.
    let Ok(tags) = serde_json::from_str::<Option<Vec<Option<String>>>>(stored) else {
        return (Vec::new(), false);
    };
    let tags: Vec<String> = tags
        .unwrap_or_default()
        .into_iter()
        .map(Option::unwrap_or_default)
        .collect();
    let Some(success) = row.last_success_at else {
        return (tags, false);
    };
    let ttl = SignedDuration::try_from(ttl).unwrap_or(SignedDuration::MAX);
    let fresh = now.duration_since(at_second(success)) < ttl;
    (tags, fresh)
}

/// The failure a repository waiting out its retry still serves (`recordedTagListFailure`): the
/// stored class, never re-derived from text, and never "nothing newer".
fn recorded_tag_list_failure(row: &ImageTagList, stale: Vec<String>) -> TagListing {
    let mut listing = TagListing {
        tags: stale,
        failure_class: row.failure_class.clone().unwrap_or_default(),
        failure_detail: row.failure_detail.clone().unwrap_or_default(),
    };
    if listing.failure_class.is_empty() {
        checkmodel::FAILURE_CLASS_TRANSPORT.clone_into(&mut listing.failure_class);
    }
    if listing.failure_detail.is_empty() {
        "tag list unavailable; repository is waiting for its retry window"
            .clone_into(&mut listing.failure_detail);
    }
    listing
}

impl Engine {
    /// The tag-list TTL (`tagListTTL`).
    fn tag_list_ttl(&self) -> Duration {
        if self.release_interval.is_zero() {
            DEFAULT_RELEASE_CHECK_INTERVAL
        } else {
            self.release_interval
        }
    }

    /// The repository's tags, from the cache while it is good (`tagsForRepository`): within the
    /// TTL, or a failed repository inside its retry window, nothing is asked unless `force`.
    pub(super) async fn tags_for_repository(
        &self,
        repository: &str,
        sample: &ReleaseWork,
        force: bool,
    ) -> TagListing {
        let now = self.now();
        let mut stale = Vec::new();
        if let Some(cached) = self.cached_tag_list(repository).await {
            let (tags, fresh) = reusable_tags(&cached, now, self.tag_list_ttl());
            if fresh && !force {
                return TagListing {
                    tags,
                    ..TagListing::default()
                };
            }
            stale = tags;
            let deferred = cached
                .next_attempt_at
                .is_some_and(|next| now < at_second(next));
            if deferred && !force {
                return recorded_tag_list_failure(&cached, stale);
            }
        }
        let Some(lister) = &self.tag_lister else {
            return TagListing::default();
        };
        match lister.list_tags(&sample.reference).await {
            Err(error) => {
                self.persist_tag_list_failure(repository, now, &error).await;
                TagListing {
                    tags: stale,
                    failure_class: classify_failure(&error).to_owned(),
                    failure_detail: error.to_string(),
                }
            }
            Ok(tags) => {
                self.persist_tag_list(repository, now, &tags).await;
                TagListing {
                    tags,
                    ..TagListing::default()
                }
            }
        }
    }

    /// The stored list; a read failure is a cache miss (`cachedTagList`).
    async fn cached_tag_list(&self, repository: &str) -> Option<ImageTagList> {
        match image_tag_lists::get_image_tag_list(&self.db, repository).await {
            Ok(row) => row,
            Err(error) => {
                tracing::warn!(
                    repository = %repository,
                    err = %error,
                    "read cached tag list failed",
                );
                None
            }
        }
    }

    /// Stores a successful listing (`persistTagList`).
    async fn persist_tag_list(&self, repository: &str, now: Timestamp, tags: &[String]) {
        let encoded = match go_json::to_string(tags) {
            Ok(encoded) => encoded,
            Err(error) => {
                tracing::warn!(repository = %repository, err = %error, "encode tag list failed");
                return;
            }
        };
        let row = ImageTagList {
            repository: repository.to_owned(),
            tags_json: Some(encoded),
            fetched_at: now.as_second(),
            last_success_at: Some(now.as_second()),
            ..ImageTagList::default()
        };
        if let Err(error) = image_tag_lists::upsert_image_tag_list(&self.db, &row).await {
            tracing::warn!(repository = %repository, err = %error, "persist tag list failed");
        }
    }

    /// Stores a failed listing with its retry time (`persistTagListFailure`).
    async fn persist_tag_list_failure(
        &self,
        repository: &str,
        now: Timestamp,
        cause: &registry::Error,
    ) {
        let retry = SignedDuration::try_from(RELEASE_FAILURE_RETRY).unwrap_or(SignedDuration::MAX);
        let row = ImageTagList {
            repository: repository.to_owned(),
            fetched_at: now.as_second(),
            failure_class: Some(classify_failure(cause).to_owned()),
            failure_detail: Some(cause.to_string()),
            next_attempt_at: Some(
                now.saturating_add(retry)
                    .unwrap_or(Timestamp::MAX)
                    .as_second(),
            ),
            ..ImageTagList::default()
        };
        if let Err(error) = image_tag_lists::upsert_image_tag_list(&self.db, &row).await {
            tracing::warn!(
                repository = %repository,
                err = %error,
                "persist tag list failure failed",
            );
        }
    }
}
