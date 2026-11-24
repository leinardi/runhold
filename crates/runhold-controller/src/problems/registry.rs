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

use std::collections::HashMap;

use super::refresh::Accounted;
use super::{Kind, Problem, Severity, Snapshot, TARGET_TYPE_IMAGE};
use crate::db::repo::image_checks::ImageCheck;
use crate::image::checkmodel::{self, STATE_AUTH_FAILED, STATE_NO_CREDENTIAL};
use crate::image::state;

/// The registry rows (`registryProblems`), one per reference in the order the checks first name
/// it. A failing check equivalent to a state `accounted` already holds for its reference is the
/// same problem seen from the image side and is dropped; one failing differently is kept, since a
/// reference can be failing now for a reason no refresh attempt hit.
pub(super) fn problems(snapshot: &Snapshot, accounted: &Accounted) -> Vec<Problem> {
    let mut by_ref: HashMap<&str, Vec<ImageCheck>> = HashMap::new();
    let mut order = Vec::with_capacity(snapshot.image_checks.len());
    for check in &snapshot.image_checks {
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
        found.push(problem(image_ref, worst, state));
    }
    found
}

/// `registryProblem`. A missing credential is an authentication failure, the archetypal "this
/// registry needs auth and has none", and auth failures are the category an operator navigates
/// by (ui/dashboard.md).
fn problem(image_ref: &str, check: &ImageCheck, state: &str) -> Problem {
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
        since: super::unix_rfc3339(check.last_success_at.unwrap_or(check.last_check_at)),
    }
}
