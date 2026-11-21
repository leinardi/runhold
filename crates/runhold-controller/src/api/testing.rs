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

//! What the handler tests share: a response read whole, rows seeded with plain SQL, and the
//! bodies a Go run of the same handlers wrote over the same rows.

use http::header::CONTENT_TYPE;
use http_body_util::BodyExt as _;
use serde::Deserialize;
use serde_json::Value;
use sqlx::SqlitePool;

use super::common::Response;

pub(crate) mod resources;

/// A response read whole.
#[derive(Debug)]
pub(crate) struct Read {
    pub(crate) status: u16,
    pub(crate) content_type: String,
    pub(crate) body: String,
}

impl Read {
    /// The body as JSON.
    pub(crate) fn json(&self) -> Value {
        serde_json::from_str(&self.body)
            .unwrap_or_else(|error| panic!("body {:?}: {error}", self.body))
    }

    /// The error envelope's code.
    pub(crate) fn code(&self) -> String {
        self.json()["code"].as_str().unwrap_or_default().to_owned()
    }
}

/// Reads `response` whole.
pub(crate) async fn read(response: Response) -> Read {
    let status = response.status().as_u16();
    let content_type = response
        .headers()
        .get(CONTENT_TYPE)
        .and_then(|value| value.to_str().ok())
        .unwrap_or_default()
        .to_owned();
    let bytes = response
        .into_body()
        .collect()
        .await
        .expect("the body reads")
        .to_bytes();
    Read {
        status,
        content_type,
        body: String::from_utf8(bytes.to_vec()).expect("a UTF-8 body"),
    }
}

/// Runs each statement of `seed` on `db`.
pub(crate) async fn seed(db: &SqlitePool, seed: &[&'static str]) {
    for statement in seed {
        sqlx::query(*statement)
            .execute(db)
            .await
            .unwrap_or_else(|error| panic!("seed: {error}\n{statement}"));
    }
}

/// One request of a Go run and what Go answered it: the path, the status, the content type and
/// the body, byte for byte.
#[derive(Debug, Deserialize)]
#[serde(rename_all = "camelCase")]
pub(crate) struct GoBody {
    pub(crate) path: String,
    pub(crate) status: u16,
    pub(crate) content_type: String,
    pub(crate) body: String,
}

/// The rows of a Go run's output, one JSON object per line.
pub(crate) fn go_bodies(lines: &str) -> Vec<GoBody> {
    lines
        .lines()
        .map(|line| serde_json::from_str(line).expect("a Go body row"))
        .collect()
}

/// The path and the query of `target` (`/api/containers?limit=2`).
pub(crate) fn split_target(target: &str) -> (&str, Option<&str>) {
    match target.split_once('?') {
        Some((path, query)) => (path, Some(query)),
        None => (target, None),
    }
}

/// Asserts that `got` is what Go answered for `want`'s request.
pub(crate) fn assert_go_body(got: &Read, want: &GoBody) {
    assert_eq!(got.status, want.status, "{}: status", want.path);
    assert_eq!(
        got.content_type, want.content_type,
        "{}: content type",
        want.path
    );
    assert_eq!(got.body, want.body, "{}: body", want.path);
}
