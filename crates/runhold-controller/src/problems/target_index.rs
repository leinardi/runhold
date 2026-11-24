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

//! The refresh-target index (`targetindex.go`): a refresh run's target resolved back to the
//! object it names and that object's current image state.

use std::collections::HashMap;

use runhold_protocol::labels::Defaults;

use super::Snapshot;
use crate::audit::TargetType;
use crate::db::repo::containers::Container;
use crate::db::repo::image_checks::ImageCheck;
use crate::db::repo::services::Service;
use crate::image::checkmodel::CheckTarget;
use crate::image::state;
use crate::inventory::workload_id::{self, WorkloadId};

/// Every target the snapshot can resolve (`targetIndex`).
pub(super) struct TargetIndex<'snap> {
    services: HashMap<&'snap str, &'snap Service>,
    containers: &'snap [Container],
    checks: HashMap<&'snap str, Vec<ImageCheck>>,
    defaults: &'snap Defaults,
}

/// What the index could say about a target (`resolution`).
#[derive(Debug, Default)]
pub(super) struct Resolution {
    /// The reference the engine would have stored the target's check under; empty when the
    /// target could not be resolved.
    pub(super) resolved_ref: String,
    /// The target's current digest-side update state; empty when unknown.
    pub(super) state: &'static str,
    /// False only when the target is positively gone: an unresolvable target type exists, since
    /// silence about a target is no evidence its problem is over.
    pub(super) exists: bool,
}

impl<'snap> TargetIndex<'snap> {
    /// The index over `snapshot` (`newTargetIndex`).
    pub(super) fn new(snapshot: &'snap Snapshot, defaults: &'snap Defaults) -> Self {
        let mut services = HashMap::with_capacity(snapshot.services.len());
        for service in &snapshot.services {
            services.insert(service.service_id.as_str(), service);
        }
        let mut checks: HashMap<&str, Vec<ImageCheck>> = HashMap::new();
        for check in &snapshot.image_checks {
            checks
                .entry(check.image_ref.as_str())
                .or_default()
                .push(check.clone());
        }
        Self {
            services,
            containers: &snapshot.containers,
            checks,
            defaults,
        }
    }

    /// The target's resolved reference, current state and existence (`resolve`). A target type
    /// this module cannot resolve exists with no state and no reference: the conservative answer
    /// keeps the failure on the dashboard, where a person can judge it.
    pub(super) fn resolve(&self, target_type: &str, target_id: &str) -> Resolution {
        if target_type == TargetType::Service.as_str() {
            return self
                .services
                .get(target_id)
                .map_or_else(Resolution::default, |service| {
                    self.derive(&CheckTarget::from_service(service))
                });
        }
        if target_type == TargetType::ComposeService.as_str() {
            return self.compose_resolution(target_id);
        }
        Resolution {
            exists: true,
            ..Resolution::default()
        }
    }

    /// A Compose workload ID resolved through one of its containers (`composeResolution`). Any
    /// one answers for the workload: the replicas of one Compose service share its declared
    /// reference, so they resolve to the same check row and the same state.
    fn compose_resolution(&self, target_id: &str) -> Resolution {
        let Ok(WorkloadId::Compose {
            agent_id,
            project,
            service,
        }) = workload_id::parse(target_id)
        else {
            return Resolution {
                exists: true,
                ..Resolution::default()
            };
        };
        self.containers
            .iter()
            .find(|container| {
                container.agent_id.as_deref().unwrap_or_default() == agent_id
                    && container.compose_project.as_deref().unwrap_or_default() == project
                    && container.compose_service.as_deref().unwrap_or_default() == service
            })
            .map_or_else(Resolution::default, |container| {
                self.derive(&CheckTarget::from_container(container))
            })
    }

    /// The digest-side state only (`derive`): the release row is deliberately not read, so a
    /// target current on its own reference reads current even when a newer major exists. A newer
    /// major is informational, and can neither resolve nor sustain a refresh failure.
    fn derive(&self, target: &CheckTarget) -> Resolution {
        let resolved_ref = state::resolved_ref_for_target(target, self.defaults);
        let checks = self
            .checks
            .get(resolved_ref.as_str())
            .map_or(&[][..], Vec::as_slice);
        let derived =
            state::derive_for_target(target, state::worst_check(checks), None, self.defaults);
        Resolution {
            resolved_ref,
            state: derived.state,
            exists: true,
        }
    }
}
