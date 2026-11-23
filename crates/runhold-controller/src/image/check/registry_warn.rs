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

//! The configured registry hosts no tracked image uses (`registry_warn.go`, images.md §9.10.1).

use std::collections::HashSet;

use runhold_protocol::image;
use runhold_protocol::labels::Defaults;
use runhold_protocol::registry::hostnorm;
use sqlx::SqlitePool;

use super::policy_of_null;
use crate::db::repo::containers::{self, ListFilter};
use crate::db::repo::services;
use crate::image::checkmodel;

/// Warns for every configured host that matches no registry a check would resolve a tracked
/// service or container against (`WarnUnmatchedRegistryHosts`): a service counts with both its
/// raw and its resolved registry, a container with its raw one. A warning only, never a refusal.
pub async fn warn_unmatched_registry_hosts(db: &SqlitePool, hosts: &[String]) {
    if hosts.is_empty() {
        return;
    }
    let svcs = match services::list_services(db).await {
        Ok(svcs) => svcs,
        Err(error) => {
            tracing::warn!(
                err = %error,
                "check configured registry hosts against tracked images failed",
            );
            return;
        }
    };
    let rows = match containers::list_containers(db, ListFilter::All).await {
        Ok(rows) => rows,
        Err(error) => {
            tracing::warn!(
                err = %error,
                "check configured registry hosts against tracked images failed",
            );
            return;
        }
    };
    let mut tracked = HashSet::new();
    let mut add = |registry: &str| {
        if let Ok(canonical) = hostnorm::normalize(registry) {
            tracked.insert(canonical);
        }
    };
    for svc in &svcs {
        let Ok(parsed) = image::parse(&svc.image_ref) else {
            continue;
        };
        add(&parsed.registry);
        let policy = policy_of_null(svc.labels.as_deref(), &Defaults::default());
        let (resolve_ref, _) = checkmodel::determine_resolve_ref(svc, &policy, parsed);
        add(&resolve_ref.registry);
    }
    for row in &rows {
        if let Ok(parsed) = image::parse(&row.image_ref) {
            add(&parsed.registry);
        }
    }
    for host in hosts {
        // Already refused at config load; defensive only.
        let Ok(canonical) = hostnorm::normalize(host) else {
            continue;
        };
        if !tracked.contains(&canonical) {
            tracing::warn!(
                host = %host,
                "normalizedHost" = %canonical,
                "configured registry host matches no tracked image",
            );
        }
    }
}
