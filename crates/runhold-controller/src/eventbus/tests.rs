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

use std::collections::BTreeMap;
use std::sync::Arc;
use std::sync::atomic::{AtomicBool, Ordering};
use std::time::Duration;

use serde::Serialize;
use tokio::sync::{mpsc, oneshot};
use tokio::time::{Instant, sleep, timeout};

use super::{Bus, Event, EventType, Subscription};

const SECOND: Duration = Duration::from_secs(1);

/// Publishes enough events that every current subscriber's queue is full.
fn saturate(bus: &Bus) {
    for _ in 0..100 {
        bus.publish(&Event::bare(EventType::AuditEvent));
    }
}

/// Go: `TestBus_FanOut`
#[tokio::test(start_paused = true)]
async fn bus_fan_out() {
    let bus = Bus::new();
    let mut first = bus.subscribe();
    let mut second = bus.subscribe();

    bus.publish(&Event::new(EventType::InventoryUpdated, "hello"));

    for subscription in [&mut first, &mut second] {
        let got = timeout(SECOND, subscription.recv())
            .await
            .expect("an event arrives")
            .expect("the subscription is open");
        assert_eq!(got.event_type, EventType::InventoryUpdated);
        assert_eq!(got.payload::<&str>(), Some(&"hello"));
    }
}

/// Go: `TestBus_Unsubscribe_StopsDelivery`
#[tokio::test(start_paused = true)]
async fn bus_unsubscribe_stops_delivery() {
    let bus = Bus::new();
    let mut subscription = bus.subscribe();
    subscription.unsubscribe();

    bus.publish(&Event::bare(EventType::AuditEvent));

    let got = timeout(Duration::from_millis(50), subscription.recv()).await;
    assert!(
        !matches!(got, Ok(Some(_))),
        "received an event after unsubscribe"
    );
    assert_eq!(bus.subscriber_count(), 0);
}

/// Go: `TestBus_SlowSubscriberDropsEvents`
#[tokio::test]
async fn bus_slow_subscriber_drops_events() {
    let bus = Bus::new();
    let mut subscription = bus.subscribe();

    for _ in 0..200 {
        bus.publish(&Event::bare(EventType::LogsChunk));
    }

    let mut drained = 0;
    while subscription.try_recv().is_ok() {
        drained += 1;
    }
    assert!(
        drained > 0,
        "some events are delivered even to a slow subscriber"
    );
    assert_eq!(drained, super::SUBSCRIBER_QUEUE, "the rest are dropped");
    assert_eq!(bus.subscriber_count(), 1, "the subscriber stays subscribed");
}

/// Go: `TestBus_UnsubscribeIdempotent`
#[tokio::test]
async fn bus_unsubscribe_idempotent() {
    let bus = Bus::new();
    let _kept = bus.subscribe();
    let mut subscription = bus.subscribe();

    subscription.unsubscribe();
    subscription.unsubscribe();
    drop(subscription);

    assert_eq!(bus.subscriber_count(), 1);
}

/// Go: `TestBus_PublishRacesUnsubscribe`
#[tokio::test(flavor = "multi_thread", worker_threads = 2)]
async fn bus_publish_races_unsubscribe() {
    let bus = Bus::new();
    let subscriptions: Vec<Subscription> = (0..50).map(|_| bus.subscribe()).collect();
    let stop = Arc::new(AtomicBool::new(false));

    let publisher = {
        let bus = bus.clone();
        let stop = Arc::clone(&stop);
        tokio::task::spawn_blocking(move || {
            while !stop.load(Ordering::Relaxed) {
                bus.publish(&Event::bare(EventType::AuditEvent));
            }
        })
    };
    let unsubscriber = tokio::task::spawn_blocking(move || {
        for mut subscription in subscriptions {
            subscription.unsubscribe();
            let _ = subscription.try_recv();
        }
        stop.store(true, Ordering::Relaxed);
    });

    unsubscriber.await.unwrap();
    publisher.await.unwrap();
    assert_eq!(bus.subscriber_count(), 0);
}

/// Go: `TestBus_PublishBlocking_WaitsForSpaceInsteadOfDropping`
#[tokio::test(start_paused = true)]
async fn bus_publish_blocking_waits_for_space_instead_of_dropping() {
    let bus = Bus::new();
    let mut subscription = bus.subscribe();
    saturate(&bus);

    let (done, mut finished) = oneshot::channel();
    let publisher = bus.clone();
    tokio::spawn(async move {
        let deadline = Instant::now() + 2 * SECOND;
        let _ = publisher
            .publish_blocking(&Event::bare(EventType::LogsEnd), 2 * SECOND, deadline)
            .await;
        let _ = done.send(());
    });

    sleep(Duration::from_millis(20)).await;
    assert!(
        finished.try_recv().is_err(),
        "publish_blocking returned at once although the queue was full"
    );

    let mut saw_marker = false;
    let drained = timeout(3 * SECOND, async {
        loop {
            let event = subscription.recv().await.expect("the subscription is open");
            if event.event_type == EventType::LogsEnd {
                saw_marker = true;
                return;
            }
        }
    })
    .await;
    assert!(drained.is_ok(), "the subscriber drained in time");
    assert!(
        saw_marker,
        "the blocking event is delivered once room frees up"
    );
}

/// Go: `TestBus_PublishBlocking_GivesUpAtContextDeadline`
#[tokio::test(start_paused = true)]
async fn bus_publish_blocking_gives_up_at_context_deadline() {
    let bus = Bus::new();
    let _subscription = bus.subscribe();
    saturate(&bus);

    let deadline = Duration::from_millis(20);
    let start = Instant::now();
    let delivered = bus
        .publish_blocking(
            &Event::bare(EventType::LogsEnd),
            Duration::from_secs(60),
            start + deadline,
        )
        .await;

    assert!(
        start.elapsed() <= SECOND,
        "gave up at the deadline: {:?}",
        start.elapsed()
    );
    assert!(!delivered, "the subscriber never drained");
}

/// Go: `TestBus_PublishBlocking_GivesUpAtPerSubscriberTimeout`
#[tokio::test(start_paused = true)]
async fn bus_publish_blocking_gives_up_at_per_subscriber_timeout() {
    let bus = Bus::new();
    let _subscription = bus.subscribe();
    saturate(&bus);

    let start = Instant::now();
    let delivered = bus
        .publish_blocking(
            &Event::bare(EventType::LogsEnd),
            Duration::from_millis(20),
            start + Duration::from_secs(60),
        )
        .await;

    assert!(
        start.elapsed() <= SECOND,
        "gave up at the per-subscriber timeout: {:?}",
        start.elapsed()
    );
    assert!(!delivered, "the subscriber never drained");
}

/// Drains `subscription` on its own task until it sees `marker`, reporting each sighting on the
/// returned channel.
fn drain_for(mut subscription: Subscription, marker: EventType) -> mpsc::Receiver<Event> {
    let (sender, receiver) = mpsc::channel(8);
    tokio::spawn(async move {
        while let Some(event) = subscription.recv().await {
            if event.event_type == marker {
                let _ = sender.try_send(event);
            }
        }
    });
    receiver
}

/// Go: `TestBus_PublishBlocking_OneStuckSubscriberDoesNotStarveAnother`
#[tokio::test(start_paused = true)]
async fn bus_publish_blocking_one_stuck_subscriber_does_not_starve_another() {
    let bus = Bus::new();
    let _stuck = bus.subscribe();
    let healthy = bus.subscribe();
    saturate(&bus);
    let mut received = drain_for(healthy, EventType::LogsEnd);

    let per_subscriber = Duration::from_millis(500);
    let start = Instant::now();
    let _ = bus
        .publish_blocking(
            &Event::bare(EventType::LogsEnd),
            per_subscriber,
            start + 5 * SECOND,
        )
        .await;
    let elapsed = start.elapsed();

    timeout(3 * SECOND, received.recv())
        .await
        .expect("the healthy subscriber receives the event")
        .expect("the drain task runs");
    assert!(
        elapsed >= per_subscriber,
        "the stuck subscriber used its own budget: {elapsed:?}"
    );
    assert!(
        elapsed < 2 * per_subscriber,
        "the healthy subscriber did not need a second budget: {elapsed:?}"
    );
}

/// The budget the two exclusion tests share (`exclusionTimeout`).
const EXCLUSION_TIMEOUT: Duration = Duration::from_millis(500);

/// A saturated subscription never drained during the publish (the publisher's own inbox) beside a
/// peer drained continuously (`saturatedPublisherBus`).
fn saturated_publisher_bus() -> (Bus, Subscription, mpsc::Receiver<Event>) {
    let bus = Bus::new();
    let own = bus.subscribe();
    let peer = bus.subscribe();
    saturate(&bus);
    let received = drain_for(peer, EventType::NotificationUi);
    (bus, own, received)
}

/// Go: `TestBus_PublishBlockingExcept_SkipsTheExcludedSubscriber`
#[tokio::test(start_paused = true)]
async fn bus_publish_blocking_except_skips_the_excluded_subscriber() {
    let (bus, own, mut received) = saturated_publisher_bus();

    let start = Instant::now();
    let delivered = bus
        .publish_blocking_except(
            &Event::bare(EventType::NotificationUi),
            EXCLUSION_TIMEOUT,
            start + 5 * SECOND,
            Some(&own),
        )
        .await;

    assert!(
        delivered,
        "only the excluded subscriber could not accept it"
    );
    assert!(
        start.elapsed() < EXCLUSION_TIMEOUT,
        "the excluded subscriber is not waited on: {:?}",
        start.elapsed()
    );
    timeout(3 * SECOND, received.recv())
        .await
        .expect("the peer receives the event")
        .expect("the drain task runs");
}

/// Go: `TestBus_PublishBlockingExcept_WithoutTheExclusionReportsFailure`
#[tokio::test(start_paused = true)]
async fn bus_publish_blocking_except_without_the_exclusion_reports_failure() {
    let (bus, _own, mut received) = saturated_publisher_bus();

    let start = Instant::now();
    let delivered = bus
        .publish_blocking_except(
            &Event::bare(EventType::NotificationUi),
            EXCLUSION_TIMEOUT,
            start + 5 * SECOND,
            None,
        )
        .await;

    assert!(!delivered, "the saturated subscriber was included");
    assert!(
        start.elapsed() >= EXCLUSION_TIMEOUT,
        "the included subscriber used its whole budget: {:?}",
        start.elapsed()
    );
    timeout(3 * SECOND, received.recv())
        .await
        .expect("the peer receives the event")
        .expect("the drain task runs");
}

#[derive(Debug, Serialize)]
struct Shaped {
    #[serde(rename = "agentId")]
    agent_id: String,
    note: String,
}

/// The browser stream's bytes for an event, as Go's `json.Marshal(evt)` wrote them (a portgen run
/// of `internal/eventbus`).
#[test]
fn event_json_is_go_json_marshal() {
    let map: BTreeMap<&str, &str> = [("status", "online"), ("agentId", "a<1>")].into();
    let cases: [(Event, &str); 4] = [
        (
            Event::bare(EventType::InventoryUpdated),
            r#"{"type":"inventory.updated"}"#,
        ),
        (
            Event::new(EventType::AgentStatusChanged, map),
            r#"{"type":"agent.status_changed","payload":{"agentId":"a\u003c1\u003e","status":"online"}}"#,
        ),
        (
            Event::new(EventType::LogsEnd, ""),
            r#"{"type":"logs.end","payload":""}"#,
        ),
        (
            Event::new(
                EventType::AgentRevoked,
                Shaped {
                    agent_id: "z".to_owned(),
                    note: "a&b".to_owned(),
                },
            ),
            r#"{"type":"agent.revoked","payload":{"agentId":"z","note":"a\u0026b"}}"#,
        ),
    ];
    for (event, want) in cases {
        let got = String::from_utf8(event.to_json().unwrap()).unwrap();
        assert_eq!(got, want, "{event:?}");
    }
}
