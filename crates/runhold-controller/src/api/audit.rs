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

//! The audit log's reads (`internal/api/audit`): `GET /api/audit`, the filtered list with its
//! facet counts, `GET /api/audit/{operationId}`, one event, and `GET /api/audit/export`, every
//! event the list's filters match as one download.
//!
//! Every projection redacts the error text again on the way out, as Go's does, although every
//! stored row is redacted at its insert (difference 11).

use std::sync::Arc;

use clock::Clock;
use http::StatusCode;
use jiff::Timestamp;
use runhold_protocol::go_json::GoTime;
use runhold_protocol::redact;
use serde::Serialize;
use sqlx::SqlitePool;

use crate::api::common::{self, Response};
use crate::audit::{Outcome, parse_outcome};
use crate::db::repo::audit_events::{
    self, AuditEvent, AuditFilter, Facet, FacetCount, Order, Page,
};
use crate::db::stamp;

mod export;

#[cfg(test)]
pub(crate) mod tests;

/// The longest `q` a request may send, in characters (`maxSearchRunes`). A search is something
/// typed into a box, and each character is matched against every searched field of every event.
const MAX_SEARCH_CHARS: usize = 200;

/// One event as the list, the read and the NDJSON export write it (`auditEventJSON`). The
/// before-state is never written.
#[derive(Debug, Serialize)]
#[serde(rename_all = "camelCase")]
struct EventJson<'row> {
    operation_id: &'row str,
    #[serde(skip_serializing_if = "Option::is_none")]
    run_id: Option<&'row str>,
    trigger: &'row str,
    actor: &'row str,
    target_type: &'row str,
    target_id: &'row str,
    target_name: Option<&'row str>,
    node_id: Option<&'row str>,
    action: &'row str,
    result: &'row str,
    error_details: Option<String>,
    started_at: String,
    ended_at: Option<String>,
    /// Left out, rather than `null`, when the row has none or one that does not validate: rows
    /// recorded before outcomes existed have none.
    #[serde(skip_serializing_if = "Option::is_none")]
    outcome: Option<Outcome>,
}

impl<'row> EventJson<'row> {
    /// `row` as the API writes it (`auditEventToJSON`). A stored outcome is validated on the way
    /// out, not trusted: part of it came from an agent, and the row may predate the vocabulary
    /// it names.
    fn of(row: &'row AuditEvent) -> Self {
        Self {
            operation_id: &row.operation_id,
            run_id: row.run_id.as_deref(),
            trigger: &row.trigger,
            actor: &row.actor,
            target_type: &row.target_type,
            target_id: &row.target_id,
            target_name: row.target_name.as_deref(),
            node_id: row.node_id.as_deref(),
            action: &row.action,
            result: &row.result,
            error_details: row.error_details.as_deref().map(redact::credentials),
            started_at: stamp::rfc3339(row.started_at),
            ended_at: row.ended_at.map(stamp::rfc3339),
            outcome: row
                .outcome
                .as_deref()
                .and_then(|outcome| parse_outcome(outcome.as_bytes())),
        }
    }
}

/// The list's paging (`paginationMeta`).
#[derive(Debug, Serialize)]
struct Meta {
    total: i64,
    limit: usize,
    offset: usize,
}

/// The list (`auditListResponse`); the facets only when asked for.
#[derive(Debug, Serialize)]
struct ListJson<'row> {
    events: Vec<EventJson<'row>>,
    meta: Meta,
    #[serde(skip_serializing_if = "Option::is_none")]
    facets: Option<FacetsJson>,
}

/// One value of a facet and its count (`facetCountJSON`).
#[derive(Debug, Serialize)]
struct FacetValue {
    value: String,
    count: i64,
}

/// The counts behind the Activity filter-bar menus (`facetsJSON`), each ordered by value.
#[derive(Debug, Default, Serialize)]
#[serde(rename_all = "camelCase")]
struct FacetsJson {
    target_types: Vec<FacetValue>,
    nodes: Vec<FacetValue>,
    actions: Vec<FacetValue>,
    results: Vec<FacetValue>,
    triggers: Vec<FacetValue>,
}

impl FacetsJson {
    /// Sorts the flat counted rows into their menus (`groupFacets`).
    fn of(counts: Vec<FacetCount>) -> Self {
        let mut facets = Self::default();
        for count in counts {
            let menu = match count.facet {
                Facet::TargetType => &mut facets.target_types,
                Facet::Node => &mut facets.nodes,
                Facet::Action => &mut facets.actions,
                Facet::Result => &mut facets.results,
                Facet::Trigger => &mut facets.triggers,
            };
            menu.push(FacetValue {
                value: count.value,
                count: count.count,
            });
        }
        for menu in [
            &mut facets.target_types,
            &mut facets.nodes,
            &mut facets.actions,
            &mut facets.results,
            &mut facets.triggers,
        ] {
            menu.sort_by(|left, right| left.value.cmp(&right.value));
        }
        facets
    }
}

/// `GET /api/audit`, `GET /api/audit/export` and `GET /api/audit/{operationId}`
/// (`audit.Handler`).
#[derive(Clone)]
pub struct Handler {
    db: SqlitePool,
    clock: Arc<dyn Clock>,
}

impl std::fmt::Debug for Handler {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        formatter.debug_struct("Handler").finish_non_exhaustive()
    }
}

impl Handler {
    /// The reads of the log in `db`; the export pins its end to `clock`'s now.
    #[must_use]
    pub fn new(db: SqlitePool, clock: Arc<dyn Clock>) -> Self {
        Self { db, clock }
    }

    /// `GET /api/audit` (`List`): the page `query` asks for of the events its filters match,
    /// their total, and with `facets=true` the counts of every facet; 400 `invalid_param` for a
    /// malformed filter.
    pub async fn list(&self, query: Option<&str>) -> Response {
        let (limit, offset) = common::parse_pagination(query);
        let (filter, order) = match parse_filters(query) {
            Ok(parsed) => parsed,
            Err(message) => return invalid_param(message),
        };
        let total = match audit_events::count_audit_events_filtered(&self.db, &filter).await {
            Ok(total) => total,
            Err(error) => return common::internal("count audit events", &error),
        };
        let page = Page {
            order,
            limit: i64::try_from(limit).unwrap_or(i64::MAX),
            offset: i64::try_from(offset).unwrap_or(i64::MAX),
        };
        let rows = match audit_events::list_audit_events_filtered(&self.db, &filter, page).await {
            Ok(rows) => rows,
            Err(error) => return common::internal("list audit events", &error),
        };
        let facets = if common::query_value(query, "facets").as_deref() == Some("true") {
            match audit_events::count_audit_event_facets(&self.db, &filter).await {
                Ok(counts) => Some(FacetsJson::of(counts)),
                Err(error) => return common::internal("count audit event facets", &error),
            }
        } else {
            None
        };
        common::json(
            "encode audit list",
            &ListJson {
                events: rows.iter().map(EventJson::of).collect(),
                meta: Meta {
                    total,
                    limit,
                    offset,
                },
                facets,
            },
        )
    }

    /// `GET /api/audit/{operationId}` (`Get`): the event, or 404.
    pub async fn get(&self, operation_id: &str) -> Response {
        match audit_events::get_audit_event_by_operation_id(&self.db, operation_id).await {
            Ok(Some(row)) => common::json("encode audit event", &EventJson::of(&row)),
            Ok(None) => common::not_found(),
            Err(error) => common::internal("get audit event", &error),
        }
    }
}

/// 400 `invalid_param` with `message`.
fn invalid_param(message: &str) -> Response {
    common::error(StatusCode::BAD_REQUEST, "invalid_param", message)
}

/// The filters the list and the export share (`parseFilters`), or the message of the 400 a
/// malformed one answers with.
fn parse_filters(query: Option<&str>) -> Result<(AuditFilter, Order), &'static str> {
    let text = |name| common::query_value(query, name).unwrap_or_default();
    let mut filter = AuditFilter {
        actor: text("actor"),
        target_type: text("target_type"),
        target_id: text("target_id"),
        action: text("action"),
        result: text("result"),
        run_id: text("run_id"),
        trigger: text("trigger"),
        node_id: text("node_id"),
        ..AuditFilter::default()
    };
    // The cap applies to q as sent, which is what the spec's maxLength describes; trimming is only
    // so that spaces typed around a search do not narrow it.
    let search = text("q");
    if search.chars().count() > MAX_SEARCH_CHARS {
        return Err("q must be at most 200 characters");
    }
    search.trim().clone_into(&mut filter.query);
    filter.since = stamp_param(&text("since"), "since must be RFC3339 date-time")?;
    filter.until = stamp_param(&text("until"), "until must be RFC3339 date-time")?;
    let order = match text("order").as_str() {
        "" | "desc" => Order::NewestFirst,
        "asc" => Order::OldestFirst,
        _ => return Err("order must be desc or asc"),
    };
    Ok((filter, order))
}

/// A `since` or `until` as Go's `time.Parse(time.RFC3339, …)` reads it: `None` when it is empty
/// or Go's zero time (no bound, as `nullTimeString` sends none), `invalid` when it does not
/// parse. A stamp past jiff's range (within a day of the year 9999's end) is clamped to jiff's
/// last instant.
fn stamp_param(text: &str, invalid: &'static str) -> Result<Option<Timestamp>, &'static str> {
    if text.is_empty() {
        return Ok(None);
    }
    let stamp = GoTime::parse_rfc3339(text).map_err(|_| invalid)?;
    if stamp.is_zero() {
        return Ok(None);
    }
    Ok(Some(stamp.timestamp().unwrap_or(Timestamp::MAX)))
}
