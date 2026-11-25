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

//! The notification engine end to end (`test/integration/notifications_test.go`): a run matching a
//! webhook route is delivered once, a repeat inside the dedup window is not, and a Swarm update
//! that pauses on its own is announced as `service.update_failed`.
//!
//! Go builds the engine in process from a `NotificationsConfig`; here the controller binary reads
//! the same channel and routes from its config's `notifications` section.

use std::time::Duration;

use testenv::api::RunStatus;
use testenv::webhook::WebhookReceiver;
use testenv_core::bollard::query_parameters::UpdateServiceOptionsBuilder;

use crate::actions::wait_services_listed;
use crate::docker::{ALPINE_IMAGE, CONTAINER_REGISTER_WAIT};
use crate::maintenance::run_settled;
use crate::processes::{
    ControllerOpts, INVENTORY_WAIT, start_agent, start_agents_per_node, start_controller,
};
use crate::swarm::{DeployOpts, deploy_service, op};
use crate::testing::{Fatal, OrFatal as _, TestHandle, TestResult, cluster, swarm};

/// The pause the dedup assertion gives a wrongly delivered notification, Go's
/// `time.Sleep(2 * time.Second)`: "nothing arrived" has no positive wait.
const DEDUP_SETTLE: Duration = Duration::from_secs(2);

/// How long a second delivery of one run gets to show up: none is expected, and the first one
/// was already in, so this only catches a batch split in two.
const SECOND_DELIVERY_WAIT: Duration = Duration::from_millis(500);

/// The image tag no registry has (`forceServiceUpdateFailure`).
const MISSING_TAG_IMAGE: &str = "alpine:runhold-notify-test-missing-tag";

/// A notifications section with the webhook at `url` and one route for `event`.
fn notifications(url: &str, event: &str) -> String {
    format!(
        "notifications:
  channels:
    webhook:
      enabled: true
      url: \"{url}\"
  routes:
    - match:
        event: {event}
      send_to: [webhook]
"
    )
}

/// Go's `maintCfg`: a scheduled container prune on every node, announced on success.
const PRUNE_CONFIG: &str = "maintenance:
  timezone: UTC
  prune:
    enabled: true
    schedule: \"0 3 * * *\"
    targets:
      nodes: [all]
    policy:
      containers: true
    concurrency_per_node: 1
    notify:
      on_success: true
";

/// A string field of a delivered payload.
fn field<'a>(payload: &'a serde_json::Value, key: &str) -> &'a str {
    payload[key].as_str().unwrap_or_default()
}

/// A real prune run, which must complete: a failed target would classify as `prune.failed`.
async fn prune_completed(test: &TestHandle, api: &testenv::api::Api) -> TestResult {
    let run = run_settled(test, api, "prune").await?;
    if run.status != RunStatus::Completed {
        return Err(test.fatal(format!("prune run {run:?}, want completed")));
    }
    Ok(())
}

/// Go: `TestNotifications_WebhookBatchAndDedup`.
pub async fn webhook_batch_and_dedup(test: TestHandle) -> TestResult {
    let mut hook = WebhookReceiver::start().await.or_fatal(&test)?;
    let api = start_controller(
        &test,
        &ControllerOpts {
            extra_config: format!(
                "{PRUNE_CONFIG}{}",
                notifications(&hook.url(), "prune.completed")
            ),
            ..ControllerOpts::default()
        },
    )
    .await?;
    // One agent per node: a node with no agent bound makes its prune target fail, and a run with
    // a failed target classifies as prune.failed rather than the prune.completed routed here.
    start_agents_per_node(&test, &api).await?;

    let hook = &mut hook;
    test.run("run_delivers_one_batched_webhook", async |sub| {
        prune_completed(&sub, &api).await?;
        let payload = hook
            .next(sub.ctx(), INVENTORY_WAIT)
            .await
            .map_err(|error| {
                sub.fatal(format!(
                    "webhook route must receive a notification: {error}"
                ))
            })?;
        if let Ok(second) = hook.next(sub.ctx(), SECOND_DELIVERY_WAIT).await {
            return Err(sub.fatal(format!(
                "one run must produce exactly one batched notification, also got {second}"
            )));
        }
        let got = (
            field(&payload, "event"),
            field(&payload, "resourceType"),
            field(&payload, "resourceId"),
        );
        if got != ("prune.completed", "job", "prune") {
            return Err(sub.fatal(format!(
                "notification {payload}, want prune.completed for job prune"
            )));
        }
        let link = field(&payload, "link");
        if !link.starts_with("/maintenance/prune?runId=") {
            return Err(sub.fatal(format!(
                "notification link must deep-link to the run report, got {link:?}"
            )));
        }
        Ok(())
    })
    .await;
    test.run(
        "repeat_run_within_dedup_window_is_suppressed",
        async |sub| {
            prune_completed(&sub, &api).await?;
            if let Ok(payload) = hook.next(sub.ctx(), DEDUP_SETTLE).await {
                return Err(sub.fatal(format!(
                "a second prune.completed within the default 15m dedup window must not redeliver: \
                 {payload}"
            )));
            }
            Ok(())
        },
    )
    .await;
    Ok(())
}

/// Go's `forceServiceUpdateFailure`: moves `service_id` to an image no node can pull, so Swarm's
/// own update supervisor (no `UpdateConfig`, so `FailureAction` pause) takes its update state from
/// updating to paused, a `docker service update` from outside Runhold. The service has no
/// healthcheck, so bollard's inspect-then-update round trip loses nothing.
async fn force_service_update_failure(test: &TestHandle, service_id: &str) -> Result<(), Fatal> {
    let inspected = op(test.ctx(), swarm().inspect_service(service_id, None))
        .await
        .map_err(|error| test.fatal(format!("inspect service {service_id}: {error}")))?;
    let version = inspected
        .version
        .and_then(|version| version.index)
        .and_then(|index| i32::try_from(index).ok())
        .ok_or_else(|| test.fatal(format!("service {service_id} has no usable version")))?;
    let mut spec = inspected
        .spec
        .ok_or_else(|| test.fatal(format!("service {service_id} has no spec")))?;
    if let Some(container) = spec
        .task_template
        .as_mut()
        .and_then(|task| task.container_spec.as_mut())
    {
        container.image = Some(MISSING_TAG_IMAGE.to_owned());
    }
    let options = UpdateServiceOptionsBuilder::new().version(version).build();
    op(
        test.ctx(),
        swarm().update_service(service_id, spec, options, None),
    )
    .await
    .map_err(|error| {
        test.fatal(format!(
            "update service {service_id} to an unpullable image: {error}"
        ))
    })?;
    Ok(())
}

/// Go: `TestNotifications_ServiceUpdateFailed`.
pub async fn service_update_failed(test: TestHandle) -> TestResult {
    let mut hook = WebhookReceiver::start().await.or_fatal(&test)?;
    let api = start_controller(
        &test,
        &ControllerOpts {
            extra_config: notifications(&hook.url(), "service.update_failed"),
            ..ControllerOpts::default()
        },
    )
    .await?;
    // The launch waits until the agent reads online, and its first snapshot lists the nodes.
    start_agent(&test, &api, &cluster().manager).await?;

    let service_id = deploy_service(
        &test,
        "wi2-update-failed",
        ALPINE_IMAGE,
        &DeployOpts {
            cmd: vec!["sleep".to_owned(), "3600".to_owned()],
            ..DeployOpts::default()
        },
    )
    .await?;
    wait_services_listed(&test, &api, &[&service_id]).await?;

    Box::pin(force_service_update_failure(&test, &service_id)).await?;

    let note = hook
        .next(test.ctx(), CONTAINER_REGISTER_WAIT)
        .await
        .map_err(|error| {
            test.fatal(format!(
                "webhook route must receive service.update_failed: {error}"
            ))
        })?;
    let got = (
        field(&note, "event"),
        field(&note, "resourceType"),
        field(&note, "resourceId"),
    );
    if got != ("service.update_failed", "service", service_id.as_str()) {
        return Err(test.fatal(format!(
            "notification {note}, want service.update_failed for service {service_id}"
        )));
    }
    Ok(())
}
