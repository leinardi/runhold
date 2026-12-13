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

//! The one completion every Compose refresh runs, manual or scheduled (`composesettle.go`): the
//! history row of what the refresh did, then a registry re-check, so the cached check is not the
//! one the refresh was decided from.

use std::time::Duration;

use runhold_protocol::compose_outcome::{AuditResult, terminal_state_of_result};
use runhold_protocol::image::digest_of;
use service_kit::tokio_util::sync::CancellationToken;

use super::Refresher;
use crate::image::checkmodel::CheckTarget;
use crate::maintenance::model::{ComposeSettlement, DispatchRecord};

/// The bound of the re-check after a Compose refresh (`composeRecheckTimeout`): it runs after
/// the operation settled, apart from its budget, so a slow registry cannot hold the history write.
const COMPOSE_RECHECK_TIMEOUT: Duration = Duration::from_mins(1);

impl Refresher {
    /// Records a finished Compose refresh, then re-checks its reference when it ran
    /// (`SettleComposeRefresh`).
    ///
    /// Two facts stay apart: what the refresh did is the digest the agent observed afterwards,
    /// which the history row carries; what the registry says now is the re-check's, which never
    /// feeds that record. A re-check that fails is logged and changes nothing: the last good
    /// check row is kept. `stop` ends the re-check, never the history write: a run the
    /// controller's shutdown cuts off must not spend its report's time on the registry.
    ///
    /// # Errors
    ///
    /// The history write's failure; the re-check has none to give.
    pub async fn settle_compose_refresh(
        &self,
        settlement: &ComposeSettlement,
        stop: &CancellationToken,
    ) -> Result<(), sqlx::Error> {
        let recorded = self.record_dispatch(&settlement.record).await;
        if compose_refresh_ran(&settlement.record)
            && let Some(instance) = &settlement.instance
        {
            tokio::select! {
                () = self.recheck_compose(settlement, instance) => {}
                () = stop.cancelled() => {
                    tracing::info!(
                        target_id = %settlement.record.target.id,
                        "re-check after compose refresh stopped by the shutdown; the last check stands"
                    );
                }
            }
        }
        recorded
    }

    /// Re-resolves the refreshed reference for the instance's platform (`recheckCompose`),
    /// against the digest the agent observed or none, never the pre-refresh container's.
    async fn recheck_compose(
        &self,
        settlement: &ComposeSettlement,
        instance: &crate::db::repo::containers::Container,
    ) {
        let mut target = CheckTarget::from_container(instance);
        let running = settlement
            .record
            .answer
            .as_ref()
            .ok()
            .and_then(|result| result.compose_refresh.as_ref())
            .map(|compose| digest_of(&compose.digest).to_owned())
            .unwrap_or_default();
        running.clone_into(&mut target.running_digest);
        for platform in &mut target.platforms {
            running.clone_into(&mut platform.running_digest);
        }
        let failure = match tokio::time::timeout(
            COMPOSE_RECHECK_TIMEOUT,
            self.checker().recheck_image(&target),
        )
        .await
        {
            Ok(answer) => answer.error.map(|error| error.to_string()),
            Err(_) => Some("context deadline exceeded".to_owned()),
        };
        if let Some(error) = failure {
            tracing::warn!(
                target_id = %settlement.record.target.id,
                image = %target.image_ref,
                err = %error,
                "re-check after compose refresh; the last check stands"
            );
        }
    }
}

/// Whether the agent ran the refresh and observed its result (`composeRefreshRan`): the only
/// case where the image may have changed and the registry is worth asking again.
fn compose_refresh_ran(record: &DispatchRecord) -> bool {
    let Ok(result) = &record.answer else {
        return false;
    };
    result
        .compose_refresh
        .as_ref()
        .and_then(terminal_state_of_result)
        .is_some_and(|state| matches!(state.audit, AuditResult::Success | AuditResult::Partial))
}
