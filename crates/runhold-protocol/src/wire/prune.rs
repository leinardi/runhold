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

//! What a `node.prune` reports (`dockerclient.PruneResult`): the agent writes it, the controller
//! reads it into a run's report and its audit outcome. Here rather than in `runhold-docker`
//! because the controller links no Docker crate.

use serde::{Deserialize, Serialize};

/// One category's outcome, or its estimate in a plan (`PruneCategoryResult`).
#[derive(Clone, Copy, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct PruneCategoryResult {
    pub count: u64,
    pub space_reclaimed: u64,
    /// Candidates left only for `runhold.prune.protect=true`; zero under an override. Computed
    /// for containers and images, the two categories whose real run lists no candidates.
    #[serde(default, skip_serializing_if = "is_zero")]
    pub protected_skipped: u64,
}

#[expect(
    clippy::trivially_copy_pass_by_ref,
    reason = "serde's skip_serializing_if takes a reference"
)]
const fn is_zero(value: &u64) -> bool {
    *value == 0
}

/// Every category's outcome (`PruneResult`); a category the policy left out is `None`.
#[derive(Clone, Copy, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct PruneResult {
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub containers: Option<PruneCategoryResult>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub networks: Option<PruneCategoryResult>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub images: Option<PruneCategoryResult>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub build_cache: Option<PruneCategoryResult>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub volumes: Option<PruneCategoryResult>,
}
