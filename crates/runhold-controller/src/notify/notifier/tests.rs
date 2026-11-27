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

use std::sync::Arc;
use std::time::Duration;

use jiff::SignedDuration;
use runhold_protocol::wire::{PruneCategoryResult, PruneResult};
use tokio::time::Instant;

use super::*;
use crate::eventbus::Event;
use crate::image::check::StaleImage;
use crate::maintenance::jobs::NotifyPolicy;
use crate::maintenance::model::JobType;
use crate::maintenance::report::{RunReport, RunSummary, TargetResult};
use crate::notify::Severity;
use crate::notify::testing::{
    BlockingChannel, FakeChannel, FakeRecorder, SETTLE, WAIT, channels, config, publish_map,
    publish_report, refreshed, report, route, route_all_to, start,
};

mod release;

/// A notifier delivering everything to `webhook`.
fn to_webhook(bus: &Bus, webhook: &Arc<FakeChannel>) -> crate::notify::testing::Started {
    start(
        bus,
        &config(route_all_to(&["webhook"])),
        channels(&[Arc::clone(webhook) as Arc<dyn Channel>]),
        None,
    )
}

/// Go: `TestNotifier_DigestRefreshAppliedRoutesToWebhook`
#[tokio::test]
async fn digest_refresh_applied_routes_to_webhook() {
    let bus = Bus::new();
    let webhook = FakeChannel::webhook();
    let notifier = to_webhook(&bus, &webhook);

    publish_report(&bus, refreshed(3, 2));

    let note = webhook.first().await;
    assert_eq!(note.event, EventName::DigestRefreshApplied);
    assert_eq!(note.resource_id, "digest-refresh");
    assert_eq!(note.summary, "2 of 3 targets refreshed");
    assert_eq!(note.link, "/maintenance/digest-refresh?runId=run-1");
    notifier.stop().await;
}

/// Go: `TestNotifier_DigestRefreshSkippedSuppressedByDefault`
#[tokio::test]
async fn digest_refresh_skipped_suppressed_by_default() {
    let bus = Bus::new();
    let webhook = FakeChannel::webhook();
    let notifier = to_webhook(&bus, &webhook);

    publish_report(
        &bus,
        report(
            "digest-refresh",
            JobType::DigestRefresh,
            RunSummary {
                scanned: 3,
                ..RunSummary::default()
            },
            NotifyPolicy::default(),
        ),
    );

    // A negative wait: nothing to observe but the absence of a delivery.
    tokio::time::sleep(SETTLE).await;
    assert!(webhook.received().is_empty());
    notifier.stop().await;
}

/// A prune run of one target that reclaimed `reclaimed` bytes of images.
fn prune_report(summary: RunSummary, notify: NotifyPolicy, reclaimed: u64) -> RunReport {
    let mut run = report("prune", JobType::Prune, summary, notify);
    run.targets = vec![TargetResult {
        prune: Some(PruneResult {
            images: Some(PruneCategoryResult {
                space_reclaimed: reclaimed,
                ..PruneCategoryResult::default()
            }),
            ..PruneResult::default()
        }),
        ..TargetResult::default()
    }];
    run
}

/// Go: `TestNotifier_PruneThresholdExceeded`
#[tokio::test]
async fn prune_threshold_exceeded() {
    let bus = Bus::new();
    let webhook = FakeChannel::webhook();
    let notifier = to_webhook(&bus, &webhook);

    publish_report(
        &bus,
        prune_report(
            RunSummary {
                scanned: 1,
                updated: 1,
                ..RunSummary::default()
            },
            NotifyPolicy {
                on_reclaimed_space_over: "1GB".to_owned(),
                ..NotifyPolicy::default()
            },
            2_000_000_000,
        ),
    );

    let note = webhook.first().await;
    assert_eq!(note.event, EventName::PruneThresholdExceeded);
    assert_eq!(note.summary, "reclaimed 2.0 GB across 1 nodes");
    notifier.stop().await;
}

/// Go: `TestNotifier_PruneFailedTakesPriorityOverThreshold`
#[tokio::test]
async fn prune_failed_takes_priority_over_threshold() {
    let bus = Bus::new();
    let webhook = FakeChannel::webhook();
    let notifier = to_webhook(&bus, &webhook);

    publish_report(
        &bus,
        prune_report(
            RunSummary {
                scanned: 2,
                failed: 1,
                ..RunSummary::default()
            },
            NotifyPolicy {
                on_failure: true,
                on_reclaimed_space_over: "1GB".to_owned(),
                ..NotifyPolicy::default()
            },
            2_000_000_000,
        ),
    );

    let note = webhook.first().await;
    assert_eq!(note.event, EventName::PruneFailed);
    assert_eq!(note.summary, "1 of 2 nodes failed");
    notifier.stop().await;
}

/// Go: `TestNotifier_ImageScan`
#[tokio::test]
async fn image_scan() {
    let cases = [
        (
            "Completes_WhenOnSuccess",
            RunSummary {
                scanned: 5,
                ..RunSummary::default()
            },
            NotifyPolicy {
                on_success: true,
                ..NotifyPolicy::default()
            },
            Some((EventName::ImageScanCompleted, "scanned 5 targets")),
        ),
        (
            "Completed_SuppressedWithoutOnSuccess",
            RunSummary {
                scanned: 5,
                ..RunSummary::default()
            },
            NotifyPolicy::default(),
            None,
        ),
        (
            "Failed_WhenOnFailure",
            RunSummary {
                scanned: 5,
                failed: 2,
                ..RunSummary::default()
            },
            NotifyPolicy {
                on_failure: true,
                ..NotifyPolicy::default()
            },
            Some((EventName::ImageScanFailed, "scanned 5 targets, 2 failed")),
        ),
        (
            "Failed_NotSuppressedByOnSuccess",
            RunSummary {
                scanned: 5,
                failed: 2,
                ..RunSummary::default()
            },
            NotifyPolicy {
                on_success: true,
                ..NotifyPolicy::default()
            },
            None,
        ),
    ];
    for (name, summary, policy, want) in cases {
        let bus = Bus::new();
        let webhook = FakeChannel::webhook();
        let notifier = to_webhook(&bus, &webhook);

        publish_report(&bus, report("image-scan", JobType::Scan, summary, policy));

        if let Some((event, summary)) = want {
            let note = webhook.first().await;
            assert_eq!(note.event, event, "{name}");
            assert_eq!(note.summary, summary, "{name}");
        } else {
            tokio::time::sleep(SETTLE).await;
            assert!(webhook.received().is_empty(), "{name}");
        }
        notifier.stop().await;
    }
}

/// Go: `TestNotifier_JobRunSkippedNeverNotifies`
#[tokio::test]
async fn job_run_skipped_never_notifies() {
    let bus = Bus::new();
    let webhook = FakeChannel::webhook();
    let notifier = to_webhook(&bus, &webhook);
    let mut skipped = report(
        "prune",
        JobType::Prune,
        RunSummary::default(),
        NotifyPolicy::default(),
    );
    skipped.skip_reason = "skipped: a digest_refresh job run is already active".to_owned();

    bus.publish(&Event::new(EventType::JobRunSkipped, skipped));

    tokio::time::sleep(SETTLE).await;
    assert!(webhook.received().is_empty());
    notifier.stop().await;
}

/// Go: `TestNotifier_NoMatchingRouteSuppressesDelivery`
#[tokio::test]
async fn no_matching_route_suppresses_delivery() {
    let bus = Bus::new();
    let webhook = FakeChannel::webhook();
    let notifier = start(
        &bus,
        &config(vec![route("prune.failed", "", "", &["webhook"])]),
        channels(&[Arc::clone(&webhook) as Arc<dyn Channel>]),
        None,
    );

    publish_report(&bus, refreshed(1, 1));

    tokio::time::sleep(SETTLE).await;
    assert!(webhook.received().is_empty());
    notifier.stop().await;
}

/// Go: `TestNotifier_ExplicitSuppressionRouteSendsNowhere`
#[tokio::test]
async fn explicit_suppression_route_sends_nowhere() {
    let bus = Bus::new();
    let webhook = FakeChannel::webhook();
    let notifier = start(
        &bus,
        &config(vec![route("digest_refresh.applied", "", "", &[])]),
        channels(&[Arc::clone(&webhook) as Arc<dyn Channel>]),
        None,
    );

    publish_report(&bus, refreshed(1, 1));

    tokio::time::sleep(SETTLE).await;
    assert!(webhook.received().is_empty());
    notifier.stop().await;
}

/// Go: `TestNotifier_DedupSuppressesRepeatWithinWindow`
#[tokio::test]
async fn dedup_suppresses_repeat_within_window() {
    let bus = Bus::new();
    let webhook = FakeChannel::webhook();
    let mut notifications = config(route_all_to(&["webhook"]));
    notifications.dedup_window = SignedDuration::from_hours(1);
    let notifier = start(
        &bus,
        &notifications,
        channels(&[Arc::clone(&webhook) as Arc<dyn Channel>]),
        None,
    );

    publish_report(&bus, refreshed(1, 1));
    webhook.first().await;
    publish_report(&bus, refreshed(1, 1));

    tokio::time::sleep(SETTLE).await;
    assert_eq!(webhook.received().len(), 1);
    notifier.stop().await;
}

/// Go: `TestNotifier_UnknownChannelNameIsSkippedNotFatal`
#[tokio::test]
async fn unknown_channel_name_is_skipped_not_fatal() {
    let bus = Bus::new();
    let webhook = FakeChannel::webhook();
    let notifier = start(
        &bus,
        &config(route_all_to(&["gotify", "webhook"])),
        channels(&[Arc::clone(&webhook) as Arc<dyn Channel>]),
        None,
    );

    publish_report(&bus, refreshed(1, 1));

    webhook.first().await;
    notifier.stop().await;
}

/// A notifier delivering everything to `webhook` with a flap window of `window`.
fn flapping(
    bus: &Bus,
    webhook: &Arc<FakeChannel>,
    window: Duration,
) -> crate::notify::testing::Started {
    let mut notifications = config(route_all_to(&["webhook"]));
    notifications.flap_suppression_window = SignedDuration::try_from(window).expect("a window");
    start(
        bus,
        &notifications,
        channels(&[Arc::clone(webhook) as Arc<dyn Channel>]),
        None,
    )
}

/// Go: `TestNotifier_AgentOfflineFlapSuppression`
#[tokio::test(start_paused = true)]
async fn agent_offline_flap_suppression() {
    let bus = Bus::new();
    let webhook = FakeChannel::webhook();
    let notifier = flapping(&bus, &webhook, Duration::from_millis(500));

    publish_map(
        &bus,
        EventType::AgentStatusChanged,
        &[("agentId", "agent-1"), ("status", "offline")],
    );
    publish_map(
        &bus,
        EventType::AgentStatusChanged,
        &[("agentId", "agent-1"), ("status", "online")],
    );

    // A real elapsed window: past the flap window, no alert may have fired.
    tokio::time::sleep(Duration::from_millis(700)).await;
    assert!(webhook.received().is_empty());
    notifier.stop().await;
}

/// A refused hello's announcement (`agent.status_changed` with the stored `offline` status
/// unchanged, finding 248) is not a transition: it starts no `agent.offline` alert.
#[tokio::test(start_paused = true)]
async fn a_row_change_starts_no_offline_alert() {
    let bus = Bus::new();
    let webhook = FakeChannel::webhook();
    let notifier = flapping(&bus, &webhook, Duration::from_millis(500));

    bus.publish(&crate::hub::agent_row_changed("agent-1", "offline"));

    tokio::time::sleep(Duration::from_millis(700)).await;
    assert!(webhook.received().is_empty());
    notifier.stop().await;
}

/// Go: `TestNotifier_RevocationCancelsAPendingOfflineAlert`
#[tokio::test(start_paused = true)]
async fn revocation_cancels_a_pending_offline_alert() {
    let bus = Bus::new();
    let webhook = FakeChannel::webhook();
    let notifier = flapping(&bus, &webhook, Duration::from_millis(500));

    publish_map(
        &bus,
        EventType::AgentStatusChanged,
        &[("agentId", "agent-1"), ("status", "offline")],
    );
    publish_map(&bus, EventType::AgentRevoked, &[("agentId", "agent-1")]);

    tokio::time::sleep(Duration::from_millis(700)).await;
    assert!(webhook.received().is_empty());
    notifier.stop().await;
}

/// Go: `TestNotifier_AgentOfflineFiresAfterWindow`
#[tokio::test]
async fn agent_offline_fires_after_window() {
    let bus = Bus::new();
    let webhook = FakeChannel::webhook();
    let notifier = flapping(&bus, &webhook, Duration::from_millis(10));

    publish_map(
        &bus,
        EventType::AgentStatusChanged,
        &[("agentId", "agent-1"), ("status", "offline")],
    );

    let note = webhook.first().await;
    assert_eq!(note.event, EventName::AgentOffline);
    assert_eq!(note.resource_id, "agent-1");
    assert_eq!(
        note.summary,
        "agent agent-1 has been offline for at least 10ms"
    );
    notifier.stop().await;
}

/// Go: `TestNotifier_NodeUnhealthyFiresImmediately`
#[tokio::test]
async fn node_unhealthy_fires_immediately() {
    let bus = Bus::new();
    let webhook = FakeChannel::webhook();
    let notifier = to_webhook(&bus, &webhook);

    publish_map(
        &bus,
        EventType::NodeStatusChanged,
        &[
            ("nodeId", "node-2"),
            ("status", "down"),
            ("previousStatus", "ready"),
        ],
    );

    let note = webhook.first().await;
    assert_eq!(note.event, EventName::NodeUnhealthy);
    assert_eq!(note.resource_id, "node-2");
    assert_eq!(note.summary, "node node-2 reported Swarm status \"down\"");
    notifier.stop().await;
}

/// Go: `TestNotifier_NodeStatusBackToReadyNeverNotifies`
#[tokio::test]
async fn node_status_back_to_ready_never_notifies() {
    let bus = Bus::new();
    let webhook = FakeChannel::webhook();
    let notifier = to_webhook(&bus, &webhook);

    publish_map(
        &bus,
        EventType::NodeStatusChanged,
        &[
            ("nodeId", "node-3"),
            ("status", "ready"),
            ("previousStatus", "down"),
        ],
    );

    tokio::time::sleep(SETTLE).await;
    assert!(webhook.received().is_empty());
    notifier.stop().await;
}

/// Go: `TestNotifier_AgentDegradedNeverNotifiesNodeUnhealthy`
#[tokio::test]
async fn agent_degraded_never_notifies_node_unhealthy() {
    let bus = Bus::new();
    let webhook = FakeChannel::webhook();
    let notifier = to_webhook(&bus, &webhook);

    publish_map(
        &bus,
        EventType::AgentStatusChanged,
        &[("agentId", "agent-2"), ("status", "degraded")],
    );

    tokio::time::sleep(SETTLE).await;
    assert!(webhook.received().is_empty());
    notifier.stop().await;
}

/// One service case: its name, the payload, and the event, resource and summary expected.
type ServiceCase<'a> = (
    &'a str,
    &'a [(&'static str, &'a str)],
    EventName,
    &'a str,
    &'a str,
);

/// Go: `TestNotifier_ServiceFires`
#[tokio::test]
async fn service_fires() {
    let cases: [ServiceCase<'_>; 3] = [
        (
            "UpdateFailedFiresOnPause",
            &[
                ("serviceId", "svc-1"),
                ("name", "web"),
                ("state", "paused"),
                ("previousState", "updating"),
                ("message", "update paused due to failure"),
            ],
            EventName::ServiceUpdateFailed,
            "svc-1",
            "service web update failed: update paused due to failure",
        ),
        (
            "RolledBackFiresOnRollbackCompleted",
            &[
                ("serviceId", "svc-2"),
                ("name", "api"),
                ("state", "rollback_completed"),
                ("previousState", "rollback_started"),
            ],
            EventName::ServiceRolledBack,
            "svc-2",
            "service api rolled back automatically",
        ),
        (
            "RolledBackFiresOnFirstObservedCompleted",
            &[
                ("serviceId", "svc-2b"),
                ("name", "api"),
                ("state", "rollback_completed"),
                ("previousState", ""),
            ],
            EventName::ServiceRolledBack,
            "svc-2b",
            "service api rolled back automatically",
        ),
    ];
    for (name, payload, event, resource_id, summary) in cases {
        let bus = Bus::new();
        let webhook = FakeChannel::webhook();
        let notifier = to_webhook(&bus, &webhook);

        publish_map(&bus, EventType::ServiceUpdateStatusChanged, payload);

        let note = webhook.first().await;
        assert_eq!(note.event, event, "{name}");
        assert_eq!(note.resource_id, resource_id, "{name}");
        assert_eq!(note.summary, summary, "{name}");
        assert_eq!(note.link, format!("/workloads/{resource_id}"), "{name}");
        notifier.stop().await;
    }
}

/// Go: `TestNotifier_ServiceSilent`
#[tokio::test]
async fn service_silent() {
    let cases: [(&str, &[(&'static str, &str)]); 3] = [
        (
            "RollbackEntryDoesNotFireYet",
            &[
                ("serviceId", "svc-3"),
                ("name", "api"),
                ("state", "rollback_started"),
                ("previousState", "paused"),
            ],
        ),
        (
            "RollbackPhaseAdvanceNeverRefires",
            &[
                ("serviceId", "svc-3b"),
                ("name", "api"),
                ("state", "rollback_completed"),
                ("previousState", "rollback_completed"),
            ],
        ),
        (
            "UpdateCompletedNeverNotifies",
            &[
                ("serviceId", "svc-4"),
                ("name", "web"),
                ("state", "completed"),
                ("previousState", "updating"),
            ],
        ),
    ];
    for (name, payload) in cases {
        let bus = Bus::new();
        let webhook = FakeChannel::webhook();
        let notifier = to_webhook(&bus, &webhook);

        publish_map(&bus, EventType::ServiceUpdateStatusChanged, payload);

        tokio::time::sleep(SETTLE).await;
        assert!(webhook.received().is_empty(), "{name}");
        notifier.stop().await;
    }
}

/// A recorder of the rollbacks detected.
#[derive(Debug, Default)]
struct Rollbacks(std::sync::atomic::AtomicUsize);

impl metrics::Recorder for Rollbacks {
    fn set_agent_connected(&self, _agent_id: &str, _connected: bool) {}
    fn set_agent_last_seen(&self, _agent_id: &str, _seen_at: jiff::Timestamp) {}
    fn record_service_restart(&self) {}
    fn record_service_removal(&self) {}
    fn inc_terminal_sessions(&self) {}
    fn dec_terminal_sessions(&self) {}
    fn record_image_scan(&self) {}
    fn record_release_check(&self) {}
    fn record_digest_refresh(&self, _failed: bool) {}
    fn record_prune_run(&self, _failed: bool) {}
    fn add_prune_reclaimed_bytes(&self, _bytes: u64) {}
    fn record_rollback_detected(&self) {
        self.0.fetch_add(1, std::sync::atomic::Ordering::SeqCst);
    }
}

/// Entering a rollback counts it at once, whatever its phase, and staying in one does not count
/// it again (`handleServiceUpdateStatus`'s metric branch).
#[tokio::test]
async fn entering_a_rollback_counts_it_once() {
    let bus = Bus::new();
    let rollbacks = Arc::new(Rollbacks::default());
    let notifier = crate::notify::testing::started(
        Notifier::new(
            bus.clone(),
            &config(Vec::new()),
            HashMap::new(),
            None,
            crate::hub::testing::test_clock(),
        )
        .with_metrics(Arc::clone(&rollbacks) as Arc<dyn metrics::Recorder>),
    );
    for (state, previous) in [
        ("rollback_started", "paused"),
        ("rollback_completed", "rollback_started"),
        ("rollback_completed", ""),
    ] {
        publish_map(
            &bus,
            EventType::ServiceUpdateStatusChanged,
            &[
                ("serviceId", "svc-1"),
                ("state", state),
                ("previousState", previous),
            ],
        );
    }

    crate::hub::testing::wait_for(WAIT, "two rollbacks", || {
        rollbacks.0.load(std::sync::atomic::Ordering::SeqCst) >= 2
    })
    .await;
    tokio::time::sleep(SETTLE).await;
    assert_eq!(rollbacks.0.load(std::sync::atomic::Ordering::SeqCst), 2);
    notifier.stop().await;
}

/// Go: `TestNotifier_ImageScanFailed_RoutesBySeverity`
#[tokio::test]
async fn image_scan_failed_routes_by_severity() {
    let bus = Bus::new();
    let critical = FakeChannel::named("critical");
    let warning = FakeChannel::named("warning");
    let notifier = start(
        &bus,
        &config(vec![
            route("", "critical", "", &["critical"]),
            route("", "warning", "", &["warning"]),
        ]),
        channels(&[
            Arc::clone(&critical) as Arc<dyn Channel>,
            Arc::clone(&warning) as Arc<dyn Channel>,
        ]),
        None,
    );

    publish_report(
        &bus,
        report(
            "image-scan",
            JobType::Scan,
            RunSummary {
                scanned: 5,
                failed: 2,
                ..RunSummary::default()
            },
            NotifyPolicy {
                on_failure: true,
                ..NotifyPolicy::default()
            },
        ),
    );

    let note = critical.first().await;
    assert_eq!(note.event, EventName::ImageScanFailed);
    assert_eq!(note.severity, Severity::Critical);
    tokio::time::sleep(SETTLE).await;
    assert!(warning.received().is_empty());
    notifier.stop().await;
}

fn stale(image_ref: &str, platform: &str, last_success_at: &str) -> StaleImage {
    StaleImage {
        image_ref: image_ref.to_owned(),
        platform: platform.to_owned(),
        last_success_at: last_success_at.to_owned(),
    }
}

/// Go: `TestNotifier_ImageCheckStaleFires`
#[tokio::test]
async fn image_check_stale_fires() {
    let bus = Bus::new();
    let webhook = FakeChannel::webhook();
    let notifier = to_webhook(&bus, &webhook);

    bus.publish(&Event::new(
        EventType::ImageCheckStale,
        vec![stale(
            "ghcr.io/acme/app:latest",
            "linux/amd64",
            "2026-08-01T00:00:00Z",
        )],
    ));

    let note = webhook.first().await;
    assert_eq!(note.event, EventName::ImageCheckStale);
    assert_eq!(note.severity, Severity::Warning);
    assert_eq!(note.resource_id, "ghcr.io/acme/app:latest@linux/amd64");
    assert_eq!(
        note.summary,
        "ghcr.io/acme/app:latest (linux/amd64) last succeeded at 2026-08-01T00:00:00Z, beyond \
         the staleness threshold"
    );
    assert_eq!(note.link, "/resources/images");
    notifier.stop().await;
}

/// Go: `TestNotifier_ImageCheckStale_DedupsByImageRefAndPlatform`
#[tokio::test]
async fn image_check_stale_dedups_by_image_ref_and_platform() {
    let bus = Bus::new();
    let webhook = FakeChannel::webhook();
    let notifier = to_webhook(&bus, &webhook);

    for platform in ["linux/amd64", "linux/amd64", "linux/arm64"] {
        bus.publish(&Event::new(
            EventType::ImageCheckStale,
            vec![stale("ghcr.io/acme/app:latest", platform, "")],
        ));
    }

    crate::hub::testing::wait_for(WAIT, "one notification per platform", || {
        webhook.received().len() >= 2
    })
    .await;
    tokio::time::sleep(SETTLE).await;
    let calls = webhook.received();
    assert_eq!(calls.len(), 2, "{calls:?}");
    assert_eq!(
        calls[0].summary,
        "ghcr.io/acme/app:latest (linux/amd64) has had no successful registry check within the \
         staleness threshold"
    );
    notifier.stop().await;
}

/// Go: `TestNotifier_ImageCheckStale_OneBatchedEventProducesOneNotificationPerRow`
#[tokio::test]
async fn image_check_stale_one_batched_event_produces_one_notification_per_row() {
    let bus = Bus::new();
    let webhook = FakeChannel::webhook();
    let notifier = to_webhook(&bus, &webhook);

    bus.publish(&Event::new(
        EventType::ImageCheckStale,
        vec![
            stale("ghcr.io/acme/app-a:latest", "linux/amd64", ""),
            stale("ghcr.io/acme/app-b:latest", "linux/amd64", ""),
            stale("ghcr.io/acme/app-c:latest", "linux/arm64", ""),
        ],
    ));

    crate::hub::testing::wait_for(WAIT, "one notification per row", || {
        webhook.received().len() >= 3
    })
    .await;
    let seen: Vec<String> = webhook
        .received()
        .into_iter()
        .map(|note| note.resource_id)
        .collect();
    assert_eq!(
        seen,
        [
            "ghcr.io/acme/app-a:latest@linux/amd64",
            "ghcr.io/acme/app-b:latest@linux/amd64",
            "ghcr.io/acme/app-c:latest@linux/arm64",
        ]
    );
    notifier.stop().await;
}

/// Go: `TestNotifier_RecordsSuccessfulDispatch`
#[tokio::test]
async fn records_successful_dispatch() {
    let bus = Bus::new();
    let webhook = FakeChannel::webhook();
    let recorder = Arc::new(FakeRecorder::default());
    let notifier = start(
        &bus,
        &config(route_all_to(&["webhook"])),
        channels(&[Arc::clone(&webhook) as Arc<dyn Channel>]),
        Some(Arc::clone(&recorder) as Arc<dyn DispatchRecorder>),
    );

    publish_report(&bus, refreshed(3, 2));

    let record = recorder.first().await;
    assert_eq!(record.event, EventName::DigestRefreshApplied);
    assert_eq!(record.channel, "webhook");
    assert_eq!(record.outcome, DispatchOutcome::Success);
    assert_eq!(record.error_class, "");
    assert_eq!(record.target_type, "job");
    assert_eq!(record.summary, "2 of 3 targets refreshed");
    notifier.stop().await;
}

/// Go: `TestNotifier_RecordsFailedDispatch`
#[tokio::test]
async fn records_failed_dispatch() {
    let bus = Bus::new();
    let webhook = FakeChannel::webhook();
    webhook.fail_with(Some("boom"));
    let recorder = Arc::new(FakeRecorder::default());
    let notifier = start(
        &bus,
        &config(route_all_to(&["webhook"])),
        channels(&[Arc::clone(&webhook) as Arc<dyn Channel>]),
        Some(Arc::clone(&recorder) as Arc<dyn DispatchRecorder>),
    );

    publish_report(&bus, refreshed(3, 2));

    let record = recorder.first().await;
    assert_eq!(record.outcome, DispatchOutcome::Failure);
    assert_eq!(record.error_class, "error");
    notifier.stop().await;
}

/// A persisted dispatch about a service tells the timeline's notify lane, after the write; one
/// about anything else does not (`persistDispatch`).
#[tokio::test]
async fn a_persisted_service_dispatch_is_announced() {
    let bus = Bus::new();
    let mut announcements = bus.subscribe();
    let webhook = FakeChannel::webhook();
    let recorder = Arc::new(FakeRecorder::default());
    let notifier = start(
        &bus,
        &config(route_all_to(&["webhook"])),
        channels(&[Arc::clone(&webhook) as Arc<dyn Channel>]),
        Some(Arc::clone(&recorder) as Arc<dyn DispatchRecorder>),
    );

    publish_report(&bus, refreshed(1, 1));
    publish_map(
        &bus,
        EventType::ServiceUpdateStatusChanged,
        &[("serviceId", "svc-1"), ("name", "web"), ("state", "paused")],
    );

    let announced = tokio::time::timeout(WAIT, async {
        loop {
            let event = announcements.recv().await.expect("an event");
            if event.event_type == EventType::NotificationDispatched {
                return event
                    .payload::<StringPayload>()
                    .and_then(|payload| payload.get("serviceId").cloned());
            }
        }
    })
    .await
    .expect("a notification.dispatched event");
    assert_eq!(announced.as_deref(), Some("svc-1"));
    assert_eq!(recorder.received().len(), 2);
    tokio::time::sleep(SETTLE).await;
    assert!(
        std::iter::from_fn(|| announcements.try_recv().ok())
            .all(|event| event.event_type != EventType::NotificationDispatched),
        "the job's dispatch was announced too"
    );
    notifier.stop().await;
}

/// Go: `TestNotifier_StopDrainsPendingRecords`
#[tokio::test]
async fn stop_drains_pending_records() {
    let bus = Bus::new();
    let webhook = FakeChannel::webhook();
    let recorder = Arc::new(FakeRecorder::default());
    let notifier = start(
        &bus,
        &config(route_all_to(&["webhook"])),
        channels(&[Arc::clone(&webhook) as Arc<dyn Channel>]),
        Some(Arc::clone(&recorder) as Arc<dyn DispatchRecorder>),
    );

    publish_report(&bus, refreshed(3, 2));
    webhook.first().await;
    notifier.stop().await;

    assert_eq!(recorder.received().len(), 1);
}

/// Go: `TestNotifier_StopDoesNotPanicOnPendingFlapCallback`
#[tokio::test]
async fn stop_does_not_panic_on_pending_flap_callback() {
    let bus = Bus::new();
    let webhook = FakeChannel::webhook();
    let recorder = Arc::new(FakeRecorder::default());
    let mut notifications = config(route_all_to(&["webhook"]));
    notifications.flap_suppression_window = SignedDuration::from_nanos(1);
    for _ in 0..20 {
        let notifier = start(
            &bus,
            &notifications,
            channels(&[Arc::clone(&webhook) as Arc<dyn Channel>]),
            Some(Arc::clone(&recorder) as Arc<dyn DispatchRecorder>),
        );
        publish_map(
            &bus,
            EventType::AgentStatusChanged,
            &[("agentId", "agent-1"), ("status", "offline")],
        );
        notifier.stop().await;
    }
}

/// Go: `TestNotifier_StopReturnsWithinDeadlineWhenChannelIgnoresContext`
#[tokio::test]
async fn stop_returns_within_deadline_when_channel_ignores_context() {
    let bus = Bus::new();
    let blocker = Arc::new(BlockingChannel::default());
    let recorder = Arc::new(FakeRecorder::default());
    let notifier = start(
        &bus,
        &config(route_all_to(&["webhook"])),
        channels(&[Arc::clone(&blocker) as Arc<dyn Channel>]),
        Some(Arc::clone(&recorder) as Arc<dyn DispatchRecorder>),
    );
    publish_report(&bus, refreshed(1, 1));
    // An ordering barrier: the loop is inside the blocked send before the stop.
    tokio::time::sleep(Duration::from_millis(5)).await;
    notifier.parent.cancel();

    let start = Instant::now();
    notifier
        .notifier
        .stop(Instant::now() + Duration::from_millis(20))
        .await;

    assert!(
        start.elapsed() < Duration::from_secs(1),
        "{:?}",
        start.elapsed()
    );
    blocker.release.cancel();
}

/// Go: `TestNotifier_StopIsIdempotent`
#[tokio::test]
async fn stop_is_idempotent() {
    let bus = Bus::new();
    let webhook = FakeChannel::webhook();
    let recorder = Arc::new(FakeRecorder::default());
    let notifier = Arc::new(start(
        &bus,
        &config(route_all_to(&["webhook"])),
        channels(&[Arc::clone(&webhook) as Arc<dyn Channel>]),
        Some(Arc::clone(&recorder) as Arc<dyn DispatchRecorder>),
    ));
    notifier.parent.cancel();
    let deadline = Instant::now() + WAIT;

    let stops: Vec<_> = (0..5)
        .map(|_| {
            let notifier = Arc::clone(&notifier);
            tokio::spawn(async move { notifier.notifier.stop(deadline).await })
        })
        .collect();
    for stop in stops {
        stop.await.expect("a stop that does not panic");
    }
}

/// Go: `TestNotifier_StopTeardownSurvivesCallerDeadline`
#[tokio::test]
async fn stop_teardown_survives_caller_deadline() {
    let bus = Bus::new();
    let blocker = Arc::new(BlockingChannel::default());
    let recorder = Arc::new(FakeRecorder::default());
    let notifier = start(
        &bus,
        &config(route_all_to(&["webhook"])),
        channels(&[Arc::clone(&blocker) as Arc<dyn Channel>]),
        Some(Arc::clone(&recorder) as Arc<dyn DispatchRecorder>),
    );
    publish_report(&bus, refreshed(1, 1));
    // An ordering barrier, as above.
    tokio::time::sleep(Duration::from_millis(5)).await;
    notifier.parent.cancel();
    notifier
        .notifier
        .stop(Instant::now() + Duration::from_millis(1))
        .await;

    let release_delay = Duration::from_millis(30);
    let release = blocker.release.clone();
    tokio::spawn(async move {
        // A real elapsed window before the blocked send is let go.
        tokio::time::sleep(release_delay).await;
        release.cancel();
    });
    let start = Instant::now();
    notifier.notifier.stop(Instant::now() + WAIT).await;

    assert!(
        start.elapsed() >= release_delay / 2,
        "the second stop returned after {:?}, without waiting for the teardown",
        start.elapsed()
    );
}

/// Go: `TestStartStopNotifications` (`internal/server/server_test.go`): a notifier started and
/// stopped at once, with nothing configured, stops cleanly.
#[tokio::test]
async fn start_stop_notifications() {
    let bus = Bus::new();
    let notifier = start(&bus, &config(Vec::new()), HashMap::new(), None);

    notifier.stop().await;

    assert_eq!(bus.subscriber_count(), 0);
}
