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

//! `/api/services` (`internal/api/services`): the Swarm services with their image state, release
//! answer, rollout forensics and condition badges, the combined event timeline, the inspect and
//! the live stats, the restart and the removal. The digest refresh and the refresh history come
//! with later M5 phases.

mod actions;
mod forensics;
mod refresh;
mod stats;
mod timeline;

use std::sync::Arc;

use clock::Clock;

use runhold_protocol::labels::{self, Defaults};
use serde::Serialize;
use sqlx::SqlitePool;

use self::forensics::{ForensicsJson, Lookups, TransitionJson};
use super::common::inspect::Reader;
use super::common::{self, RawJson, Response};
use crate::audit::{Auditor, TargetType};
use crate::db::repo::services::{self, Service};
use crate::db::repo::{image_update_history, service_update_transitions};
use crate::db::stamp;
use crate::image::{checkmodel, state};
use crate::inventory::runtime_stats::Sampler;
use crate::projections::release_view::{self, ReleaseJson};
use crate::projections::service_view::{self, Conditions};

#[cfg(test)]
mod tests;

/// How much rollout history the forensics panel shows (`forensicsTransitionLimit`): the rollout
/// being looked at and the one before it.
const FORENSICS_TRANSITION_LIMIT: i64 = 10;

/// The `/api/services` handlers (`services.Handler`).
#[derive(Clone)]
pub struct Handler {
    db: SqlitePool,
    /// The controller-wide label fallbacks (`checkerDefaults`), from `image.*`.
    defaults: Defaults,
    /// The inspect's dispatch and the manager it goes to.
    reader: Reader,
    /// The live readings, through the same dispatcher.
    sampler: Sampler,
    /// The protect override's auditor; `None` refuses every override.
    auditor: Option<Auditor>,
    /// The digest refresh, shared with the scheduled job; `None` refuses every refresh.
    refresher: Option<crate::maintenance::refresh::Refresher>,
    clock: Arc<dyn Clock>,
}

impl std::fmt::Debug for Handler {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        formatter
            .debug_struct("Handler")
            .field("defaults", &self.defaults)
            .field("reader", &self.reader)
            .finish_non_exhaustive()
    }
}

/// One service (`serviceJSON`).
#[derive(Debug, Serialize)]
#[serde(rename_all = "camelCase")]
struct ServiceJson<'row> {
    service_id: &'row str,
    agent_id: Option<&'row str>,
    name: &'row str,
    mode: &'row str,
    replicas_desired: Option<i64>,
    replicas_running: Option<i64>,
    image_ref: &'row str,
    image_digest: Option<&'row str>,
    remote_digest: Option<&'row str>,
    #[serde(skip_serializing_if = "Option::is_none")]
    update_state: Option<&'static str>,
    #[serde(skip_serializing_if = "Option::is_none")]
    policy_source: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    reason: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    decision: Option<&'static str>,
    /// What release detection found, under this service's own policy.
    #[serde(skip_serializing_if = "Option::is_none")]
    release: Option<ReleaseJson>,
    forensics: ForensicsJson<'row>,
    #[serde(rename = "stackName")]
    stack: Option<&'row str>,
    /// `runhold.group` and `runhold.description`, lifted out of the labels so a client needs no
    /// label vocabulary; read-only, since the declaration owns them.
    #[serde(skip_serializing_if = "Option::is_none")]
    group: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    description: Option<String>,
    ports: Option<RawJson<'row>>,
    labels: Option<RawJson<'row>>,
    #[serde(skip_serializing_if = "Vec::is_empty")]
    flags: Vec<&'static str>,
    collected_at: &'row str,
    created_at: Option<&'row str>,
}

impl Handler {
    /// The handlers over `db`, resolving label policies with `defaults`, inspecting and
    /// sampling through `reader` (`New`).
    #[must_use]
    pub fn new(db: SqlitePool, defaults: Defaults, reader: Reader, clock: Arc<dyn Clock>) -> Self {
        let sampler = Sampler::new(reader.dispatcher.clone());
        Self {
            db,
            defaults,
            reader,
            sampler,
            auditor: None,
            refresher: None,
            clock,
        }
    }

    /// The handlers refreshing digests through `refresher`.
    #[must_use]
    pub fn with_refresher(mut self, refresher: crate::maintenance::refresh::Refresher) -> Self {
        self.refresher = Some(refresher);
        self
    }

    /// The handlers recording protect overrides with `auditor`.
    #[must_use]
    pub fn with_auditor(mut self, auditor: Auditor) -> Self {
        self.auditor = Some(auditor);
        self
    }

    /// `GET /api/services` (`List`): every service, or one stack's, paged.
    pub async fn list(&self, query: Option<&str>) -> Response {
        let stack = common::query_value(query, "stack").unwrap_or_default();
        let rows = if stack.is_empty() {
            services::list_services(&self.db).await
        } else {
            services::list_services_by_stack(&self.db, &stack).await
        };
        let rows = match rows {
            Ok(rows) => rows,
            Err(error) => return common::internal("list services", &error),
        };
        let lookups = match Lookups::load(&self.db).await {
            Ok(lookups) => lookups,
            Err(error) => return common::internal(error.action(true), &error),
        };
        common::respond_page(query, "encode services list", &rows, |row| {
            self.service_json(row, &lookups)
        })
    }

    /// `GET /api/services/{id}` (`Get`), with the rollout transitions only the detail page shows.
    pub async fn get(&self, service_id: &str) -> Response {
        let row = match services::get_service_by_id(&self.db, service_id).await {
            Ok(Some(row)) => row,
            Ok(None) => return common::not_found(),
            Err(error) => return common::internal("get service", &error),
        };
        let lookups = match Lookups::load(&self.db).await {
            Ok(lookups) => lookups,
            Err(error) => return common::internal(error.action(false), &error),
        };
        let transitions = self.transitions(service_id).await;
        let mut record = self.service_json(&row, &lookups);
        record.forensics.transitions = transitions;
        common::json("encode service", &record)
    }

    /// `GET /api/services/{id}/refresh-history` (`RefreshHistory`): the service's digest-refresh
    /// runs, newest first.
    pub async fn refresh_history(&self, service_id: &str) -> Response {
        match image_update_history::list_image_update_runs_by_target(
            &self.db,
            TargetType::Service.as_str(),
            service_id,
        )
        .await
        {
            Ok(runs) => {
                let items = release_view::refresh_runs(runs);
                let total = items.len();
                common::list("encode refresh history response", items, total)
            }
            Err(error) => common::internal("list refresh runs for service", &error),
        }
    }

    /// `GET /api/services/{id}/timeline` (`Timeline`).
    pub async fn timeline(&self, service_id: &str, query: Option<&str>) -> Response {
        timeline::respond(&self.db, service_id, query).await
    }

    /// A service's recent rollout states (`loadTransitions`). A failed read drops them rather
    /// than the page: they are context beside the current state.
    async fn transitions(&self, service_id: &str) -> Vec<TransitionJson> {
        let rows = match service_update_transitions::list_service_update_transitions_by_service(
            &self.db,
            service_id,
            FORENSICS_TRANSITION_LIMIT,
        )
        .await
        {
            Ok(rows) => rows,
            Err(error) => {
                tracing::warn!(
                    err = %error,
                    service_id,
                    "list service update transitions"
                );
                return Vec::new();
            }
        };
        rows.into_iter()
            // A stateless row is Docker reporting no update status: an arrow pointing at nothing.
            .filter(|row| !row.state.is_empty())
            .map(|row| TransitionJson {
                occurred_at: stamp::rfc3339(row.occurred_at),
                previous_state: Some(row.previous_state).filter(|state| !state.is_empty()),
                message: Some(row.message).filter(|message| !message.is_empty()),
                state: row.state,
            })
            .collect()
    }

    /// One row in its wire shape (`serviceToJSON`).
    fn service_json<'row>(&self, row: &'row Service, lookups: &'row Lookups) -> ServiceJson<'row> {
        let policy = labels::read(
            &labels::decode_json(row.labels.as_deref().unwrap_or_default()).unwrap_or_default(),
            &self.defaults,
        );
        // The check rows are keyed by the reference the engine resolved, not the declared one:
        // two services declaring one reference can resolve to different images.
        let resolved = state::resolved_image_ref(row, &self.defaults);
        let check = state::worst_check(lookups.checks(&resolved));
        let stored_release = lookups.release(&resolved);
        let derived = state::derive(row, check, stored_release, &self.defaults);
        let update_state = Some(derived.state).filter(|state| !state.is_empty());
        let forensics = forensics::build(row, check, derived.state, lookups);
        let flags = service_view::flags(
            Vec::new(),
            &Conditions {
                update_state: derived.state,
                rollback: forensics.rollback,
                labels: row.labels.as_deref(),
                agent_offline: lookups.agent_offline(&row.service_id),
            },
        );
        ServiceJson {
            service_id: &row.service_id,
            agent_id: row.agent_id.as_deref(),
            name: &row.name,
            mode: &row.mode,
            replicas_desired: row.replicas_desired,
            replicas_running: row.replicas_running,
            image_ref: &row.image_ref,
            image_digest: row.image_digest.as_deref(),
            remote_digest: check
                .and_then(|check| check.remote_digest.as_deref())
                .filter(|digest| !digest.is_empty()),
            update_state,
            decision: update_state
                .map(|state| checkmodel::decision_for_state(state, &derived.reason).as_str()),
            policy_source: Some(derived.policy_source).filter(|source| !source.is_empty()),
            reason: Some(derived.reason).filter(|reason| !reason.is_empty()),
            // No row is no answer yet, reported as no release object rather than "nothing newer".
            release: stored_release.map(|release| release_view::build(Some(release), &policy)),
            forensics,
            stack: row.stack.as_deref(),
            group: Some(policy.group).filter(|group| !group.is_empty()),
            description: Some(policy.description).filter(|text| !text.is_empty()),
            ports: row.ports.as_deref().map(RawJson),
            labels: row.labels.as_deref().map(RawJson),
            flags,
            collected_at: &row.collected_at,
            created_at: row.created_at.as_deref(),
        }
    }
}
