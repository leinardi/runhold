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

//! The server on a real loopback socket: decision 3's ignored-body case, the shutdown step, and
//! the listener as Go's `net.Listen` binds `server.addr`.

use std::net::SocketAddr;

use tokio::io::{AsyncReadExt as _, AsyncWriteExt as _};
use tokio::net::TcpStream;

use super::*;
use crate::http::router::TableOptions;
use crate::http::router::tests::open_router;

/// A server on a loopback port serving `router`, drained within one second.
pub(crate) async fn serve(router: axum::Router) -> (SocketAddr, HttpServer) {
    let listener = listen("127.0.0.1:0").await.expect("a listener");
    let addr = listener.local_addr().expect("an address");
    let server = HttpServer::start(listener, router, config(Duration::from_secs(1)));
    (addr, server)
}

/// Reads until the peer closes or `limit` passes; whether it closed, and what it sent.
async fn read_to_close(stream: &mut TcpStream, limit: Duration) -> (bool, String) {
    let mut received = Vec::new();
    let mut buffer = [0_u8; 4096];
    let deadline = Instant::now() + limit;
    loop {
        match timeout_at(deadline, stream.read(&mut buffer)).await {
            Err(_) => return (false, String::from_utf8_lossy(&received).into_owned()),
            Ok(Ok(0) | Err(_)) => return (true, String::from_utf8_lossy(&received).into_owned()),
            Ok(Ok(read)) => received.extend_from_slice(buffer.get(..read).unwrap_or_default()),
        }
    }
}

/// One raw request on a fresh connection to a server on the open router: what came back, read to
/// the close or two seconds.
async fn exchange(raw: &str) -> (bool, String) {
    let (addr, _server) = serve(open_router(&TableOptions::default())).await;
    let mut stream = TcpStream::connect(addr).await.expect("a connection");
    stream.write_all(raw.as_bytes()).await.expect("the request");
    read_to_close(&mut stream, Duration::from_secs(2)).await
}

/// `net/http`'s own `Host` checks (`readRequest`), answered before any handler as a Go 1.26 run
/// over raw TCP answers them: an HTTP/1.1 request with no `Host`, with two, or with one that is
/// not a valid host is a 400 whose reason phrase and body name why (two `Host`s name nothing),
/// and the connection closes. An empty `Host`, a bracketed IPv6 host and an HTTP/1.0 request
/// with none reach the router, as in Go.
#[tokio::test]
async fn the_host_header_is_checked_as_net_http_checks_it() {
    for (raw, status) in [
        (
            "GET /healthz HTTP/1.1\r\n\r\n",
            "HTTP/1.1 400 Bad Request: missing required Host header\r\n",
        ),
        (
            "GET http://x/healthz HTTP/1.1\r\n\r\n",
            "HTTP/1.1 400 Bad Request: missing required Host header\r\n",
        ),
        (
            "GET /healthz HTTP/1.1\r\nHost: a\r\nHost: b\r\n\r\n",
            "HTTP/1.1 400 Bad Request\r\n",
        ),
        (
            "GET /healthz HTTP/1.1\r\nHost: a b\r\n\r\n",
            "HTTP/1.1 400 Bad Request: malformed Host header\r\n",
        ),
        (
            "GET /healthz HTTP/1.1\r\nHost: a/b\r\n\r\n",
            "HTTP/1.1 400 Bad Request: malformed Host header\r\n",
        ),
        (
            "GET /healthz HTTP/1.1\r\nHost: a\"b\r\n\r\n",
            "HTTP/1.1 400 Bad Request: malformed Host header\r\n",
        ),
    ] {
        let (closed, answer) = exchange(raw).await;
        assert!(answer.starts_with(status), "{raw:?}: {answer:?}");
        let text = status
            .strip_prefix("HTTP/1.1 ")
            .and_then(|line| line.strip_suffix("\r\n"))
            .expect("a status line");
        assert!(
            answer.ends_with(&format!("\r\n\r\n{text}")),
            "{raw:?}: {answer:?}"
        );
        assert!(
            answer.contains("\r\ncontent-type: text/plain; charset=utf-8\r\n")
                && answer.contains("\r\nconnection: close\r\n"),
            "{raw:?}: {answer:?}"
        );
        assert!(
            !answer.contains("x-content-type-options"),
            "{raw:?}: {answer:?}"
        );
        assert!(closed, "{raw:?}: the connection stayed open");
    }
    for raw in [
        "GET /healthz HTTP/1.1\r\nHost:\r\nConnection: close\r\n\r\n",
        "GET /healthz HTTP/1.1\r\nHost: [::1]:80\r\nConnection: close\r\n\r\n",
        "GET /healthz HTTP/1.0\r\n\r\n",
    ] {
        let (_, answer) = exchange(raw).await;
        assert!(answer.starts_with("HTTP/1."), "{raw:?}: {answer:?}");
        assert!(answer.contains(" 200 OK\r\n"), "{raw:?}: {answer:?}");
    }
}

/// `OPTIONS *` is answered by `net/http` itself (`globalOptionsHandler`): 200 with an empty
/// body and `Content-Length: 0`, none of the router's headers; without a `Host` it is the
/// missing-host 400 first.
#[tokio::test]
async fn options_asterisk_is_net_http_s_own_answer() {
    let (_, answer) = exchange("OPTIONS * HTTP/1.1\r\nHost: x\r\nConnection: close\r\n\r\n").await;
    assert!(answer.starts_with("HTTP/1.1 200 OK\r\n"), "{answer:?}");
    assert!(answer.contains("\r\ncontent-length: 0\r\n"), "{answer:?}");
    assert!(answer.ends_with("\r\n\r\n"), "{answer:?}");
    assert!(!answer.contains("x-content-type-options"), "{answer:?}");
    let (_, refused) = exchange("OPTIONS * HTTP/1.1\r\n\r\n").await;
    assert!(
        refused.starts_with("HTTP/1.1 400 Bad Request: missing required Host header\r\n"),
        "{refused:?}"
    );
}

/// A CONNECT needs no `Host` (`readRequest` exempts it) and reaches the router, which routes its
/// empty path as `/`, as chi does: the answer to `GET /` (the SPA's index, or Go's plain 404 on a
/// build without one), never the router's JSON 404 for an unknown path.
#[tokio::test]
async fn connect_needs_no_host_and_routes_as_the_root() {
    let services = crate::api::Services::for_tests(
        crate::db::testing::memory().await,
        crate::http::body::DEADLINE,
    );
    let router = crate::http::router::App::new(
        crate::http::router::route_table(&TableOptions::default()),
        crate::http::auth::Authenticator::None,
        services,
    )
    .into_router();
    let (addr, _server) = serve(router).await;
    let mut stream = TcpStream::connect(addr).await.expect("a connection");
    stream
        .write_all(b"CONNECT 127.0.0.1:22 HTTP/1.1\r\n\r\n")
        .await
        .expect("the request");
    let (_, answer) = read_to_close(&mut stream, Duration::from_secs(2)).await;
    let mut root = TcpStream::connect(addr).await.expect("a connection");
    root.write_all(b"GET / HTTP/1.1\r\nHost: x\r\nConnection: close\r\n\r\n")
        .await
        .expect("the request");
    let (_, index) = read_to_close(&mut root, Duration::from_secs(2)).await;
    let status = |text: &str| text.lines().next().unwrap_or_default().to_owned();
    assert_eq!(status(&answer), status(&index), "{answer:?}");
    assert!(!answer.contains("\"not_found\""), "{answer:?}");
}

/// Decision 3, the ignored body: `GET /healthz` declaring a 1 MiB body and sending none is
/// answered at once, and the server closes the connection within service-kit's linger (500 ms)
/// rather than waiting for the body.
#[tokio::test]
async fn an_ignored_body_is_never_waited_for() {
    let (addr, server) = serve(open_router(&TableOptions::default())).await;
    let mut stream = TcpStream::connect(addr).await.expect("a connection");
    stream
        .write_all(b"GET /healthz HTTP/1.1\r\nHost: x\r\nContent-Length: 1048576\r\n\r\n")
        .await
        .expect("the head is sent");
    let start = Instant::now();
    let mut buffer = [0_u8; 1024];
    let read = timeout_at(start + Duration::from_millis(500), stream.read(&mut buffer))
        .await
        .expect("the answer does not wait for the body")
        .expect("a read");
    let head = String::from_utf8_lossy(buffer.get(..read).unwrap_or_default()).into_owned();
    assert!(head.starts_with("HTTP/1.1 200 OK\r\n"), "{head}");
    let (closed, _) = read_to_close(&mut stream, Duration::from_millis(1500)).await;
    assert!(closed, "the connection was kept open for the unread body");
    assert!(start.elapsed() < Duration::from_millis(1500));
    server
        .shutdown(Instant::now() + Duration::from_secs(1))
        .await
        .expect("a clean shutdown");
}

/// Decision 3, the ignored body, on the one write route that reads none: `POST
/// /api/_debug/audit` declaring a 1 MiB body and sending none records its event and answers 201
/// at once, and the connection is closed rather than kept for the body.
#[tokio::test]
async fn an_ignored_body_on_the_debug_audit_write_is_never_waited_for() {
    use crate::api::Services;
    use crate::http::auth::Authenticator;
    use crate::http::router::{App, route_table};
    let db = crate::db::testing::memory().await;
    let options = TableOptions {
        debug_endpoints: true,
        metrics_path: None,
    };
    let router = crate::http::router::tests::checked(App::new(
        route_table(&options),
        Authenticator::None,
        Services::for_tests(db.clone(), crate::http::body::DEADLINE),
    ));
    let (addr, server) = serve(router).await;
    let mut stream = TcpStream::connect(addr).await.expect("a connection");
    stream
        .write_all(
            b"POST /api/_debug/audit HTTP/1.1\r\nHost: x\r\nContent-Type: application/json\r\n\
              Content-Length: 1048576\r\n\r\n",
        )
        .await
        .expect("the head is sent");
    let start = Instant::now();
    let mut buffer = [0_u8; 1024];
    let read = timeout_at(start + Duration::from_millis(500), stream.read(&mut buffer))
        .await
        .expect("the answer does not wait for the body")
        .expect("a read");
    let head = String::from_utf8_lossy(buffer.get(..read).unwrap_or_default()).into_owned();
    assert!(head.starts_with("HTTP/1.1 201 Created\r\n"), "{head}");
    let (closed, _) = read_to_close(&mut stream, Duration::from_millis(1500)).await;
    assert!(closed, "the connection was kept open for the unread body");
    assert!(start.elapsed() < Duration::from_millis(1500));
    let rows = crate::db::repo::audit_events::list_audit_events(&db, 10, 0)
        .await
        .expect("the log reads");
    assert_eq!(rows.len(), 1, "the event was recorded");
    server
        .shutdown(Instant::now() + Duration::from_secs(1))
        .await
        .expect("a clean shutdown");
}

/// The server's settings are difference 7's.
#[test]
fn the_settings_are_difference_sevens() {
    let settings = config(Duration::from_secs(25));
    assert_eq!(settings.header_read_timeout, Duration::from_secs(5));
    assert_eq!(settings.write_stall_timeout, Duration::from_secs(30));
    assert_eq!(settings.max_headers, Some(100));
    assert_eq!(settings.max_header_size, Some(16 * 1024));
    assert!(settings.upgrades);
    assert_eq!(super::super::body::DEADLINE, Duration::from_secs(30));
}

/// Shutdown closes an idle connection at once and returns.
#[tokio::test]
async fn shutdown_closes_idle_connections() {
    let (addr, server) = serve(open_router(&TableOptions::default())).await;
    let mut stream = TcpStream::connect(addr).await.expect("a connection");
    stream
        .write_all(b"GET /readyz HTTP/1.1\r\nHost: x\r\n\r\n")
        .await
        .expect("a request");
    let mut buffer = [0_u8; 1024];
    let read = stream.read(&mut buffer).await.expect("an answer");
    assert!(read > 0);
    server
        .shutdown(Instant::now() + Duration::from_secs(2))
        .await
        .expect("drained");
    let (closed, _) = read_to_close(&mut stream, Duration::from_secs(1)).await;
    assert!(closed);
    assert!(TcpStream::connect(addr).await.is_err(), "still listening");
}

/// A request still in flight at the shutdown deadline is cut there, and the step says so: the
/// handler never answers, the drain bound is far later, and the connection still closes right
/// after the deadline (finding 116, difference 23).
#[tokio::test]
async fn shutdown_cuts_at_its_deadline() {
    let (entered, mut handler_entered) = tokio::sync::mpsc::channel::<()>(1);
    let router = axum::Router::new().fallback(move || {
        let entered = entered.clone();
        async move {
            let _ = entered.send(()).await;
            std::future::pending::<&'static str>().await
        }
    });
    let listener = listen("127.0.0.1:0").await.expect("a listener");
    let addr = listener.local_addr().expect("an address");
    // A drain bound far past the step's deadline: only the step's cut can close the connection
    // in time.
    let server = HttpServer::start(listener, router, config(Duration::from_secs(30)));
    let mut stream = TcpStream::connect(addr).await.expect("a connection");
    stream
        .write_all(b"GET /hang HTTP/1.1\r\nHost: x\r\n\r\n")
        .await
        .expect("a request");
    tokio::time::timeout(Duration::from_secs(5), handler_entered.recv())
        .await
        .expect("the handler runs")
        .expect("entered");

    let start = Instant::now();
    let deadline = start + Duration::from_millis(200);
    let (result, (closed, received)) = tokio::join!(
        server.shutdown(deadline),
        read_to_close(&mut stream, Duration::from_secs(5)),
    );
    let closed_after = start.elapsed();
    assert!(matches!(result, Err(StepError::TimedOut)), "{result:?}");
    assert!(closed, "the connection outlived the shutdown");
    assert!(
        received.is_empty(),
        "the hung request was answered: {received}"
    );
    assert!(
        closed_after >= Duration::from_millis(200) && closed_after < Duration::from_millis(450),
        "closed {closed_after:?} after the shutdown began, not at its 200 ms deadline"
    );
}

/// Every shape of `server.addr` Go's `net.Listen` takes.
#[tokio::test]
async fn addresses_of_every_listen_shape() {
    let parsed = |list: &[&str]| -> Vec<SocketAddr> {
        list.iter()
            .map(|address| address.parse().expect("an address"))
            .collect()
    };
    for (text, want) in [
        (":8080", &["[::]:8080", "0.0.0.0:8080"][..]),
        ("0.0.0.0:8080", &["[::]:8080", "0.0.0.0:8080"][..]),
        ("[::]:8080", &["[::]:8080", "0.0.0.0:8080"][..]),
        ("[::ffff:0.0.0.0]:8080", &["[::]:8080", "0.0.0.0:8080"][..]),
        ("[::ffff:192.0.2.1]:8080", &["192.0.2.1:8080"][..]),
        ("192.168.1.10:8080", &["192.168.1.10:8080"][..]),
        ("[fd00::5]:8080", &["[fd00::5]:8080"][..]),
        ("[fe80::1%7]:8080", &["[fe80::1%7]:8080"][..]),
        (":http", &["[::]:80", "0.0.0.0:80"][..]),
        (":HTTPS", &["[::]:443", "0.0.0.0:443"][..]),
        (":", &["[::]:0", "0.0.0.0:0"][..]),
        ("localhost:8080", &["127.0.0.1:8080"][..]),
    ] {
        let got: Vec<SocketAddr> = addresses(text)
            .await
            .expect(text)
            .into_iter()
            .map(|candidate| candidate.address)
            .collect();
        assert_eq!(got, parsed(want), "{text}");
    }
    for (text, want) in [
        ("8080", "listen tcp: address 8080: missing port in address"),
        (
            "::1:8080",
            "listen tcp: address ::1:8080: too many colons in address",
        ),
        (":70000", "listen tcp: address 70000: invalid port"),
        (
            ":no-such-service",
            "listen tcp: lookup tcp/no-such-service: unknown port",
        ),
        (
            "[::1:8080",
            "listen tcp: address [::1:8080: missing ']' in address",
        ),
        (
            "[::1]x:8080",
            "listen tcp: address [::1]x:8080: missing port in address",
        ),
        (
            "a]:8080",
            "listen tcp: address a]:8080: unexpected ']' in address",
        ),
    ] {
        let error = listen(text).await.expect_err(text);
        assert_eq!(error.to_string(), want);
    }
}

/// A wildcard listener takes IPv4 connections too.
#[tokio::test]
async fn a_wildcard_listener_is_dual_stack() {
    let listener = listen(":0").await.expect("a listener");
    let address = listener.local_addr().expect("an address");
    assert!(address.is_ipv6(), "{address}");
    let accepted = tokio::spawn(async move { listener.accept().await.map(|(_, peer)| peer) });
    let _stream = TcpStream::connect(SocketAddr::from(([127, 0, 0, 1], address.port())))
        .await
        .expect("an IPv4 connection");
    let peer = accepted.await.expect("the accept").expect("a peer");
    assert!(peer.ip().to_canonical().is_loopback(), "{peer}");
}

/// A taken port is the error, without falling back.
#[tokio::test]
async fn a_taken_port_is_refused() {
    let taken = listen("127.0.0.1:0").await.expect("a listener");
    let port = taken.local_addr().expect("an address").port();
    let error = listen(&format!("127.0.0.1:{port}"))
        .await
        .expect_err("the port is taken");
    assert_eq!(
        error.to_string(),
        format!("listen tcp 127.0.0.1:{port}: bind: address already in use")
    );
}

/// Decision 3, the slow body: `POST /api/stream/tickets` declaring 100 bytes and sending 10 is
/// answered 400 `invalid_body` once the body deadline passes, as Go's read deadline ends the
/// decode, and the connection is closed after the answer rather than waited on.
#[tokio::test]
async fn a_slow_ticket_body_is_refused_at_the_deadline_then_closed() {
    let deadline = Duration::from_millis(300);
    let services = crate::api::Services::for_tests(crate::db::testing::memory().await, deadline);
    let app = crate::http::router::App::new(
        crate::http::router::route_table(&TableOptions::default()),
        crate::http::auth::Authenticator::None,
        services,
    );
    let (addr, server) = serve(crate::http::router::tests::checked(app)).await;
    let mut stream = TcpStream::connect(addr).await.expect("a connection");
    stream
        .write_all(
            b"POST /api/stream/tickets HTTP/1.1\r\nHost: x\r\nContent-Type: application/json\r\n\
              Content-Length: 100\r\n\r\n{\"route\":",
        )
        .await
        .expect("the head and 10 bytes are sent");
    let start = Instant::now();
    let (closed, received) = read_to_close(&mut stream, Duration::from_secs(3)).await;
    assert!(start.elapsed() >= deadline, "answered before the deadline");
    assert!(
        received.starts_with("HTTP/1.1 400 Bad Request\r\n"),
        "{received}"
    );
    assert!(received.contains("\"code\":\"invalid_body\""), "{received}");
    assert!(
        received
            .to_ascii_lowercase()
            .contains("cache-control: no-store"),
        "{received}"
    );
    assert!(closed, "the connection was kept open after the answer");
    server
        .shutdown(Instant::now() + Duration::from_secs(1))
        .await
        .expect("a clean shutdown");
}
