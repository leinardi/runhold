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

//! The `node.prune` action's parameters (`parsePrunePolicy`) and its output's shape
//! (`prunePlanEnvelope`).

use std::collections::BTreeMap;
use std::time::Duration;

use runhold_docker::{PrunePolicy, PruneResult};
use runhold_protocol::go_text::{self, quote};
use serde::Serialize;

/// The output of a `node.prune` dispatch (`prunePlanEnvelope`). A real run carries the plan
/// computed just before it (maintenance.md §10.6); a dry run's result already is the plan.
#[derive(Debug, Serialize)]
pub(super) struct Envelope {
    #[serde(skip_serializing_if = "Option::is_none")]
    pub(super) plan: Option<PruneResult>,
    pub(super) result: PruneResult,
}

/// The policy `params` describe; a key absent or empty keeps its default.
///
/// # Errors
///
/// Go's text for the first value that does not parse: `parse "until" duration "<v>": …` or
/// `parse "<key>" bool "<v>": …`.
pub(super) fn policy(params: &BTreeMap<String, String>) -> Result<PrunePolicy, String> {
    let given = |key: &str| params.get(key).filter(|value| !value.is_empty());
    let mut policy = PrunePolicy::default();
    if let Some(raw) = given("until") {
        let until = go_text::parse_duration(raw).map_err(|error| {
            format!("parse {} duration {}: {error}", quote("until"), quote(raw))
        })?;
        // A negative age is no age filter, as Go's `pruneCutoff` reads one.
        policy.until = Duration::try_from(until).unwrap_or(Duration::ZERO);
    }
    let switches: [(&str, &mut bool); 8] = [
        ("containers", &mut policy.containers),
        ("networks", &mut policy.networks),
        ("images", &mut policy.images),
        ("build_cache", &mut policy.build_cache),
        ("all_images", &mut policy.all_images),
        ("volumes", &mut policy.volumes),
        ("dry_run", &mut policy.dry_run),
        ("protect_override", &mut policy.protect_override),
    ];
    for (key, switch) in switches {
        if let Some(raw) = given(key) {
            *switch = go_text::parse_bool(raw)
                .map_err(|error| format!("parse {} bool {}: {error}", quote(key), quote(raw)))?;
        }
    }
    Ok(policy)
}
