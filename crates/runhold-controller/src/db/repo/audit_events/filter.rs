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

//! The audit log's filtered reads (`ListAuditEventsFiltered`, `CountAuditEventsFiltered`,
//! `CountAuditEventFacets`): one filter, built with the one `QueryBuilder` of the controller,
//! so the page, its total and the facet counts answer the same question.
//!
//! The search matches the stored text, which is redacted at the insert (difference 11): Go also
//! redacted it in the query, for rows stored before its insert site redacted, which a database
//! the Rust controller opens cannot hold.

use jiff::Timestamp;
use sqlx::sqlite::SqliteRow;
use sqlx::{QueryBuilder, Row as _, Sqlite, SqliteExecutor};

use super::{AuditEvent, AuditEventError};
use crate::db::stamp;

/// The columns the search reads, in Go's order: every stored field the list can be read by.
const SEARCHED: [&str; 9] = [
    "actor",
    "action",
    "target_type",
    "target_id",
    "target_name",
    "node_id",
    "operation_id",
    "run_id",
    "error_details",
];

/// The columns of a listed row, in `auditListFilteredSQL`'s order.
const COLUMNS: &str = "id, operation_id, trigger, actor, target_type, target_id, target_name, \
                       node_id, action, prev_state, result, error_details, started_at, ended_at, \
                       run_id, outcome";

/// What a filtered read keeps (`db.AuditFilterParams`). An empty text and `None` filter
/// nothing, as Go's `NULL` parameters do.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct AuditFilter {
    /// Who acted.
    pub actor: String,
    /// What kind of object.
    pub target_type: String,
    /// Which one.
    pub target_id: String,
    /// The audited action.
    pub action: String,
    /// The result.
    pub result: String,
    /// The maintenance run.
    pub run_id: String,
    /// What started it.
    pub trigger: String,
    /// The node.
    pub node_id: String,
    /// Events that started at this second or later.
    pub since: Option<Timestamp>,
    /// Events that started at this second or earlier.
    pub until: Option<Timestamp>,
    /// The search: an ASCII case-insensitive substring of any searched field, trimmed by the
    /// caller.
    pub query: String,
}

/// The order of a listed page.
#[derive(Debug, Clone, Copy, Default, PartialEq, Eq)]
pub enum Order {
    /// Newest first, the log's reading order.
    #[default]
    NewestFirst,
    /// Oldest first.
    OldestFirst,
}

/// One page of a filtered list.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct Page {
    /// The order; equal start times are ordered by row ID the same way.
    pub order: Order,
    /// At most this many rows.
    pub limit: i64,
    /// After skipping this many.
    pub offset: i64,
}

/// A filter-bar menu of the Activity page: a column whose values are counted.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
pub enum Facet {
    /// `target_type`.
    TargetType,
    /// `node_id`; an event without a node counts toward no value.
    Node,
    /// `action`.
    Action,
    /// `result`.
    Result,
    /// `trigger`.
    Trigger,
}

impl Facet {
    /// Every facet, in `CountAuditEventFacets`' order.
    pub const ALL: [Self; 5] = [
        Self::TargetType,
        Self::Node,
        Self::Action,
        Self::Result,
        Self::Trigger,
    ];

    /// The column, which is also the facet's name in a counted row.
    #[must_use]
    pub const fn column(self) -> &'static str {
        match self {
            Self::TargetType => "target_type",
            Self::Node => "node_id",
            Self::Action => "action",
            Self::Result => "result",
            Self::Trigger => "trigger",
        }
    }
}

/// One value of a facet and how many events choosing it would leave (`db.AuditFacetCount`).
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct FacetCount {
    /// The facet.
    pub facet: Facet,
    /// The value.
    pub value: String,
    /// How many events have it.
    pub count: i64,
}

/// Appends `filter`'s conditions, leaving out `skip`'s own column, after `first` (a
/// condition every row of the statement must meet, or none).
fn push_filter(
    builder: &mut QueryBuilder<Sqlite>,
    filter: &AuditFilter,
    skip: Option<Facet>,
    first: Option<&str>,
) {
    let mut separator = " WHERE ";
    let mut condition = |builder: &mut QueryBuilder<Sqlite>| {
        builder.push(separator);
        separator = " AND ";
    };
    if let Some(first) = first {
        condition(builder);
        builder.push(first);
    }
    let skipped = skip.map(Facet::column);
    let equalities = [
        ("actor", &filter.actor),
        ("target_type", &filter.target_type),
        ("target_id", &filter.target_id),
        ("action", &filter.action),
        ("result", &filter.result),
        ("run_id", &filter.run_id),
        ("trigger", &filter.trigger),
        ("node_id", &filter.node_id),
    ];
    for (column, value) in equalities {
        if value.is_empty() || skipped == Some(column) {
            continue;
        }
        condition(builder);
        builder.push(column).push(" = ").push_bind(value.clone());
    }
    if let Some(since) = filter.since {
        condition(builder);
        builder
            .push("started_at >= ")
            .push_bind(stamp::rfc3339(since));
    }
    if let Some(until) = filter.until {
        condition(builder);
        builder
            .push("started_at <= ")
            .push_bind(stamp::rfc3339(until));
    }
    if !filter.query.is_empty() {
        condition(builder);
        builder.push("(");
        for (index, column) in SEARCHED.iter().enumerate() {
            if index > 0 {
                builder.push(" OR ");
            }
            // instr rather than LIKE: a substring has no wildcards, so a % or _ in the search
            // is just a character.
            builder
                .push("instr(lower(")
                .push(*column)
                .push("), lower(")
                .push_bind(filter.query.clone())
                .push(")) > 0");
        }
        builder.push(")");
    }
}

/// The rows `filter` keeps, one page of them (`ListAuditEventsFiltered`).
///
/// # Errors
///
/// [`AuditEventError`] when the query fails or a stored stamp does not parse.
pub async fn list_audit_events_filtered(
    db: impl SqliteExecutor<'_>,
    filter: &AuditFilter,
    page: Page,
) -> Result<Vec<AuditEvent>, AuditEventError> {
    let mut builder = QueryBuilder::new(format!("SELECT {COLUMNS} FROM audit_events"));
    push_filter(&mut builder, filter, None, None);
    builder.push(match page.order {
        Order::NewestFirst => " ORDER BY started_at DESC, id DESC",
        Order::OldestFirst => " ORDER BY started_at ASC, id ASC",
    });
    builder
        .push(" LIMIT ")
        .push_bind(page.limit)
        .push(" OFFSET ")
        .push_bind(page.offset);
    let rows = builder.build().fetch_all(db).await?;
    rows.iter().map(event_of).collect()
}

/// How many rows `filter` keeps (`CountAuditEventsFiltered`).
///
/// # Errors
///
/// The query's failure.
pub async fn count_audit_events_filtered(
    db: impl SqliteExecutor<'_>,
    filter: &AuditFilter,
) -> Result<i64, sqlx::Error> {
    let mut builder = QueryBuilder::new("SELECT COUNT(*) FROM audit_events");
    push_filter(&mut builder, filter, None, None);
    let row = builder.build().fetch_one(db).await?;
    row.try_get(0)
}

/// Every facet's per-value counts, each with every filter of `filter` applied but its own
/// (`CountAuditEventFacets`), in one statement.
///
/// # Errors
///
/// The query's failure.
pub async fn count_audit_event_facets(
    db: impl SqliteExecutor<'_>,
    filter: &AuditFilter,
) -> Result<Vec<FacetCount>, sqlx::Error> {
    let mut builder = QueryBuilder::new("");
    for (index, facet) in Facet::ALL.into_iter().enumerate() {
        if index > 0 {
            builder.push(" UNION ALL ");
        }
        let column = facet.column();
        builder
            .push("SELECT ")
            .push_bind(column)
            .push(" AS facet, ")
            .push(column)
            .push(" AS value, COUNT(*) AS count FROM audit_events");
        let first = (facet == Facet::Node).then_some("node_id IS NOT NULL AND node_id != ''");
        push_filter(&mut builder, filter, Some(facet), first);
        builder.push(" GROUP BY ").push(column);
    }
    let rows = builder.build().fetch_all(db).await?;
    let mut counts = Vec::with_capacity(rows.len());
    for row in &rows {
        let name: String = row.try_get("facet")?;
        let Some(facet) = Facet::ALL.into_iter().find(|known| known.column() == name) else {
            continue;
        };
        counts.push(FacetCount {
            facet,
            value: row.try_get("value")?,
            count: row.try_get("count")?,
        });
    }
    Ok(counts)
}

/// A listed row as [`AuditEvent`] (`auditEventFromRow`).
fn event_of(row: &SqliteRow) -> Result<AuditEvent, AuditEventError> {
    let started_at: String = row.try_get("started_at")?;
    let ended_at: Option<String> = row.try_get("ended_at")?;
    Ok(AuditEvent {
        id: row.try_get("id")?,
        operation_id: row.try_get("operation_id")?,
        trigger: row.try_get("trigger")?,
        actor: row.try_get("actor")?,
        target_type: row.try_get("target_type")?,
        target_id: row.try_get("target_id")?,
        target_name: row.try_get("target_name")?,
        node_id: row.try_get("node_id")?,
        action: row.try_get("action")?,
        prev_state: row.try_get("prev_state")?,
        result: row.try_get("result")?,
        error_details: row.try_get("error_details")?,
        started_at: stamp::parse(&started_at)?,
        ended_at: ended_at.as_deref().map(stamp::parse).transpose()?,
        run_id: row.try_get("run_id")?,
        outcome: row.try_get("outcome")?,
    })
}
