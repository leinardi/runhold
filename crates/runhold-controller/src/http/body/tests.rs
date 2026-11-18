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

//! The capped body reader: the cap as `http.MaxBytesReader` draws it, the deadline, and a body
//! that breaks.

use std::convert::Infallible;
use std::time::Duration;

use futures_util::StreamExt as _;
use futures_util::stream;

use super::*;

fn chunked(chunks: &[&'static str]) -> Body {
    let items: Vec<Result<Bytes, Infallible>> = chunks
        .iter()
        .map(|chunk| Ok(Bytes::from_static(chunk.as_bytes())))
        .collect();
    Body::from_stream(stream::iter(items))
}

fn later() -> Instant {
    Instant::now() + Duration::from_secs(5)
}

/// A body up to the cap is read whole; one byte more is too large, whole or in chunks.
#[tokio::test]
async fn the_cap_is_maxbytesreaders() {
    let read = read_capped(Body::from("abcd"), 4, later()).await;
    assert_eq!(read, Ok(Bytes::from_static(b"abcd")));
    let read = read_capped(Body::from("abcde"), 4, later()).await;
    assert_eq!(read, Err(BodyError::TooLarge));
    let read = read_capped(chunked(&["ab", "cd"]), 4, later()).await;
    assert_eq!(read, Ok(Bytes::from_static(b"abcd")));
    let read = read_capped(chunked(&["ab", "cd", "e"]), 4, later()).await;
    assert_eq!(read, Err(BodyError::TooLarge));
    let read = read_capped(Body::empty(), 4, later()).await;
    assert_eq!(read, Ok(Bytes::new()));
}

/// A body still arriving at the deadline is cut there.
#[tokio::test(start_paused = true)]
async fn a_slow_body_times_out() {
    let items: Vec<Result<Bytes, Infallible>> = vec![Ok(Bytes::from_static(b"ab"))];
    let endless = stream::iter(items).chain(stream::pending());
    let body = Body::from_stream(endless);
    let start = Instant::now();
    let read = read_capped(body, 100, start + Duration::from_millis(200)).await;
    assert_eq!(read, Err(BodyError::TimedOut));
    assert_eq!(start.elapsed(), Duration::from_millis(200));
}

/// A body whose stream fails (the client went away) is a read error.
#[tokio::test]
async fn a_broken_body_is_a_read_error() {
    let items: Vec<Result<Bytes, std::io::Error>> = vec![
        Ok(Bytes::from_static(b"ab")),
        Err(std::io::Error::from(std::io::ErrorKind::UnexpectedEof)),
    ];
    let read = read_capped(Body::from_stream(stream::iter(items)), 100, later()).await;
    assert_eq!(read, Err(BodyError::Read));
}

/// The refusal of a body cut short closes the connection.
#[test]
fn closing_closes() {
    let response = closing(Response::new(Body::empty()));
    assert_eq!(response.headers()[CONNECTION], "close");
}
