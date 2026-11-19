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

//! The event stream and the subscribe messages (`internal/api/stream/handler_test.go`).

use std::net::SocketAddr;

use serde_json::Value;
use tokio::net::TcpStream;
use tokio_tungstenite::tungstenite::client::IntoClientRequest as _;
use tokio_tungstenite::{WebSocketStream, client_async};

use super::*;
use crate::eventbus::EventType;
use crate::http::server::HttpServer;
use crate::http::server::tests::serve;

type Client = WebSocketStream<TcpStream>;

const WAIT: Duration = Duration::from_secs(5);

/// A server answering every request with `events`' upgrade.
async fn events_server(events: &Events) -> (SocketAddr, HttpServer) {
    let events = events.clone();
    let router = axum::Router::new().fallback(move |mut request: Request<Body>| {
        let events = events.clone();
        async move { events.connect(&mut request) }
    });
    serve(router).await
}

async fn dial(addr: SocketAddr) -> Client {
    let stream = TcpStream::connect(addr).await.expect("a connection");
    let request = format!("ws://{addr}/api/stream/events")
        .into_client_request()
        .expect("a request");
    client_async(request, stream).await.expect("an upgrade").0
}

/// The next text message, failing after [`WAIT`].
async fn next_text(client: &mut Client) -> String {
    loop {
        match timeout(WAIT, client.next()).await {
            Ok(Some(Ok(Message::Text(text)))) => return text.as_str().to_owned(),
            Ok(Some(Ok(_))) => {}
            other => panic!("expected a text message, got {other:?}"),
        }
    }
}

/// The close frame the server sends, failing after [`WAIT`].
async fn close_frame(client: &mut Client) -> Option<CloseFrame> {
    loop {
        match timeout(WAIT, client.next()).await {
            Ok(Some(Ok(Message::Close(frame)))) => return frame,
            Ok(Some(Ok(_))) => {}
            Ok(None | Some(Err(_))) => return None,
            Err(elapsed) => panic!("the server did not close: {elapsed}"),
        }
    }
}

fn quiet_events(bus: &Bus) -> Events {
    Events::with_heartbeat(
        bus.clone(),
        crate::hub::testing::test_clock(),
        Duration::from_secs(3600),
    )
}

/// Go: `TestEventsHandler_DeliversBusEvent`
#[tokio::test]
async fn events_handler_delivers_bus_event() {
    let bus = Bus::new();
    let events = quiet_events(&bus);
    let (addr, _server) = events_server(&events).await;
    let mut client = dial(addr).await;
    crate::hub::testing::wait_for(WAIT, "the handler to subscribe to the bus", || {
        bus.subscriber_count() > 0
    })
    .await;
    let event = Event::new(EventType::InventoryUpdated, "hello");
    bus.publish(&event);
    let text = next_text(&mut client).await;
    let mut want = event.to_json().expect("an event");
    want.push(b'\n');
    assert_eq!(
        text.as_bytes(),
        want,
        "json.Marshal of the event, then wsjson's newline"
    );
    let got: Value = serde_json::from_str(&text).expect("JSON");
    assert_eq!(got["type"], EventType::InventoryUpdated.as_str());
}

/// Go: `TestEventsHandler_ContextCancel_ClosesConnection`. Go closes the test server, which ends
/// its hijacked connections; here the handler's streams are closed, which is what that ends.
#[tokio::test]
async fn events_handler_context_cancel_closes_connection() {
    let bus = Bus::new();
    let events = quiet_events(&bus);
    let (addr, _server) = events_server(&events).await;
    let mut client = dial(addr).await;
    crate::hub::testing::wait_for(WAIT, "the subscription", || bus.subscriber_count() > 0).await;
    events.close_all();
    let read = timeout(WAIT, async {
        loop {
            match client.next().await {
                Some(Ok(Message::Text(_))) => return true,
                Some(Ok(_)) => {}
                None | Some(Err(_)) => return false,
            }
        }
    })
    .await
    .expect("the read ends");
    assert!(!read, "expected the read to fail after the server closed");
    crate::hub::testing::wait_for(WAIT, "the unsubscribe", || bus.subscriber_count() == 0).await;
}

/// Go: `TestEventsHandler_BeatsEvenOnAQuietStream`
#[tokio::test]
async fn events_handler_beats_even_on_a_quiet_stream() {
    let events = Events::with_heartbeat(
        Bus::new(),
        crate::hub::testing::test_clock(),
        Duration::from_millis(20),
    );
    let (addr, _server) = events_server(&events).await;
    let mut client = dial(addr).await;
    let text = next_text(&mut client).await;
    assert!(text.ends_with('\n'), "{text:?}");
    let beat: Value = serde_json::from_str(&text).expect("JSON");
    assert_eq!(beat["type"], "stream.heartbeat");
    let ts = beat["ts"].as_str().expect("a timestamp");
    assert!(
        ts.starts_with("2026-11-18T10:00:") && ts.ends_with('Z'),
        "{ts}"
    );
}

/// Go: `TestHeartbeatInterval_IsWhatTheStatusEndpointAdvertises`
#[test]
fn heartbeat_interval_is_what_the_status_endpoint_advertises() {
    assert_eq!(HEARTBEAT_INTERVAL, Duration::from_secs(15), "D7");
}

/// A subscriber that falls behind by more than the bus queue and the connection's backlog is
/// closed 1008 `connection_lagging`, as Go's fan-out closes it.
#[tokio::test]
async fn a_lagging_connection_is_closed_as_a_policy_violation() {
    let bus = Bus::new();
    let events = quiet_events(&bus);
    let (addr, _server) = events_server(&events).await;
    let mut client = dial(addr).await;
    crate::hub::testing::wait_for(WAIT, "the subscription", || bus.subscriber_count() > 0).await;
    let large = "x".repeat(64 << 10);
    // The client reads nothing, so the socket's buffers, then the backlog, then the queue fill.
    for _ in 0..4096 {
        bus.publish(&Event::new(EventType::InventoryUpdated, large.clone()));
        if bus.subscriber_count() == 0 {
            break;
        }
        tokio::task::yield_now().await;
    }
    let frame = close_frame(&mut client).await.expect("a close frame");
    assert_eq!(frame.code, CloseCode::Policy);
    assert_eq!(frame.reason.as_str(), CONNECTION_LAGGING);
}

/// A message `json.Unmarshal` refuses closes the stream 1007, as `wsjson.Read` closes it; a
/// subscribe message it accepts changes nothing.
#[tokio::test]
async fn a_message_go_cannot_unmarshal_closes_the_stream() {
    let bus = Bus::new();
    let events = quiet_events(&bus);
    let (addr, _server) = events_server(&events).await;
    let mut client = dial(addr).await;
    client
        .send(Message::text(r#"{"type":"subscribe","channels":["a"]}"#))
        .await
        .expect("a send");
    crate::hub::testing::wait_for(WAIT, "the subscription", || bus.subscriber_count() > 0).await;
    let event = Event::new(EventType::InventoryUpdated, "still open");
    bus.publish(&event);
    assert!(next_text(&mut client).await.contains("still open"));
    client
        .send(Message::text(r#"{"channels":"x"}"#))
        .await
        .expect("a send");
    let frame = close_frame(&mut client).await.expect("a close frame");
    assert_eq!(frame.code, CloseCode::Invalid);
    assert_eq!(frame.reason.as_str(), "failed to unmarshal JSON");
}

/// A message over coder/websocket's default read limit closes the stream 1009.
#[tokio::test]
async fn a_message_over_the_read_limit_closes_the_stream() {
    let events = quiet_events(&Bus::new());
    let (addr, _server) = events_server(&events).await;
    let mut client = dial(addr).await;
    let message = format!(r#"{{"type":"{}"}}"#, "x".repeat(DEFAULT_READ_LIMIT));
    client.send(Message::text(message)).await.expect("a send");
    let frame = close_frame(&mut client).await.expect("a close frame");
    assert_eq!(frame.code, CloseCode::Size);
    assert_eq!(frame.reason.as_str(), "read limited at 32769 bytes");
}

/// What `json.Unmarshal` into `subscribeMsg` accepts, as a Go run answered each message.
#[test]
fn subscribe_messages_unmarshal_as_go_unmarshals_them() {
    for (message, go) in [
        (&br#"{"type":"subscribe","channels":["a","b"]}"#[..], true),
        (b"{}", true),
        (b"null", true),
        (b" null ", true),
        (b"", false),
        (b" ", false),
        (b"[]", false),
        (br#""x""#, false),
        (b"1", false),
        (b"true", false),
        (br#"{"type":1}"#, false),
        (br#"{"Type":1}"#, false),
        (br#"{"TYPE":"x"}"#, true),
        (br#"{"channels":"x"}"#, false),
        (br#"{"Channels":["a",1]}"#, false),
        (br#"{"channels":["a",null]}"#, true),
        (br#"{"channels":null}"#, true),
        (br#"{"type":null}"#, true),
        (br#"{"channels":[]}"#, true),
        ("{\"chaſnels\":[1]}".as_bytes(), true),
        (br#"{"other":{"x":[1,2]}}"#, true),
        (br#"{"other":1e5}"#, true),
        (b"{} {}", false),
        (b"{}x", false),
        (b"{} ", true),
        (br#"{"type":"a""#, false),
        (br#"{"type":"\ud800"}"#, true),
        (b"{\"type\":\"\xff\"}", true),
        (br#"{"type":"a","type":2}"#, false),
        (br#"{"channels":[["a"]]}"#, false),
        (br#"{"channels":{}}"#, false),
        (br#"{"x":1,}"#, false),
    ] {
        assert_eq!(
            subscribe_message_ok(message),
            go,
            "{}",
            String::from_utf8_lossy(message)
        );
    }
}

/// A client that closes gets the close answered, and the stream unsubscribes.
#[tokio::test]
async fn a_client_close_is_answered() {
    let bus = Bus::new();
    let events = quiet_events(&bus);
    let (addr, _server) = events_server(&events).await;
    let mut client = dial(addr).await;
    crate::hub::testing::wait_for(WAIT, "the subscription", || bus.subscriber_count() > 0).await;
    client
        .close(Some(CloseFrame {
            code: CloseCode::Normal,
            reason: "bye".into(),
        }))
        .await
        .expect("a close");
    let answered = close_frame(&mut client).await.expect("the close answered");
    assert_eq!(answered.code, CloseCode::Normal);
    crate::hub::testing::wait_for(WAIT, "the unsubscribe", || bus.subscriber_count() == 0).await;
}
