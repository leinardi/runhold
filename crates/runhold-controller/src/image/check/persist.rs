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

//! The `image_checks` writes and platform reconciliation (`persist.go`).

use std::collections::BTreeSet;

use super::platform::{PlatformInfo, PlatformUnion};
use super::{CheckResult, Engine};
use crate::db::repo::image_checks::{self, UpsertImageCheck};
use crate::image::registry::platform_label;

/// Why a check row could not be written (`persist image check: …`).
#[derive(Debug, thiserror::Error)]
#[error("persist image check: {0}")]
pub(super) struct PersistError(#[source] sqlx::Error);

impl Engine {
    /// Upserts one platform's row, keyed by the resolved reference (`persistCheck`); a failure
    /// is logged and returned, so reconciliation never treats an unwritten row as evidence.
    pub(super) async fn persist_check(
        &self,
        result: &CheckResult,
        platform: &str,
    ) -> Result<(), PersistError> {
        let now = result.checked_at.as_second();
        let succeeded = !result.remote_digest.is_empty();
        let failed = !result.failure_class.is_empty();
        let row = UpsertImageCheck {
            image_ref: result.resolved_ref.clone(),
            platform: platform.to_owned(),
            remote_digest: succeeded.then(|| result.remote_digest.clone()),
            index_digest: (!result.index_digest.is_empty()).then(|| result.index_digest.clone()),
            failure_class: failed.then(|| result.failure_class.clone()),
            failure_detail: failed.then(|| result.failure_detail.clone()),
            last_check_at: now,
            last_success_at: succeeded.then_some(now),
            anonymous: succeeded && result.anonymous,
            // Zero means the manifest could not be read for it: unset, and the upsert decides.
            size_bytes: (result.size_bytes > 0).then_some(result.size_bytes),
        };
        image_checks::upsert_image_check(&self.db, &row)
            .await
            .map_err(|error| {
                tracing::warn!(
                    image = %result.image_ref,
                    err = %error,
                    "persist image check failed",
                );
                PersistError(error)
            })
    }

    /// Deletes every row of `resolved_ref` whose platform neither `infos` nor any other target
    /// sharing the reference still runs (`reconcilePlatforms`); skipped whole when sibling
    /// discovery was incomplete.
    pub(super) async fn reconcile_platforms(
        &self,
        exclude_service_id: &str,
        resolved_ref: &str,
        infos: &[PlatformInfo],
        not_refreshed_since: i64,
    ) {
        let mut current: BTreeSet<String> = infos
            .iter()
            .map(|info| platform_label(&info.platform))
            .collect();
        let (shared, complete) = self
            .shared_resolved_ref_platforms(exclude_service_id, resolved_ref)
            .await;
        if !complete {
            tracing::warn!(
                image = %resolved_ref,
                "skipping platform reconciliation: sibling platform discovery incomplete",
            );
            return;
        }
        current.extend(shared);
        self.delete_obsolete_platform_rows(resolved_ref, &current, not_refreshed_since)
            .await;
    }

    /// Removes each row of `resolved_ref` outside `current` that nothing refreshed since
    /// `not_refreshed_since` (`deleteObsoletePlatformRows`): the predicate is evaluated inside the
    /// delete, so a row refreshed after it was listed survives.
    pub(super) async fn delete_obsolete_platform_rows(
        &self,
        resolved_ref: &str,
        current: &BTreeSet<String>,
        not_refreshed_since: i64,
    ) {
        let existing = match image_checks::list_image_checks_for_ref(&self.db, resolved_ref).await {
            Ok(existing) => existing,
            Err(error) => {
                tracing::warn!(
                    image = %resolved_ref,
                    err = %error,
                    "list image checks for platform reconciliation failed",
                );
                return;
            }
        };
        #[cfg(test)]
        self.hooks.after_list(&self.db, resolved_ref).await;
        for row in existing {
            if current.contains(&row.platform) {
                continue;
            }
            if let Err(error) = image_checks::delete_image_check_if_not_refreshed(
                &self.db,
                resolved_ref,
                &row.platform,
                not_refreshed_since,
            )
            .await
            {
                tracing::warn!(
                    image = %resolved_ref,
                    platform = %row.platform,
                    err = %error,
                    "delete obsolete platform check failed",
                );
            }
        }
    }

    /// Reconciles one resolved reference against a sweep's union (`reconcilePlatformGroup`),
    /// skipped when the union is incomplete.
    pub(super) async fn reconcile_platform_group(
        &self,
        resolved_ref: &str,
        group: &PlatformUnion,
        not_refreshed_since: i64,
    ) {
        if !group.complete {
            tracing::warn!(
                image = %resolved_ref,
                "skipping platform reconciliation: platform discovery incomplete",
            );
            return;
        }
        let current: BTreeSet<String> = group.platforms.iter().cloned().collect();
        self.delete_obsolete_platform_rows(resolved_ref, &current, not_refreshed_since)
            .await;
    }
}
