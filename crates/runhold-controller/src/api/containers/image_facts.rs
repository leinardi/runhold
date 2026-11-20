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
 *
 */

//! The image facts of a container (`image_facts.go`): the repo digests and the platform the
//! agent recorded from the image inspect it already makes for every container list.

use std::collections::HashSet;
use std::sync::{Mutex, PoisonError};

use crate::db::repo::containers::Container;

/// How many rows the warn-once set remembers (`maxWarnedRepoDigestRows`): the routes are polled,
/// so a damaged row would repeat its warning; past the bound Runhold stops warning, never
/// answering.
const MAX_WARNED_ROWS: usize = 64;

/// The containers whose malformed repo digests were already warned about
/// (`warnedRepoDigestRows`).
pub(super) type WarnedRows = HashSet<String>;

/// The repo digests stored for a container (`storedRepoDigests`). `NULL`, an empty list and a
/// malformed value are all `None`, which the response carries as null: the list is a display
/// fact, and damaged bytes are never echoed back.
pub(super) fn stored_repo_digests(
    row: &Container,
    warned: &Mutex<WarnedRows>,
) -> Option<Vec<String>> {
    let stored = row.repo_digests_json.as_deref()?;
    // Go's `json.Unmarshal` into a `[]string`: `null` is no list, and a `null` element is "".
    match serde_json::from_str::<Option<Vec<Option<String>>>>(stored) {
        Ok(digests) => {
            let digests: Vec<String> = digests
                .unwrap_or_default()
                .into_iter()
                .map(Option::unwrap_or_default)
                .collect();
            (!digests.is_empty()).then_some(digests)
        }
        Err(error) => {
            warn_malformed(&row.container_id, &error, warned);
            None
        }
    }
}

/// The os/arch of the container's image, or `None` when the agent could not establish both
/// halves (`containerPlatform`): half a platform is not a platform.
pub(super) fn container_platform(row: &Container) -> Option<String> {
    match (row.platform_os.as_deref(), row.platform_arch.as_deref()) {
        (Some(os), Some(arch)) if !os.is_empty() && !arch.is_empty() => {
            Some(format!("{os}/{arch}"))
        }
        _ => None,
    }
}

/// Warns once per container, up to [`MAX_WARNED_ROWS`] containers
/// (`warnMalformedRepoDigests`).
fn warn_malformed(container_id: &str, error: &serde_json::Error, warned: &Mutex<WarnedRows>) {
    {
        let mut rows = warned.lock().unwrap_or_else(PoisonError::into_inner);
        if rows.contains(container_id) || rows.len() >= MAX_WARNED_ROWS {
            return;
        }
        rows.insert(container_id.to_owned());
    }
    tracing::warn!(
        container_id,
        err = %error,
        "stored container repo digests are malformed; serving none"
    );
}
