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

//! Image references whose last registry check failed (`registry.go`).

use std::collections::{HashMap, HashSet};

use runhold_protocol::labels::Defaults;

use super::refresh::Accounted;
use super::{Kind, Problem, Severity, Snapshot, TARGET_TYPE_IMAGE};
use crate::db::repo::image_checks::ImageCheck;
use crate::image::checkmodel::{self, CheckTarget, STATE_AUTH_FAILED, STATE_NO_CREDENTIAL};
use crate::image::state;

/// The registry rows (`registryProblems`), one per reference in the order the checks first name
/// it. A failing check equivalent to a state `accounted` already holds for its reference is the
/// same problem seen from the image side and is dropped; one failing differently is kept, since a
/// reference can be failing now for a reason no refresh attempt hit.
pub(super) fn problems(snapshot: &Snapshot, accounted: &Accounted) -> Vec<Problem> {
    let skipped = local_only_refs(snapshot);
    let mut by_ref: HashMap<&str, Vec<ImageCheck>> = HashMap::new();
    let mut order = Vec::with_capacity(snapshot.image_checks.len());
    for check in &snapshot.image_checks {
        if skipped.contains(&check.image_ref) {
            continue;
        }
        let checks = by_ref.entry(check.image_ref.as_str()).or_insert_with(|| {
            order.push(check.image_ref.as_str());
            Vec::new()
        });
        checks.push(check.clone());
    }
    let mut found = Vec::with_capacity(order.len());
    for image_ref in order {
        let Some(worst) = by_ref
            .get(image_ref)
            .and_then(|checks| state::worst_check(checks))
        else {
            continue;
        };
        let Some(class) = worst
            .failure_class
            .as_deref()
            .filter(|class| !class.is_empty())
        else {
            continue;
        };
        // Only a class the registry check assigns is a registry failure: the column also carries
        // `digest_only_pinned`, a description of a reference with no mutable tag, and reporting
        // it would put every digest-pinned image, the practice Runhold recommends, on the
        // dashboard.
        let Some(state) = checkmodel::failure_state_ok(class) else {
            continue;
        };
        if accounted
            .get(image_ref)
            .is_some_and(|states| states.contains(state))
        {
            continue;
        }
        let since = by_ref.get(image_ref).and_then(|checks| onset(checks));
        found.push(problem(image_ref, worst, state, since));
    }
    found
}

/// The keys only local images resolve to, which no check asks a registry about: a failure row
/// under one predates the agent reporting the image as local, and is not a problem now. Each key
/// is resolved as the engine resolves it, `runhold.declared-image` included, and a service or a
/// pulled container resolving to it keeps its rows.
fn local_only_refs(snapshot: &Snapshot) -> HashSet<String> {
    let defaults = Defaults::default();
    let mut local = HashSet::new();
    let mut checked: HashSet<String> = snapshot
        .services
        .iter()
        .map(|service| state::resolved_image_ref(service, &defaults))
        .collect();
    for container in &snapshot.containers {
        let target = CheckTarget::from_container(container);
        let resolved = state::resolved_ref_for_target(&target, &defaults);
        if target.local_image {
            local.insert(resolved);
        } else {
            checked.insert(resolved);
        }
    }
    local.retain(|key| !checked.contains(key));
    local
}

/// When the reference's registry failure began: the earliest `failing_since` among its platforms
/// whose latest check is a registry failure, a platform that succeeds no longer counting. `None`
/// when any of them has no recorded onset (a row already failing before onsets were recorded),
/// since the earliest known one could then be later than the real start.
fn onset(checks: &[ImageCheck]) -> Option<i64> {
    let mut earliest: Option<i64> = None;
    for check in checks {
        let failing = check
            .failure_class
            .as_deref()
            .and_then(checkmodel::failure_state_ok)
            .is_some();
        if failing {
            let began = check.failing_since?;
            earliest = Some(earliest.map_or(began, |known| known.min(began)));
        }
    }
    earliest
}

/// `registryProblem`. A missing credential is an authentication failure, the archetypal "this
/// registry needs auth and has none", and auth failures are the category an operator navigates
/// by (ui/dashboard.md).
fn problem(image_ref: &str, check: &ImageCheck, state: &str, since: Option<i64>) -> Problem {
    let (kind, mut detail) = match state {
        STATE_NO_CREDENTIAL => (
            Kind::RegistryAuthFailed,
            "no registry credential configured".to_owned(),
        ),
        STATE_AUTH_FAILED => (Kind::RegistryAuthFailed, "registry auth failed".to_owned()),
        _ => (
            Kind::RegistryCheckFailed,
            format!("registry check failed ({state})"),
        ),
    };
    if let Some(recorded) = check
        .failure_detail
        .as_deref()
        .filter(|recorded| !recorded.is_empty())
    {
        recorded.clone_into(&mut detail);
    }
    Problem {
        id: super::problem_id(kind, TARGET_TYPE_IMAGE, image_ref),
        kind,
        severity: Severity::Warn,
        title: image_ref.to_owned(),
        detail,
        target_type: TARGET_TYPE_IMAGE.to_owned(),
        target_id: image_ref.to_owned(),
        node_id: String::new(),
        // Absent rather than approximated: the latest check or the last success is not when the
        // failure began (QA-169).
        since: since.map(super::unix_rfc3339).unwrap_or_default(),
    }
}
