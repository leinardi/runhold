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

//! Go: `release_notification_test.go`.

use std::sync::Arc;
use std::sync::atomic::Ordering;
use std::time::Duration;

use jiff::SignedDuration;

use super::super::*;
use crate::image::check::ReleaseEvent;
use crate::image::check::release::{RELEASE_KIND_MAJOR, RELEASE_KIND_MINOR_PATCH};
use crate::notify::Severity;
use crate::notify::testing::{
    FakeChannel, FakeRecorder, FakeWatermarks, Mark, SETTLE, Started, channels, config, route,
    started,
};

const RELEASE_REF: &str = "docker.io/library/nginx:1.2.3";

/// The bus's per-subscriber queue (`busBufferSize`).
const BUS_BUFFER_SIZE: usize = crate::eventbus::SUBSCRIBER_QUEUE;

/// Short enough that a retry of the same release is not deduplicated away (`testDedupWindow`).
const TEST_DEDUP_WINDOW: Duration = Duration::from_millis(1);

/// A publish that may wait out the toast budget before failing (`slowRecordTimeout`).
const SLOW_RECORD_TIMEOUT: Duration = Duration::from_secs(10);

/// The route naming `release.major_available` for `send_to` (`releaseRoute`).
fn release_route(send_to: &[&str]) -> Vec<Route> {
    vec![route("release.major_available", "", "", send_to)]
}

/// A running release notifier and its doubles (`releaseFixture`).
struct Fixture {
    bus: Bus,
    watermarks: Arc<FakeWatermarks>,
    recorder: Arc<FakeRecorder>,
    started: Started,
}

impl Fixture {
    /// `startReleaseNotifier`.
    fn start(routes: Vec<Route>, list: &[Arc<dyn Channel>]) -> Self {
        Self::start_with(
            routes,
            list,
            Bus::new(),
            Arc::new(FakeWatermarks::default()),
            Arc::new(FakeRecorder::default()),
        )
    }

    /// `startReleaseNotifierWith`.
    fn start_with(
        routes: Vec<Route>,
        list: &[Arc<dyn Channel>],
        bus: Bus,
        watermarks: Arc<FakeWatermarks>,
        recorder: Arc<FakeRecorder>,
    ) -> Self {
        let mut notifications = config(routes);
        notifications.dedup_window = SignedDuration::try_from(TEST_DEDUP_WINDOW).expect("a window");
        let notifier = Notifier::new(
            bus.clone(),
            &notifications,
            channels(list),
            Some(Arc::clone(&recorder) as Arc<dyn DispatchRecorder>),
            crate::hub::testing::test_clock(),
        )
        .with_release_watermarks(Arc::clone(&watermarks) as Arc<dyn ReleaseWatermarkRecorder>);
        Self {
            bus,
            watermarks,
            recorder,
            started: started(notifier),
        }
    }

    /// `publishRelease`.
    fn publish_release(&self, kind: &str, latest: &str) {
        self.bus.publish(&Event::new(
            EventType::ReleaseDetected,
            vec![ReleaseEvent {
                image_ref: RELEASE_REF.to_owned(),
                repository: "index.docker.io/library/nginx".to_owned(),
                kind: kind.to_owned(),
                running_tag: "1.2.3".to_owned(),
                latest_tag: latest.to_owned(),
                targets: Vec::new(),
            }],
        ));
    }
}

fn mark(kind: &str, version: &str) -> Mark {
    Mark {
        image_ref: RELEASE_REF.to_owned(),
        kind: kind.to_owned(),
        version: version.to_owned(),
    }
}

/// Go: `TestReleaseNotification_ExplicitRouteDeliversAndMarks`
#[tokio::test]
async fn explicit_route_delivers_and_marks() {
    let webhook = FakeChannel::webhook();
    let fixture = Fixture::start(
        release_route(&["webhook"]),
        &[Arc::clone(&webhook) as Arc<dyn Channel>],
    );

    fixture.publish_release(RELEASE_KIND_MAJOR, "2.0.0");

    let note = webhook.first().await;
    assert_eq!(note.event, EventName::ReleaseMajorAvailable);
    assert_eq!(note.severity, Severity::Info);
    assert_eq!(
        (note.resource_type.as_str(), note.resource_id.as_str()),
        ("image", RELEASE_REF)
    );
    assert_eq!(
        note.summary,
        "docker.io/library/nginx:1.2.3: 2.0.0 available (major) \u{2014} informational; adopt via \
         IaC"
    );
    let marks = fixture.watermarks.at_least(1).await;
    assert_eq!(marks[0], mark("major", "2.0.0"));
    let record = fixture.recorder.first().await;
    assert_eq!(
        (record.channel.as_str(), record.outcome),
        ("webhook", DispatchOutcome::Success)
    );
    fixture.started.stop().await;
}

/// Go: `TestReleaseNotification_SeverityOnlyRouteNeitherDeliversNorMarks`
#[tokio::test]
async fn severity_only_route_neither_delivers_nor_marks() {
    let webhook = FakeChannel::webhook();
    let fixture = Fixture::start(
        vec![route("", "info", "", &["webhook"])],
        &[Arc::clone(&webhook) as Arc<dyn Channel>],
    );

    fixture.publish_release(RELEASE_KIND_MAJOR, "2.0.0");

    tokio::time::sleep(SETTLE).await;
    assert!(webhook.received().is_empty());
    assert!(fixture.watermarks.received().is_empty());
    fixture.started.stop().await;
}

/// Go: `TestReleaseNotification_FailedChannelDoesNotMark`
#[tokio::test]
async fn failed_channel_does_not_mark() {
    let webhook = FakeChannel::webhook();
    webhook.fail_with(Some("channel unavailable"));
    let fixture = Fixture::start(
        release_route(&["webhook"]),
        &[Arc::clone(&webhook) as Arc<dyn Channel>],
    );

    fixture.publish_release(RELEASE_KIND_MAJOR, "2.0.0");

    webhook.first().await;
    tokio::time::sleep(SETTLE).await;
    assert!(fixture.watermarks.received().is_empty());
    assert_eq!(
        fixture.recorder.first().await.outcome,
        DispatchOutcome::Failure
    );
    fixture.started.stop().await;
}

/// Go: `TestReleaseNotification_PartialSuccessDoesNotMark`
#[tokio::test]
async fn partial_success_does_not_mark() {
    let email = FakeChannel::named("email");
    let gotify = FakeChannel::named("gotify");
    gotify.fail_with(Some("channel unavailable"));
    let fixture = Fixture::start(
        release_route(&["email", "gotify"]),
        &[
            Arc::clone(&email) as Arc<dyn Channel>,
            Arc::clone(&gotify) as Arc<dyn Channel>,
        ],
    );

    fixture.publish_release(RELEASE_KIND_MAJOR, "2.0.0");
    tokio::time::sleep(SETTLE).await;
    assert_eq!((email.received().len(), gotify.received().len()), (1, 1));
    assert!(fixture.watermarks.received().is_empty());

    gotify.fail_with(None);
    fixture.publish_release(RELEASE_KIND_MAJOR, "2.0.0");

    let marks = fixture.watermarks.at_least(1).await;
    assert_eq!(marks[0], mark("major", "2.0.0"));
    assert_eq!((email.received().len(), gotify.received().len()), (2, 2));
    fixture.started.stop().await;
}

/// Go: `TestReleaseNotification_DisabledChannelDoesNotMark`
#[tokio::test]
async fn disabled_channel_does_not_mark() {
    let fixture = Fixture::start(release_route(&["gotify"]), &[]);

    fixture.publish_release(RELEASE_KIND_MAJOR, "2.0.0");

    tokio::time::sleep(SETTLE).await;
    assert!(fixture.watermarks.received().is_empty());
    fixture.started.stop().await;
}

/// Go: `TestReleaseNotification_DisabledChannelDeliversOnceEnabled`
#[tokio::test]
async fn disabled_channel_delivers_once_enabled() {
    let bus = Bus::new();
    let watermarks = Arc::new(FakeWatermarks::default());
    let disabled = Fixture::start_with(
        release_route(&["gotify"]),
        &[],
        bus.clone(),
        Arc::clone(&watermarks),
        Arc::new(FakeRecorder::default()),
    );
    disabled.publish_release(RELEASE_KIND_MAJOR, "2.0.0");
    tokio::time::sleep(SETTLE).await;
    assert!(watermarks.received().is_empty());
    disabled.started.stop().await;

    let gotify = FakeChannel::named("gotify");
    let enabled = Fixture::start_with(
        release_route(&["gotify"]),
        &[Arc::clone(&gotify) as Arc<dyn Channel>],
        bus,
        Arc::clone(&watermarks),
        Arc::new(FakeRecorder::default()),
    );
    enabled.publish_release(RELEASE_KIND_MAJOR, "2.0.0");

    let marks = watermarks.at_least(1).await;
    assert_eq!(marks[0].version, "2.0.0");
    assert_eq!(gotify.received().len(), 1);
    enabled.started.stop().await;
}

/// Go: `TestReleaseNotification_UIOnlyMarksAndPublishesAToast`
#[tokio::test]
async fn ui_only_marks_and_publishes_a_toast() {
    let fixture = Fixture::start(release_route(&["ui-only"]), &[]);
    let mut subscription = fixture.bus.subscribe();

    fixture.publish_release(RELEASE_KIND_MAJOR, "2.0.0");

    let toast = tokio::time::timeout(crate::notify::testing::WAIT, async {
        loop {
            let event = subscription.recv().await.expect("an event");
            if event.event_type == EventType::NotificationUi {
                return event
                    .payload::<StringPayload>()
                    .cloned()
                    .expect("a string payload");
            }
        }
    })
    .await
    .expect("a notification.ui event");
    assert_eq!(toast.get("imageRef").map(String::as_str), Some(RELEASE_REF));
    assert_eq!(
        toast.get("event").map(String::as_str),
        Some("release.major_available")
    );
    assert!(
        toast
            .get("summary")
            .is_some_and(|summary| !summary.is_empty())
    );
    assert_eq!(
        toast.get("link").map(String::as_str),
        Some("/resources/images")
    );
    let marks = fixture.watermarks.at_least(1).await;
    assert_eq!(marks[0].version, "2.0.0");
    fixture.started.stop().await;
}

/// Go: `TestReleaseNotification_UIOnlySaturatedSubscriberDoesNotMark`
#[tokio::test]
async fn ui_only_saturated_subscriber_does_not_mark() {
    let fixture = Fixture::start(release_route(&["ui-only"]), &[]);
    let _stuck = fixture.bus.subscribe();
    for _ in 0..=BUS_BUFFER_SIZE {
        fixture
            .bus
            .publish(&Event::bare(EventType::InventoryUpdated));
    }
    tokio::time::sleep(SETTLE).await;

    fixture.publish_release(RELEASE_KIND_MAJOR, "2.0.0");

    let record = fixture.recorder.first_within(SLOW_RECORD_TIMEOUT).await;
    assert_eq!(
        (record.channel.as_str(), record.outcome),
        ("ui-only", DispatchOutcome::Failure)
    );
    assert!(fixture.watermarks.received().is_empty());
    fixture.started.stop().await;
}

/// Go: `TestReleaseNotification_UIOnlyWithAFailingExternalChannelDoesNotMark`
#[tokio::test]
async fn ui_only_with_a_failing_external_channel_does_not_mark() {
    let webhook = FakeChannel::webhook();
    webhook.fail_with(Some("channel unavailable"));
    let fixture = Fixture::start(
        release_route(&["ui-only", "webhook"]),
        &[Arc::clone(&webhook) as Arc<dyn Channel>],
    );

    fixture.publish_release(RELEASE_KIND_MAJOR, "2.0.0");

    webhook.first().await;
    tokio::time::sleep(SETTLE).await;
    assert!(fixture.watermarks.received().is_empty());
    fixture.started.stop().await;
}

/// Go: `TestReleaseNotification_HigherMajorNotifiesAgain`
#[tokio::test]
async fn higher_major_notifies_again() {
    let webhook = FakeChannel::webhook();
    let fixture = Fixture::start(
        release_route(&["webhook"]),
        &[Arc::clone(&webhook) as Arc<dyn Channel>],
    );

    fixture.publish_release(RELEASE_KIND_MAJOR, "2.0.0");
    fixture.watermarks.at_least(1).await;
    // A real elapsed window: past the deduplication window.
    tokio::time::sleep(TEST_DEDUP_WINDOW * 50).await;
    fixture.publish_release(RELEASE_KIND_MAJOR, "3.0.0");

    let marks = fixture.watermarks.at_least(2).await;
    assert_eq!(marks[1], mark("major", "3.0.0"));
    let calls = webhook.received();
    assert_ne!(calls[1].summary, calls[0].summary);
    fixture.started.stop().await;
}

/// Go: `TestReleaseNotification_MinorPatchKindMapsToItsOwnEvent`
#[tokio::test]
async fn minor_patch_kind_maps_to_its_own_event() {
    let webhook = FakeChannel::webhook();
    let fixture = Fixture::start(
        vec![route("release.minor_patch_available", "", "", &["webhook"])],
        &[Arc::clone(&webhook) as Arc<dyn Channel>],
    );

    fixture.publish_release(RELEASE_KIND_MINOR_PATCH, "1.3.0");

    assert_eq!(
        webhook.first().await.event,
        EventName::ReleaseMinorPatchAvailable
    );
    let marks = fixture.watermarks.at_least(1).await;
    assert_eq!(marks[0], mark("minor_patch", "1.3.0"));
    fixture.started.stop().await;
}

/// Go: `TestReleaseNotification_WatermarkFailureStillDelivered`
#[tokio::test]
async fn watermark_failure_still_delivered() {
    let webhook = FakeChannel::webhook();
    let fixture = Fixture::start(
        release_route(&["webhook"]),
        &[Arc::clone(&webhook) as Arc<dyn Channel>],
    );
    fixture.watermarks.fail.store(true, Ordering::SeqCst);

    fixture.publish_release(RELEASE_KIND_MAJOR, "2.0.0");

    webhook.first().await;
    fixture.watermarks.at_least(1).await;
    fixture.started.stop().await;
}

/// A kind neither watermark column knows is refused, not delivered (`releaseEventForKind`).
#[tokio::test]
async fn an_unknown_release_kind_is_not_delivered() {
    let webhook = FakeChannel::webhook();
    let fixture = Fixture::start(
        release_route(&["webhook"]),
        &[Arc::clone(&webhook) as Arc<dyn Channel>],
    );

    fixture.publish_release("patch", "1.2.4");

    tokio::time::sleep(SETTLE).await;
    assert!(webhook.received().is_empty());
    assert!(fixture.watermarks.received().is_empty());
    fixture.started.stop().await;
}
