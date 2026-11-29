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

//! A service whose network sits in the deprecated top-level `Spec.Networks`
//! (`test/integration/legacy_networks_test.go`): the agent refuses every update of it, and the
//! network still counts it as a consumer.

use std::collections::VecDeque;
use std::time::Duration;

use reqwest::Method;
use serde::Deserialize;
use serde_json::{Value, json};
use testenv::api::{Api, List};
use testenv::config::ENV_IDS;
use testenv::registry::Registry;
use testenv_core::bollard::models::NetworkCreateRequest;
use tokio::time::Instant;

use crate::actions::wait_services_listed;
use crate::processes::{
    ControllerOpts, INVENTORY_WAIT, eventually, start_agents_per_node, start_controller,
};
use crate::resource_removal::run_labels;
use crate::swarm::{DeployOpts, OLD_DIGEST, deploy_service, op, teardown_ctx};
use crate::testing::{Fatal, OrFatal as _, TestHandle, TestResult, cluster, swarm};

/// Go's `legacyCreateAPIVersion`: the last Engine API that accepts networks at the top level of
/// a service spec. The service is created through it directly, since no SDK still writes that
/// field.
const LEGACY_CREATE_API_VERSION: &str = "v1.43";
/// Go's `swapAPIVersion`: from Docker 29 (API 1.52) the engine moves a service's top-level
/// networks under its task template when it stores the service, so none has legacy networks.
const SWAP_API_VERSION: (u32, u32) = (1, 52);
/// Go's `authorityWait`: how long the network verdict takes once a cluster-wide snapshot has been
/// prompted.
const AUTHORITY_WAIT: Duration = Duration::from_secs(60);
/// Go's `networkTickHistory`: how many of the last network reads a failed poll reports.
const NETWORK_TICK_HISTORY: usize = 20;

#[derive(Debug, Deserialize)]
struct ErrorBody {
    code: String,
    message: String,
}

#[derive(Debug, Deserialize)]
struct AuditOutcomeError {
    code: String,
}

#[derive(Debug, Deserialize)]
struct AuditOutcome {
    error: Option<AuditOutcomeError>,
}

#[derive(Debug, Deserialize)]
struct AuditRow {
    result: String,
    outcome: Option<AuditOutcome>,
}

#[derive(Debug, Deserialize)]
struct AuditList {
    events: Vec<AuditRow>,
}

#[derive(Debug, Deserialize)]
struct Consumer {
    #[serde(rename = "type")]
    kind: String,
    id: String,
}

#[derive(Debug, Deserialize)]
#[serde(rename_all = "camelCase")]
struct ListedNetwork {
    name: String,
    used_by: Vec<Consumer>,
    safe_to_remove: String,
    unknown_reason: Option<String>,
}

#[derive(Debug, Deserialize)]
#[serde(rename_all = "camelCase")]
struct Check {
    update_state: Option<String>,
}

/// Go's `legacyServiceFacts`: what must not move while Runhold refuses to update the service.
/// The spec is compared whole, and `PreviousSpec` is what any update through the API leaves
/// behind. The version index is not used: Swarm's allocator bumps it after a create on its own.
#[derive(Debug, Clone, PartialEq)]
struct LegacyFacts {
    spec: Value,
    previous_spec: Option<Value>,
}

/// `major.minor` of an Engine API version.
fn api_version(text: &str) -> (u32, u32) {
    let (major, minor) = text.split_once('.').unwrap_or((text, "0"));
    (major.parse().unwrap_or(0), minor.parse().unwrap_or(0))
}

/// Go's `engineRequest`: one plain HTTP request to the manager's Engine API, the status and the
/// decoded body.
async fn engine_request(
    test: &TestHandle,
    method: Method,
    path: &str,
    body: Option<&Value>,
) -> Result<(u16, Value), Fatal> {
    let base = cluster()
        .manager
        .docker_host
        .replacen("tcp://", "http://", 1);
    // The Docker engine, not Runhold: its answers are not the contract's.
    let engine = Api::new(&base).or_fatal(test)?.without_contract();
    let (status, answer) = engine
        .call(test.ctx(), method.clone(), path, body)
        .await
        .or_fatal(test)?;
    let decoded = if status < 300 {
        serde_json::from_str(&answer)
            .map_err(|error| test.fatal(format!("decode {method} {path}: {error}: {answer}")))?
    } else {
        Value::String(answer)
    };
    Ok((status, decoded))
}

/// Go's `createLegacyNetworkService`: a service created through the old API with its network in
/// the top-level `Networks` field; removed when the test ends.
async fn create_legacy_service(
    test: &TestHandle,
    image: &str,
    network_id: &str,
) -> Result<String, Fatal> {
    // A known digest on its tag, as a stack deploy leaves it, so the refresh is dispatched: a
    // running digest nobody can read never is (QA-172).
    let mut labels = run_labels();
    labels.insert("com.docker.stack.image".to_owned(), image.to_owned());
    let spec = json!({
        "Name": ENV_IDS.resource_name(&cluster().spec.env_id, "legacy-net-svc"),
        "Labels": labels,
        "TaskTemplate": {"ContainerSpec": {"Image": format!("{image}@{OLD_DIGEST}")}},
        "Mode": {"Replicated": {"Replicas": 1}},
        "Networks": [{"Target": network_id}],
    });
    let (status, created) = engine_request(
        test,
        Method::POST,
        &format!("/{LEGACY_CREATE_API_VERSION}/services/create"),
        Some(&spec),
    )
    .await?;
    if status != 201 {
        return Err(test.fatal(format!("create the legacy service: {status}: {created}")));
    }
    let id = created["ID"].as_str().unwrap_or_default().to_owned();
    if id.is_empty() {
        return Err(test.fatal(format!("create the legacy service: no ID in {created}")));
    }
    let cleanup_id = id.clone();
    test.cleanup(move || async move {
        let _ = op(&teardown_ctx(), swarm().delete_service(&cleanup_id)).await;
    });
    Ok(id)
}

/// Go's `inspectLegacyService`: the facts that must not change, straight from the daemon.
async fn inspect_legacy_service(test: &TestHandle, service_id: &str) -> Result<LegacyFacts, Fatal> {
    let (status, service) = engine_request(
        test,
        Method::GET,
        &format!("/{LEGACY_CREATE_API_VERSION}/services/{service_id}"),
        None,
    )
    .await?;
    if status != 200 {
        return Err(test.fatal(format!("inspect the legacy service: {status}: {service}")));
    }
    Ok(LegacyFacts {
        spec: service["Spec"].clone(),
        previous_spec: service
            .get("PreviousSpec")
            .filter(|spec| !spec.is_null())
            .cloned(),
    })
}

/// Go's `requireUpdateRefused`: the agent's refusal came back as a 409 with its own code.
async fn expect_update_refused(test: &TestHandle, api: &Api, path: &str) -> TestResult {
    let (status, body) = api
        .call(test.ctx(), Method::POST, path, None)
        .await
        .or_fatal(test)?;
    if status != 409 {
        return Err(test.fatal(format!("POST {path}: {status}, want 409: {body}")));
    }
    let error: ErrorBody = serde_json::from_str(&body)
        .map_err(|error| test.fatal(format!("decode {body:?}: {error}")))?;
    if error.code != "service_update_unsupported" || !error.message.contains("redeploy") {
        test.error(format!(
            "POST {path}: {error:?}, want service_update_unsupported naming a redeploy"
        ));
    }
    Ok(())
}

/// Go's `requireRefusalAudited`: the dispatched action left one audit event, a failure whose
/// outcome carries the refusal code.
async fn expect_refusal_audited(
    test: &TestHandle,
    api: &Api,
    service_id: &str,
    action: &str,
) -> TestResult {
    let list: AuditList = api
        .get_json(
            test.ctx(),
            &format!("/api/audit?target_type=service&target_id={service_id}&action={action}"),
        )
        .await
        .or_fatal(test)?;
    match list.events.as_slice() {
        [event] => {
            let code = event
                .outcome
                .as_ref()
                .and_then(|outcome| outcome.error.as_ref())
                .map(|error| error.code.as_str());
            if event.result != "failure" || code != Some("service_update_unsupported") {
                test.error(format!(
                    "{action} event {event:?}, want a failure with service_update_unsupported"
                ));
            }
        }
        events => test.error(format!(
            "{} {action} events, want exactly one: {events:?}",
            events.len()
        )),
    }
    Ok(())
}

/// Go's `networkTickLog`: the most recent reads of one network row, so a poll that runs out can
/// say what it saw. A row absent between reads, a verdict that stays unknown and one naming the
/// wrong consumers are three faults behind the same timeout.
struct TickLog {
    start: Instant,
    lines: VecDeque<String>,
}

impl TickLog {
    fn new() -> Self {
        Self {
            start: Instant::now(),
            lines: VecDeque::with_capacity(NETWORK_TICK_HISTORY + 1),
        }
    }

    fn record(&mut self, row: Option<&ListedNetwork>) {
        let elapsed = self.start.elapsed().as_millis();
        let line = match row {
            None => format!("+{elapsed}ms absent"),
            Some(row) => format!(
                "+{elapsed}ms present safeToRemove={} unknownReason={:?} usedBy=[{}]",
                row.safe_to_remove,
                row.unknown_reason.as_deref().unwrap_or("-"),
                row.used_by
                    .iter()
                    .map(|consumer| format!("{}:{}", consumer.kind, consumer.id))
                    .collect::<Vec<_>>()
                    .join(" ")
            ),
        };
        self.lines.push_back(line);
        if self.lines.len() > NETWORK_TICK_HISTORY {
            self.lines.pop_front();
        }
    }

    fn text(&self) -> String {
        self.lines.iter().cloned().collect::<Vec<_>>().join("\n")
    }
}

/// The case [`service_update_refused`] runs on: the legacy service on its overlay network, its
/// image in the test registry, as the daemon had it before any action, and a controller with an
/// agent on every node that lists it.
struct Legacy {
    api: Api,
    registry: Registry,
    image: String,
    net_name: String,
    network_id: String,
    service_id: String,
    before: LegacyFacts,
}

async fn legacy_fixture(test: &TestHandle) -> Result<Legacy, Fatal> {
    // DinD cannot reach this registry, so the task never runs: the spec is all this case needs.
    let registry = Registry::start().await.or_fatal(test)?;
    let image = registry.reference("test/legacy-net", "v1");
    registry
        .push("test/legacy-net", "v1", "legacy=1\n")
        .or_fatal(test)?;

    let net_name = ENV_IDS.resource_name(&cluster().spec.env_id, "legacy-net");
    let network_id = op(
        test.ctx(),
        swarm().create_network(NetworkCreateRequest {
            name: net_name.clone(),
            driver: Some("overlay".to_owned()),
            attachable: Some(true),
            labels: Some(run_labels()),
            ..NetworkCreateRequest::default()
        }),
    )
    .await
    .map_err(|error| test.fatal(format!("create overlay network: {error}")))?
    .id;
    let cleanup_id = network_id.clone();
    test.cleanup(move || async move {
        let _ = op(&teardown_ctx(), swarm().remove_network(&cleanup_id)).await;
    });

    let service_id = create_legacy_service(test, &image, &network_id).await?;
    let before = inspect_legacy_service(test, &service_id).await?;
    if !before.spec["Networks"].to_string().contains(&network_id) {
        return Err(test.fatal(format!(
            "the daemon must report the network at the top level, or this case tests nothing: {}",
            before.spec
        )));
    }

    let api = start_controller(
        test,
        &ControllerOpts {
            debug_endpoints: true,
            ..ControllerOpts::default()
        },
    )
    .await?;
    // A swarm network's consumer verdict needs each Swarm member's inventory.
    start_agents_per_node(test, &api).await?;
    wait_services_listed(test, &api, &[&service_id]).await?;
    Ok(Legacy {
        api,
        registry,
        image,
        net_name,
        network_id,
        service_id,
        before,
    })
}

/// A refresh that is due (a new digest under the same tag) is dispatched and refused.
async fn refresh_refused(sub: &TestHandle, legacy: &Legacy) -> TestResult {
    let Legacy {
        api, service_id, ..
    } = legacy;
    // A new digest under the same tag, so the refusal is reached through a refresh that was due
    // rather than one the controller turned away as current.
    legacy
        .registry
        .push("test/legacy-net", "v1", "legacy=2\n")
        .or_fatal(sub)?;
    let check_path = format!("/api/services/{service_id}/check");
    eventually(
        sub,
        INVENTORY_WAIT,
        "the bumped digest makes the service refreshable",
        async || {
            let (status, body) = api.call(sub.ctx(), Method::POST, &check_path, None).await?;
            let check: Check = serde_json::from_str(&body)
                .map_err(|error| format!("{status}: {error}: {body}"))?;
            if status == 200 && check.update_state.as_deref() == Some("update-available") {
                Ok(())
            } else {
                Err(format!("{status}: {body}"))
            }
        },
    )
    .await?;
    expect_update_refused(
        sub,
        api,
        &format!("/api/services/{service_id}/refresh-digest"),
    )
    .await?;
    expect_refusal_audited(sub, api, service_id, "service.image_digest_refresh").await
}

/// The network names the legacy service among its consumers, and its removal is refused.
async fn network_counts_consumer(sub: &TestHandle, legacy: &Legacy) -> TestResult {
    let Legacy {
        api,
        net_name,
        network_id,
        service_id,
        ..
    } = legacy;
    // The verdict needs confirmed cluster authority, a second cluster-wide snapshot from the
    // manager's agent; a service event makes it send one now rather than at its next resync.
    deploy_service(
        sub,
        "legacy-net-nudge",
        &legacy.image,
        &DeployOpts {
            bare: true,
            ..DeployOpts::default()
        },
    )
    .await?;
    let mut ticks = TickLog::new();
    let found = eventually(
        sub,
        AUTHORITY_WAIT,
        "the network names the legacy service as its consumer",
        async || {
            let list: List<ListedNetwork> =
                api.get_json(sub.ctx(), "/api/networks?limit=500").await?;
            let row = list.items.iter().find(|item| &item.name == net_name);
            ticks.record(row);
            match row {
                Some(row)
                    if row.safe_to_remove == "in-use"
                        && row.used_by.iter().any(|consumer| {
                            consumer.kind == "service" && &consumer.id == service_id
                        }) =>
                {
                    Ok(())
                }
                _ => Err("not yet".to_owned()),
            }
        },
    )
    .await;
    if found.is_err() {
        sub.log(format!(
            "the last {NETWORK_TICK_HISTORY} network reads:\n{}",
            ticks.text()
        ));
        return found;
    }
    // Logged on a pass too: how long the verdict took is the evidence a slow pass carries.
    sub.log(format!(
        "network reads until the verdict (last {NETWORK_TICK_HISTORY}):\n{}",
        ticks.text()
    ));
    let (status, body) = api
        .call(
            sub.ctx(),
            Method::DELETE,
            &format!("/api/networks/{network_id}"),
            None,
        )
        .await
        .or_fatal(sub)?;
    if status != 409 || !body.contains("\"in_use\"") {
        sub.error(format!(
            "removal preflight must block with in_use: {status}: {body}"
        ));
    }
    Ok(())
}

/// Go: `TestLegacyNetworks_ServiceUpdateRefused`. A restart and a digest refresh are both
/// dispatched and both refused by the agent with `service_update_unsupported`, the service is
/// left exactly as it was, and the network still counts it as a consumer.
pub async fn service_update_refused(test: TestHandle) -> TestResult {
    let version = op(test.ctx(), swarm().version())
        .await
        .or_fatal(&test)?
        .api_version
        .unwrap_or_default();
    if api_version(&version) >= SWAP_API_VERSION {
        return Err(test.skip(format!(
            "the engine's API is v{}.{} or newer",
            SWAP_API_VERSION.0, SWAP_API_VERSION.1
        )));
    }
    let legacy = legacy_fixture(&test).await?;
    let (api, service_id) = (&legacy.api, &legacy.service_id);

    test.run("restart_is_refused_by_the_agent", async |sub| {
        expect_update_refused(&sub, api, &format!("/api/services/{service_id}/restart")).await?;
        expect_refusal_audited(&sub, api, service_id, "service.restart").await
    })
    .await;
    test.run(
        "refresh_is_dispatched_and_refused_by_the_agent",
        async |sub| refresh_refused(&sub, &legacy).await,
    )
    .await;
    test.run("service_is_unchanged", async |sub| {
        let after = inspect_legacy_service(&sub, service_id).await?;
        if after.spec != legacy.before.spec {
            sub.error(format!(
                "the spec must be exactly as the daemon had it:\nbefore {}\nafter  {}",
                legacy.before.spec, after.spec
            ));
        }
        if let Some(previous) = &after.previous_spec {
            sub.error(format!(
                "no update may have reached the daemon: PreviousSpec {previous}"
            ));
        }
        Ok(())
    })
    .await;
    test.run(
        "network_still_counts_the_service_as_a_consumer",
        async |sub| network_counts_consumer(&sub, &legacy).await,
    )
    .await;
    Ok(())
}
