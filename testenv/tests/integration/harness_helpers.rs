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

//! The shared helpers the agent-facing suites build on, proved once against the binaries under
//! test and the `DinD` Swarm: an agent per node, a service and its container, `docker exec`, the
//! event stream with its ticket, the test registry behind a digest refresh, the completion read,
//! and a controller a test stops itself.

use std::collections::HashMap;
use std::time::Duration;

use reqwest::Method;
use serde::Deserialize;
use testenv::api::{Accepted, Api, AuditResult};
use testenv::registry::Registry;
use testenv::stream::Stream;

use crate::docker::{
    ALPINE_IMAGE, create_stopped_container, exec, pull_image, wait_controller_has_container,
};
use crate::processes::{
    ControllerOpts, INVENTORY_WAIT, eventually, start_agents_per_node, start_controller_process,
};
use crate::swarm::{DeployOpts, OLD_DIGEST, deploy_service, op, wait_container_id};
use crate::testing::{OrFatal as _, TestHandle, TestResult, swarm};

const MARKER: &str = "harness-helpers-marker";

#[derive(Debug, Deserialize)]
#[serde(rename_all = "camelCase")]
struct LogStream {
    stream_id: String,
}

#[derive(Debug, Deserialize)]
#[serde(rename_all = "camelCase")]
struct ListedService {
    service_id: String,
}

#[derive(Debug, Deserialize)]
struct Services {
    items: Vec<ListedService>,
}

/// No Go test: the harness's own control for the helpers the phase 7 suites share.
pub async fn suite_helpers(test: TestHandle) -> TestResult {
    let registry = Registry::start().await.or_fatal(&test)?;
    let image = registry.reference("test/harness", "v1");
    let first = registry
        .push("test/harness", "v1", "version=1\n")
        .or_fatal(&test)?;
    let digest = registry
        .push("test/harness", "v1", "version=2\n")
        .or_fatal(&test)?;
    if first == digest {
        return Err(test.fatal("two pushes under one tag gave one digest"));
    }

    let (api, controller) = start_controller_process(
        &test,
        &ControllerOpts {
            debug_endpoints: true,
            ..ControllerOpts::default()
        },
    )
    .await?;

    pull_image(&test, swarm(), ALPINE_IMAGE).await?;
    let sleeper = deploy_service(
        &test,
        "helpers-sleep",
        ALPINE_IMAGE,
        &DeployOpts {
            cmd: vec![
                "sh".to_owned(),
                "-c".to_owned(),
                format!("echo {MARKER}; sleep 3600"),
            ],
            ..DeployOpts::default()
        },
    )
    .await?;
    let bare = deploy_service(
        &test,
        "helpers-registry",
        &image,
        &DeployOpts {
            bare: true,
            // A known digest other than the pushed one, so the refresh has something to move.
            running_digest: Some(OLD_DIGEST.to_owned()),
            ..DeployOpts::default()
        },
    )
    .await?;
    let container_id = wait_container_id(&test, &sleeper).await?;
    let stopped =
        create_stopped_container(&test, swarm(), "helpers-stopped", HashMap::new()).await?;

    start_agents_per_node(&test, &api).await?;
    wait_controller_has_container(&test, &api, &container_id).await?;
    wait_controller_has_container(&test, &api, &stopped).await?;

    test.run("exec", async |sub| {
        let ran = exec(
            sub.ctx(),
            swarm(),
            &container_id,
            &["sh", "-c", "echo out; exit 3"],
        )
        .await
        .or_fatal(&sub)?;
        if ran.exit_code != Some(3) || !ran.output.contains("out") {
            sub.error(format!("exec: {ran:?}, want exit 3 and \"out\""));
        }
        Ok(())
    })
    .await;

    test.run("event_stream_logs", async |sub| {
        event_stream_logs(&sub, &api, &container_id).await
    })
    .await;
    test.run("registry_digest_refresh", async |sub| {
        registry_digest_refresh(&sub, &api, &registry, &bare, &digest).await
    })
    .await;

    test.run("controller_stops_on_sigterm", async |sub| {
        controller
            .stop(&sub.ctx().with_timeout(Duration::from_secs(30)))
            .await
            .or_fatal(&sub)?;
        if !controller.has_exited() {
            sub.error("the controller is still running after its stop");
        }
        Ok(())
    })
    .await;
    Ok(())
}

/// A ticket opens the event stream, and a container log stream started through the API
/// delivers the container's marker line on it; the stream then stops with 204.
async fn event_stream_logs(sub: &TestHandle, api: &Api, container_id: &str) -> TestResult {
    {
        let sub = sub.clone();
        let mut stream = Stream::events(sub.ctx(), api).await.or_fatal(&sub)?;
        let started: LogStream = api
            .post_json(
                sub.ctx(),
                &format!("/api/containers/{container_id}/logs"),
                None,
                &[],
                200,
            )
            .await
            .or_fatal(&sub)?;
        let found = stream
            .read_until(sub.ctx(), INVENTORY_WAIT, |frame| {
                (frame["type"] == "logs.chunk"
                    && frame["payload"]["streamId"] == started.stream_id.as_str()
                    && frame["payload"].to_string().contains(MARKER))
                .then_some(())
            })
            .await;
        if let Err(error) = found {
            sub.error(format!("logs.chunk with the marker: {error}"));
        }
        stream.close().await;
        let (status, _) = api
            .call(
                sub.ctx(),
                Method::DELETE,
                &format!("/api/streams/{}", started.stream_id),
                None,
            )
            .await
            .or_fatal(&sub)?;
        if status != 204 {
            sub.error(format!("DELETE the stream: {status}, want 204"));
        }
        Ok(())
    }
}

/// The real controller resolves the bare service's tag through the test registry and the agent
/// moves the service onto the pushed digest; the completion read sees the success at once.
async fn registry_digest_refresh(
    sub: &TestHandle,
    api: &Api,
    registry: &Registry,
    bare: &str,
    digest: &str,
) -> TestResult {
    {
        let sub = sub.clone();
        eventually(
            &sub,
            INVENTORY_WAIT,
            "the bare service listed",
            async || {
                let services: Services = api.get_json(sub.ctx(), "/api/services").await?;
                if services.items.iter().any(|item| item.service_id == bare) {
                    Ok(())
                } else {
                    Err("not yet".to_owned())
                }
            },
        )
        .await?;
        let accepted: Accepted = api
            .post_json(
                sub.ctx(),
                &format!("/api/services/{bare}/refresh-digest"),
                None,
                &[],
                202,
            )
            .await
            .or_fatal(&sub)?;
        let event = api
            .audit_outcome(sub.ctx(), &accepted.operation_id)
            .await
            .or_fatal(&sub)?;
        if event.action != "service.image_digest_refresh" || event.result != AuditResult::Success {
            sub.error(format!(
                "audit: {} {:?}, want success",
                event.action, event.result
            ));
        }
        let inspected = op(sub.ctx(), swarm().inspect_service(bare, None))
            .await
            .or_fatal(&sub)?;
        let spec_image = inspected
            .spec
            .and_then(|spec| spec.task_template)
            .and_then(|task| task.container_spec)
            .and_then(|container| container.image)
            .unwrap_or_default();
        if !spec_image.contains(digest) {
            sub.error(format!(
                "service image {spec_image:?} does not carry {digest}"
            ));
        }
        if !registry
            .seen()
            .iter()
            .any(|line| line == "GET /v2/test/harness/manifests/v1")
        {
            sub.error(format!("the registry was not asked: {:?}", registry.seen()));
        }
        Ok(())
    }
}
