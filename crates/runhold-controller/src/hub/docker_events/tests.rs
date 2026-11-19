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

//! Forwarded Docker events over a real connection (`docker_events_test.go`), and the bus
//! payload's bytes as a Go run marshalled them.

use std::collections::BTreeMap;
use std::time::Duration;

use jiff::{SignedDuration, Timestamp};
use runhold_protocol::go_json::GoTime;
use runhold_protocol::wire::{DockerEventPayload, MessageType};

use super::super::testing::{Client, Fixture, Options, envelope, setup, write};
use super::DockerEventBusPayload;
use crate::db::repo::docker_events;
use crate::eventbus::{Event, EventType, Subscription};

/// The payload of the next `docker.event` within `timeout`, others skipped (`nextDockerEvent`).
async fn next_docker_event(
    subscription: &mut Subscription,
    timeout: Duration,
) -> Option<DockerEventBusPayload> {
    let deadline = tokio::time::Instant::now() + timeout;
    loop {
        let event = tokio::time::timeout_at(deadline, subscription.recv())
            .await
            .ok()??;
        if event.event_type == EventType::DockerEvent {
            return event.payload::<DockerEventBusPayload>().cloned();
        }
    }
}

/// Discards every event already queued (`drainEvents`).
fn drain(subscription: &mut Subscription) {
    while subscription.try_recv().is_ok() {}
}

/// A fixture with a bus, one connected agent and a drained subscription.
async fn connected() -> (Fixture, Client, Subscription) {
    let fixture = setup(Options {
        with_bus: true,
        ..Options::default()
    })
    .await;
    let mut subscription = fixture.bus.as_ref().expect("a bus").subscribe();
    let client = fixture.dial(fixture.agent_id).await;
    fixture.wait_for_session(fixture.agent_id).await;
    drain(&mut subscription);
    (fixture, client, subscription)
}

async fn send_event(client: &mut Client, id: &str, payload: &DockerEventPayload) {
    write(client, &envelope(MessageType::DockerEvent, id, payload)).await;
}

/// An allowed event is persisted, then published with the agent that observed it.
/// Go: `TestHandleDockerEvent_PersistsAndPublishes`
#[tokio::test]
async fn handle_docker_event_persists_and_publishes() {
    let (fixture, mut client, mut subscription) = connected().await;
    let now = fixture.hub.clock().now();
    let occurred = Timestamp::from_second(now.as_second()).expect("a whole second");
    let payload = DockerEventPayload {
        event_type: "container".to_owned(),
        action: "die".to_owned(),
        actor_id: "cnt-evt-1".to_owned(),
        actor_name: "web.1.abc".to_owned(),
        service_id: "svc-evt-1".to_owned(),
        container_id: "cnt-evt-1".to_owned(),
        scope: "local".to_owned(),
        attributes: BTreeMap::from([("exitCode".to_owned(), "137".to_owned())]),
        occurred_at: GoTime::utc(occurred),
    };
    send_event(&mut client, "docker-event-1", &payload).await;

    let published = next_docker_event(&mut subscription, Duration::from_secs(2))
        .await
        .expect("a docker.event on the bus");
    assert_eq!(
        (published.agent_id.as_str(), published.event.action.as_str()),
        (fixture.agent_id, "die")
    );
    let stored = docker_events::list_docker_events_by_service(&fixture.db, "svc-evt-1", 10)
        .await
        .expect("list stored docker events");
    assert_eq!(stored.len(), 1);
    assert_eq!(stored[0].agent_id, fixture.agent_id);
    assert_eq!(stored[0].attributes["exitCode"], "137");
    assert_eq!(stored[0].occurred_at, occurred);
}

/// A type outside the agent's own subscription filter is dropped.
/// Go: `TestHandleDockerEvent_RejectsUnknownType`
#[tokio::test]
async fn handle_docker_event_rejects_unknown_type() {
    let (fixture, mut client, mut subscription) = connected().await;
    let payload = DockerEventPayload {
        event_type: "plugin".to_owned(),
        action: "install".to_owned(),
        actor_id: "evt-bad-type".to_owned(),
        occurred_at: GoTime::utc(fixture.hub.clock().now()),
        ..DockerEventPayload::default()
    };
    send_event(&mut client, "docker-event-bad-type", &payload).await;

    let published = next_docker_event(&mut subscription, Duration::from_millis(300)).await;
    assert_eq!(published, None, "an unrecognized event type was published");
    let stored = docker_events::list_docker_events_by_service(&fixture.db, "evt-bad-type", 10)
        .await
        .expect("list stored docker events");
    assert!(stored.is_empty());
}

/// A far-future time is replaced with the controller's, so the event still ages out.
/// Go: `TestHandleDockerEvent_ClampsFutureTimestamp`
#[tokio::test]
async fn handle_docker_event_clamps_future_timestamp() {
    let (fixture, mut client, mut subscription) = connected().await;
    let now = fixture.hub.clock().now();
    let payload = DockerEventPayload {
        event_type: "container".to_owned(),
        action: "die".to_owned(),
        actor_id: "cnt-future".to_owned(),
        container_id: "cnt-future".to_owned(),
        occurred_at: GoTime::utc(now + SignedDuration::from_hours(366 * 24)),
        ..DockerEventPayload::default()
    };
    send_event(&mut client, "docker-event-future", &payload).await;

    let published = next_docker_event(&mut subscription, Duration::from_secs(2))
        .await
        .expect("a docker.event on the bus");
    let limit = fixture.hub.clock().now() + SignedDuration::from_mins(1);
    assert!(
        published.event.occurred_at.timestamp().expect("an instant") <= limit,
        "published occurred_at {} was not clamped",
        published.event.occurred_at
    );
    let stored = docker_events::list_docker_events_by_container(&fixture.db, "cnt-future", 10)
        .await
        .expect("list stored docker events");
    assert_eq!(stored.len(), 1);
    assert!(
        stored[0].occurred_at <= limit,
        "stored occurred_at was not clamped"
    );
}

/// Only allow-listed actor attributes are published or persisted.
/// Go: `TestHandleDockerEvent_FiltersNonAllowlistedAttributes`
#[tokio::test]
async fn handle_docker_event_filters_non_allowlisted_attributes() {
    let (fixture, mut client, mut subscription) = connected().await;
    let payload = DockerEventPayload {
        event_type: "container".to_owned(),
        action: "die".to_owned(),
        actor_id: "cnt-attr-1".to_owned(),
        container_id: "cnt-attr-1".to_owned(),
        attributes: BTreeMap::from([
            ("exitCode".to_owned(), "137".to_owned()),
            ("password".to_owned(), "secret".to_owned()),
            ("env.FOO".to_owned(), "bar".to_owned()),
        ]),
        occurred_at: GoTime::utc(fixture.hub.clock().now()),
        ..DockerEventPayload::default()
    };
    send_event(&mut client, "docker-event-attrs", &payload).await;

    let published = next_docker_event(&mut subscription, Duration::from_secs(2))
        .await
        .expect("a docker.event on the bus");
    let only_exit_code = BTreeMap::from([("exitCode".to_owned(), "137".to_owned())]);
    assert_eq!(published.event.attributes, only_exit_code);
    let stored = docker_events::list_docker_events_by_container(&fixture.db, "cnt-attr-1", 10)
        .await
        .expect("list stored docker events");
    assert_eq!(stored.len(), 1);
    assert_eq!(stored[0].attributes, only_exit_code);
}

/// The published event's bytes, as Go's `json.Marshal(eventbus.Event{…})` wrote them for the same
/// values (portgen): the wire fields, escaped as Go escapes, the offset kept, then `agentId`.
#[test]
fn bus_payload_json_matches_go() {
    let occurred: Timestamp = "2026-11-18T08:00:00.123456789Z"
        .parse()
        .expect("a timestamp");
    let offset = jiff::tz::Offset::from_hours(2).expect("an offset");
    let full = DockerEventBusPayload {
        event: DockerEventPayload {
            event_type: "container".to_owned(),
            action: "die".to_owned(),
            actor_id: "cnt-1".to_owned(),
            actor_name: "web.1.<x>&".to_owned(),
            service_id: "svc-1".to_owned(),
            container_id: "cnt-1".to_owned(),
            scope: "local".to_owned(),
            attributes: BTreeMap::from([
                ("exitCode".to_owned(), "137".to_owned()),
                ("name".to_owned(), "web".to_owned()),
            ]),
            occurred_at: GoTime::with_offset(occurred, offset),
        },
        agent_id: "agent-1".to_owned(),
    };
    let json = Event::new(EventType::DockerEvent, full)
        .to_json()
        .expect("json");
    assert_eq!(
        String::from_utf8(json).expect("utf-8"),
        r#"{"type":"docker.event","payload":{"type":"container","action":"die","actorId":"cnt-1","actorName":"web.1.\u003cx\u003e\u0026","serviceId":"svc-1","containerId":"cnt-1","scope":"local","attributes":{"exitCode":"137","name":"web"},"occurredAt":"2026-11-18T10:00:00.123456789+02:00","agentId":"agent-1"}}"#
    );

    let empty = DockerEventBusPayload {
        event: DockerEventPayload {
            event_type: "volume".to_owned(),
            action: "create".to_owned(),
            attributes: super::filter_attributes(BTreeMap::new()),
            ..DockerEventPayload::default()
        },
        agent_id: "a".to_owned(),
    };
    let json = Event::new(EventType::DockerEvent, empty)
        .to_json()
        .expect("json");
    assert_eq!(
        String::from_utf8(json).expect("utf-8"),
        r#"{"type":"docker.event","payload":{"type":"volume","action":"create","actorId":"","occurredAt":"0001-01-01T00:00:00Z","agentId":"a"}}"#
    );
}

/// A missing time takes the envelope's; one more than five minutes ahead, or past what an
/// instant can hold, takes the controller's.
#[test]
fn occurred_at_falls_back_and_clamps() {
    let now: Timestamp = "2026-11-18T10:00:00Z".parse().expect("a timestamp");
    let sent = GoTime::utc(now - SignedDuration::from_secs(3));
    assert_eq!(super::occurred_at(GoTime::default(), sent, now), sent);
    let edge = GoTime::utc(now + SignedDuration::from_mins(5));
    assert_eq!(super::occurred_at(edge, sent, now), edge);
    let beyond = GoTime::utc(now + SignedDuration::from_mins(5) + SignedDuration::from_nanos(1));
    assert_eq!(super::occurred_at(beyond, sent, now), GoTime::utc(now));
    let unrepresentable = GoTime::parse_rfc3339("9999-12-31T23:00:00-05:00").expect("a stamp");
    assert_eq!(
        super::occurred_at(unrepresentable, sent, now),
        GoTime::utc(now)
    );
}
