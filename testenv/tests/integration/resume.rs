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

//! A digest refresh cut short by a controller crash or stop, resumed at the next start over the targets
//! it had not finished (maintenance.md §10.14). The services run on the harness registry on host
//! loopback, which no `DinD` node can reach, so a refresh is a spec-only update.

use serde_json::Value;
use testenv::api::{Api, COMPLETION_WAIT, List};
use testenv::registry::Registry;
use testenv_core::bollard::query_parameters::UpdateServiceOptionsBuilder;

use crate::actions::wait_services_listed;
use crate::digest_refresh::spec_image;
use crate::maintenance::{running_service, trigger};
use crate::processes::{
    ControllerOpts, INVENTORY_WAIT, eventually, start_agent, start_controller_process,
};
use crate::swarm::op;
use crate::testing::{Fatal, OrFatal as _, TestHandle, TestResult, cluster, swarm};

/// The digest refresh over every Swarm service, one at a time, with the dispatcher's debug lines
/// on: the test waits for the one that says a request left and was recorded.
const RESUME_CONFIG: &str = "log:
  level: debug
maintenance:
  timezone: UTC
  digest_refresh:
    enabled: true
    schedule: \"0 4 * * *\"
    concurrency: 1
    targets:
      swarm_services:
        enabled: true
";

/// The line the controller logs once a refresh's request has left and its intent records it.
const SENT_LINE: &str = "dispatcher: request sent and recorded";

/// Points `service_id`'s spec at `image`, from outside Runhold: here, what the agent would have
/// done with the request whose answer the crashed controller never read.
async fn set_spec_image(test: &TestHandle, service_id: &str, image: &str) -> TestResult {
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
        container.image = Some(image.to_owned());
    }
    let options = UpdateServiceOptionsBuilder::new().version(version).build();
    op(
        test.ctx(),
        swarm().update_service(service_id, spec, options, None),
    )
    .await
    .map_err(|error| test.fatal(format!("update service {service_id} to {image}: {error}")))?;
    Ok(())
}

/// One floating-tag service: deployed at `from`, its tag since moved to `to`.
struct Moved {
    service_id: String,
    reference: String,
    to: String,
}

/// Pushes `repository:v1` twice and deploys `base` on the first push.
async fn moved_service(
    test: &TestHandle,
    registry: &Registry,
    repository: &str,
    base: &str,
) -> Result<Moved, Fatal> {
    let reference = registry.reference(repository, "v1");
    let from = registry
        .push(repository, "v1", &format!("{base}=1\n"))
        .or_fatal(test)?;
    let to = registry
        .push(repository, "v1", &format!("{base}=2\n"))
        .or_fatal(test)?;
    let service_id = running_service(test, base, &reference, &from).await?;
    Ok(Moved {
        service_id,
        reference,
        to,
    })
}

/// The run that resumed `root`, once it has settled.
async fn resumed_run(test: &TestHandle, api: &Api, root: &str) -> Result<Value, Fatal> {
    let mut found = Value::Null;
    eventually(
        test,
        COMPLETION_WAIT,
        &format!("a settled run resumed from {root}"),
        async || {
            let runs: List<Value> = api
                .get_json(test.ctx(), "/api/maintenance/runs?jobName=digest-refresh")
                .await?;
            let child = runs
                .items
                .into_iter()
                .find(|run| run["resumedFrom"] == root)
                .ok_or_else(|| "none yet".to_owned())?;
            if child["status"] == "running" {
                return Err("still running".to_owned());
            }
            found = child;
            Ok(())
        },
    )
    .await?;
    let run_id = found["runId"].as_str().unwrap_or_default().to_owned();
    api.get_json(test.ctx(), &format!("/api/maintenance/runs/{run_id}"))
        .await
        .or_fatal(test)
}

/// How the first controller goes while the run's first refresh waits for its answer.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum Stop {
    /// SIGKILL: the run is left running, and the next start finds it crashed.
    Crash,
    /// SIGTERM: the shutdown hands the unanswered refresh to the next start and records the run
    /// interrupted.
    Graceful,
}

/// A digest refresh whose controller stops while its first refresh waits for an answer, by a
/// crash and by a graceful stop: the next start confirms that refresh from the service's spec,
/// without quarantining it, and resumes the run over the service it never reached.
pub async fn interrupted_runs_resume(test: TestHandle) -> TestResult {
    let registry = Registry::start().await.or_fatal(&test)?;
    test.run("a_crashed_run", async |sub| {
        Box::pin(resume_after(&sub, &registry, "crash", Stop::Crash)).await
    })
    .await;
    test.run("a_gracefully_stopped_run", async |sub| {
        Box::pin(resume_after(&sub, &registry, "graceful", Stop::Graceful)).await
    })
    .await;
    Ok(())
}

/// One controller stopped by `stop` mid-run on its own database, services and agent, then
/// restarted, and the run resumed.
async fn resume_after(
    test: &TestHandle,
    registry: &Registry,
    prefix: &str,
    stop: Stop,
) -> TestResult {
    // The database outlives the first controller; the directory goes after every controller.
    let dir = test.temp_dir()?;
    let opts = ControllerOpts {
        extra_config: RESUME_CONFIG.to_owned(),
        db_path: Some(dir.join("runhold.db")),
        ..ControllerOpts::default()
    };
    let (api, controller) = start_controller_process(test, &opts).await?;
    // Named so the run reaches `first` before `second`.
    let first = moved_service(
        test,
        registry,
        &format!("test/{prefix}-a"),
        &format!("{prefix}-a"),
    )
    .await?;
    let second = moved_service(
        test,
        registry,
        &format!("test/{prefix}-b"),
        &format!("{prefix}-b"),
    )
    .await?;
    let agent = start_agent(test, &api, &cluster().manager).await?;
    wait_services_listed(test, &api, &[&first.service_id, &second.service_id]).await?;

    // Frozen, the agent reads nothing: the first request waits in its socket, unanswered.
    agent.suspend();
    let root = trigger(test, &api, "digest-refresh").await?.run_id;
    eventually(test, INVENTORY_WAIT, "the first refresh sent", async || {
        if controller.output().contains(SENT_LINE) {
            Ok(())
        } else {
            Err("not yet".to_owned())
        }
    })
    .await?;
    match stop {
        Stop::Crash => controller.kill().await,
        Stop::Graceful => controller.stop(test.ctx()).await.or_fatal(test)?,
    }
    // The refresh landed, but its answer never reached a controller.
    let landed = format!("{}@{}", first.reference, first.to);
    // Boxed: bollard's update future is too large to hold inline in this one.
    Box::pin(set_spec_image(test, &first.service_id, &landed)).await?;
    // Thawed, the agent finds its session gone and dials again, the restarted controller this
    // time: on the same port, as a restarted service keeps its address.
    agent.thaw();
    let port = api
        .base_url()
        .rsplit(':')
        .next()
        .and_then(|port| port.parse().ok())
        .ok_or_else(|| test.fatal(format!("no port in {}", api.base_url())))?;
    let restarted = ControllerOpts {
        port: Some(port),
        ..opts
    };
    let (api, _restarted) = start_controller_process(test, &restarted).await?;
    check_resumed(test, &api, &root, &first.service_id, &second).await?;
    let want = match stop {
        Stop::Crash => "failed",
        Stop::Graceful => "interrupted",
    };
    check_confirmed(test, &api, &root, &first.service_id, want).await
}

/// The run resumed from `root` completed, refreshed `second` to its new digest, and waited out the
/// rollout of `first_id`, already confirmed, without refreshing it again.
async fn check_resumed(
    test: &TestHandle,
    api: &Api,
    root: &str,
    first_id: &str,
    second: &Moved,
) -> TestResult {
    let child = resumed_run(test, api, root).await?;
    if child["status"] != "completed" {
        test.error(format!("resumed run {child}, want completed"));
    }
    let targets = child["targets"].as_array().cloned().unwrap_or_default();
    let line = |service_id: &str| {
        targets
            .iter()
            .find(|target| target["serviceId"] == service_id)
            .cloned()
    };
    match line(&second.service_id) {
        Some(target) if target["result"] == "updated" => {}
        other => test.error(format!(
            "resumed line for the second service {other:?}, want updated"
        )),
    }
    // The confirmed refresh is not sent again (`check_confirmed` counts its one audit row), but
    // its rollout still held a slot: the resumed run waited it out and reports how it ended.
    match line(first_id) {
        Some(target) if target["result"] == "updated" => {}
        other => test.error(format!(
            "resumed line for the confirmed service {other:?}, want its rollout updated"
        )),
    }
    eventually(
        test,
        INVENTORY_WAIT,
        "the second service on its new digest",
        async || {
            let image = spec_image(test, &second.service_id).await?;
            if image.contains(&second.to) {
                Ok(())
            } else {
                Err(format!("spec image {image}"))
            }
        },
    )
    .await
}

/// The stopped run reads `want`, and its first refresh was confirmed rather than quarantined: one
/// successful audit row.
async fn check_confirmed(
    test: &TestHandle,
    api: &Api,
    root: &str,
    service_id: &str,
    want: &str,
) -> TestResult {
    // The first refresh was confirmed, not quarantined: its audit row is a success.
    let audit: Value = api
        .get_json(
            test.ctx(),
            &format!("/api/audit?target_type=service&target_id={service_id}&action=service.image_digest_refresh"),
        )
        .await
        .or_fatal(test)?;
    let events = audit["events"].as_array().cloned().unwrap_or_default();
    if events.len() != 1 || events[0]["result"] != "success" {
        test.error(format!(
            "audit of the first refresh {events:?}, want one success"
        ));
    }
    let root_run: Value = api
        .get_json(test.ctx(), &format!("/api/maintenance/runs/{root}"))
        .await
        .or_fatal(test)?;
    if root_run["status"] != want {
        test.error(format!("stopped run {root_run}, want {want}"));
    }
    Ok(())
}
