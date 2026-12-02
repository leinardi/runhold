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

//! The end-of-scan-run staleness notice (`stale.go`, images.md §9.10.4).

use std::collections::HashSet;
use std::time::Duration;

use jiff::{SignedDuration, Timestamp};
use runhold_protocol::image;
use runhold_protocol::labels::Defaults;
use serde::Serialize;
use sqlx::SqlitePool;
use tokio::time::Instant;

use super::policy_of_null;
use crate::db::repo::containers::{self, ListFilter};
use crate::db::repo::{image_checks, services};
use crate::db::stamp;
use crate::eventbus::{Bus, Event, EventType};
use crate::image::checkmodel::{self, CheckTarget};
use crate::image::state;

/// One stale `image_checks` row (`StaleImage`): its key, and its last success when it had one.
#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct StaleImage {
    /// The resolved reference.
    pub image_ref: String,
    /// The platform.
    pub platform: String,
    /// RFC 3339; absent when the row never succeeded.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub last_success_at: String,
}

/// How many entries one `image_check.stale` event carries (`maxStaleImagesPerEvent`).
pub(crate) const MAX_STALE_IMAGES_PER_EVENT: usize = 100;

/// The bound on the whole chunked publish (`publishStaleImagesDeadline`).
pub(crate) const PUBLISH_DEADLINE: Duration = Duration::from_secs(10);

/// Each subscriber's own budget inside it (`perSubscriberPublishTimeout`).
pub(crate) const PER_SUBSCRIBER_PUBLISH_TIMEOUT: Duration = Duration::from_secs(2);

/// Publishes every tracked row whose last success is `stale_after` old or older, or that never
/// succeeded, in bounded chunks (`PublishStaleImageChecks`). Zero `stale_after` or no bus
/// disables it; a row no tracked target would write again is skipped; every failure is logged.
pub async fn publish_stale_image_checks(
    db: &SqlitePool,
    bus: Option<&Bus>,
    stale_after: Duration,
    now: Timestamp,
) {
    let Some(bus) = bus else {
        return;
    };
    if stale_after.is_zero() {
        return;
    }
    let checks = match image_checks::list_image_checks(db).await {
        Ok(checks) => checks,
        Err(error) => {
            tracing::warn!(err = %error, "list image checks for staleness detection failed");
            return;
        }
    };
    if checks.is_empty() {
        return;
    }
    let tracked = match tracked_image_refs(db).await {
        Ok(tracked) => tracked,
        Err(error) => {
            tracing::warn!(err = %error, "list tracked images for staleness detection failed");
            return;
        }
    };
    let threshold = SignedDuration::try_from(stale_after).unwrap_or(SignedDuration::MAX);
    let stale: Vec<StaleImage> = checks
        .into_iter()
        .filter(|check| tracked.contains(&check.image_ref))
        .filter_map(|check| {
            let (last_success_at, is_stale) = match check.last_success_at {
                None => (String::new(), true),
                Some(seconds) => {
                    let success = Timestamp::from_second(seconds).unwrap_or(Timestamp::UNIX_EPOCH);
                    (
                        stamp::rfc3339(success),
                        now.duration_since(success) >= threshold,
                    )
                }
            };
            is_stale.then_some(StaleImage {
                image_ref: check.image_ref,
                platform: check.platform,
                last_success_at,
            })
        })
        .collect();
    if stale.is_empty() {
        return;
    }
    let deadline = Instant::now() + PUBLISH_DEADLINE;
    for (index, chunk) in stale.chunks(MAX_STALE_IMAGES_PER_EVENT).enumerate() {
        let start = index * MAX_STALE_IMAGES_PER_EVENT;
        let event = Event::new(EventType::ImageCheckStale, chunk.to_vec());
        if !bus
            .publish_blocking(&event, PER_SUBSCRIBER_PUBLISH_TIMEOUT, deadline)
            .await
        {
            tracing::warn!(
                "chunkStart" = start,
                "chunkEnd" = start + chunk.len(),
                "image_check.stale event may not have reached every subscriber",
            );
        }
    }
}

/// Every key a check would persist under now (`trackedImageRefs`): each service's resolved
/// reference, never its raw one, and each pulled container's resolved reference, never its raw
/// one either: a `runhold.declared-image` override moves the check's rows off the raw tag. A local
/// image's container adds nothing: no check writes a row for it.
async fn tracked_image_refs(db: &SqlitePool) -> Result<HashSet<String>, String> {
    let svcs = services::list_services(db)
        .await
        .map_err(|error| format!("list services: {error}"))?;
    let rows = containers::list_containers(db, ListFilter::All)
        .await
        .map_err(|error| format!("list containers: {error}"))?;
    let mut tracked = HashSet::with_capacity(svcs.len() + rows.len());
    for svc in &svcs {
        let Ok(parsed) = image::parse(&svc.image_ref) else {
            continue;
        };
        let policy = policy_of_null(svc.labels.as_deref(), &Defaults::default());
        let (_, resolved) = checkmodel::determine_resolve_ref(svc, &policy, parsed);
        tracked.insert(resolved);
    }
    let defaults = Defaults::default();
    for row in &rows {
        let target = CheckTarget::from_container(row);
        if target.local_image {
            continue;
        }
        tracked.insert(state::resolved_ref_for_target(&target, &defaults));
    }
    Ok(tracked)
}
