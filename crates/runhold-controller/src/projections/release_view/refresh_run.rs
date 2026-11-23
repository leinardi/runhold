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

//! The digest-refresh history entries both history endpoints answer with
//! (`releaseview.RefreshRunJSON`).

use jiff::Timestamp;
use serde::Serialize;

use crate::db::repo::image_update_history::ImageUpdateHistory;
use crate::db::stamp;
use crate::maintenance::model::decision_of_outcome;

/// One digest-refresh history entry (`RefreshRunJSON`).
#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct RefreshRunJson {
    /// The run.
    pub id: String,
    /// Its target's type, ID and name, the triple the audit log uses.
    pub target_type: String,
    /// The target's ID.
    pub target_id: String,
    /// The target's name, when recorded.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub target_name: Option<String>,
    /// The target's ID again, only for a Swarm service: a Compose workload has none worth guessing.
    #[serde(rename = "serviceId", skip_serializing_if = "Option::is_none")]
    pub service_id: Option<String>,
    /// The reference refreshed.
    pub image_ref: String,
    /// The digest before.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub old_digest: Option<String>,
    /// The digest after.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub new_digest: Option<String>,
    /// How it ended.
    pub outcome: String,
    /// The policy-decision class the outcome maps to.
    pub decision: &'static str,
    /// The failure class.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub failure_class: Option<String>,
    /// Its detail.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub failure_detail: Option<String>,
    /// Who ran it.
    pub actor: String,
    /// When it started.
    pub started_at: String,
    /// When it ended.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub finished_at: Option<String>,
}

fn unix(seconds: i64) -> String {
    stamp::rfc3339(Timestamp::from_second(seconds).unwrap_or(Timestamp::UNIX_EPOCH))
}

/// The history rows in their JSON shape, in order (`RefreshRuns`).
#[must_use]
pub fn refresh_runs(runs: Vec<ImageUpdateHistory>) -> Vec<RefreshRunJson> {
    runs.into_iter()
        .map(|run| RefreshRunJson {
            decision: decision_of_outcome(&run.outcome),
            service_id: (run.target_type == "service").then(|| run.target_id.clone()),
            started_at: unix(run.started_at),
            finished_at: run.finished_at.map(unix),
            id: run.id,
            target_type: run.target_type,
            target_id: run.target_id,
            target_name: run.target_name,
            image_ref: run.image_ref,
            old_digest: run.old_digest,
            new_digest: run.new_digest,
            outcome: run.outcome,
            failure_class: run.failure_class,
            failure_detail: run.failure_detail,
            actor: run.actor,
        })
        .collect()
}
