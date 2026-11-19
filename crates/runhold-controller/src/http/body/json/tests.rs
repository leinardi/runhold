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

//! The JSON body reader against Go's decoder: every row of `testenv/fixtures/http/json-bodies.json`
//! (a Go run of `json.Decoder` over `http.MaxBytesReader`), read whole and in small pieces.

use std::convert::Infallible;
use std::time::Duration;

use bytes::Bytes;
use futures_util::{StreamExt as _, stream};
use serde_json::Value;

use super::*;
use crate::http::router::tests::fixture;

/// The enrollment body's fields, in `enrollRequest`'s order.
const ENROLL: [&str; 5] = ["hostname", "os", "arch", "engineVersion", "swarmRole"];
/// The ticket request's fields.
const TICKET: [&str; 3] = ["route", "containerId", "sessionId"];
const CAP: usize = 4096;

fn later() -> Instant {
    Instant::now() + Duration::from_secs(5)
}

/// A row's body: its bytes in hex when Go could not write them as text, else the case's prefix,
/// repeated part and suffix.
pub(crate) fn body_of(row: &Value) -> Vec<u8> {
    if let Some(hex) = row["hex"].as_str() {
        return (0..hex.len())
            .step_by(2)
            .map(|index| u8::from_str_radix(&hex[index..index + 2], 16).expect("hex"))
            .collect();
    }
    let case = &row["case"];
    let count = usize::try_from(case["count"].as_u64().unwrap_or_default()).expect("a count");
    let mut body = case["prefix"].as_str().unwrap_or_default().to_owned();
    body.push_str(&case["repeat"].as_str().unwrap_or_default().repeat(count));
    body.push_str(case["suffix"].as_str().unwrap_or_default());
    body.into_bytes()
}

fn pieces(body: &[u8], size: usize) -> Body {
    let items: Vec<Result<Bytes, Infallible>> = body
        .chunks(size.max(1))
        .map(|chunk| Ok(Bytes::copy_from_slice(chunk)))
        .collect();
    Body::from_stream(stream::iter(items))
}

/// What Go's decoder made of a row, as `decode` and `fields` (or `ticket` and `ticketFields`)
/// record it.
fn expected<const N: usize>(
    row: &Value,
    outcome: &str,
    fields_key: &str,
    names: [&str; N],
) -> Result<[String; N], JsonBodyError> {
    match row[outcome].as_str().expect("an outcome") {
        "too_large" => Err(JsonBodyError::TooLarge),
        "invalid" => Err(JsonBodyError::Invalid),
        _ => Ok(names.map(|name| row[fields_key][name].as_str().expect("a field").to_owned())),
    }
}

async fn decoded<const N: usize>(
    body: Body,
    names: [&str; N],
) -> Result<[String; N], JsonBodyError> {
    let read = read_value(body, CAP, later()).await;
    let fields = decode_strings(&read.value?, names)?;
    Ok(fields.map(Option::unwrap_or_default))
}

/// Every row decodes as Go decoded it, into the enrollment fields and into the ticket fields,
/// whether the body arrives whole or a few bytes at a time.
#[tokio::test]
async fn read_value_decodes_every_body_as_go_does() {
    let fixture = fixture("json-bodies.json");
    let rows = fixture["rows"].as_array().expect("rows");
    assert!(rows.len() > 100, "the fixture's rows");
    for row in rows {
        let body = body_of(row);
        let label = String::from_utf8_lossy(&body[..body.len().min(60)]).into_owned();
        let enroll = expected(row, "decode", "fields", ENROLL);
        // The ticket handler answers 400 to a body too large, as to any other.
        let ticket = match row["ticket"].as_str() {
            Some("ok") => Ok(TICKET.map(|name| {
                row["ticketFields"][name]
                    .as_str()
                    .expect("a field")
                    .to_owned()
            })),
            _ => Err(JsonBodyError::Invalid),
        };
        for size in [body.len(), 7, 1] {
            assert_eq!(
                decoded(pieces(&body, size), ENROLL).await,
                enroll,
                "{label} in {size}-byte pieces"
            );
            let got = decoded(pieces(&body, size), TICKET)
                .await
                .map_err(|_| JsonBodyError::Invalid);
            assert_eq!(got, ticket, "ticket {label} in {size}-byte pieces");
        }
    }
}

/// A body the decoder has settled is answered without waiting for the rest: a syntax error or
/// trailing data as soon as it arrives.
#[tokio::test(start_paused = true)]
async fn read_value_answers_as_soon_as_the_answer_is_settled() {
    let stalled = |head: &'static str| {
        let first = stream::iter([Ok::<_, Infallible>(Bytes::from_static(head.as_bytes()))]);
        Body::from_stream(first.chain(stream::pending()))
    };
    for (head, want) in [
        ("{} x", Err(JsonBodyError::Invalid)),
        ("{\"a\" 1", Err(JsonBodyError::Invalid)),
        (
            "{\"route\":\"events\"}}",
            Ok(b"{\"route\":\"events\"}".to_vec()),
        ),
    ] {
        let start = Instant::now();
        let read = read_value(stalled(head), CAP, later()).await;
        assert_eq!(read.value, want, "{head}");
        assert!(!read.close, "{head}");
        assert_eq!(Instant::now(), start, "{head}: answered without waiting");
    }
}

/// A body that stalls inside the value, or after it with only white space, is read until the
/// deadline: inside the value it is refused, after it the value stands (Go's `More()` reports
/// no more on a read error); either way the connection closes.
#[tokio::test(start_paused = true)]
async fn read_value_stalled_body_waits_for_the_deadline() {
    let stalled = |head: &'static str| {
        let first = stream::iter([Ok::<_, Infallible>(Bytes::from_static(head.as_bytes()))]);
        Body::from_stream(first.chain(stream::pending()))
    };
    let deadline = Instant::now() + Duration::from_secs(30);
    let read = read_value(stalled("{\"route\":"), CAP, deadline).await;
    assert_eq!(read.value, Err(JsonBodyError::Invalid));
    assert!(read.close);
    assert_eq!(Instant::now(), deadline);

    let deadline = Instant::now() + Duration::from_secs(30);
    let read = read_value(stalled("{} \n"), CAP, deadline).await;
    assert_eq!(read.value, Ok(b"{}".to_vec()));
    assert!(read.close);
}

/// The cap closes the connection; a body that ends does not.
#[tokio::test]
async fn read_value_closes_only_past_the_cap() {
    let read = read_value(Body::from("{}"), 4, later()).await;
    assert_eq!(read.value, Ok(b"{}".to_vec()));
    assert!(!read.close);
    let read = read_value(Body::from("{\"a\":\"bc\"}"), 4, later()).await;
    assert_eq!(read.value, Err(JsonBodyError::TooLarge));
    assert!(read.close);
}
