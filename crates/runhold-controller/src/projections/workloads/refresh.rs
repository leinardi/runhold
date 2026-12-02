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

//! Whether a workload can be digest-refreshed, why not, and what the refresh would run
//! (`refreshBlockedReason`, `composeRefreshBlockedReason`, `composeRefreshCommand`), and the
//! release object under a workload's own policy (`releaseFor`).

use runhold_protocol::go_text;
use runhold_protocol::labels::{self, Defaults};

use super::snapshot::Lookups;
use super::{IMAGE_MIXED, TYPE_COMPOSE, TYPE_SWARM, Workload};
use crate::compose_plan::{self, cap};
use crate::db::repo::image_release_checks::ImageReleaseCheck;
use crate::image::checkmodel::{
    STATE_LOCAL_IMAGE, STATE_MAJOR_AVAILABLE, STATE_MONITOR, STATE_PINNED, STATE_SEMVER_PINNED,
    STATE_UNKNOWN,
};
use crate::projections::release_view::{self, ReleaseJson};

/// Why a digest refresh is unavailable, as a sentence of its own; empty when it is available
/// (`refreshBlockedReason`). The causes stay lower-case where maintenance embeds them.
pub(super) fn blocked_reason(workload: &Workload, lookups: &Lookups<'_>) -> String {
    sentence_case(&blocked_cause(workload, lookups))
}

/// The first letter upper-cased as Go's `unicode.ToUpper` does, the rest as written
/// (`sentenceCase`).
fn sentence_case(reason: &str) -> String {
    let mut characters = reason.chars();
    match characters.next() {
        Some(first) => {
            let mut sentence = String::with_capacity(reason.len());
            sentence.push(go_text::upper(first));
            sentence.push_str(characters.as_str());
            sentence
        }
        None => String::new(),
    }
}

fn blocked_cause(workload: &Workload, lookups: &Lookups<'_>) -> String {
    if workload.kind != TYPE_SWARM && workload.kind != TYPE_COMPOSE {
        // Nothing declares it, so a re-resolved digest has nowhere to land; answered before any
        // pin, since unpinning would not help.
        return "unavailable \u{2014} nothing declares a standalone container".to_owned();
    }
    let reason = if workload.image_state == IMAGE_MIXED {
        "the backing instances run different images; there is no single current digest to refresh"
    } else if workload.stale {
        "an agent backing this workload is offline"
    } else if workload.update_state == STATE_LOCAL_IMAGE {
        "the image was built or loaded locally; no registry holds a newer copy to refresh to"
    } else if workload.update_state == STATE_PINNED {
        "the image is digest-pinned; there is no mutable tag to re-resolve"
    } else if workload.update_state == STATE_SEMVER_PINNED {
        "the image is semver-pinned; a refresh needs an explicit override"
    } else if workload.update_state == STATE_MONITOR {
        "this workload is monitor-only; Runhold reports its state without updating it"
    } else if workload.update_state == STATE_UNKNOWN {
        // Fails closed (Q-1): a refresh would move it to a digest nobody compared with its own.
        "its running digest could not be read, so nothing was compared and there is nothing to \
         refresh to"
    } else if workload.update_state == STATE_MAJOR_AVAILABLE {
        // Current on its own reference; only the declaration can move to the newer major.
        "already current on its reference; the newer major is informational \u{2014} adopting it \
         is an IaC change"
    } else if workload.kind == TYPE_COMPOSE {
        return compose_blocked_reason(workload, lookups);
    } else {
        ""
    };
    reason.to_owned()
}

/// A Compose workload's answer, from what its own node reported (`composeRefreshBlockedReason`):
/// too old to report, not reported yet and reported no are three different answers.
fn compose_blocked_reason(workload: &Workload, lookups: &Lookups<'_>) -> String {
    let [agent_id] = workload.agent_ids.as_slice() else {
        // One node by construction: this is a projection that no longer describes one workload.
        return "this workload's instances are not all on one node".to_owned();
    };
    if workload.registry_host.is_empty() {
        // Permanent: a reference nothing parses a registry from will not start working.
        return "this workload's image reference names no usable registry".to_owned();
    }
    let (availability, reason) = cap::target_availability(
        &lookups.compose_query(agent_id, &workload.project),
        &cap::Target {
            registry_host: workload.registry_host.clone(),
            anonymously_resolved: workload.anonymously_resolved,
        },
    );
    match availability {
        cap::Availability::Eligible => String::new(),
        cap::Availability::Ineligible if !reason.is_empty() => reason,
        cap::Availability::Ineligible => "this node cannot refresh this Compose project".to_owned(),
        cap::Availability::NotReported => {
            "this node's agent has not reported its Compose capability yet".to_owned()
        }
    }
}

/// What a refresh of this workload would run (`composeRefreshCommand`): the invocation its own
/// node reported, through the argv builder the child is started with, pinned to the instances
/// running now.
pub(super) fn compose_command(
    workload: &Workload,
    lookups: &Lookups<'_>,
    running: i64,
) -> Vec<String> {
    let [agent_id] = workload.agent_ids.as_slice() else {
        return Vec::new();
    };
    let Ok(scale) = usize::try_from(running) else {
        return Vec::new();
    };
    compose_plan::command(
        compose_plan::project_invocation(
            lookups.compose_capability.get(agent_id),
            &workload.project,
        ),
        &workload.project,
        &workload.name,
        scale,
    )
    .unwrap_or_default()
}

/// A release row under the workload's own policy (`releaseFor`), `None` without a row: the row
/// is shared by everything running the reference, and they can disagree about wanting it.
pub(super) fn release_for(
    row: Option<&ImageReleaseCheck>,
    raw_labels: &str,
    defaults: &Defaults,
) -> Option<ReleaseJson> {
    let row = row?;
    let policy = labels::read(
        &labels::decode_json(raw_labels).unwrap_or_default(),
        defaults,
    );
    Some(release_view::build(Some(row), &policy))
}

#[cfg(test)]
mod tests;
