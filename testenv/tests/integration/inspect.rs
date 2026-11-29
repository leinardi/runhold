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

//! The inspect documents an agent hands back through the API, and the audit log they leave
//! untouched (`test/integration/{inspect_audit,engine_inspect}_test.go`).
//!
//! Go's `TestEngineInspect_DescribesTheEngineOnAnyNode` called the agent's own Docker client
//! (`dockerclient.EngineInspect`) on each node. A black-box test reaches the same document through
//! `GET /api/nodes/{id}/inspect`, which the node's own agent answers (fixed fallback 1).

use serde::Deserialize;
use serde_json::Value;
use testenv::api::{Api, ClusterNode, List};

use crate::actions::{
    controller_with_manager_agent, manager_agent_id, wait_manager_bound, wait_status,
};
use crate::docker::{ALPINE_IMAGE, pull_image};
use crate::processes::{
    ControllerOpts, INVENTORY_WAIT, eventually, start_agents_per_node, start_controller,
};
use crate::resource_removal::{Kind, create_resource};
use crate::swarm::{DeployOpts, deploy_service, op};
use crate::testing::{Fatal, OrFatal as _, TestHandle, TestResult, cluster, swarm};

/// What the Engine API's `docker info` always carries, and what the node document must keep.
const ENGINE_KEYS: [&str; 5] = ["ID", "ServerVersion", "NCPU", "MemTotal", "Swarm"];
/// What the node document must never carry.
const EXCLUDED_KEYS: [&str; 5] = [
    "HttpProxy",
    "HttpsProxy",
    "NoProxy",
    "SystemStatus",
    "SecurityOptions",
];
/// The redaction marker (`internal/redact.Marker`).
const REDACTED: &str = "[redacted]";

#[derive(Debug, Deserialize)]
struct AuditMeta {
    total: i64,
}

#[derive(Debug, Deserialize)]
struct AuditList {
    meta: AuditMeta,
}

#[derive(Debug, Deserialize)]
#[serde(rename_all = "camelCase")]
struct ListedContainer {
    container_id: String,
    status: String,
    service_id: Option<String>,
}

/// Go's `auditEventCount`: how many audit events the controller holds. Go read a top-level
/// `total` the list does not have (it is `meta.total`), so its count was always 0; this reads
/// the real one.
pub async fn audit_total(test: &TestHandle, api: &Api) -> Result<i64, Fatal> {
    let list: AuditList = api
        .get_json(test.ctx(), "/api/audit")
        .await
        .or_fatal(test)?;
    Ok(list.meta.total)
}

/// The container `GET /api/containers` lists running for `service_id`, within
/// [`crate::docker::CONTAINER_REGISTER_WAIT`].
pub async fn wait_running_container(
    test: &TestHandle,
    api: &Api,
    service_id: &str,
) -> Result<String, Fatal> {
    let mut found = String::new();
    eventually(
        test,
        crate::docker::CONTAINER_REGISTER_WAIT,
        &format!("a running container of {service_id} in /api/containers"),
        async || {
            let list: List<ListedContainer> = api
                .get_json(test.ctx(), "/api/containers?limit=500")
                .await?;
            match list.items.into_iter().find(|item| {
                item.service_id.as_deref() == Some(service_id) && item.status == "running"
            }) {
                Some(item) => {
                    found = item.container_id;
                    Ok(())
                }
                None => Err("none yet".to_owned()),
            }
        },
    )
    .await?;
    Ok(found)
}

/// `GET path`, which must answer 200 with a JSON object.
async fn inspect_document(test: &TestHandle, api: &Api, path: &str) -> Result<Value, Fatal> {
    let doc: Value = api.get_json(test.ctx(), path).await.or_fatal(test)?;
    if doc.as_object().is_none_or(serde_json::Map::is_empty) {
        return Err(test.fatal(format!("GET {path}: {doc}, want the daemon's document")));
    }
    Ok(doc)
}

/// Fails `test` unless `doc[pointer]` is the string `want`.
fn expect_str(test: &TestHandle, what: &str, doc: &Value, pointer: &str, want: &str) {
    let got = doc.pointer(pointer);
    if got.and_then(Value::as_str) != Some(want) {
        test.error(format!("{what}: {pointer} is {got:?}, want {want:?}"));
    }
}

/// Fails `test` unless every `Config.Env` entry of a container document keeps its name and has
/// its value redacted.
fn expect_env_redacted(test: &TestHandle, doc: &Value) {
    let env: Vec<&str> = doc
        .pointer("/Config/Env")
        .and_then(Value::as_array)
        .map(|entries| entries.iter().filter_map(Value::as_str).collect())
        .unwrap_or_default();
    // alpine's image sets PATH, so the list is never empty.
    if env.is_empty()
        || env
            .iter()
            .any(|entry| !entry.ends_with(&format!("={REDACTED}")))
    {
        test.error(format!(
            "Config.Env {env:?}: every value must be {REDACTED}"
        ));
    }
}

/// The objects [`records_no_audit`] inspects, each listed by the controller first.
struct Objects {
    api: Api,
    container_id: String,
    service_id: String,
    service_name: String,
    node_id: String,
    engine_id: String,
    network_id: String,
    network_name: String,
    volume_name: String,
    manager_agent: String,
    config_id: String,
    config_name: String,
    secret_id: String,
    secret_name: String,
}

/// A controller with the manager's agent, and one object of every kind it inspects: a config, a
/// secret, a network and a volume created before the agent starts (so its first inventory carries
/// them), and a service with its running container.
async fn inspected_objects(test: &TestHandle) -> Result<Objects, Fatal> {
    // Created before the agent starts, so its first inventory carries them.
    let (config_id, config_name) = create_resource(test, Kind::Config, "inspect-config").await?;
    let (secret_id, secret_name) = create_resource(test, Kind::Secret, "inspect-secret").await?;
    let (network_id, network_name) = create_resource(test, Kind::Network, "inspect-net").await?;
    let (volume_name, _) = create_resource(test, Kind::Volume, "inspect-vol").await?;

    let api = controller_with_manager_agent(test).await?;
    pull_image(test, swarm(), ALPINE_IMAGE).await?;
    let service_id = deploy_service(
        test,
        "inspect-unaudited",
        ALPINE_IMAGE,
        &DeployOpts {
            cmd: vec!["sleep".to_owned(), "3600".to_owned()],
            ..DeployOpts::default()
        },
    )
    .await?;
    let container_id = wait_running_container(test, &api, &service_id).await?;
    let node_id = wait_manager_bound(test, &api).await?;
    let manager_agent = manager_agent_id(test, &api).await?;
    for path in [
        format!("/api/configs/{config_id}"),
        format!("/api/secrets/{secret_id}"),
        format!("/api/networks/{network_id}"),
        Kind::Volume.path(&volume_name, &manager_agent, ""),
    ] {
        wait_status(test, &api, &path, 200, INVENTORY_WAIT).await?;
    }
    let service_name = op(test.ctx(), swarm().inspect_service(&service_id, None))
        .await
        .or_fatal(test)?
        .spec
        .and_then(|spec| spec.name)
        .unwrap_or_default();
    let engine_id = op(test.ctx(), swarm().info())
        .await
        .or_fatal(test)?
        .id
        .unwrap_or_default();
    Ok(Objects {
        api,
        container_id,
        service_id,
        service_name,
        node_id,
        engine_id,
        network_id,
        network_name,
        volume_name,
        manager_agent,
        config_id,
        config_name,
        secret_id,
        secret_name,
    })
}

/// Go: `TestInspect_RecordsNoAudit`, extended to every inspect of the action-coverage table: each
/// document is the daemon's own for the object asked for, with what must not leave the
/// controller redacted, and none of them writes an audit event.
pub async fn records_no_audit(test: TestHandle) -> TestResult {
    let Objects {
        api,
        container_id,
        service_id,
        service_name,
        node_id,
        engine_id,
        network_id,
        network_name,
        volume_name,
        manager_agent,
        config_id,
        config_name,
        secret_id,
        secret_name,
    } = Box::pin(inspected_objects(&test)).await?;

    let audit_before = audit_total(&test, &api).await?;

    test.run("container", async |sub| {
        let doc = inspect_document(
            &sub,
            &api,
            &format!("/api/containers/{container_id}/inspect"),
        )
        .await?;
        expect_str(&sub, "container", &doc, "/Id", &container_id);
        expect_env_redacted(&sub, &doc);
        Ok(())
    })
    .await;

    test.run("service", async |sub| {
        let doc =
            inspect_document(&sub, &api, &format!("/api/services/{service_id}/inspect")).await?;
        expect_str(&sub, "service", &doc, "/ID", &service_id);
        expect_str(&sub, "service", &doc, "/Spec/Name", &service_name);
        Ok(())
    })
    .await;

    test.run("node", async |sub| {
        let doc = inspect_document(&sub, &api, &format!("/api/nodes/{node_id}/inspect")).await?;
        expect_str(&sub, "node", &doc, "/ID", &engine_id);
        expect_str(&sub, "node", &doc, "/Swarm/NodeID", &node_id);
        if !doc.get("Runhold").is_some_and(Value::is_object) {
            sub.error(format!("node: no Runhold block in {doc}"));
        }
        Ok(())
    })
    .await;

    test.run("network", async |sub| {
        let doc =
            inspect_document(&sub, &api, &format!("/api/networks/{network_id}/inspect")).await?;
        expect_str(&sub, "network", &doc, "/Id", &network_id);
        expect_str(&sub, "network", &doc, "/Name", &network_name);
        Ok(())
    })
    .await;

    test.run("volume", async |sub| {
        let doc = inspect_document(
            &sub,
            &api,
            &Kind::Volume.path(&volume_name, &manager_agent, "/inspect"),
        )
        .await?;
        expect_str(&sub, "volume", &doc, "/Name", &volume_name);
        Ok(())
    })
    .await;

    // Go's assertConfigInspectRedacted.
    test.run("config", async |sub| {
        let doc =
            inspect_document(&sub, &api, &format!("/api/configs/{config_id}/inspect")).await?;
        expect_str(&sub, "config", &doc, "/Spec/Name", &config_name);
        expect_str(&sub, "config", &doc, "/Spec/Data", REDACTED);
        Ok(())
    })
    .await;

    test.run("secret", async |sub| {
        let doc =
            inspect_document(&sub, &api, &format!("/api/secrets/{secret_id}/inspect")).await?;
        expect_str(&sub, "secret", &doc, "/Spec/Name", &secret_name);
        if let Some(data) = doc.pointer("/Spec/Data") {
            sub.error(format!("secret: Spec.Data served: {data}"));
        }
        Ok(())
    })
    .await;

    let audit_after = audit_total(&test, &api).await?;
    if audit_after != audit_before {
        test.error(format!(
            "audit events {audit_before} before the inspects, {audit_after} after: an inspect is \
             a read and must not write audit events"
        ));
    }
    Ok(())
}

/// Go: `TestEngineInspect_DescribesTheEngineOnAnyNode`, through the API (fixed fallback 1): every
/// node's own agent describes its engine, workers included.
pub async fn describes_the_engine_on_any_node(test: TestHandle) -> TestResult {
    let api = start_controller(&test, &ControllerOpts::default()).await?;
    start_agents_per_node(&test, &api).await?;
    let listed: Vec<ClusterNode> = api.nodes(test.ctx()).await.or_fatal(&test)?;

    for node in &cluster().nodes {
        test.run(&node.name, async |sub| {
            if !listed
                .iter()
                .any(|item| item.node_id == node.swarm_node_id && item.agent_id.is_some())
            {
                return Err(sub.fatal(format!("node {} has no bound agent", node.swarm_node_id)));
            }
            let doc = inspect_document(
                &sub,
                &api,
                &format!("/api/nodes/{}/inspect", node.swarm_node_id),
            )
            .await?;
            for key in ENGINE_KEYS {
                if doc.get(key).is_none() {
                    sub.error(format!("{key} missing from the engine document"));
                }
            }
            for key in EXCLUDED_KEYS {
                if doc.get(key).is_some() {
                    sub.error(format!("excluded field {key} served"));
                }
            }
            expect_str(
                &sub,
                "a cluster node",
                &doc,
                "/Swarm/LocalNodeState",
                "active",
            );
            Ok(())
        })
        .await;
    }
    Ok(())
}
