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

//! What release detection found for an image reference, as one target or the Images tab sees it
//! (Go's `api/releaseview`, its read side; the refresh-run history arrives with the refresh
//! routes).
//!
//! All of it is informational: every field names a version that exists elsewhere, and adopting
//! one means changing a declared image reference, which is the deployment's to change.

use std::fmt;

use jiff::Timestamp;
use runhold_protocol::go_json;
use runhold_protocol::labels::{Policy, PolicySource, ReleaseCheckPolicy, UpdatePolicy};
use serde::de::{Deserializer, IgnoredAny, MapAccess, Visitor};
use serde::{Deserialize, Serialize};

use crate::db::repo::image_release_checks::ImageReleaseCheck;
use crate::db::stamp;
use crate::image::checkmodel::{RELEASE_STATUS_DISABLED, RELEASE_STATUS_NONE};

mod refresh_run;
#[cfg(test)]
mod tests;

pub use self::refresh_run::{RefreshRunJson, refresh_runs};

/// The policy source of an Images-tab row whose users disagree (`SourceMixed`); a per-target
/// view never reports it.
pub const SOURCE_MIXED: &str = "mixed";

/// One newer tag (`releaseview.Candidate`, the `ReleaseCandidate` schema).
#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize)]
pub struct Candidate {
    /// The tag.
    pub tag: String,
    /// `patch`, `minor` or `major`.
    pub kind: String,
}

/// The `ReleaseInfo` schema (`releaseview.ReleaseJSON`).
#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct ReleaseJson {
    /// One of the `RELEASE_STATUS_*` values.
    pub status: String,
    /// The tag the reference runs.
    pub running_tag: String,
    /// The newest patch candidate; absent when there is none.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub latest_patch: Option<String>,
    /// The newest minor candidate.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub latest_minor: Option<String>,
    /// The newest major candidate.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub latest_major: Option<String>,
    /// The newer tags: empty is "nothing newer", an answer. `None` only for a stored `null`,
    /// which Go's decoder reads as a nil list and writes as `null`.
    pub candidates: Option<Vec<Candidate>>,
    /// The latest attempt.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub checked_at: Option<String>,
    /// The latest success.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub last_success_at: Option<String>,
    /// The latest attempt's failure class.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub failure_class: Option<String>,
    /// Its redacted detail.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub failure_detail: Option<String>,
    /// Where the release policy behind the answer came from: `label`, `config`, `default`, or
    /// on the Images tab [`SOURCE_MIXED`].
    pub policy_source: String,
}

/// A stored row for one target under that target's own policy (`Build`): a target that opted
/// out is told `disabled`, whatever the row holds for others.
#[must_use]
pub fn build(row: Option<&ImageReleaseCheck>, policy: &Policy) -> ReleaseJson {
    let mut view = from_row(row);
    policy
        .release_check_source
        .as_str()
        .clone_into(&mut view.policy_source);
    if disabled_for(policy) {
        RELEASE_STATUS_DISABLED.clone_into(&mut view.status);
    }
    view
}

/// A row for the Images tab, shared by every user of the reference (`Aggregate`): the
/// detection stands while anyone still asks, with the source folded across those users; when
/// nobody asks it is disabled, folded across all. No users at all keeps the detection and the
/// default source.
#[must_use]
pub fn aggregate(row: Option<&ImageReleaseCheck>, policies: &[Policy]) -> ReleaseJson {
    let mut view = from_row(row);
    if policies.is_empty() {
        PolicySource::Default
            .as_str()
            .clone_into(&mut view.policy_source);
        return view;
    }
    let active: Vec<&Policy> = policies
        .iter()
        .filter(|policy| !disabled_for(policy))
        .collect();
    if active.is_empty() {
        RELEASE_STATUS_DISABLED.clone_into(&mut view.status);
        view.policy_source = fold_sources(policies.iter());
        return view;
    }
    view.policy_source = fold_sources(active.into_iter());
    view
}

/// Whether release detection applies to a target at all (`DisabledFor`):
/// `runhold.release-check=off` declines it, `runhold.update=disabled` declines every image
/// check it is part of.
#[must_use]
pub fn disabled_for(policy: &Policy) -> bool {
    policy.release_check == ReleaseCheckPolicy::Off || policy.update == UpdatePolicy::Disabled
}

/// The one source every policy agrees on, or [`SOURCE_MIXED`] (`foldSources`); the caller
/// passes at least one.
fn fold_sources<'policy>(mut policies: impl Iterator<Item = &'policy Policy>) -> String {
    let Some(first) = policies.next() else {
        return String::new();
    };
    let source = first.release_check_source.as_str();
    if policies.any(|policy| policy.release_check_source.as_str() != source) {
        return SOURCE_MIXED.to_owned();
    }
    source.to_owned()
}

/// The stored detection on the wire, before any policy (`fromRow`); no row is `none`.
fn from_row(row: Option<&ImageReleaseCheck>) -> ReleaseJson {
    let Some(row) = row else {
        return ReleaseJson {
            status: RELEASE_STATUS_NONE.to_owned(),
            candidates: Some(Vec::new()),
            ..ReleaseJson::default()
        };
    };
    ReleaseJson {
        status: row.status.clone(),
        running_tag: row.running_tag.clone(),
        latest_patch: non_empty(row.latest_patch.as_deref()),
        latest_minor: non_empty(row.latest_minor.as_deref()),
        latest_major: non_empty(row.latest_major.as_deref()),
        candidates: decode_candidates(&row.candidates_json),
        checked_at: unix_rfc3339(Some(row.checked_at)),
        last_success_at: unix_rfc3339(row.last_success_at),
        failure_class: non_empty(row.failure_class.as_deref()),
        failure_detail: non_empty(row.failure_detail.as_deref()),
        policy_source: String::new(),
    }
}

/// The stored list as Go's `json.Unmarshal` reads it into `[]Candidate` (`decodeCandidates`):
/// anything that does not decode is an empty list, since the row's status still carries the
/// answer.
fn decode_candidates(raw: &str) -> Option<Vec<Candidate>> {
    if raw.is_empty() {
        return Some(Vec::new());
    }
    match serde_json::from_str::<Option<Vec<Option<Candidate>>>>(raw) {
        Ok(decoded) => {
            decoded.map(|items| items.into_iter().map(Option::unwrap_or_default).collect())
        }
        Err(_) => Some(Vec::new()),
    }
}

/// Go's field matching for a candidate: keys fold to `tag` and `kind`, the last match wins,
/// `null` leaves a field as it was and any other key is ignored.
impl<'de> Deserialize<'de> for Candidate {
    fn deserialize<D: Deserializer<'de>>(deserializer: D) -> Result<Self, D::Error> {
        struct Fields;

        impl<'de> Visitor<'de> for Fields {
            type Value = Candidate;

            fn expecting(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
                formatter.write_str("a release candidate object")
            }

            fn visit_map<A: MapAccess<'de>>(self, mut map: A) -> Result<Candidate, A::Error> {
                let mut candidate = Candidate::default();
                while let Some(key) = map.next_key::<String>()? {
                    let slot = if go_json::field_matches(&key, "tag") {
                        &mut candidate.tag
                    } else if go_json::field_matches(&key, "kind") {
                        &mut candidate.kind
                    } else {
                        map.next_value::<IgnoredAny>()?;
                        continue;
                    };
                    if let Some(value) = map.next_value::<Option<String>>()? {
                        *slot = value;
                    }
                }
                Ok(candidate)
            }
        }

        deserializer.deserialize_map(Fields)
    }
}

fn non_empty(value: Option<&str>) -> Option<String> {
    value.filter(|value| !value.is_empty()).map(str::to_owned)
}

/// Unix seconds as Go's `time.Unix(s, 0).UTC().Format(time.RFC3339)`; zero is absent
/// (`unixToRFC3339`). A second outside jiff's range is absent too, where Go prints a year past
/// 9999.
fn unix_rfc3339(seconds: Option<i64>) -> Option<String> {
    let seconds = seconds.filter(|seconds| *seconds != 0)?;
    Timestamp::from_second(seconds).ok().map(stamp::rfc3339)
}
