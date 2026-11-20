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

//! The export (`internal/api/audit/export_test.go`).

use jiff::SignedDuration;
use sqlx::SqlitePool;

use super::{base, event, handler, insert_raw, record};
use crate::api::testing::{Read, read, split_target};
use crate::db::testing::memory;

/// `GET target` through the export handler (`exportAudit`).
async fn export(db: &SqlitePool, target: &str) -> Read {
    let (_, query) = split_target(target);
    read(handler(db).export(query).await).await
}

/// The records of a CSV body, as Go's `csv.Reader` reads one: quoted fields with doubled quotes,
/// line breaks kept inside quotes.
fn records(body: &str) -> Vec<Vec<String>> {
    let mut records = Vec::new();
    let (mut record, mut field) = (Vec::new(), String::new());
    let mut chars = body.chars().peekable();
    let mut quoted = false;
    while let Some(next) = chars.next() {
        match (quoted, next) {
            (true, '"') if chars.peek() == Some(&'"') => {
                chars.next();
                field.push('"');
            }
            (true, '"') => quoted = false,
            (false, '"') if field.is_empty() => quoted = true,
            (false, ',') => record.push(std::mem::take(&mut field)),
            (false, '\n') => {
                record.push(std::mem::take(&mut field));
                records.push(std::mem::take(&mut record));
            }
            (_, other) => field.push(other),
        }
    }
    records
}

/// More events than one export batch reads (`exportBatch` is 500).
const TOTAL: i64 = 1203;

/// Go: `TestExport_CSVIsEveryMatchingEvent`
#[tokio::test]
async fn export_csv_is_every_matching_event() {
    let db = memory().await;
    let start = base() - SignedDuration::from_hours(1);
    for index in 0..TOTAL {
        record(
            &db,
            event(
                &format!("op-{index:04}"),
                "alice",
                "service",
                "svc-1",
                "service.restart",
                "success",
                start + SignedDuration::from_millis(index),
            ),
        )
        .await;
    }
    record(
        &db,
        event(
            "op-bob",
            "bob",
            "service",
            "svc-2",
            "service.restart",
            "success",
            start,
        ),
    )
    .await;
    let answer = export(&db, "/api/audit/export?actor=alice").await;
    assert_eq!(answer.status, 200);
    assert_eq!(answer.content_type, "text/csv; charset=utf-8");
    let response = handler(&db).export(Some("actor=alice")).await;
    let disposition = response
        .headers()
        .get("content-disposition")
        .and_then(|value| value.to_str().ok())
        .unwrap_or_default()
        .to_owned();
    assert!(
        disposition.starts_with(r#"attachment; filename="runhold-audit-"#)
            && disposition.ends_with(r#".csv""#),
        "Content-Disposition = {disposition:?}"
    );
    let rows = records(&answer.body);
    assert_eq!(
        rows[0].join(","),
        "startedAt,endedAt,operationId,runId,trigger,actor,action,result,targetType,targetId,\
         targetName,nodeId,errorDetails,outcome"
    );
    let mut seen = std::collections::BTreeSet::new();
    for row in &rows[1..] {
        assert!(
            seen.insert(row[2].clone()),
            "operation {} exported twice",
            row[2]
        );
        assert_eq!(row[5], "alice", "row {row:?} escaped the actor filter");
    }
    assert_eq!(seen.len(), usize::try_from(TOTAL).expect("a count"));
}

/// Go: `TestExport_NDJSONIsTheListShape`
#[tokio::test]
async fn export_ndjson_is_the_list_shape() {
    let db = memory().await;
    record(
        &db,
        event(
            "op-1",
            "alice",
            "service",
            "svc-1",
            "service.restart",
            "success",
            base() - SignedDuration::from_mins(2),
        ),
    )
    .await;
    record(
        &db,
        event(
            "op-2",
            "alice",
            "service",
            "svc-1",
            "service.remove",
            "failure",
            base() - SignedDuration::from_mins(1),
        ),
    )
    .await;
    let answer = export(&db, "/api/audit/export?format=ndjson&order=asc").await;
    assert_eq!(answer.status, 200);
    assert_eq!(answer.content_type, "application/x-ndjson");
    let ids: Vec<String> = answer
        .body
        .lines()
        .map(|line| {
            let event: serde_json::Value = serde_json::from_str(line)
                .unwrap_or_else(|error| panic!("line {line:?} is not JSON: {error}"));
            event["operationId"].as_str().unwrap_or_default().to_owned()
        })
        .collect();
    assert_eq!(ids, ["op-1", "op-2"], "oldest first");
}

/// Go: `TestExport_CSVNeutralizesFormulas`
#[tokio::test]
async fn export_csv_neutralizes_formulas() {
    let db = memory().await;
    record(
        &db,
        event(
            "op-1",
            r#"=HYPERLINK("http://x")"#,
            "container",
            "+cmd",
            "container.restart",
            "success",
            base() - SignedDuration::from_mins(1),
        ),
    )
    .await;
    let rows = records(&export(&db, "/api/audit/export").await.body);
    assert_eq!(rows[1][5], r#"'=HYPERLINK("http://x")"#, "{:?}", rows[1]);
    assert_eq!(rows[1][9], "'+cmd", "{:?}", rows[1]);
}

/// Go: `TestExport_RedactsStoredCredentials`
#[tokio::test]
async fn export_redacts_stored_credentials() {
    let db = memory().await;
    insert_raw(
        &db,
        "op-raw",
        "Cannot connect to the Docker daemon at tcp://user:secret@host:2376",
        "",
    )
    .await;
    for format in ["csv", "ndjson"] {
        let body = export(&db, &format!("/api/audit/export?format={format}"))
            .await
            .body;
        assert!(
            !body.contains("secret") && body.contains("tcp://***@host:2376"),
            "{format} export = {body:?}"
        );
    }
}

/// Go: `TestExport_RejectsAnUnknownFormatOrFilter`
#[tokio::test]
async fn export_rejects_an_unknown_format_or_filter() {
    let db = memory().await;
    for target in [
        "/api/audit/export?format=xml".to_owned(),
        "/api/audit/export?since=yesterday".to_owned(),
        format!("/api/audit/export?q={}", "x".repeat(201)),
    ] {
        assert_eq!(export(&db, &target).await.status, 400, "{target}");
    }
}

/// Go: `TestExport_HonorsTheSearch`
#[tokio::test]
async fn export_honors_the_search() {
    let db = memory().await;
    record(
        &db,
        event(
            "op-1",
            "alice",
            "container",
            "3f9c2a71be04",
            "container.restart",
            "success",
            base(),
        ),
    )
    .await;
    record(
        &db,
        event(
            "op-2",
            "bob",
            "container",
            "77aa01bb02cc",
            "container.stop",
            "failure",
            base(),
        ),
    )
    .await;
    let answer = export(&db, "/api/audit/export?q=77aa01").await;
    assert_eq!(answer.status, 200);
    let rows = records(&answer.body);
    assert_eq!(rows.len(), 2, "the header and op-2: {rows:?}");
    assert_eq!(rows[1][2], "op-2");
}

/// The quoting of Go's `csv.Writer` on the fields its rules single out (a Go run of
/// `csv.Writer.Write` over the same record).
#[test]
fn records_are_quoted_as_go_s_csv_writer_quotes_them() {
    let mut out = Vec::new();
    super::super::export::write_record(
        &mut out,
        &[
            "",
            "plain",
            "a,b",
            "say \"hi\"",
            "one\ntwo",
            "cr\rhere",
            " lead",
            "\u{a0}nbsp",
            "\\.",
        ],
    );
    assert_eq!(
        String::from_utf8(out).expect("UTF-8"),
        ",plain,\"a,b\",\"say \"\"hi\"\"\",\"one\ntwo\",\"cr\rhere\",\" lead\",\"\u{a0}nbsp\",\"\\.\"\n"
    );
}
