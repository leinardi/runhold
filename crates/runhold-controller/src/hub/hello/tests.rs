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

//! The first message's verdict, on a scripted stream: no socket, so the timeout runs on tokio's
//! paused clock.

use std::time::Duration;

use futures_util::stream;
use runhold_protocol::wire::{HeartbeatPayload, MessageType, PROTOCOL_VERSION};
use tokio_tungstenite::tungstenite::Message;
use tokio_tungstenite::tungstenite::error::Error as WsError;
use tokio_tungstenite::tungstenite::protocol::frame::coding::CloseCode;

use super::{First, HELLO_TIMEOUT, HelloRefusal, first_message};
use crate::hub::testing::{envelope, hello};

mod sessions;

fn text(envelope: &runhold_protocol::wire::Envelope) -> Message {
    Message::text(runhold_protocol::go_json::to_string(envelope).expect("an envelope"))
}

async fn verdict(messages: Vec<Result<Message, WsError>>) -> First {
    let mut scripted = stream::iter(messages);
    first_message(&mut scripted, HELLO_TIMEOUT).await
}

#[tokio::test]
async fn a_hello_at_the_one_version_is_accepted() {
    let first = verdict(vec![Ok(text(&hello(PROTOCOL_VERSION)))]).await;
    assert!(matches!(first, First::Hello(_)), "{first:?}");
}

#[tokio::test]
async fn control_frames_before_the_hello_are_not_messages() {
    let first = verdict(vec![
        Ok(Message::Ping(Vec::new().into())),
        Ok(Message::Pong(Vec::new().into())),
        Ok(text(&hello(PROTOCOL_VERSION))),
    ])
    .await;
    assert!(matches!(first, First::Hello(_)), "{first:?}");
}

#[tokio::test]
async fn a_hello_at_any_other_version_is_refused_with_it() {
    for version in [0, 2, 5, -1, i64::MAX] {
        let first = verdict(vec![Ok(text(&hello(version)))]).await;
        assert!(
            matches!(first, First::Refused(HelloRefusal::Version(got)) if got == version),
            "{version}: {first:?}"
        );
    }
}

#[tokio::test]
async fn anything_but_a_hello_first_is_refused() {
    let heartbeat = envelope(MessageType::Heartbeat, "hb-1", &HeartbeatPayload::default());
    let mut bad_hello = hello(PROTOCOL_VERSION);
    bad_hello.payload =
        Some(serde_json::value::RawValue::from_string(r#""not a hello""#.to_owned()).expect("raw"));
    let cases: Vec<(&str, Vec<Result<Message, WsError>>)> = vec![
        ("a heartbeat", vec![Ok(text(&heartbeat))]),
        ("a hello that does not decode", vec![Ok(text(&bad_hello))]),
        ("not an envelope", vec![Ok(Message::text("{"))]),
        ("a close", vec![Ok(Message::Close(None))]),
        ("a read error", vec![Err(WsError::ConnectionClosed)]),
        ("the end of the stream", vec![]),
    ];
    for (what, messages) in cases {
        let first = verdict(messages).await;
        assert!(
            matches!(first, First::Refused(HelloRefusal::ExpectedHello)),
            "{what}: {first:?}"
        );
    }
}

#[tokio::test(start_paused = true)]
async fn silence_is_refused_once_the_hello_timeout_passes() {
    let mut silent = stream::pending::<Result<Message, WsError>>();
    let started = tokio::time::Instant::now();
    let first = first_message(&mut silent, HELLO_TIMEOUT).await;
    assert!(
        matches!(first, First::Refused(HelloRefusal::ExpectedHello)),
        "{first:?}"
    );
    assert_eq!(started.elapsed(), HELLO_TIMEOUT);
    assert_eq!(HELLO_TIMEOUT, Duration::from_secs(10));
}

#[test]
fn the_reasons_are_the_documented_ones_and_fit_a_close_frame() {
    let cases = [
        (HelloRefusal::ExpectedHello, "expected hello"),
        (
            HelloRefusal::Version(5),
            "protocol version 5 not supported; controller speaks 1",
        ),
        (
            HelloRefusal::Version(0),
            "protocol version 0 not supported; controller speaks 1",
        ),
    ];
    for (refusal, reason) in cases {
        assert_eq!(refusal.to_string(), reason);
        let frame = refusal.close_frame();
        assert_eq!(frame.code, CloseCode::Policy);
        assert_eq!(u16::from(frame.code), 1008);
        assert_eq!(frame.reason.as_str(), reason);
    }
    // The longest reason a version can produce still fits the 123-byte limit.
    assert!(HelloRefusal::Version(i64::MIN).to_string().len() <= 123);
}
