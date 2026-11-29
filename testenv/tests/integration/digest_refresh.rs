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

//! A Swarm service's same-reference digest refresh through the API
//! (`test/integration/digest_refresh_test.go`), against the harness registry on host loopback.
//! The `DinD` nodes cannot reach it, so no task ever runs: a refresh is a spec-only update.

use reqwest::Method;
use serde::Deserialize;
use testenv::api::{Accepted, Api, AuditResult, List};
use testenv::registry::Registry;

use crate::actions::wait_services_listed;
use crate::processes::{ControllerOpts, INVENTORY_WAIT, eventually, start_agent, start_controller};
use crate::swarm::{DeployOpts, OLD_DIGEST, deploy_service, op};
use crate::testing::{Fatal, OrFatal as _, TestHandle, TestResult, cluster, swarm};

#[derive(Debug, Deserialize)]
#[serde(rename_all = "camelCase")]
struct HistoryRow {
    outcome: String,
    new_digest: Option<String>,
    image_ref: String,
}

#[derive(Debug, Deserialize)]
struct History {
    items: Vec<HistoryRow>,
    total: i64,
}

#[derive(Debug, Deserialize)]
#[serde(rename_all = "camelCase")]
struct ListedTask {
    task_id: String,
    service_id: String,
    current_state: String,
    started_at: Option<String>,
}

#[derive(Debug, Deserialize)]
struct ErrorBody {
    code: String,
}

/// `POST /api/services/{id}/refresh-digest` with `headers`, which must answer 202, and the
/// operation it names.
async fn refresh(
    test: &TestHandle,
    api: &Api,
    service_id: &str,
    headers: &[(&str, &str)],
) -> Result<Accepted, Fatal> {
    let accepted: Accepted = api
        .post_json(
            test.ctx(),
            &format!("/api/services/{service_id}/refresh-digest"),
            None,
            headers,
            202,
        )
        .await
        .or_fatal(test)?;
    if accepted.operation_id.is_empty() || accepted.status != "accepted" {
        test.error(format!("{accepted:?}, want an accepted operation"));
    }
    Ok(accepted)
}

/// The service's spec image on the daemon.
pub async fn spec_image(test: &TestHandle, service_id: &str) -> Result<String, String> {
    let service = op(test.ctx(), swarm().inspect_service(service_id, None))
        .await
        .map_err(|error| format!("inspect service {service_id}: {error}"))?;
    Ok(service
        .spec
        .and_then(|spec| spec.task_template)
        .and_then(|task| task.container_spec)
        .and_then(|container| container.image)
        .unwrap_or_default())
}

/// Go: `TestDigestRefresh_SwarmService`, plus the audit row's digest outcome.
///
/// Go deployed the floating service on the bare tag, which the manager cannot resolve here, so the
/// inventory held no digest for it and Go refreshed it anyway, recording `to` with no `from`. A
/// running digest nobody can read is now never refreshed (QA-172), so each service is deployed as a
/// stack deploy leaves it, `tag@digest` with the stack label naming the tag: the floating one on
/// the first push, whose refresh records `from` and `to`.
pub async fn swarm_service(test: TestHandle) -> TestResult {
    let registry = Registry::start().await.or_fatal(&test)?;
    let floating_ref = registry.reference("test/app", "v1");
    let digest1 = registry
        .push("test/app", "v1", "version=1\n")
        .or_fatal(&test)?;
    let digest2 = registry
        .push("test/app", "v1", "version=2\n")
        .or_fatal(&test)?;
    if digest1 == digest2 {
        return Err(test.fatal("two pushes must yield different digests"));
    }
    let semver_ref = registry.reference("test/app", "1.2.3");
    registry
        .push("test/app", "1.2.3", "version=1.2.3\n")
        .or_fatal(&test)?;

    let api = start_controller(
        &test,
        &ControllerOpts {
            debug_endpoints: true,
            ..ControllerOpts::default()
        },
    )
    .await?;
    // Each runs a known digest on its tag, as a stack deploy leaves it: a service whose running
    // digest nobody can read is never refreshed (QA-172).
    let running = |digest: &str| DeployOpts {
        bare: true,
        running_digest: Some(digest.to_owned()),
        ..DeployOpts::default()
    };
    let floating_id =
        deploy_service(&test, "v02-app-float", &floating_ref, &running(&digest1)).await?;
    let semver_id =
        deploy_service(&test, "v02-app-semver", &semver_ref, &running(OLD_DIGEST)).await?;
    start_agent(&test, &api, &cluster().manager).await?;
    wait_services_listed(&test, &api, &[&floating_id, &semver_id]).await?;

    let floating = Floating {
        service_id: floating_id,
        reference: floating_ref,
        from: digest1,
        to: digest2,
    };
    test.run(
        "floating_tag_refresh_returns_202_and_creates_audit_and_history",
        async |sub| floating_refresh(&sub, &api, &floating, &semver_id).await,
    )
    .await;

    test.run(
        "semver_pinned_without_override_returns_409_policy_blocked",
        async |sub| {
            let path = format!("/api/services/{semver_id}/refresh-digest");
            let (status, body) = api
                .call(sub.ctx(), Method::POST, &path, None)
                .await
                .or_fatal(&sub)?;
            if status != 409 {
                return Err(sub.fatal(format!("POST {path}: {status}, want 409: {body}")));
            }
            let error: ErrorBody = serde_json::from_str(&body)
                .map_err(|error| sub.fatal(format!("decode {body:?}: {error}")))?;
            if error.code != "policy_blocked" {
                sub.error(format!("code {}, want policy_blocked", error.code));
            }
            Ok(())
        },
    )
    .await;

    test.run(
        "semver_pinned_with_override_returns_202_and_creates_audit",
        async |sub| {
            let accepted =
                refresh(&sub, &api, &semver_id, &[("X-Runhold-Override", "true")]).await?;
            let event = api
                .audit_outcome(sub.ctx(), &accepted.operation_id)
                .await
                .or_fatal(&sub)?;
            if event.action != "service.image_digest_refresh" {
                sub.error(format!(
                    "audit action {}, want service.image_digest_refresh",
                    event.action
                ));
            }
            Ok(())
        },
    )
    .await;
    Ok(())
}

/// Go's `assertServiceTasksFilter`: `/api/tasks` narrowed to one service in both of the filter's
/// spellings (QA-99), `serviceId` and the older `service_id`, answers that service's tasks alone;
/// and a task that never ran (none can pull from the test registry) carries no start time (QA-72).
async fn service_tasks_filter(
    test: &TestHandle,
    api: &Api,
    service_id: &str,
    other_service_id: &str,
) -> TestResult {
    let mut camel = Vec::new();
    eventually(
        test,
        INVENTORY_WAIT,
        &format!("the tasks of {service_id} in /api/tasks"),
        async || {
            let list: List<ListedTask> = api
                .get_json(test.ctx(), &format!("/api/tasks?serviceId={service_id}"))
                .await?;
            if list.items.is_empty() {
                return Err("none yet".to_owned());
            }
            camel = list.items;
            Ok(())
        },
    )
    .await?;
    for task in &camel {
        if task.service_id != service_id || task.service_id == other_service_id {
            test.error(format!(
                "serviceId={service_id} listed task {} of {}",
                task.task_id, task.service_id
            ));
        }
        if task.current_state != "running" && task.started_at.is_some() {
            test.error(format!(
                "task {} never ran, so it has no start: {:?}",
                task.task_id, task.started_at
            ));
        }
    }
    let snake: List<ListedTask> = api
        .get_json(test.ctx(), &format!("/api/tasks?service_id={service_id}"))
        .await
        .or_fatal(test)?;
    for task in &snake.items {
        if task.service_id != service_id {
            test.error(format!(
                "service_id={service_id} listed task {} of {}",
                task.task_id, task.service_id
            ));
        }
    }
    Ok(())
}

/// The floating service of [`swarm_service`]: deployed on `reference` at `from`, whose tag has
/// moved to `to`.
struct Floating {
    service_id: String,
    reference: String,
    from: String,
    to: String,
}

/// The floating tag's refresh: a 202, a successful audit row with the new digest, one applied
/// history row, the spec on the new digest, and the task filter.
async fn floating_refresh(
    sub: &TestHandle,
    api: &Api,
    floating: &Floating,
    semver_id: &str,
) -> TestResult {
    let accepted = refresh(sub, api, &floating.service_id, &[]).await?;
    let event = api
        .audit_outcome(sub.ctx(), &accepted.operation_id)
        .await
        .or_fatal(sub)?;
    if event.action != "service.image_digest_refresh" || event.result != AuditResult::Success {
        sub.error(format!(
            "audit {} {:?}, want service.image_digest_refresh success",
            event.action, event.result
        ));
    }
    let digest = event
        .outcome
        .as_ref()
        .and_then(|outcome| outcome.get("digest"));
    let field = |name: &str| digest.and_then(|arm| arm.get(name)?.as_str());
    if event.outcome_kind() != Some("digest")
        || field("change") != Some("refreshed")
        || field("from") != Some(floating.from.as_str())
        || field("to") != Some(floating.to.as_str())
    {
        sub.error(format!(
            "audit outcome {:?}, want digest refreshed from {} to {}",
            event.outcome, floating.from, floating.to
        ));
    }

    let history: History = api
        .get_json(
            sub.ctx(),
            &format!("/api/services/{}/refresh-history", floating.service_id),
        )
        .await
        .or_fatal(sub)?;
    match history.items.as_slice() {
        [row] if history.total == 1 => {
            if row.outcome != "applied"
                || row.image_ref != floating.reference
                || row.new_digest.as_deref() != Some(floating.to.as_str())
            {
                sub.error(format!(
                    "history row {row:?}, want applied {} at {}",
                    floating.reference, floating.to
                ));
            }
        }
        rows => sub.error(format!(
            "{} history rows (total {}), want exactly one: {rows:?}",
            rows.len(),
            history.total
        )),
    }

    // A spec-only update, so it lands although no node can pull the image.
    eventually(
        sub,
        INVENTORY_WAIT,
        &format!("service spec references {}", floating.to),
        async || {
            let image = spec_image(sub, &floating.service_id).await?;
            if image.contains(&floating.to) {
                Ok(())
            } else {
                Err(format!("spec image {image}"))
            }
        },
    )
    .await?;
    service_tasks_filter(sub, api, &floating.service_id, semver_id).await
}
