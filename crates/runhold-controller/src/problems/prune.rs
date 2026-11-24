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

//! The latest prune run of each job, when it did not come out clean (`prune.go`). A disabled job
//! qualifies too: `enabled` controls scheduling, and a disabled job can still be run by hand.

use std::fmt;

use runhold_protocol::go_json;
use serde::Deserialize;
use serde::de::{Deserializer, IgnoredAny, MapAccess, Visitor};

use super::{Kind, Problem, Severity, Snapshot};
use crate::audit::TargetType;
use crate::db::repo::ops_history::OpsRun;
use crate::db::stamp;
use crate::maintenance::model::JobType;

/// A run that failed outright.
const RUN_STATUS_FAILED: &str = "failed";
/// A run that failed on some of its targets.
const RUN_STATUS_PARTIAL: &str = "partial";

/// The prune rows (`pruneProblems`).
pub(super) fn problems(snapshot: &Snapshot) -> Vec<Problem> {
    let target_type = TargetType::Job.as_str();
    snapshot
        .job_runs
        .iter()
        .filter(|run| run.job_type == JobType::Prune.as_str())
        .filter_map(|run| {
            let severity = match run.status.as_str() {
                RUN_STATUS_FAILED => Severity::Danger,
                RUN_STATUS_PARTIAL => Severity::Warn,
                _ => return None,
            };
            Some(Problem {
                id: super::problem_id(Kind::PruneFailed, target_type, &run.job_name),
                kind: Kind::PruneFailed,
                severity,
                title: run.job_name.clone(),
                detail: detail(run),
                target_type: target_type.to_owned(),
                target_id: run.job_name.clone(),
                node_id: String::new(),
                since: stamp::rfc3339(run.started_at),
            })
        })
        .collect()
}

/// `pruneDetail`: the status, then how many targets failed when the summary says.
fn detail(run: &OpsRun) -> String {
    let detail = format!("prune {}", run.status);
    let failed = run
        .summary_json
        .as_deref()
        .filter(|summary| !summary.is_empty())
        .and_then(|summary| serde_json::from_str::<Summary>(summary).ok())
        .map_or(0, |summary| summary.failed);
    match failed {
        0 => detail,
        1 => format!("{detail} \u{b7} 1 target failed"),
        failed => format!("{detail} \u{b7} {failed} targets failed"),
    }
}

/// The part of a stored run summary this projection reads (`pruneSummary`).
#[derive(Debug, Default)]
struct Summary {
    failed: i64,
}

/// Go's `json.Unmarshal` into the summary: `failed` matched as Go folds keys, the last match
/// winning, `null` leaving it as it was, other keys ignored, and anything but an integer (or a
/// document that is not an object or `null`) an error, which reads as no count.
impl<'de> Deserialize<'de> for Summary {
    fn deserialize<D: Deserializer<'de>>(deserializer: D) -> Result<Self, D::Error> {
        struct Fields;

        impl<'de> Visitor<'de> for Fields {
            type Value = Summary;

            fn expecting(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
                formatter.write_str("a run summary object")
            }

            fn visit_unit<E: serde::de::Error>(self) -> Result<Summary, E> {
                Ok(Summary::default())
            }

            fn visit_map<A: MapAccess<'de>>(self, mut map: A) -> Result<Summary, A::Error> {
                let mut summary = Summary::default();
                while let Some(key) = map.next_key::<String>()? {
                    if !go_json::field_matches(&key, "failed") {
                        map.next_value::<IgnoredAny>()?;
                        continue;
                    }
                    if let Some(failed) = map.next_value::<Option<i64>>()? {
                        summary.failed = failed;
                    }
                }
                Ok(summary)
            }
        }

        deserializer.deserialize_any(Fields)
    }
}
