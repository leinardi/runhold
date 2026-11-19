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
 * Adapted from bitgauge/src/handlers/drain.rs at feaeac0f5634, originally GPL-3.0-or-later, Copyright (c) 2026 Roberto Leinardi.
 */

//! The one reader of every request body a route reads (decision 3 of the M4 plan): at most the
//! route's cap, within a whole-body deadline.
//!
//! Go wraps such a body in `http.MaxBytesReader` and lets `ReadTimeout` bound the whole request.
//! Here the head has service-kit's 5 s and a body read through this reader has [`DEADLINE`]: it
//! reads at most the cap plus one byte and fails as `MaxBytesReader` does, and each route maps
//! the failure to its own Go status. A body read past its cap or its deadline closes the
//! connection ([`closing`]), as Go's `MaxBytesReader` does on the one and its read deadline on
//! the other. A route that never reads its body never calls this, and the body is ignored, as in
//! Go.

use std::time::Duration;

use axum::body::Body;
use bytes::{Bytes, BytesMut};
use http::HeaderValue;
use http::header::CONNECTION;
use http_body_util::BodyExt as _;
use tokio::time::{Instant, timeout_at};

use crate::api::common::Response;

pub mod json;

#[cfg(test)]
mod tests;

/// How long a body that is read may take to arrive, from the start of the read (Go's 30 s
/// `ReadTimeout`, which covered the head as well). A server setting: tests shorten it.
pub const DEADLINE: Duration = Duration::from_secs(30);

/// Why a body could not be read whole.
#[derive(Debug, Clone, Copy, PartialEq, Eq, thiserror::Error)]
pub enum BodyError {
    /// More than the cap arrived (Go's `*http.MaxBytesError`).
    #[error("http: request body too large")]
    TooLarge,
    /// The deadline passed before the body's end.
    #[error("i/o timeout")]
    TimedOut,
    /// The client went away or broke the framing.
    #[error("unexpected EOF")]
    Read,
}

/// Reads `body` whole, failing past `cap` bytes or at `deadline`. At most `cap + 1` bytes are
/// kept: the byte past the cap is what tells an oversized body from one that fits.
///
/// # Errors
///
/// [`BodyError`]: too large, timed out, or broken.
pub async fn read_capped(body: Body, cap: usize, deadline: Instant) -> Result<Bytes, BodyError> {
    let mut body = std::pin::pin!(body);
    let mut read = BytesMut::new();
    loop {
        let frame = match timeout_at(deadline, body.as_mut().frame()).await {
            Err(_elapsed) => return Err(BodyError::TimedOut),
            Ok(None) => return Ok(read.freeze()),
            Ok(Some(Err(_))) => return Err(BodyError::Read),
            Ok(Some(Ok(frame))) => frame,
        };
        let Ok(data) = frame.into_data() else {
            continue;
        };
        let room = cap + 1 - read.len();
        read.extend_from_slice(data.get(..room).unwrap_or(&data));
        if read.len() > cap {
            return Err(BodyError::TooLarge);
        }
    }
}

/// `response`, closing the connection after it: the unread rest of a body is never waited for.
#[must_use]
pub fn closing(mut response: Response) -> Response {
    response
        .headers_mut()
        .insert(CONNECTION, HeaderValue::from_static("close"));
    response
}
