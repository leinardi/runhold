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

//! What each bus event means for notifications (`handle` and the `handle*` methods). Every
//! other event, `job.run_skipped` included (no canonical event: "do not spam"), is ignored.

use std::sync::Arc;

use runhold_protocol::go_text::{format_duration, quote};
use service_kit::tokio_util::sync::CancellationToken;

use super::budget::UiPublishBudget;
use super::{Inner, StringPayload};
use crate::eventbus::{Event, EventType, Subscription};
use crate::image::check::release::{RELEASE_KIND_MAJOR, RELEASE_KIND_MINOR_PATCH};
use crate::image::check::{ReleaseEvent, StaleImage};
use crate::maintenance::report::RunReport;
use crate::notify::classify::{RESOURCE_TYPE_JOB, classify_run_report};
use crate::notify::{EventName, Notification};

/// The resource types of agent, node, service and image notifications.
const RESOURCE_TYPE_AGENT: &str = "agent";
const RESOURCE_TYPE_NODE: &str = "node";
pub(super) const RESOURCE_TYPE_SERVICE: &str = "service";
const RESOURCE_TYPE_IMAGE: &str = "image";

/// Docker's healthy `NodeState` (`swarmNodeStateReady`); every other one is `node.unhealthy`.
const NODE_STATE_READY: &str = "ready";

/// Docker's `UpdateStatus.State` values: `paused` is an update stopped on failure, `rollback_*`
/// the three rollback phases.
const UPDATE_STATE_PAUSED: &str = "paused";
const UPDATE_STATE_ROLLBACK_PREFIX: &str = "rollback_";
const UPDATE_STATE_ROLLBACK_COMPLETED: &str = "rollback_completed";

/// Dispatches one bus event (`handle`).
pub(super) async fn handle(
    inner: &Arc<Inner>,
    run: &CancellationToken,
    subscription: &Subscription,
    event: &Event,
) {
    match event.event_type {
        EventType::JobRunCompleted => {
            if let Some(report) = event.payload::<RunReport>() {
                handle_run_report(inner, run, subscription, report).await;
            }
        }
        EventType::AgentStatusChanged | EventType::AgentRevoked => {
            if let Some(payload) = event.payload::<StringPayload>() {
                handle_agent_event(inner, run, event.event_type, payload);
            }
        }
        EventType::NodeStatusChanged => {
            if let Some(payload) = event.payload::<StringPayload>() {
                handle_node_status(
                    inner,
                    run,
                    subscription,
                    field(payload, "nodeId"),
                    field(payload, "status"),
                )
                .await;
            }
        }
        EventType::ServiceUpdateStatusChanged => {
            if let Some(payload) = event.payload::<StringPayload>() {
                handle_service_update_status(inner, run, subscription, payload).await;
            }
        }
        EventType::ImageCheckStale => {
            if let Some(stale) = event.payload::<Vec<StaleImage>>() {
                handle_image_check_stale(inner, run, subscription, stale).await;
            }
        }
        EventType::ReleaseDetected => {
            if let Some(releases) = event.payload::<Vec<ReleaseEvent>>() {
                handle_release_detected(inner, run, subscription, releases).await;
            }
        }
        // Every other event is irrelevant to notifications.
        EventType::InventoryUpdated
        | EventType::ContainerStatusChanged
        | EventType::ServiceStatusChanged
        | EventType::AuditEvent
        | EventType::LogsChunk
        | EventType::LogsEnd
        | EventType::ImageCheckCompleted
        | EventType::DigestRefreshApplied
        | EventType::DigestRefreshFailed
        | EventType::DigestRefreshSkipped
        | EventType::RegistryAuthFailed
        | EventType::NotificationUi
        | EventType::JobRunStarted
        | EventType::JobRunSkipped
        | EventType::DockerEvent
        | EventType::NotificationDispatched
        | EventType::TerminalSessionChanged => {}
    }
}

/// A key of a string payload, empty when absent (Go's map read).
fn field<'a>(payload: &'a StringPayload, key: &str) -> &'a str {
    payload.get(key).map_or("", String::as_str)
}

async fn handle_run_report(
    inner: &Inner,
    run: &CancellationToken,
    subscription: &Subscription,
    report: &RunReport,
) {
    let Some((event, summary)) = classify_run_report(report) else {
        return;
    };
    inner
        .dispatch(
            run,
            Some(subscription),
            &Notification {
                event,
                severity: event.default_severity(),
                resource_type: RESOURCE_TYPE_JOB.to_owned(),
                resource_id: report.job_name.clone(),
                summary,
                link: run_link(&report.job_name, &report.run_id),
                occurred_at: report.ended,
            },
        )
        .await;
}

/// An agent leaving: a status change, which may be an outage, or a revocation, which never is
/// (`handleAgentEvent`).
fn handle_agent_event(
    inner: &Arc<Inner>,
    run: &CancellationToken,
    event_type: EventType,
    payload: &StringPayload,
) {
    let agent_id = field(payload, "agentId");
    if agent_id.is_empty() {
        return;
    }
    if event_type == EventType::AgentRevoked {
        // An intentional removal: a pending offline alert for a host nobody waits for any more
        // is cancelled, and nothing is sent (`handleAgentRevoked`).
        inner.flap.cancel(agent_id);
        return;
    }
    handle_agent_status(inner, run, agent_id, field(payload, "status"));
}

/// The agent's connection status (`handleAgentStatus`): `offline` (re)starts the flap timer,
/// every other status, `degraded` included, cancels it.
fn handle_agent_status(inner: &Arc<Inner>, run: &CancellationToken, agent_id: &str, status: &str) {
    if status != "offline" {
        inner.flap.cancel(agent_id);
        return;
    }
    let fired = Arc::clone(inner);
    let run = run.clone();
    let agent_id_owned = agent_id.to_owned();
    inner.flap.offline(agent_id, async move {
        let note = Notification {
            event: EventName::AgentOffline,
            severity: EventName::AgentOffline.default_severity(),
            resource_type: RESOURCE_TYPE_AGENT.to_owned(),
            resource_id: agent_id_owned.clone(),
            summary: format!(
                "agent {agent_id_owned} has been offline for at least {}",
                format_duration(fired.flap.window())
            ),
            link: String::new(),
            occurred_at: fired.occurred_now(),
        };
        fired.dispatch(&run, None, &note).await;
    });
}

/// Swarm's view of a node (`handleNodeStatus`): any state but `ready` is `node.unhealthy`, with no
/// flap suppression.
async fn handle_node_status(
    inner: &Inner,
    run: &CancellationToken,
    subscription: &Subscription,
    node_id: &str,
    status: &str,
) {
    if node_id.is_empty() || status == NODE_STATE_READY {
        return;
    }
    inner
        .dispatch(
            run,
            Some(subscription),
            &Notification {
                event: EventName::NodeUnhealthy,
                severity: EventName::NodeUnhealthy.default_severity(),
                resource_type: RESOURCE_TYPE_NODE.to_owned(),
                resource_id: node_id.to_owned(),
                summary: format!("node {node_id} reported Swarm status {}", quote(status)),
                link: String::new(),
                occurred_at: inner.occurred_now(),
            },
        )
        .await;
}

/// A rollout state transition (`handleServiceUpdateStatus`): it notifies on entry into the failed
/// or rolled-back state only, not on every snapshot while it lasts.
async fn handle_service_update_status(
    inner: &Inner,
    run: &CancellationToken,
    subscription: &Subscription,
    payload: &StringPayload,
) {
    let service_id = field(payload, "serviceId");
    let name = field(payload, "name");
    let state = field(payload, "state");
    let previous = field(payload, "previousState");
    if service_id.is_empty() {
        return;
    }
    if state == UPDATE_STATE_PAUSED && previous != UPDATE_STATE_PAUSED {
        inner
            .dispatch(
                run,
                Some(subscription),
                &service_note(
                    inner,
                    EventName::ServiceUpdateFailed,
                    service_id,
                    format!(
                        "service {name} update failed: {}",
                        field(payload, "message")
                    ),
                ),
            )
            .await;
    }
    // Independent of the two notifications: a service first seen at rollback_completed counts
    // the rollback and notifies from the same transition.
    if state.starts_with(UPDATE_STATE_ROLLBACK_PREFIX)
        && !previous.starts_with(UPDATE_STATE_ROLLBACK_PREFIX)
    {
        inner.metrics.record_rollback_detected();
    }
    // service.rolled_back means the rollback finished, not merely started: a rollback can itself
    // pause or fail.
    if state == UPDATE_STATE_ROLLBACK_COMPLETED && previous != UPDATE_STATE_ROLLBACK_COMPLETED {
        inner
            .dispatch(
                run,
                Some(subscription),
                &service_note(
                    inner,
                    EventName::ServiceRolledBack,
                    service_id,
                    format!("service {name} rolled back automatically"),
                ),
            )
            .await;
    }
}

fn service_note(
    inner: &Inner,
    event: EventName,
    service_id: &str,
    summary: String,
) -> Notification {
    Notification {
        event,
        severity: event.default_severity(),
        resource_type: RESOURCE_TYPE_SERVICE.to_owned(),
        resource_id: service_id.to_owned(),
        summary,
        link: format!("/workloads/{service_id}"),
        occurred_at: inner.occurred_now(),
    }
}

/// One notification per stale row of a scan's batched event (`handleImageCheckStale`), keyed by
/// (reference, platform), the `image_checks` key, so the standard window governs repeats.
async fn handle_image_check_stale(
    inner: &Inner,
    run: &CancellationToken,
    subscription: &Subscription,
    stale: &[StaleImage],
) {
    for image in stale {
        if image.image_ref.is_empty() {
            continue;
        }
        let summary = if image.last_success_at.is_empty() {
            format!(
                "{} ({}) has had no successful registry check within the staleness threshold",
                image.image_ref, image.platform
            )
        } else {
            format!(
                "{} ({}) last succeeded at {}, beyond the staleness threshold",
                image.image_ref, image.platform, image.last_success_at
            )
        };
        inner
            .dispatch(
                run,
                Some(subscription),
                &Notification {
                    event: EventName::ImageCheckStale,
                    severity: EventName::ImageCheckStale.default_severity(),
                    resource_type: RESOURCE_TYPE_IMAGE.to_owned(),
                    resource_id: format!("{}@{}", image.image_ref, image.platform),
                    summary,
                    link: IMAGE_LINK.to_owned(),
                    occurred_at: inner.occurred_now(),
                },
            )
            .await;
    }
}

/// The console's image list (`imageLink`).
const IMAGE_LINK: &str = "/resources/images";

/// Each detected release as a notification, remembering the ones fully delivered
/// (`handleReleaseDetected`). The watermark moves only on full delivery: a release that reached no
/// channel stays outstanding and the next pass offers it again.
async fn handle_release_detected(
    inner: &Inner,
    run: &CancellationToken,
    subscription: &Subscription,
    releases: &[ReleaseEvent],
) {
    // One budget for the whole payload, not one per release; external channels' time is not
    // charged to it.
    let mut budget = UiPublishBudget::batch();
    for release in releases {
        if release.image_ref.is_empty() || release.latest_tag.is_empty() {
            continue;
        }
        let Some(event) = release_event_for_kind(&release.kind) else {
            // Neither watermark column knows the kind: delivering would remember nothing and
            // announce it on every scan.
            tracing::warn!(
                "imageRef" = %release.image_ref,
                kind = %release.kind,
                "release detection reported an unrecognized kind"
            );
            continue;
        };
        let note = Notification {
            event,
            severity: event.default_severity(),
            resource_type: RESOURCE_TYPE_IMAGE.to_owned(),
            resource_id: release.image_ref.clone(),
            summary: format!(
                "{}: {} available ({}) \u{2014} informational; adopt via IaC",
                release.image_ref, release.latest_tag, release.kind
            ),
            link: IMAGE_LINK.to_owned(),
            occurred_at: inner.occurred_now(),
        };
        if !inner
            .deliver(run, Some(subscription), &mut budget, &note)
            .await
        {
            continue;
        }
        mark_release_notified(inner, release).await;
    }
}

/// A release kind's event (`releaseEventForKind`); the same kind selects the watermark column.
fn release_event_for_kind(kind: &str) -> Option<EventName> {
    match kind {
        RELEASE_KIND_MAJOR => Some(EventName::ReleaseMajorAvailable),
        RELEASE_KIND_MINOR_PATCH => Some(EventName::ReleaseMinorPatchAvailable),
        _ => None,
    }
}

/// Advances the delivery watermark (`markReleaseNotified`). A failure is logged, never raised:
/// the notification went out, and forgetting it costs a duplicate, the safe direction to fail.
async fn mark_release_notified(inner: &Inner, release: &ReleaseEvent) {
    let Some(watermarks) = &inner.watermarks else {
        return;
    };
    if let Err(error) = watermarks
        .mark_release_notified(&release.image_ref, &release.kind, &release.latest_tag)
        .await
    {
        tracing::warn!(
            "imageRef" = %release.image_ref,
            kind = %release.kind,
            err = %error,
            "record release notification watermark"
        );
    }
}

/// A run summary's deep link (`runLink`).
fn run_link(job_name: &str, run_id: &str) -> String {
    format!("/maintenance/{job_name}?runId={run_id}")
}
