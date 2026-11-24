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

//! Recorded refresh attempts that are still unresolved (`refresh.go`).

use std::collections::{HashMap, HashSet};

use super::target_index::{Resolution, TargetIndex};
use super::{Kind, Options, Problem, Severity, Snapshot};
use crate::db::repo::image_update_history::{ImageUpdateHistory, LastAppliedRefresh};
use crate::image::checkmodel::{self, STATE_CURRENT};

/// An outcome that half-landed.
const OUTCOME_PARTIAL: &str = "partial";
/// An outcome Runhold could not account for.
const OUTCOME_TIMEOUT: &str = "timeout";

/// The update states the refresh rows account for, by resolved reference: the key the image-check
/// rows carry, and what [`super::registry::problems`] suppresses against.
pub(super) type Accounted = HashMap<String, HashSet<&'static str>>;

/// The unresolved refresh rows and the states they account for (`refreshProblems`).
///
/// The accounted states stop one registry problem being reported twice: a refresh that failed on
/// a 401 leaves a history row and a failing check row, one problem seen from two sides, and the
/// history row names the workload. They are keyed by the resolved reference rather than the run's
/// own, since `image_update_history.image_ref` is the declared reference and
/// `image_checks.image_ref` the resolved one, and any target with a
/// `runhold.declared-image` label or a digest in its spec image has two strings for one image.
pub(super) fn problems(snapshot: &Snapshot, options: &Options) -> (Vec<Problem>, Accounted) {
    let index = TargetIndex::new(snapshot, &options.defaults);
    let applied = last_applied_by_target(&snapshot.last_applied);
    let mut found = Vec::with_capacity(snapshot.refresh_failures.len());
    let mut accounted = Accounted::new();
    let mut seen = HashSet::with_capacity(snapshot.refresh_failures.len());
    for run in &snapshot.refresh_failures {
        // By target, not by reference: the rows arrive newest first, so a target's first row is
        // its current outcome and the older ones its history.
        let key = (run.target_type.as_str(), run.target_id.as_str());
        if !seen.insert(key) {
            continue;
        }
        let resolution = index.resolve(&run.target_type, &run.target_id);
        if resolved(
            run,
            applied.get(&key).copied().unwrap_or_default(),
            &resolution,
        ) {
            continue;
        }
        // An unresolvable target contributes its declared reference, the only name there is:
        // suppressing nothing beats suppressing the wrong row.
        let accounted_ref = if resolution.resolved_ref.is_empty() {
            run.image_ref.clone()
        } else {
            resolution.resolved_ref
        };
        // Only a class the registry check assigns accounts for a registry problem: the column
        // also records the refresh layer's own outcomes (`refresh_error`), and reading one as a
        // registry state would let a dispatch failure hide an unrelated registry failure.
        if let Some(state) =
            checkmodel::failure_state_ok(run.failure_class.as_deref().unwrap_or_default())
        {
            accounted.entry(accounted_ref).or_default().insert(state);
        }
        found.push(problem(run));
    }
    (found, accounted)
}

/// The three ways a recorded failure stops being current (`refreshResolved`), all saying the
/// state it described is no longer the target's: a later refresh landed, the target's check
/// reads current however it got there, or the target is gone.
fn resolved(run: &ImageUpdateHistory, last_applied: i64, resolution: &Resolution) -> bool {
    last_applied > run.started_at || !resolution.exists || resolution.state == STATE_CURRENT
}

/// `lastAppliedByTarget`.
fn last_applied_by_target(rows: &[LastAppliedRefresh]) -> HashMap<(&str, &str), i64> {
    rows.iter()
        .map(|row| {
            (
                (row.target_type.as_str(), row.target_id.as_str()),
                row.last_applied_at,
            )
        })
        .collect()
}

/// `refreshProblem`.
fn problem(run: &ImageUpdateHistory) -> Problem {
    Problem {
        id: super::problem_id(Kind::ImageRefreshFailed, &run.target_type, &run.target_id),
        kind: Kind::ImageRefreshFailed,
        severity: Severity::Warn,
        title: run.image_ref.clone(),
        detail: detail(run),
        target_type: run.target_type.clone(),
        target_id: run.target_id.clone(),
        node_id: String::new(),
        since: super::unix_rfc3339(run.started_at),
    }
}

/// What happened (`refreshDetail`), which for two of the three outcomes is not "it failed": a
/// timeout may well have taken effect, and its recorded detail is the mechanical text that does
/// not say so; a partial half-landed.
fn detail(run: &ImageUpdateHistory) -> String {
    let recorded = run
        .failure_detail
        .as_deref()
        .filter(|detail| !detail.is_empty());
    match run.outcome.as_str() {
        OUTCOME_TIMEOUT => {
            "refresh outcome unknown \u{2014} it may or may not have taken effect".to_owned()
        }
        OUTCOME_PARTIAL => recorded.map_or_else(
            || {
                "refresh partially applied \u{2014} some instances refreshed and some did not"
                    .to_owned()
            },
            |detail| format!("refresh partially applied \u{b7} {detail}"),
        ),
        _ => recorded.map_or_else(
            || {
                let class = run
                    .failure_class
                    .as_deref()
                    .filter(|class| !class.is_empty())
                    .unwrap_or("unknown");
                format!("digest refresh failed ({class})")
            },
            str::to_owned,
        ),
    }
}
