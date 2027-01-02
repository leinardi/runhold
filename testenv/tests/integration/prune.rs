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

//! The prune job and a node prune requested through the API (`test/integration/prune_test.go`).

use std::collections::HashMap;
use std::time::Duration;

use serde_json::Value;
use serde_json::json;
use testenv::api::{AgentStatus, COMPLETION_WAIT, RunAccepted, RunStatus};
use testenv::config::ENV_IDS;
use testenv::registry::Registry;
use testenv::wait::poll_until;
use testenv_core::bollard::Docker;
use testenv_core::bollard::models::{ContainerConfig, ContainerCreateBody};
use testenv_core::bollard::query_parameters::{
    CommitContainerOptions, InspectImageOptions, RemoveContainerOptions, RemoveImageOptions,
};

use crate::actions::{PROTECT_LABEL, wait_manager_bound};
use crate::docker::{create_container, create_stopped_container, pull_image};
use crate::maintenance::{
    deploy_fillers, dry_run, expect_audit, expect_locked, expect_skipped_run, run_settled, trigger,
};
use crate::processes::{
    ControllerOpts, INVENTORY_WAIT, eventually, start_agent, start_agents_per_node,
    start_controller,
};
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
    match op(
        test.ctx(),
        swarm().inspect_image(&dangling, None::<InspectImageOptions>),
    )
    .await
    {
        Err(error) if error.is_not_found() => {}
        Err(error) => test.error(format!("inspect the dangling image: {error}")),
        Ok(_) => test.error(format!("dangling image {dangling} must have been pruned")),
    }
    Ok(())
}

/// Go's `maintCfg` of `TestPrune_LockedByDigestRefresh`: the digest refresh over Swarm services
/// beside a containers-only prune of every node.
const LOCKED_CONFIG: &str = "maintenance:
  timezone: UTC
  digest_refresh:
    enabled: true
    schedule: \"0 4 * * *\"
    concurrency: 1
    targets:
      swarm_services:
        enabled: true
  prune:
    enabled: true
    schedule: \"0 3 * * *\"
    targets:
      nodes: [all]
    policy:
      until: 0s
      containers: true
    concurrency_per_node: 1
";

/// What the node targets' `prune` or `prunePlan` say, summed over the targets.
#[derive(Debug, Default, Clone, Copy)]
struct Seen {
    /// Containers removed.
    removed: i64,
    /// Containers kept by the protect label.
    protected_skipped: i64,
    /// Images removed.
    images: i64,
    /// Bytes reclaimed, containers and images.
    space: i64,
}

impl Seen {
    /// Adds `result` (a target's `prune` or `prunePlan`).
    fn add(&mut self, result: &Value) {
        let containers = &result["containers"];
        let images = &result["images"];
        let count = |value: &Value| value.as_i64().unwrap_or_default();
        self.removed += count(&containers["count"]);
        self.protected_skipped += count(&containers["protectedSkipped"]);
        self.images += count(&images["count"]);
        self.space += count(&containers["spaceReclaimed"]) + count(&images["spaceReclaimed"]);
    }

    /// Whether some target removed a container and an image, kept a protected one, and
    /// reclaimed space.
    const fn all(&self) -> bool {
        self.removed > 0 && self.protected_skipped > 0 && self.images > 0 && self.space > 0
    }
}

/// Go: `TestPrune_ScheduledJob`: a dry run previews the junk container and the dangling image,
/// counts the protected container as skipped, and deletes nothing; a real run removes them,
/// spares the protected one, carries the preview it ran from, and records `job.run` and
/// `node.prune` rows. An agent runs on every node, since one with none is a failed target; the
/// junk is on the manager alone, so the targets are read as "at least one says".
pub async fn scheduled_job(test: TestHandle) -> TestResult {
    let api = start_controller(
        &test,
        &ControllerOpts {
            extra_config: MAINTENANCE_CONFIG.to_owned(),
            ..ControllerOpts::default()
        },
    )
    .await?;
    start_agents_per_node(&test, &api).await?;

    let junk = create_stopped_container(&test, swarm(), "prune-junk", HashMap::new()).await?;
    let protected = create_stopped_container(
        &test,
        swarm(),
        "prune-protected",
        HashMap::from([(PROTECT_LABEL.to_owned(), "true".to_owned())]),
    )
    .await?;
    let dangling = create_dangling_image(&test, swarm()).await?;
    let seeded = Seeded {
        junk,
        protected,
        dangling,
    };

    test.run("dry_run_previews_without_deleting", async |sub| {
        previews(&sub, &api, &seeded).await
    })
    .await;
    test.run("real_run_prunes_junk_and_spares_protected", async |sub| {
        prunes(&sub, &api, &seeded).await
    })
    .await;
    Ok(())
}

/// What [`scheduled_job`] seeded on the manager.
struct Seeded {
    junk: String,
    protected: String,
    dangling: String,
}

/// Fails `test` unless the dangling image is there (`want_exists`) or gone.
async fn expect_image(test: &TestHandle, image_id: &str, want_exists: bool) {
    match op(
        test.ctx(),
        swarm().inspect_image(image_id, None::<InspectImageOptions>),
    )
    .await
    {
        Ok(_) if want_exists => {}
        Err(error) if !want_exists && error.is_not_found() => {}
        Ok(_) => test.error(format!("dangling image {image_id} must have been pruned")),
        Err(error) => test.error(format!("image {image_id}: {error}")),
    }
}

/// The node targets of `run`.
fn targets(run: &Value) -> &[Value] {
    run["targets"].as_array().map_or(&[], Vec::as_slice)
}

/// The dry run of [`scheduled_job`].
async fn previews(test: &TestHandle, api: &testenv::api::Api, seeded: &Seeded) -> TestResult {
    let report = dry_run(test, api, "prune").await?;
    if report["dryRun"] != true || targets(&report).is_empty() {
        return Err(test.fatal(format!("report {report}, want a dry run with node targets")));
    }
    let mut seen = Seen::default();
    for target in targets(&report) {
        if target["result"] != "would_prune" {
            test.error(format!("target {target}: want would_prune"));
        }
        seen.add(&target["prune"]);
    }
    if !seen.all() {
        test.error(format!(
            "{seen:?}: the plan counts the junk container, the protected one as skipped, the \
             dangling image, and estimates the space"
        ));
    }
    expect_container(test, &seeded.junk, true).await;
    expect_container(test, &seeded.protected, true).await;
    expect_image(test, &seeded.dangling, true).await;
    Ok(())
}

/// The real run of [`scheduled_job`].
async fn prunes(test: &TestHandle, api: &testenv::api::Api, seeded: &Seeded) -> TestResult {
    let run = run_settled(test, api, "prune").await?;
    let summary = &run.raw["summary"];
    let count = targets(&run.raw).len();
    if run.status != RunStatus::Completed
        || summary["failed"] != 0
        || summary["updated"].as_u64() != u64::try_from(count).ok()
    {
        test.error(format!(
            "run {}: want completed, every target updated",
            run.raw
        ));
    }
    let (mut seen, mut plan) = (Seen::default(), Seen::default());
    let mut planned = false;
    for target in targets(&run.raw) {
        if target["result"] != "pruned" {
            test.error(format!("target {target}: want pruned"));
        }
        if target["prunePlan"].is_object() {
            planned = true;
            plan.add(&target["prunePlan"]);
        }
        seen.add(&target["prune"]);
    }
    if !seen.all() {
        test.error(format!(
            "{seen:?}: a target reports the removed container, the protected one skipped, the \
             removed image and the space"
        ));
    }
    if !planned || plan.space <= 0 {
        test.error("a real run carries the preview computed before it, with its space estimate");
    }
    expect_container(test, &seeded.junk, false).await;
    expect_container(test, &seeded.protected, true).await;
    expect_image(test, &seeded.dangling, false).await;
    expect_audit(test, api, "target_type=job&target_id=prune&action=job.run").await?;
    expect_audit(test, api, "target_type=node&action=node.prune").await
}

/// Go: `TestPrune_LockedByDigestRefresh`: a prune triggered while a digest-refresh run holds the
/// lock is refused with 409 and recorded as a skipped run, never queued; pruning while services
/// are being updated is unsafe.
pub async fn locked_by_digest_refresh(test: TestHandle) -> TestResult {
    let registry = Registry::start().await.or_fatal(&test)?;
    let api = start_controller(
        &test,
        &ControllerOpts {
            extra_config: LOCKED_CONFIG.to_owned(),
            ..ControllerOpts::default()
        },
    )
    .await?;
    start_agent(&test, &api, &cluster().manager).await?;
    // Enough eligible services that the refresh run is still in flight when the prune lands.
    deploy_fillers(&test, &api, &registry, "prune-lock").await?;
    let refresh = trigger(&test, &api, "digest-refresh").await?;
    expect_locked(&test, &api, "prune").await?;
    // Drained, so it does not bleed into other tests.
    api.wait_run_settled(test.ctx(), &refresh.run_id, COMPLETION_WAIT)
        .await
        .or_fatal(&test)?;
    expect_skipped_run(&test, &api, "prune").await
}

/// Go: `TestPrune_NodeOfflineAgentIsRefused`: a node whose own agent went away is a conflict
/// naming the reason, with no run recorded for a prune that never began.
pub async fn node_offline_agent_is_refused(test: TestHandle) -> TestResult {
    let api = start_controller(
        &test,
        &ControllerOpts {
            extra_config: MAINTENANCE_CONFIG.to_owned(),
            ..ControllerOpts::default()
        },
    )
    .await?;
    let agent = start_agent(&test, &api, &cluster().manager).await?;
    // The node must be the one this agent is bound to, as in [`node_on_request`].
    let node_id = wait_manager_bound(&test, &api).await?;
    agent.stop(&teardown_ctx()).await.or_fatal(&test)?;
    eventually(
        &test,
        INVENTORY_WAIT,
        "the agent reads offline after it stopped",
        async || {
            let agents = api.agents(test.ctx()).await?;
            match agents.first() {
                Some(agent) if agent.status == AgentStatus::Offline => Ok(()),
                agent => Err(format!("{agent:?}")),
            }
        },
    )
    .await?;
    let path = format!("/api/nodes/{node_id}/prune");
    let (status, body) = api
        .call(
            test.ctx(),
            reqwest::Method::POST,
            &path,
            Some(&json!({"override": false})),
        )
        .await
        .or_fatal(&test)?;
    if status != 409 || !body.contains("agent_offline") {
        test.error(format!(
            "POST {path}: {status} {body}, want 409 agent_offline"
        ));
    }
    Ok(())
}
