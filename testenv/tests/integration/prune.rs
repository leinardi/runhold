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

//! A node prune requested through the API (`test/integration/prune_test.go`). The other prune
//! tests are controller-domain and move to M5.

use std::collections::HashMap;
use std::time::Duration;

use bollard::Docker;
use bollard::models::{ContainerConfig, ContainerCreateBody};
use bollard::query_parameters::{
    CommitContainerOptions, RemoveContainerOptions, RemoveImageOptions,
};
use serde_json::json;
use testenv::api::{COMPLETION_WAIT, RunAccepted, RunStatus};
use testenv::config::ENV_IDS;
use testenv::wait::poll_until;

use crate::actions::{PROTECT_LABEL, wait_manager_bound};
use crate::docker::{create_container, create_stopped_container, pull_image};
use crate::processes::{ControllerOpts, start_agent, start_controller};
use crate::swarm::{NGINX_IMAGE, op, teardown_ctx};
use crate::testing::{Fatal, OrFatal as _, TestHandle, TestResult, cluster, swarm};

/// How long the throwaway container gets to write its marker and exit.
const MARKER_WRITE_WAIT: Duration = Duration::from_secs(30);

/// Go's `maintCfg` of `TestPrune_NodeOnRequest`, plus dangling images: the action-coverage row
/// checks that the prune removes one, which Go's containers-only policy never asked for. Go's
/// struct left `until` at zero; a config file that omits it gets the default 168h, which would
/// keep the containers this test has just stopped.
const MAINTENANCE_CONFIG: &str = "maintenance:
  timezone: UTC
  prune:
    enabled: true
    schedule: \"0 3 * * *\"
    targets:
      nodes: [all]
    policy:
      until: 0s
      containers: true
      images: true
    concurrency_per_node: 1
";

/// Go's `createDanglingImage`: commits a throwaway container, never tagged, so the result is
/// dangling (what `docker image prune` targets), force-removed when the test ends. The container
/// writes a few MB first: an unmodified commit shares every layer with the still-tagged base image,
/// so its removal would reclaim nothing.
pub async fn create_dangling_image(test: &TestHandle, docker: &Docker) -> Result<String, Fatal> {
    pull_image(test, docker, NGINX_IMAGE).await?;
    let source = create_container(
        test,
        docker,
        &ENV_IDS.resource_name(&cluster().spec.env_id, "prune-dangling-src"),
        ContainerCreateBody {
            image: Some(NGINX_IMAGE.to_owned()),
            cmd: Some(vec![
                "sh".to_owned(),
                "-c".to_owned(),
                "dd if=/dev/zero of=/prune-marker bs=1M count=2".to_owned(),
            ]),
            ..ContainerCreateBody::default()
        },
        true,
    )
    .await?;
    poll_until(
        test.ctx(),
        MARKER_WRITE_WAIT,
        "the throwaway container wrote its marker and exited",
        async || {
            let state = op(test.ctx(), docker.inspect_container(&source, None))
                .await
                .map_err(|error| error.to_string())?
                .state
                .unwrap_or_default();
            if state.running == Some(false) {
                Ok(())
            } else {
                Err(format!("state {:?}", state.status))
            }
        },
    )
    .await
    .or_fatal(test)?;
    let committed = op(
        test.ctx(),
        docker.commit_container(
            CommitContainerOptions {
                container: Some(source.clone()),
                ..CommitContainerOptions::default()
            },
            ContainerConfig::default(),
        ),
    )
    .await
    .map_err(|error| test.fatal(format!("commit the throwaway container: {error}")))?;
    op(
        test.ctx(),
        docker.remove_container(
            &source,
            Some(RemoveContainerOptions {
                force: true,
                ..RemoveContainerOptions::default()
            }),
        ),
    )
    .await
    .map_err(|error| test.fatal(format!("remove the throwaway container: {error}")))?;
    let (cleanup_docker, image_id) = (docker.clone(), committed.id.clone());
    test.cleanup(move || async move {
        let _ = op(
            &teardown_ctx(),
            cleanup_docker.remove_image(
                &image_id,
                Some(RemoveImageOptions {
                    force: true,
                    ..RemoveImageOptions::default()
                }),
                None,
            ),
        )
        .await;
    });
    Ok(committed.id)
}

/// Fails `test` unless the daemon has `container_id` (`want_exists`) or answers 404.
async fn expect_container(test: &TestHandle, container_id: &str, want_exists: bool) {
    match op(test.ctx(), swarm().inspect_container(container_id, None)).await {
        Ok(_) if want_exists => {}
        Err(error) if !want_exists && error.is_not_found() => {}
        Ok(_) => test.error(format!("container {container_id} must have been pruned")),
        Err(error) => test.error(format!(
            "container {container_id}: {error}, want it {}",
            if want_exists { "kept" } else { "gone (404)" }
        )),
    }
}

/// Go: `TestPrune_NodeOnRequest`. The run is polled until it settles (`wait_run_settled`), and the
/// policy adds dangling images, so the prune's effect is checked on an image as well as on the
/// containers.
pub async fn node_on_request(test: TestHandle) -> TestResult {
    let api = start_controller(
        &test,
        &ControllerOpts {
            extra_config: MAINTENANCE_CONFIG.to_owned(),
            ..ControllerOpts::default()
        },
    )
    .await?;
    // The launch waits until the agent reads online, which the prune endpoint requires.
    start_agent(&test, &api, &cluster().manager).await?;

    // The node to prune is the one this agent claimed for itself: the manager agent reports every
    // Swarm node but binds only its own, and a node with no agent is refused with 409.
    let node_id = wait_manager_bound(&test, &api).await?;

    let junk = create_stopped_container(&test, swarm(), "node-prune-junk", HashMap::new()).await?;
    let protected = create_stopped_container(
        &test,
        swarm(),
        "node-prune-protected",
        HashMap::from([(PROTECT_LABEL.to_owned(), "true".to_owned())]),
    )
    .await?;
    let dangling = create_dangling_image(&test, swarm()).await?;

    let accepted: RunAccepted = api
        .post_json(
            test.ctx(),
            &format!("/api/nodes/{node_id}/prune"),
            Some(&json!({"override": false})),
            &[],
            202,
        )
        .await
        .or_fatal(&test)?;
    if accepted.run_id.is_empty() || accepted.status != "running" {
        test.error(format!("{accepted:?}, want a running run to poll"));
    }
    let run = api
        .wait_run_settled(test.ctx(), &accepted.run_id, COMPLETION_WAIT)
        .await
        .or_fatal(&test)?;

    // Recorded as a prune-job run, so prune history is one story whatever triggered a run.
    if run.status != RunStatus::Completed
        || run.job_name != "prune"
        || run.raw["trigger"] != "manual"
        || run.dry_run
    {
        test.error(format!(
            "run {}: want a completed, manual prune that is not a dry run",
            run.raw
        ));
    }
    // One target, because one node was named.
    match run.raw["targets"].as_array().map(Vec::as_slice) {
        Some([target]) if target["result"] == "pruned" => {}
        targets => test.error(format!("targets {targets:?}, want one, pruned")),
    }

    // The label is honoured without an override, as it is for the scheduled job.
    expect_container(&test, &junk, false).await;
    expect_container(&test, &protected, true).await;
    match op(test.ctx(), swarm().inspect_image(&dangling)).await {
        Err(error) if error.is_not_found() => {}
        Err(error) => test.error(format!("inspect the dangling image: {error}")),
        Ok(_) => test.error(format!("dangling image {dangling} must have been pruned")),
    }
    Ok(())
}
