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
 */

//! The engine's events (`internal/dockerclient/events.go`), filtered to the four resource types
//! the inventory follows.
//!
//! The one read still on bollard's types, through docker-client's `events_established`: its
//! closed type enum cannot fail a line here, since the daemon sends only the four types asked
//! for.

use std::collections::BTreeMap;
use std::collections::HashMap;

use docker_client::bollard::models::EventMessage;
use docker_client::bollard::query_parameters::EventsOptions;
use docker_client::{EventStream, events_established};
use futures_util::StreamExt as _;

use crate::client::Client;
use crate::context::CallContext;
use crate::error::{Error, ErrorKind};

/// The event types the inventory follows, in the order Go's filter names them.
const EVENT_TYPES: [&str; 4] = ["container", "service", "network", "volume"];

/// One engine event (moby's `events.Message`), the fields the agent reads.
#[derive(Clone, Debug, Default, PartialEq, Eq)]
pub struct Event {
    /// `container`, `service`, `network` or `volume`.
    pub event_type: String,
    /// What happened (`start`, `destroy`, `exec_start: …`, …).
    pub action: String,
    /// The object's ID.
    pub actor_id: String,
    /// The object's attributes; empty when the engine sent none.
    pub attributes: BTreeMap<String, String>,
    /// `local` or `swarm`.
    pub scope: String,
    /// Seconds since the epoch; 0 when the daemon omitted it.
    pub time: i64,
    /// Nanoseconds since the epoch; 0 when the daemon omitted it.
    pub time_nano: i64,
}

/// A subscription the engine accepted (`Subscribe`'s two channels as one stream).
pub struct Events {
    stream: Option<EventStream>,
}

impl std::fmt::Debug for Events {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        formatter
            .debug_struct("Events")
            .field("open", &self.stream.is_some())
            .finish()
    }
}

impl Events {
    /// The next event, or why the subscription ended: moby's client stops at the first line that
    /// does not decode, at a broken connection and at the stream's end (`EOF`), and reports each
    /// once. Every call after that answers the same end.
    ///
    /// # Errors
    ///
    /// When the subscription ended.
    pub async fn next(&mut self) -> Result<Event, Error> {
        let Some(stream) = self.stream.as_mut() else {
            return Err(ended());
        };
        let failure = match stream.next().await {
            Some(Ok(message)) => return Ok(event(message)),
            Some(Err(error)) => Error::read(&error),
            None => Error::new(ErrorKind::Unavailable, "EOF"),
        };
        self.stream = None;
        Err(failure)
    }
}

fn ended() -> Error {
    Error::new(ErrorKind::Unavailable, "EOF")
}

impl Client {
    /// Subscribes to the engine's events of the four followed types, answering once the engine
    /// has accepted the subscription (`Subscribe` with the collector's
    /// `establishedSubscription`).
    ///
    /// # Errors
    ///
    /// When the subscription is refused or the engine cannot be reached, in moby's words.
    pub async fn subscribe(&self, cx: &CallContext) -> Result<Events, Error> {
        let settled = self
            .settled(cx, crate::client::Negotiation::Lenient)
            .await?;
        let options = EventsOptions {
            since: None,
            until: None,
            filters: Some(HashMap::from([(
                "type".to_owned(),
                EVENT_TYPES.map(str::to_owned).to_vec(),
            )])),
        };
        let stream = events_established(
            &settled.config,
            Some(options),
            cx.remaining(),
            &cx.cancellation(),
        )
        .await
        .map_err(|error| Error::bare(self.daemon_host(), &error))?;
        Ok(Events {
            stream: Some(stream),
        })
    }
}

fn event(message: EventMessage) -> Event {
    let actor = message.actor.unwrap_or_default();
    Event {
        event_type: message.typ.map(|typ| typ.to_string()).unwrap_or_default(),
        action: message.action.unwrap_or_default(),
        actor_id: actor.id.unwrap_or_default(),
        attributes: actor.attributes.unwrap_or_default().into_iter().collect(),
        scope: message
            .scope
            .map(|scope| scope.to_string())
            .unwrap_or_default(),
        time: message.time.unwrap_or_default(),
        time_nano: message.time_nano.unwrap_or_default(),
    }
}

#[cfg(test)]
mod tests {
    use docker_client::test_util::Reply;

    use super::*;
    use crate::test_support::Engine;

    #[tokio::test]
    async fn events_are_read_until_the_stream_ends() {
        let engine = Engine::start(&[(
            "/events",
            Reply::events(&[
                r#"{"Type":"container","Action":"start","Actor":{"ID":"c1","Attributes":{"name":"web"}},"scope":"local","time":1700000000,"timeNano":1700000000123456789}"#,
                r#"{"Type":"service","Action":"update","Actor":{"ID":"s1","Attributes":null},"scope":"swarm"}"#,
            ]),
        )]);
        let mut events = engine.client().subscribe(&engine.cx()).await.unwrap();
        assert_eq!(
            events.next().await.unwrap(),
            Event {
                event_type: "container".to_owned(),
                action: "start".to_owned(),
                actor_id: "c1".to_owned(),
                attributes: BTreeMap::from([("name".to_owned(), "web".to_owned())]),
                scope: "local".to_owned(),
                time: 1_700_000_000,
                time_nano: 1_700_000_000_123_456_789,
            }
        );
        let second = events.next().await.unwrap();
        assert_eq!(
            (
                second.event_type.as_str(),
                second.scope.as_str(),
                second.attributes.len()
            ),
            ("service", "swarm", 0)
        );
        assert_eq!(events.next().await.unwrap_err().to_string(), "EOF");
        assert_eq!(events.next().await.unwrap_err().to_string(), "EOF");
        let sent = engine.sent();
        assert_eq!(sent.len(), 1, "{sent:?}");
        assert!(
            sent[0].starts_with("GET /v1.47/events?filters="),
            "{sent:?}"
        );
    }

    #[tokio::test]
    async fn the_filter_names_the_four_followed_types() {
        let engine = Engine::start(&[("/events", Reply::events(&[]))]);
        engine.client().subscribe(&engine.cx()).await.unwrap();
        let request = engine
            .requests()
            .into_iter()
            .find(|request| request.path() == "/events")
            .unwrap();
        let (key, value) = request.query().split_once('=').unwrap();
        assert_eq!(key, "filters");
        let filters: serde_json::Value = serde_json::from_str(&percent_decode(value)).unwrap();
        assert_eq!(
            filters,
            serde_json::json!({"type": ["container", "service", "network", "volume"]})
        );
    }

    #[tokio::test]
    async fn a_line_that_does_not_decode_ends_the_subscription() {
        let engine = Engine::start(&[(
            "/events",
            Reply::events(&[
                "not json",
                r#"{"Type":"container","Action":"start","Actor":{"ID":"c1"}}"#,
            ]),
        )]);
        let mut events = engine.client().subscribe(&engine.cx()).await.unwrap();
        let error = events.next().await.unwrap_err();
        assert_ne!(error.to_string(), "EOF");
        assert_eq!(events.next().await.unwrap_err().to_string(), "EOF");
    }

    #[tokio::test]
    async fn a_refused_subscription_is_the_engine_s_answer() {
        let engine = Engine::start(&[("/events", Reply::error(500, "boom"))]);
        let error = engine.client().subscribe(&engine.cx()).await.unwrap_err();
        assert_eq!(error.to_string(), "Error response from daemon: boom");
    }

    fn percent_decode(text: &str) -> String {
        let bytes = text.as_bytes();
        let mut out = Vec::with_capacity(bytes.len());
        let mut index = 0;
        while index < bytes.len() {
            if bytes[index] == b'%' {
                let hex = std::str::from_utf8(&bytes[index + 1..index + 3]).unwrap();
                out.push(u8::from_str_radix(hex, 16).unwrap());
                index += 3;
            } else {
                out.push(if bytes[index] == b'+' {
                    b' '
                } else {
                    bytes[index]
                });
                index += 1;
            }
        }
        String::from_utf8(out).unwrap()
    }
}
