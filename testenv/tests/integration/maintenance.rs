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
//! The maintenance jobs driven by manual triggers against the real wiring: scheduler, runner,
//! locks and run history (`test/integration/maintenance_test.go`). The services run on the
//! harness registry on host loopback, which no `DinD` node can reach, so a refresh is a spec-only
//! update.

use serde::Deserialize;
use serde_json::{Value, json};
use testenv::api::{Api, COMPLETION_WAIT, List, MaintenanceRun, RunAccepted, RunStatus};
use testenv::registry::Registry;

use crate::actions::wait_services_listed;
use crate::digest_refresh::spec_image;
use crate::processes::{ControllerOpts, INVENTORY_WAIT, eventually, start_agent, start_controller};
use crate::swarm::{DeployOpts, deploy_service};
use crate::testing::{Fatal, OrFatal as _, TestHandle, TestResult, cluster};

/// Go's `maintCfg`: the digest refresh over Swarm services and a monitor-only scan, the prune
/// job left unconfigured.
const MAINTENANCE_CONFIG: &str = "maintenance:
  timezone: UTC
  digest_refresh:
    enabled: true
    schedule: \"0 4 * * *\"
    concurrency: 1
    targets:
      swarm_services:
        enabled: true
  image_scan:
    enabled: true
    schedule: \"30 8 * * *\"
    mode: monitor-only
";

/// How many extra eligible services keep a digest-refresh run in flight (concurrency 1, one
/// dispatch each) long enough for a second trigger to find its lock held.
pub const FILLER_COUNT: usize = 10;

#[derive(Debug, Deserialize)]
#[serde(rename_all = "camelCase")]
struct ListedJob {
    name: String,
    enabled: bool,
    next_run: Option<String>,
}

#[derive(Debug, Deserialize)]
struct Total {
    total: i64,
}

#[derive(Debug, Deserialize)]
struct AuditList {
    events: Vec<Value>,
}

#[derive(Debug, Deserialize)]
struct ErrorBody {
    code: String,
}

/// An image-only service `base` on `reference`, removed when `test` ends.
async fn bare_service(test: &TestHandle, base: &str, reference: &str) -> Result<String, Fatal> {
    let image_only = DeployOpts {
        bare: true,
        ..DeployOpts::default()
    };
    deploy_service(test, base, reference, &image_only).await
}

/// The same, running `digest` on `reference`'s tag as a stack deploy leaves it, so it can be
/// refreshed: a running digest nobody can read never is (QA-172).
pub async fn running_service(
    test: &TestHandle,
    base: &str,
    reference: &str,
    digest: &str,
) -> Result<String, Fatal> {
    let image_only = DeployOpts {
        bare: true,
        running_digest: Some(digest.to_owned()),
        ..DeployOpts::default()
    };
    deploy_service(test, base, reference, &image_only).await
}

/// `POST /api/jobs/{job}/run` for a real run, answered 202, and the run settled.
pub async fn run_settled(test: &TestHandle, api: &Api, job: &str) -> Result<MaintenanceRun, Fatal> {
    let accepted = trigger(test, api, job).await?;
    api.wait_run_settled(test.ctx(), &accepted.run_id, COMPLETION_WAIT)
        .await
        .or_fatal(test)
}

/// `POST /api/jobs/{job}/run` for a real run, answered 202 with a running run.
pub async fn trigger(test: &TestHandle, api: &Api, job: &str) -> Result<RunAccepted, Fatal> {
    let accepted: RunAccepted = api
        .post_json(
            test.ctx(),
            &format!("/api/jobs/{job}/run"),
            Some(&json!({"dryRun": false})),
            &[],
            202,
        )
        .await
        .or_fatal(test)?;
    if accepted.run_id.is_empty() {
        return Err(test.fatal(format!("{accepted:?}, want a run to poll")));
    }
    Ok(accepted)
}

/// `POST /api/jobs/{job}/run` for a dry run, answered 200 with its report.
pub async fn dry_run(test: &TestHandle, api: &Api, job: &str) -> Result<Value, Fatal> {
    api.post_json(
        test.ctx(),
        &format!("/api/jobs/{job}/run"),
        Some(&json!({"dryRun": true})),
        &[],
        200,
    )
    .await
    .or_fatal(test)
}

/// A second real trigger of `job` while one holds its lock: 409 `job_locked`.
pub async fn expect_locked(test: &TestHandle, api: &Api, job: &str) -> TestResult {
    let path = format!("/api/jobs/{job}/run");
    let (status, body) = api
        .call(
            test.ctx(),
            reqwest::Method::POST,
            &path,
            Some(&json!({"dryRun": false})),
        )
        .await
        .or_fatal(test)?;
    if status != 409 {
        return Err(test.fatal(format!(
            "POST {path}: {status}, want 409 while a conflicting run holds the lock: {body}"
        )));
    }
    let error: ErrorBody = serde_json::from_str(&body)
        .map_err(|error| test.fatal(format!("decode {body:?}: {error}")))?;
    if error.code != "job_locked" {
        test.error(format!("code {}, want job_locked", error.code));
    }
    Ok(())
}

/// Fails `test` unless `job` has a skipped run recorded: a refused trigger is recorded, never
/// silently dropped.
pub async fn expect_skipped_run(test: &TestHandle, api: &Api, job: &str) -> TestResult {
    let skipped: List<Value> = api
        .get_json(
            test.ctx(),
            &format!("/api/maintenance/runs?jobName={job}&status=skipped"),
        )
        .await
        .or_fatal(test)?;
    if skipped.items.is_empty() {
        test.error(format!(
            "no skipped {job} run recorded for the refused trigger"
        ));
    }
    Ok(())
}

/// Fails `test` unless `GET /api/audit?{query}` lists a row.
pub async fn expect_audit(test: &TestHandle, api: &Api, query: &str) -> TestResult {
    let list: AuditList = api
        .get_json(test.ctx(), &format!("/api/audit?{query}"))
        .await
        .or_fatal(test)?;
    if list.events.is_empty() {
        test.error(format!("no audit row for {query}"));
    }
    Ok(())
}

/// `FILLER_COUNT` eligible services on `registry` under `prefix`, removed when `test` ends,
/// waited for in the inventory: the runner discovers its targets there, not on the daemon.
pub async fn deploy_fillers(
    test: &TestHandle,
    api: &Api,
    registry: &Registry,
    prefix: &str,
) -> TestResult {
    let mut ids = Vec::with_capacity(FILLER_COUNT);
    for index in 0..FILLER_COUNT {
        let repository = format!("test/{prefix}-filler-{index}");
        registry
            .push(&repository, "v1", &format!("filler={index}\n"))
            .or_fatal(test)?;
        let reference = registry.reference(&repository, "v1");
        ids.push(bare_service(test, &format!("{prefix}-filler-{index}"), &reference).await?);
    }
    let ids: Vec<&str> = ids.iter().map(String::as_str).collect();
    wait_services_listed(test, api, &ids).await
}

/// The target of `run` for `service_id`.
fn target_of<'run>(run: &'run Value, service_id: &str) -> Option<&'run Value> {
    run["targets"]
        .as_array()?
        .iter()
        .find(|target| target["serviceId"] == service_id)
}

/// Go: `TestMaintenance_Jobs`.
pub async fn jobs(test: TestHandle) -> TestResult {
    let registry = Registry::start().await.or_fatal(&test)?;
    let floating_ref = registry.reference("test/maint-app", "v1");
    let digest1 = registry
        .push("test/maint-app", "v1", "version=1\n")
        .or_fatal(&test)?;

    let api = start_controller(
        &test,
        &ControllerOpts {
            extra_config: MAINTENANCE_CONFIG.to_owned(),
            ..ControllerOpts::default()
        },
    )
    .await?;
    let service_id = running_service(&test, "v04-app", &floating_ref, &digest1).await?;
    start_agent(&test, &api, &cluster().manager).await?;
    wait_services_listed(&test, &api, &[&service_id]).await?;

    test.run(
        "jobs_list_reports_configured_jobs_with_next_run",
        async |sub| jobs_list(&sub, &api).await,
    )
    .await;

    test.run(
        "manual_real_run_converges_the_eligible_service",
        async |sub| {
            let digest2 = registry
                .push("test/maint-app", "v1", "version=2\n")
                .or_fatal(&sub)?;
            if digest1 == digest2 {
                return Err(sub.fatal("two pushes must yield different digests"));
            }
            converges(&sub, &api, &service_id, &digest2).await
        },
    )
    .await;

    // Deployed on the parent: the scan subtest reads the same service.
    let dry_ref = registry.reference("test/maint-dryrun", "v1");
    let dry_digest1 = registry
        .push("test/maint-dryrun", "v1", "dryrun=1\n")
        .or_fatal(&test)?;
    let dry_digest2 = registry
        .push("test/maint-dryrun", "v1", "dryrun=2\n")
        .or_fatal(&test)?;
    if dry_digest1 == dry_digest2 {
        return Err(test.fatal("two pushes must yield different digests"));
    }
    // A fresh service: the one the real run refreshed now runs `tag@digest`, which reads as
    // digest-pinned and is no longer eligible.
    let dry_id = running_service(&test, "v04-dryrun-app", &dry_ref, &dry_digest1).await?;
    let eligible = Eligible {
        service_id: dry_id,
        new_digest: dry_digest2,
    };

    test.run(
        "dry_run_previews_without_mutating_or_persisting",
        async |sub| previews(&sub, &api, &eligible).await,
    )
    .await;

    test.run(
        "scan_run_never_mutates_even_when_a_target_is_eligible",
        async |sub| scan_never_mutates(&sub, &api, &eligible).await,
    )
    .await;

    test.run(
        "concurrent_trigger_of_the_same_job_is_rejected_and_recorded",
        async |sub| {
            deploy_fillers(&sub, &api, &registry, "v04").await?;
            let first = trigger(&sub, &api, "digest-refresh").await?;
            expect_locked(&sub, &api, "digest-refresh").await?;
            // Drained, so it does not bleed into cleanup.
            api.wait_run_settled(sub.ctx(), &first.run_id, COMPLETION_WAIT)
                .await
                .or_fatal(&sub)?;
            expect_skipped_run(&sub, &api, "digest-refresh").await
        },
    )
    .await;
    Ok(())
}

/// A service with a newer digest on its tag than it runs, never refreshed.
struct Eligible {
    service_id: String,
    new_digest: String,
}

/// `GET /api/jobs` lists all three jobs, the prune job disabled and unscheduled.
async fn jobs_list(test: &TestHandle, api: &Api) -> TestResult {
    let list: List<ListedJob> = api.get_json(test.ctx(), "/api/jobs").await.or_fatal(test)?;
    if list.items.len() != 3 {
        return Err(test.fatal(format!(
            "{:?}: the digest refresh, scan and prune jobs are always listed",
            list.items
        )));
    }
    for (name, enabled) in [
        ("digest-refresh", true),
        ("image-scan", true),
        ("prune", false),
    ] {
        match list.items.iter().find(|job| job.name == name) {
            Some(job) if job.enabled == enabled && job.next_run.is_some() == enabled => {}
            job => test.error(format!(
                "{name}: {job:?}, want enabled {enabled}, with a next run only when enabled"
            )),
        }
    }
    Ok(())
}

/// A real run refreshes the service: one updated target, the spec on the new digest, and the
/// `job.run` and `service.image_digest_refresh` rows.
async fn converges(test: &TestHandle, api: &Api, service_id: &str, digest2: &str) -> TestResult {
    let run = run_settled(test, api, "digest-refresh").await?;
    let summary = &run.raw["summary"];
    if run.status != RunStatus::Completed || summary["updated"] != 1 || summary["failed"] != 0 {
        test.error(format!(
            "run {}: want completed, one updated, none failed",
            run.raw
        ));
    }
    match run.raw["targets"].as_array().map(Vec::as_slice) {
        Some([target]) if target["result"] == "updated" && target["newDigest"] == digest2 => {}
        targets => test.error(format!(
            "targets {targets:?}, want one updated to {digest2}"
        )),
    }
    eventually(
        test,
        INVENTORY_WAIT,
        &format!("service spec references {digest2}"),
        async || {
            let image = spec_image(test, service_id).await?;
            if image.contains(digest2) {
                Ok(())
            } else {
                Err(format!("spec image {image}"))
            }
        },
    )
    .await?;
    expect_audit(
        test,
        api,
        "target_type=job&target_id=digest-refresh&action=job.run",
    )
    .await?;
    expect_audit(
        test,
        api,
        &format!("target_type=service&target_id={service_id}&action=service.image_digest_refresh"),
    )
    .await
}

/// A dry run reports the eligible service as `would_refresh`, persists no run and leaves the
/// spec alone.
async fn previews(test: &TestHandle, api: &Api, eligible: &Eligible) -> TestResult {
    wait_services_listed(test, api, &[&eligible.service_id]).await?;
    let runs = "/api/maintenance/runs?jobName=digest-refresh";
    let before: Total = api.get_json(test.ctx(), runs).await.or_fatal(test)?;
    let report = dry_run(test, api, "digest-refresh").await?;
    if report["dryRun"] != true {
        test.error(format!("report {report}, want a dry run"));
    }
    would_refresh(test, &report, eligible);
    let after: Total = api.get_json(test.ctx(), runs).await.or_fatal(test)?;
    if after.total != before.total {
        test.error(format!(
            "{} digest-refresh runs after a dry run, {} before: a manual dry run persists none",
            after.total, before.total
        ));
    }
    untouched(test, eligible).await
}

/// A scan run reads as a dry run and leaves the still-eligible service alone, though it
/// classifies it `would_refresh`.
async fn scan_never_mutates(test: &TestHandle, api: &Api, eligible: &Eligible) -> TestResult {
    let run = run_settled(test, api, "image-scan").await?;
    if !run.dry_run || run.status != RunStatus::Completed {
        test.error(format!("scan run {}: want a completed dry run", run.raw));
    }
    would_refresh(test, &run.raw, eligible);
    untouched(test, eligible).await
}

/// Fails `test` unless `report` has the eligible service as `would_refresh` to its new digest.
fn would_refresh(test: &TestHandle, report: &Value, eligible: &Eligible) {
    match target_of(report, &eligible.service_id) {
        Some(target)
            if target["result"] == "would_refresh"
                && target["newDigest"] == eligible.new_digest.as_str() => {}
        target => test.error(format!(
            "target {target:?} of {}, want would_refresh to {}",
            eligible.service_id, eligible.new_digest
        )),
    }
}

/// Fails `test` if the eligible service's spec moved to its new digest.
async fn untouched(test: &TestHandle, eligible: &Eligible) -> TestResult {
    let image = spec_image(test, &eligible.service_id)
        .await
        .map_err(|error| test.fatal(error))?;
    if image.contains(&eligible.new_digest) {
        test.error(format!("spec image {image}: the run mutated the service"));
    }
    Ok(())
}
