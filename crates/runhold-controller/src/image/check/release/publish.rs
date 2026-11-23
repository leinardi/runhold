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

//! The `release.detected` announcements and the watermark rule the notifier shares
//! (`publishReleaseDetections`, `ReleaseExceedsWatermark`).

use std::cmp::Ordering;
use std::collections::HashMap;
use std::time::Duration;

use tokio::time::Instant;

use super::{
    RELEASE_KIND_MAJOR, RELEASE_KIND_MINOR_PATCH, ReleaseEvent, ReleaseResult, ReleaseWork,
};
use crate::db::repo::image_release_checks::ImageReleaseCheck;
use crate::eventbus::{Event, EventType};
use crate::image::check::Engine;
use crate::image::check::stale::PER_SUBSCRIBER_PUBLISH_TIMEOUT;
use crate::image::semver_tag;

/// How many entries one `release.detected` event carries (`maxReleaseEventsPerEvent`).
const MAX_RELEASE_EVENTS_PER_EVENT: usize = 100;

/// The bound on the chunked publish (`publishReleaseDeadline`).
const PUBLISH_RELEASE_DEADLINE: Duration = Duration::from_secs(10);

/// Whether `version` is newer than an already delivered `watermark` (`ReleaseExceedsWatermark`):
/// compared as versions, never as text; a watermark that does not parse counts as never notified.
#[must_use]
pub fn release_exceeds_watermark(version: &str, watermark: &str) -> bool {
    if version.is_empty() {
        return false;
    }
    if watermark.is_empty() {
        return true;
    }
    let Some(parsed_version) = semver_tag::parse(version) else {
        return false;
    };
    let Some(parsed_watermark) = semver_tag::parse(watermark) else {
        return true;
    };
    semver_tag::compare(&parsed_version, &parsed_watermark) == Ordering::Greater
}

/// The newer of two tags as versions (`newerOf`).
fn newer_of<'tag>(left: &'tag str, right: &'tag str) -> &'tag str {
    if left.is_empty() {
        return right;
    }
    if right.is_empty() {
        return left;
    }
    if release_exceeds_watermark(right, left) {
        right
    } else {
        left
    }
}

fn release_event(
    work: &ReleaseWork,
    result: &ReleaseResult,
    kind: &str,
    latest: &str,
) -> ReleaseEvent {
    ReleaseEvent {
        image_ref: result.image_ref.clone(),
        repository: result.repository.clone(),
        kind: kind.to_owned(),
        running_tag: result.running_tag.clone(),
        latest_tag: latest.to_owned(),
        targets: work.targets.clone(),
    }
}

impl Engine {
    /// One event entry per reference whose newest release is past its kind's watermark
    /// (`publishReleaseDetections`), in chunks; the watermark is the notifier's to move.
    pub(super) async fn publish_release_detections(
        &self,
        works: &[ReleaseWork],
        results: &[ReleaseResult],
        previous: &HashMap<String, ImageReleaseCheck>,
    ) {
        let Some(bus) = &self.bus else {
            return;
        };
        let mut events = Vec::new();
        for (work, result) in works.iter().zip(results) {
            let prev = previous.get(&result.image_ref);
            let watermark = |pick: fn(&ImageReleaseCheck) -> Option<&String>| {
                prev.and_then(pick).map_or("", String::as_str)
            };
            if release_exceeds_watermark(
                &result.latest_major,
                watermark(|row| row.notified_major.as_ref()),
            ) {
                events.push(release_event(
                    work,
                    result,
                    RELEASE_KIND_MAJOR,
                    &result.latest_major,
                ));
            }
            let minor_patch = newer_of(&result.latest_minor, &result.latest_patch);
            if release_exceeds_watermark(
                minor_patch,
                watermark(|row| row.notified_minor_patch.as_ref()),
            ) {
                events.push(release_event(
                    work,
                    result,
                    RELEASE_KIND_MINOR_PATCH,
                    minor_patch,
                ));
            }
        }
        if events.is_empty() {
            return;
        }
        let deadline = Instant::now() + PUBLISH_RELEASE_DEADLINE;
        for (index, chunk) in events.chunks(MAX_RELEASE_EVENTS_PER_EVENT).enumerate() {
            let start = index * MAX_RELEASE_EVENTS_PER_EVENT;
            let event = Event::new(EventType::ReleaseDetected, chunk.to_vec());
            if !bus
                .publish_blocking(&event, PER_SUBSCRIBER_PUBLISH_TIMEOUT, deadline)
                .await
            {
                tracing::warn!(
                    "chunkStart" = start,
                    "chunkEnd" = start + chunk.len(),
                    "release.detected event may not have reached every subscriber",
                );
            }
        }
    }
}
