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

//! The upgrade helper on a real loopback server: coder/websocket's refusals, the `Origin` rule
//! and the per-route read limit (`testenv/fixtures/http/websocket.json`).

use std::fmt::Write as _;
use std::time::Duration;

use futures_util::{SinkExt as _, StreamExt as _};
use tokio::sync::mpsc;
use tokio_tungstenite::tungstenite::Message;
use tokio_tungstenite::tungstenite::client::IntoClientRequest as _;
use tokio_tungstenite::tungstenite::error::{CapacityError, Error as WsError};

use super::*;
use crate::http::router::tests::fixture;
use crate::http::server::tests::serve;

/// A router whose every request is upgraded with a read limit of `limit` bytes; the socket's
/// task reports what its first read gave and closes 1009 on a message over the limit.
fn upgrading(limit: usize, tracker: TaskTracker, seen: mpsc::Sender<String>) -> axum::Router {
    axum::Router::new().fallback(move |mut request: Request<Body>| {
        let (tracker, seen) = (tracker.clone(), seen.clone());
        async move {
            accept(
                &mut request,
                Options { read_limit: limit },
                &tracker,
                move |mut socket| async move {
                    let report = match socket.next().await {
                        Some(Ok(message)) => format!("message of {} bytes", message.len()),
                        Some(Err(WsError::Capacity(CapacityError::MessageTooLong { .. }))) => {
                            let _ = socket.close(Some(read_limited(limit))).await;
                            "too long".to_owned()
                        }
                        other => format!("{other:?}"),
                    };
                    let _ = seen.send(report).await;
                },
            )
        }
    })
}

async fn plain_get(addr: std::net::SocketAddr, headers: &[(&str, &str)]) -> (u16, String) {
    use tokio::io::{AsyncReadExt as _, AsyncWriteExt as _};
    let mut stream = tokio::net::TcpStream::connect(addr)
        .await
        .expect("a connection");
    let mut head = format!("GET /x HTTP/1.1\r\nHost: {addr}\r\nConnection: close\r\n");
    for (name, value) in headers {
        let _ = write!(head, "{name}: {value}\r\n");
    }
    head.push_str("\r\n");
    stream.write_all(head.as_bytes()).await.expect("the head");
    let mut answer = String::new();
    stream
        .read_to_string(&mut answer)
        .await
        .expect("the answer");
    let status = answer
        .get(9..12)
        .and_then(|code| code.parse().ok())
        .expect("a status");
    (status, answer)
}

/// What Go answers a handshake that is not one, and a foreign `Origin` (the fixture's 426, 400 and
/// 403), the helper answers alike.
#[tokio::test]
async fn refusals_are_coder_websockets() {
    let fixture = fixture("websocket.json");
    let connect = &fixture["routes"][1];
    let tracker = TaskTracker::new();
    let (sender, _seen) = mpsc::channel(1);
    let (addr, _server) = serve(upgrading(8, tracker, sender)).await;

    let (status, answer) = plain_get(addr, &[]).await;
    assert_eq!(
        u64::from(status),
        connect["plainGetStatus"].as_u64().expect("a status")
    );
    // Go's client sent no `Connection`; this one asks for the close.
    let body = connect["plainGetBody"]
        .as_str()
        .expect("a body")
        .replace(r#"header """#, r#"header "close""#);
    assert!(answer.ends_with(&body), "{answer}");

    let handshake = [
        ("Connection", "Upgrade"),
        ("Upgrade", "websocket"),
        ("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ=="),
    ];
    let mut bad_version = handshake.to_vec();
    bad_version.push(("Sec-WebSocket-Version", "12"));
    let (status, answer) = plain_get(addr, &bad_version).await;
    assert_eq!(
        u64::from(status),
        connect["badVersionStatus"].as_u64().expect("a status")
    );
    // Header names are case-insensitive; hyper writes them in lower case.
    assert!(
        answer
            .to_ascii_lowercase()
            .contains("sec-websocket-version: 13"),
        "{answer}"
    );

    let mut foreign = handshake.to_vec();
    foreign.extend([
        ("Sec-WebSocket-Version", "13"),
        ("Origin", "http://evil.example"),
    ]);
    let (status, answer) = plain_get(addr, &foreign).await;
    assert_eq!(
        u64::from(status),
        connect["foreignOriginStatus"].as_u64().expect("a status")
    );
    assert!(
        answer.ends_with(&format!(
            "request Origin \"evil.example\" is not authorized for Host \"{addr}\"\n"
        )),
        "{answer}"
    );
}

/// A same-host `Origin` is upgraded with no extension or subprotocol answered, and the read limit
/// holds: a message at the limit is read, one past it is refused and closed 1009 naming the limit
/// plus one, as coder/websocket does.
#[tokio::test]
async fn the_read_limit_is_the_routes() {
    let fixture = fixture("websocket.json");
    let events = &fixture["routes"][0];
    assert_eq!(
        events["readLimit"].as_u64(),
        Some(DEFAULT_READ_LIMIT as u64)
    );
    assert_eq!(
        events["closeAfterAMessageOverTheLimit"],
        format!("1009 read limited at {} bytes", DEFAULT_READ_LIMIT + 1)
    );

    let tracker = TaskTracker::new();
    let (sender, mut seen) = mpsc::channel(2);
    let (addr, _server) = serve(upgrading(8, tracker.clone(), sender)).await;
    for (size, want) in [(8, "message of 8 bytes"), (9, "too long")] {
        let mut request = format!("ws://{addr}/x")
            .into_client_request()
            .expect("a request");
        request.headers_mut().insert(
            "origin",
            HeaderValue::try_from(format!("http://{addr}")).expect("a value"),
        );
        request.headers_mut().insert(
            "sec-websocket-extensions",
            HeaderValue::from_static("permessage-deflate"),
        );
        let stream = tokio::net::TcpStream::connect(addr)
            .await
            .expect("a connection");
        let (mut socket, response) = tokio_tungstenite::client_async(request, stream)
            .await
            .expect("the upgrade");
        assert!(response.headers().get("sec-websocket-extensions").is_none());
        assert!(response.headers().get("sec-websocket-protocol").is_none());
        socket
            .send(Message::text("x".repeat(size)))
            .await
            .expect("a message");
        let report = tokio::time::timeout(Duration::from_secs(5), seen.recv())
            .await
            .expect("the socket's report")
            .expect("a report");
        assert_eq!(report, want);
        if size == 9 {
            let closed = socket.next().await;
            let Some(Ok(Message::Close(Some(frame)))) = closed else {
                panic!("no close frame: {closed:?}");
            };
            assert_eq!(u16::from(frame.code), 1009);
            assert_eq!(frame.reason.as_str(), "read limited at 9 bytes");
        }
    }
    tracker.close();
    tokio::time::timeout(Duration::from_secs(5), tracker.wait())
        .await
        .expect("the socket tasks ended");
}

/// Go's `url.Parse` view of an `Origin`'s host.
#[test]
fn an_origins_host_is_its_authority() {
    assert_eq!(origin_host("http://evil.example"), "evil.example");
    assert_eq!(origin_host("https://user@host:8443/path?q#f"), "host:8443");
    assert_eq!(origin_host("evil.example"), "");
    assert_eq!(origin_host("null"), "");
    assert_eq!(origin_host("1http://x"), "");
}
