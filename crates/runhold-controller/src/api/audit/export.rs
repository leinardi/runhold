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

//! `GET /api/audit/export` (`internal/api/audit/export.go`): every event the list's filters
//! match, in the list's order, as one CSV or NDJSON download, read from the log in batches so
//! that memory stays bounded however long the log is.

use axum::body::Body;
use bytes::Bytes;
use futures_util::stream;
use http::HeaderValue;
use http::header::{CACHE_CONTROL, CONTENT_DISPOSITION, CONTENT_TYPE};
use runhold_protocol::go_json;
use sqlx::SqlitePool;

use super::{EventJson, Handler, invalid_param, parse_filters};
use crate::api::common::{self, Response};
use crate::db::repo::audit_events::{self, AuditEvent, AuditEventError, AuditFilter, Page};

/// The rows one query reads (`exportBatch`): few queries for a long log, bounded memory.
const BATCH: i64 = 500;

/// The CSV header, in the order every row writes its cells (`exportColumns`).
const COLUMNS: [&str; 14] = [
    "startedAt",
    "endedAt",
    "operationId",
    "runId",
    "trigger",
    "actor",
    "action",
    "result",
    "targetType",
    "targetId",
    "targetName",
    "nodeId",
    "errorDetails",
    "outcome",
];

/// A download's format.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum Format {
    /// One row of flat cells per event, the outcome as a JSON cell.
    Csv,
    /// One `AuditEvent` object per line, the shape `GET /api/audit` lists.
    Ndjson,
}

impl Format {
    const fn extension(self) -> &'static str {
        match self {
            Self::Csv => "csv",
            Self::Ndjson => "ndjson",
        }
    }

    const fn content_type(self) -> &'static str {
        match self {
            Self::Csv => "text/csv; charset=utf-8",
            Self::Ndjson => "application/x-ndjson",
        }
    }
}

/// Why a download stopped partway: the response is cut, so the client sees a broken download,
/// never a file that looks complete and silently stops.
#[derive(Debug, thiserror::Error)]
enum ExportError {
    #[error("list audit events for export: {0}")]
    List(#[from] AuditEventError),
    #[error("encode audit event: {0}")]
    Encode(#[from] serde_json::Error),
}

impl Handler {
    /// `GET /api/audit/export` (`Export`): 400 `invalid_param` for an unknown format or a
    /// malformed filter; otherwise 200 and the whole answer, nothing paged.
    pub async fn export(&self, query: Option<&str>) -> Response {
        let format = match common::query_value(query, "format").as_deref() {
            None | Some("" | "csv") => Format::Csv,
            Some("ndjson") => Format::Ndjson,
            Some(_) => return invalid_param("format must be csv or ndjson"),
        };
        let (mut filter, order) = match parse_filters(query) {
            Ok(parsed) => parsed,
            Err(message) => return invalid_param(message),
        };
        // Pinned to the moment the export starts: an event recorded while the batches are read
        // would otherwise shift every later offset of a newest-first export, repeating a row.
        let now = self.clock.now();
        if filter.until.is_none_or(|until| until > now) {
            filter.until = Some(now);
        }
        let page = Page {
            order,
            limit: BATCH,
            offset: 0,
        };
        // The first batch is read before anything is written, so a failing database still
        // answers with an error rather than an empty file.
        let rows = match audit_events::list_audit_events_filtered(&self.db, &filter, page).await {
            Ok(rows) => rows,
            Err(error) => return common::internal("list audit events for export", &error),
        };
        let name = format!(
            "runhold-audit-{}.{}",
            now.strftime("%Y%m%dT%H%M%SZ"),
            format.extension()
        );
        let batches = Batches {
            db: self.db.clone(),
            filter,
            page,
            format,
            next: Some(rows),
            header: format == Format::Csv,
        };
        let body = stream::unfold(batches, |mut batches| async move {
            let chunk = batches.next().await?;
            Some((chunk, batches))
        });
        let mut response = Response::new(Body::from_stream(body));
        let headers = response.headers_mut();
        if let Ok(disposition) = HeaderValue::try_from(format!("attachment; filename=\"{name}\"")) {
            headers.insert(CONTENT_DISPOSITION, disposition);
        }
        headers.insert(CACHE_CONTROL, HeaderValue::from_static("no-store"));
        headers.insert(
            CONTENT_TYPE,
            HeaderValue::from_static(format.content_type()),
        );
        response
    }
}

/// The download's body, one batch of rows at a time (`streamExport`).
struct Batches {
    db: SqlitePool,
    filter: AuditFilter,
    page: Page,
    format: Format,
    /// The batch to write next; `None` once the last one is written or a read failed.
    next: Option<Vec<AuditEvent>>,
    /// Whether the CSV header is still to be written.
    header: bool,
}

impl Batches {
    /// The next chunk of the body, `None` at its end. A batch shorter than [`BATCH`] is the
    /// last; a full one is followed by a read of the next.
    async fn next(&mut self) -> Option<Result<Bytes, ExportError>> {
        let rows = self.next.take()?;
        let mut out = Vec::new();
        if std::mem::take(&mut self.header) {
            write_record(&mut out, &COLUMNS);
        }
        for row in &rows {
            if let Err(error) = self.write(&mut out, row) {
                return Some(Err(error));
            }
        }
        if i64::try_from(rows.len()).unwrap_or(i64::MAX) >= BATCH {
            self.page.offset += BATCH;
            match audit_events::list_audit_events_filtered(&self.db, &self.filter, self.page).await
            {
                Ok(rows) => self.next = Some(rows),
                Err(error) => return Some(Err(error.into())),
            }
        }
        Some(Ok(Bytes::from(out)))
    }

    /// Appends `row` in the download's format (`exportWriter.write`).
    fn write(&self, out: &mut Vec<u8>, row: &AuditEvent) -> Result<(), ExportError> {
        let event = EventJson::of(row);
        match self.format {
            Format::Ndjson => out.extend(common::encode(&event)?),
            Format::Csv => {
                let outcome = event
                    .outcome
                    .as_ref()
                    .map(go_json::to_string)
                    .transpose()?
                    .unwrap_or_default();
                write_record(
                    out,
                    &[
                        &event.started_at,
                        event.ended_at.as_deref().unwrap_or_default(),
                        event.operation_id,
                        event.run_id.unwrap_or_default(),
                        event.trigger,
                        &cell(event.actor),
                        event.action,
                        event.result,
                        event.target_type,
                        &cell(event.target_id),
                        &cell(event.target_name.unwrap_or_default()),
                        &cell(event.node_id.unwrap_or_default()),
                        &cell(event.error_details.as_deref().unwrap_or_default()),
                        &outcome,
                    ],
                );
            }
        }
        Ok(())
    }
}

/// Keeps a free-text cell from being read as a formula (`cell`): actors, container names and
/// error text come from outside the controller, and a spreadsheet evaluates a cell starting with
/// one of these; a leading apostrophe makes it text again (OWASP, CSV injection).
fn cell(value: &str) -> String {
    match value.bytes().next() {
        Some(b'=' | b'+' | b'-' | b'@' | b'\t' | b'\r') => format!("'{value}"),
        _ => value.to_owned(),
    }
}

/// One record as Go's `csv.Writer.Write` writes it with its defaults: comma-separated, `\n`
/// line ends, and a field quoted when it holds a comma, a quote, a `\r` or a `\n`, starts with
/// a space (`unicode.IsSpace`), or is `\.`; inside quotes a quote is doubled and line breaks
/// are kept as they are.
pub(super) fn write_record(out: &mut Vec<u8>, record: &[&str]) {
    for (index, field) in record.iter().enumerate() {
        if index > 0 {
            out.push(b',');
        }
        if !needs_quotes(field) {
            out.extend_from_slice(field.as_bytes());
            continue;
        }
        out.push(b'"');
        for byte in field.bytes() {
            if byte == b'"' {
                out.push(b'"');
            }
            out.push(byte);
        }
        out.push(b'"');
    }
    out.push(b'\n');
}

/// Go's `fieldNeedsQuotes` for a comma separator.
fn needs_quotes(field: &str) -> bool {
    if field.is_empty() {
        return false;
    }
    if field == "\\." || field.contains([',', '"', '\r', '\n']) {
        return true;
    }
    field.chars().next().is_some_and(char::is_whitespace)
}
