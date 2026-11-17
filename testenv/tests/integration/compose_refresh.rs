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

//! The Compose digest refresh end to end (Go's `compose_refresh_test.go`): an operator presses
//! **Refresh digest** on a Compose workload and the digest behind an unchanged tag moves, on a
//! real daemon, through the agent under test, with an authenticated registry in the middle.
//!
//! The agent runs natively on this host, as Go's in-process one does, so the path-identity proof
//! holds trivially and the Compose files are read off this host's filesystem. A refresh refuses
//! any daemon endpoint it cannot pin a child process to (`unix://` only), and the `DinD` nodes
//! serve theirs over TCP, so a Unix socket is put in front of the manager's endpoint
//! ([`unix_proxy`]). Unlike Go's in-process agent, the binary enrolls itself and inherits only
//! `DOCKER_HOST`, `DOCKER_CONFIG`, `PATH` and `HOME` ([`AgentEnv::Compose`]).

use std::path::{Path, PathBuf};
use std::time::Duration;

use bollard::models::ContainerCreateBody;
use reqwest::Method;
use runhold_agent::compose::probe::{detect_containerized, require_plugin};
use runhold_protocol::labels::compose as compose_labels;
use serde::Deserialize;
use testenv::api::{Api, AuditResult, List};
use testenv::config::ENV_IDS;
use testenv::launcher::AgentEnv;
use testenv_core::context::Context;

use crate::compose_fixture::{
    COMPOSE_APP_IMAGE, COMPOSE_WAIT, REGISTRY_HOST, compose_op, inline_auth_config, push_as,
    push_over, start_private_registry, tag_image, unix_proxy,
};
use crate::docker::{create_container, pull_image};
use crate::processes::{
    AgentOpts, AgentTarget, ControllerOpts, eventually, start_agent_on, start_controller,
};
use crate::testing::{Fatal, OrFatal as _, TestHandle, TestResult, cluster, swarm};

/// Go's `composeRefreshWait`: the whole dispatched operation, a registry pull included.
const COMPOSE_REFRESH_WAIT: Duration = Duration::from_mins(4);
/// Go's `capabilityWait`: the agent's first Compose answer runs the plugin once per project.
const CAPABILITY_WAIT: Duration = Duration::from_secs(90);
/// Go's `refreshedImageBase`: a different base for the second push, so the digest moves.
const REFRESHED_IMAGE_BASE: &str = "busybox:1.37";
/// The refusal the projection and the endpoint give a project the agent was never told about.
const UNCONFIGURED: &str = "The agent has no Compose configuration for this project";

/// Go's `composeWorkloadJSON`.
#[derive(Debug, Clone, Default, PartialEq, Eq, Deserialize)]
#[serde(rename_all = "camelCase")]
struct Workload {
    id: String,
    #[serde(rename = "type")]
    kind: String,
    #[serde(default)]
    project: Option<String>,
    #[serde(default)]
    image_ref: String,
    #[serde(default)]
    image_digest: String,
    #[serde(default)]
    image_state: String,
    #[serde(default)]
    replicas_running: Option<i64>,
    #[serde(default)]
    refresh_command: Option<Vec<String>>,
    #[serde(default)]
    refresh_blocked_reason: Option<String>,
}

impl Workload {
    fn command(&self) -> &[String] {
        self.refresh_command.as_deref().unwrap_or_default()
    }
}

/// The refresh's 202 body.
#[derive(Debug, Deserialize)]
#[serde(rename_all = "camelCase")]
struct RefreshAccepted {
    operation_id: String,
    status: String,
    #[serde(default)]
    command: Vec<String>,
}

/// An error body.
#[derive(Debug, Deserialize)]
struct ErrorBody {
    code: String,
    message: String,
}

/// Go's `reasonText`.
fn reason_text(reason: Option<&str>) -> &str {
    reason.unwrap_or("(no refusal recorded)")
}

async fn workloads(test: &TestHandle, api: &Api) -> Result<Vec<Workload>, String> {
    api.get_json::<List<Workload>>(test.ctx(), "/api/workloads?limit=200")
        .await
        .map(|list| list.items)
}

/// The Compose workload of `project`, once `accept` holds for it within [`CAPABILITY_WAIT`].
async fn wait_compose_workload(
    test: &TestHandle,
    api: &Api,
    project: &str,
    what: &str,
    accept: impl Fn(&Workload) -> bool,
) -> Result<Workload, Fatal> {
    let mut last = Workload::default();
    let found = eventually(test, CAPABILITY_WAIT, what, async || {
        let target = workloads(test, api)
            .await?
            .into_iter()
            .find(|item| item.kind == "compose" && item.project.as_deref() == Some(project))
            .ok_or_else(|| "not listed yet".to_owned())?;
        let accepted = accept(&target);
        last = target;
        if accepted {
            Ok(())
        } else {
            Err(format!(
                "last refused with: {}",
                reason_text(last.refresh_blocked_reason.as_deref())
            ))
        }
    })
    .await;
    found.map(|()| last)
}

/// Go's `composeProjectFile`: no bind mounts (the daemon resolving them runs on the node) and no
/// build (a refresh must never be answered by one).
fn compose_project_file(reference: &str) -> String {
    format!(
        "services:
  web:
    image: {reference}
    command: [\"sleep\", \"600\"]
"
    )
}

/// Go's `composeCommand`: the host's Compose plugin against the project, its combined output.
async fn compose_command(
    plugin: &str,
    project: &str,
    workdir: &Path,
    docker_host: &str,
    docker_config: &Path,
    args: &[&str],
) -> Result<String, String> {
    let file = workdir.join("compose.yaml");
    let mut command = tokio::process::Command::new(plugin);
    command
        .args(["--project-name", project, "--project-directory"])
        .arg(workdir)
        .arg("--file")
        .arg(&file)
        .args(args)
        .current_dir(workdir)
        .env_clear()
        .env("DOCKER_HOST", docker_host)
        .env("PATH", std::env::var_os("PATH").unwrap_or_default())
        .env("DOCKER_CONFIG", docker_config)
        .kill_on_drop(true);
    let output = Context::background()
        .with_timeout(COMPOSE_WAIT)
        .run(command.output())
        .await
        .map_err(|ended| format!("run compose: {ended}"))?
        .map_err(|error| format!("run compose: {error}"))?;
    let combined = format!(
        "{}{}",
        String::from_utf8_lossy(&output.stdout),
        String::from_utf8_lossy(&output.stderr)
    );
    if output.status.success() {
        Ok(combined)
    } else {
        Err(format!("run compose: {}: {combined}", output.status))
    }
}

/// A host directory that outlives the test's body and is removed when it ends.
fn temp_dir(test: &TestHandle) -> Result<PathBuf, Fatal> {
    let dir = tempfile::tempdir().or_fatal(test)?;
    let path = dir.path().to_owned();
    test.cleanup(move || async move { drop(dir) });
    Ok(path)
}

/// The running container of the project's `web` service: its ID and the image ID it runs.
async fn web_container(
    test: &TestHandle,
    project: &str,
) -> Result<Vec<(String, String, String)>, Fatal> {
    let listed = compose_op(swarm().list_containers(Some(
        bollard::query_parameters::ListContainersOptions {
            filters: Some(std::collections::HashMap::from([(
                "label".to_owned(),
                vec![
                    format!("{}={project}", compose_labels::PROJECT),
                    format!("{}=web", compose_labels::SERVICE),
                ],
            )])),
            ..bollard::query_parameters::ListContainersOptions::default()
        },
    )))
    .await
    .map_err(|error| test.fatal(format!("list the project's containers: {error}")))?;
    let mut running = Vec::new();
    for summary in listed {
        let id = summary.id.unwrap_or_default();
        let inspected = compose_op(swarm().inspect_container(&id, None))
            .await
            .map_err(|error| test.fatal(format!("inspect {id}: {error}")))?;
        let configured = inspected
            .config
            .and_then(|config| config.image)
            .unwrap_or_default();
        running.push((id, inspected.image.unwrap_or_default(), configured));
    }
    Ok(running)
}

/// The project of [`digest_refresh`], deployed by the host's plugin.
struct Deployed {
    plugin: String,
    docker_host: String,
    project: String,
    reference: String,
    workdir: PathBuf,
    docker_config: PathBuf,
    declared: String,
}

/// Go: `TestCompose_DigestRefresh`, with the Docker side read through the `DinD` engine as well
/// (the action-coverage row `compose.image_digest_refresh`).
pub async fn digest_refresh(test: TestHandle) -> TestResult {
    // The agent is native on this host; a containerized runner would have to prove path identity
    // from its own mounts, which the harness cannot arrange.
    if detect_containerized(Path::new("/")) {
        return Err(test.skip(
            "the test process is containerized; a native agent is required for the \
             path-identity proof",
        ));
    }
    let plugin = match require_plugin("") {
        Ok(plugin) => plugin,
        Err(error) => return Err(test.skip(format!("no Compose plugin on this host: {error}"))),
    };
    let deployed = deploy_project(&test, plugin).await?;
    let before = web_container(&test, &deployed.project).await?;
    let api = start_compose_agent(&test, &deployed).await?;

    // The projection offers the refresh, and says what it would run.
    let target = wait_compose_workload(
        &test,
        &api,
        &deployed.project,
        &format!("the Compose workload offered a refresh within {CAPABILITY_WAIT:?}"),
        |item| item.refresh_blocked_reason.is_none() && !item.command().is_empty(),
    )
    .await?;
    check_offered(&test, &target, &deployed)?;

    // The registry now serves something else behind the same tag.
    push_over(&test, REFRESHED_IMAGE_BASE, &deployed.reference).await?;
    dispatch_refresh(&test, &api, &target).await?;
    check_moved(&test, &api, &target, &deployed).await?;
    check_engine(&test, &deployed, &before).await?;

    // And the declaration itself is untouched: Runhold never edits the operator's files.
    let on_disk = std::fs::read_to_string(deployed.workdir.join("compose.yaml")).or_fatal(&test)?;
    if on_disk != deployed.declared {
        test.error(format!(
            "the Compose file must be byte-identical after a refresh; it reads {on_disk:?}"
        ));
    }
    Ok(())
}

/// The registry, the image behind the tag, the operator's files and the project brought up by
/// the plugin directly (a deployment Runhold merely found), torn down when the test ends.
async fn deploy_project(test: &TestHandle, plugin: String) -> Result<Deployed, Fatal> {
    let docker_host = format!(
        "unix://{}",
        unix_proxy(test, &cluster().manager.docker_host)?.display()
    );
    start_private_registry(test).await?;
    pull_image(test, swarm(), COMPOSE_APP_IMAGE).await?;
    pull_image(test, swarm(), REFRESHED_IMAGE_BASE).await?;
    let project = ENV_IDS.resource_name(&cluster().spec.env_id, "refresh");
    let reference = format!("{REGISTRY_HOST}/{project}:1");
    push_as(test, COMPOSE_APP_IMAGE, &reference).await?;

    // The operator's DOCKER_CONFIG: an auths-only config naming the one registry.
    let docker_config = temp_dir(test)?;
    std::fs::write(docker_config.join("config.json"), inline_auth_config()).or_fatal(test)?;
    let workdir = temp_dir(test)?;
    let declared = compose_project_file(&reference);
    std::fs::write(workdir.join("compose.yaml"), &declared).or_fatal(test)?;
    let deployed = Deployed {
        plugin,
        docker_host,
        project,
        reference,
        workdir,
        docker_config,
        declared,
    };
    deployed
        .compose(&["up", "--detach", "--pull", "always", "--no-build"])
        .await
        .map_err(|error| test.fatal(format!("compose up: {error}")))?;
    let teardown = Deployed {
        plugin: deployed.plugin.clone(),
        docker_host: deployed.docker_host.clone(),
        project: deployed.project.clone(),
        reference: deployed.reference.clone(),
        workdir: deployed.workdir.clone(),
        docker_config: deployed.docker_config.clone(),
        declared: String::new(),
    };
    let cleanup_t = test.clone();
    test.cleanup(move || async move {
        let args = ["down", "--volumes", "--remove-orphans", "--timeout", "1"];
        if let Err(error) = teardown.compose(&args).await {
            cleanup_t.log(format!("compose {args:?} during teardown: {error}"));
        }
    });
    Ok(deployed)
}

impl Deployed {
    /// Go's `runCompose`: the host's plugin on the project.
    async fn compose(&self, args: &[&str]) -> Result<String, String> {
        compose_command(
            &self.plugin,
            &self.project,
            &self.workdir,
            &self.docker_host,
            &self.docker_config,
            args,
        )
        .await
    }
}

/// A controller, and the agent under test on the manager behind the Unix socket, configured for
/// the project and holding the operator's Docker config.
async fn start_compose_agent(test: &TestHandle, deployed: &Deployed) -> Result<Api, Fatal> {
    let api = start_controller(
        test,
        &ControllerOpts {
            debug_endpoints: true,
            ..ControllerOpts::default()
        },
    )
    .await?;
    let extra_config = format!(
        "compose_projects:\n  {name}:\n    project_name: {name}\n    working_dir: {dir}\n    \
         config_files: [compose.yaml]\n",
        name = serde_json::to_string(&deployed.project).or_fatal(test)?,
        dir = serde_json::to_string(&deployed.workdir.to_string_lossy()).or_fatal(test)?,
    );
    start_agent_on(
        test,
        &api,
        &AgentTarget {
            docker_host: deployed.docker_host.clone(),
            hostname: cluster().manager.hostname.clone(),
        },
        &AgentOpts {
            env: AgentEnv::Compose {
                docker_config: deployed.docker_config.clone(),
            },
            extra_config,
            ..AgentOpts::default()
        },
    )
    .await?;
    Ok(api)
}

/// What the projection offers before the refresh.
fn check_offered(test: &TestHandle, target: &Workload, deployed: &Deployed) -> TestResult {
    if target.image_digest.is_empty() {
        return Err(test.fatal("the engine must report the digest the instance runs"));
    }
    if target.image_ref != deployed.reference {
        test.error(format!(
            "imageRef {:?}, want {:?}",
            target.image_ref, deployed.reference
        ));
    }
    if !target.command().contains(&deployed.plugin) {
        test.error(format!(
            "the advertised command {:?} must name the plugin the node resolved ({})",
            target.command(),
            deployed.plugin
        ));
    }
    if !target.command().iter().any(|arg| arg == "--pull") {
        test.error(format!(
            "the advertised command {:?} must be the pinned refresh argv",
            target.command()
        ));
    }
    Ok(())
}

/// The dispatched refresh: 202 with the advertised command, then an audit row of `success`
/// under the Compose target, polled for since the 202 comes before the refresh ends.
async fn dispatch_refresh(test: &TestHandle, api: &Api, target: &Workload) -> TestResult {
    let (status, body) = api
        .call(
            test.ctx(),
            Method::POST,
            &format!("/api/workloads/{}/refresh-digest", target.id),
            None,
        )
        .await
        .or_fatal(test)?;
    if status != 202 {
        return Err(test.fatal(format!("the refresh was refused: {status}: {body}")));
    }
    let accepted: RefreshAccepted = serde_json::from_str(&body).or_fatal(test)?;
    if accepted.operation_id.is_empty() {
        return Err(test.fatal(format!("the 202 carries no operationId: {body}")));
    }
    if accepted.status != "accepted" {
        test.error(format!("status {:?}, want \"accepted\"", accepted.status));
    }
    // The record of what was authorized is the command the operator was shown.
    if accepted.command != target.command() {
        test.error(format!(
            "the accepted command {:?} is not the advertised {:?}",
            accepted.command,
            target.command()
        ));
    }
    let event = api
        .wait_audit_outcome(test.ctx(), &accepted.operation_id, COMPOSE_REFRESH_WAIT)
        .await
        .or_fatal(test)?;
    if event.result != AuditResult::Success {
        return Err(test.fatal(format!(
            "the refresh did not succeed; the audit row says: {}",
            event.raw
        )));
    }
    if event.target_type != "compose_service" {
        test.error(format!(
            "audited against {:?}, want compose_service",
            event.target_type
        ));
    }
    if event.target_id != target.id {
        test.error(format!(
            "audited against {:?}, want {:?}",
            event.target_id, target.id
        ));
    }
    Ok(())
}

/// The projection's digest moves, and nothing else does.
async fn check_moved(
    test: &TestHandle,
    api: &Api,
    target: &Workload,
    deployed: &Deployed,
) -> TestResult {
    let old_digest = &target.image_digest;
    let mut after = Workload::default();
    eventually(
        test,
        COMPOSE_REFRESH_WAIT,
        &format!("the running digest moved off {old_digest}"),
        async || {
            let item = workloads(test, api)
                .await?
                .into_iter()
                .find(|item| item.id == target.id)
                .ok_or_else(|| "the workload is no longer listed".to_owned())?;
            let moved = !item.image_digest.is_empty() && item.image_digest != *old_digest;
            let now = item.image_digest.clone();
            after = item;
            if moved {
                Ok(())
            } else {
                Err(format!("still {now}"))
            }
        },
    )
    .await?;
    // A refresh that changed the tag would be a deployment, which the IaC invariant forbids.
    if after.image_ref != deployed.reference {
        test.error(format!(
            "the image reference must be unchanged: {:?}",
            after.image_ref
        ));
    }
    if after.replicas_running != target.replicas_running {
        test.error(format!(
            "the instance count must be unchanged: {:?} then {:?}",
            target.replicas_running, after.replicas_running
        ));
    }
    if after.image_state != "uniform" {
        test.error(format!(
            "every instance must run the one refreshed image: imageState {:?}",
            after.image_state
        ));
    }
    Ok(())
}

/// The engine agrees: as many containers as before, each declaring the same reference and
/// running another image than before.
async fn check_engine(
    test: &TestHandle,
    deployed: &Deployed,
    before: &[(String, String, String)],
) -> TestResult {
    let now = web_container(test, &deployed.project).await?;
    if now.len() != before.len() {
        test.error(format!(
            "the engine runs {} web containers, {} before the refresh",
            now.len(),
            before.len()
        ));
    }
    for (id, image, configured) in &now {
        if *configured != deployed.reference {
            test.error(format!(
                "container {id} declares {configured:?}, want {:?}",
                deployed.reference
            ));
        }
        if before.iter().any(|(_, old, _)| old == image) {
            test.error(format!(
                "container {id} still runs the image it ran before the refresh ({image})"
            ));
        }
    }
    Ok(())
}

/// Go: `TestCompose_RefreshRefusesUnconfiguredProject`: the same kind of running project, with
/// the agent told nothing about it, so what is measured is the configuration.
pub async fn refresh_refuses_unconfigured_project(test: TestHandle) -> TestResult {
    let env_id = &cluster().spec.env_id;
    let project = ENV_IDS.resource_name(env_id, "unconfigured");
    // A floating tag, so the refusal is the one about Compose identity and not an image policy's.
    let floating = format!("{}:latest", ENV_IDS.resource_name(env_id, "unconfigured"));
    pull_image(&test, swarm(), COMPOSE_APP_IMAGE).await?;
    tag_image(COMPOSE_APP_IMAGE, &floating)
        .await
        .map_err(|error| test.fatal(format!("tag the fixture image: {error}")))?;
    // Go's `createComposeContainer`.
    create_container(
        &test,
        swarm(),
        &ENV_IDS.resource_name(env_id, "unconfigured-web-1"),
        ContainerCreateBody {
            image: Some(floating.clone()),
            labels: Some(std::collections::HashMap::from([
                (compose_labels::PROJECT.to_owned(), project.clone()),
                (compose_labels::SERVICE.to_owned(), "web".to_owned()),
            ])),
            ..ContainerCreateBody::default()
        },
        true,
    )
    .await?;

    let api = start_controller(
        &test,
        &ControllerOpts {
            debug_endpoints: true,
            ..ControllerOpts::default()
        },
    )
    .await?;
    // No compose_projects at all, and Go's empty Docker config directory: an agent whose
    // environment names none (no DOCKER_CONFIG, no HOME) resolves the same "".
    start_agent_on(
        &test,
        &api,
        &AgentTarget::node(&cluster().manager),
        &AgentOpts::default(),
    )
    .await?;

    // Waits for the agent's own answer: before its first capability report the projection says
    // "not reported yet", a different state.
    let target = wait_compose_workload(
        &test,
        &api,
        &project,
        &format!("the unconfigured project listed and refused within {CAPABILITY_WAIT:?}"),
        |item| item.refresh_blocked_reason.as_deref() == Some(UNCONFIGURED),
    )
    .await?;
    if !target.command().is_empty() {
        test.error(format!(
            "a workload with no refresh must advertise no command, advertises {:?}",
            target.command()
        ));
    }

    // The endpoint refuses it with the projection's sentence.
    let (status, body) = api
        .call(
            test.ctx(),
            Method::POST,
            &format!("/api/workloads/{}/refresh-digest", target.id),
            None,
        )
        .await
        .or_fatal(&test)?;
    if status != 409 {
        return Err(test.fatal(format!("want 409, got {status}: {body}")));
    }
    let refused: ErrorBody = serde_json::from_str(&body).or_fatal(&test)?;
    if refused.code != "refresh_blocked" {
        test.error(format!("code {:?}, want refresh_blocked", refused.code));
    }
    if Some(refused.message.as_str()) != target.refresh_blocked_reason.as_deref() {
        test.error(format!(
            "message {:?}, want the projection's {:?}",
            refused.message, target.refresh_blocked_reason
        ));
    }
    Ok(())
}
