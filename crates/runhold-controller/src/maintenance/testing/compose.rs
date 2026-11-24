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

//! The seeded Compose workload the Compose refresh tests share (`compose_test.go`'s
//! `seedComposeWorkload` and its neighbours): one running instance on one agent, with the image
//! check that says its tag now resolves to something newer.

use crate::compose_plan::cap::{Capability, Project};
use crate::db::repo::containers::Container;
use crate::db::stamp;
use crate::hub::testing::test_clock;
use crate::inventory::workload_id;

use super::{Seeded, seed_agent, seed_container, seed_node};

/// The agent the workload runs on.
pub(crate) const AGENT: &str = "agent-compose";
/// The node its containers run on.
pub(crate) const NODE: &str = "node-compose";
/// The project.
pub(crate) const PROJECT: &str = "media";
/// The service.
pub(crate) const SERVICE: &str = "web";
/// The image it declares.
pub(crate) const IMAGE: &str = "nginx:1";
/// The one instance.
pub(crate) const INSTANCE: &str = "cont-compose-1";

/// The workload's ID (`composeWorkloadID`).
pub(crate) fn workload() -> String {
    workload_id::compose(AGENT, PROJECT, SERVICE)
}

/// The instance spec of `seedComposeWorkload`, `labels` on it.
fn instance(labels: &'static str) -> Seeded<'static> {
    Seeded {
        project: PROJECT,
        service: SERVICE,
        image: IMAGE,
        digest: "nginx@sha256:old",
        labels,
        node: NODE,
        agent: AGENT,
        ..Seeded::default()
    }
}

/// Seeds the agent (online, with the Compose capability protocol), its node, the running
/// instance and the image check resolving `sha256:new` anonymously (`seedComposeWorkload`).
pub(crate) async fn seed_workload(db: &sqlx::SqlitePool) {
    seed_agent(db, AGENT, "online").await;
    sqlx::query("UPDATE agents SET protocol_version = ? WHERE agent_id = ?")
        .bind(runhold_protocol::wire::PROTOCOL_VERSION_COMPOSE_CAPABILITY)
        .bind(AGENT)
        .execute(db)
        .await
        .expect("set the protocol version");
    seed_node(db, NODE, None, None).await;
    seed_container(db, INSTANCE, instance(r#"{"tier":"web"}"#)).await;
    let now = test_clock().now().as_second();
    sqlx::query(
        "INSERT INTO image_checks (image_ref, platform, remote_digest, last_check_at, \
         last_success_at, anonymous) VALUES (?, 'linux/amd64', 'sha256:new', ?, ?, 1)",
    )
    .bind(IMAGE)
    .bind(now)
    .bind(now)
    .execute(db)
    .await
    .expect("seed the image check");
}

/// Removes the check that made the workload a candidate (`deleteComposeImageCheck`).
pub(crate) async fn delete_image_check(db: &sqlx::SqlitePool) {
    sqlx::query("DELETE FROM image_checks WHERE image_ref = ?")
        .bind(IMAGE)
        .execute(db)
        .await
        .expect("delete the image check");
}

/// Replaces the instance's labels (`setComposeLabels`).
pub(crate) async fn set_labels(db: &sqlx::SqlitePool, raw: &str) {
    sqlx::query("UPDATE containers SET labels = ? WHERE container_id = ?")
        .bind(raw)
        .bind(INSTANCE)
        .execute(db)
        .await
        .expect("set the labels");
}

/// Adds another instance of the service (`seedComposeInstance`).
pub(crate) async fn seed_instance(
    db: &sqlx::SqlitePool,
    container_id: &str,
    status: &'static str,
    image: &'static str,
) {
    seed_container(
        db,
        container_id,
        Seeded {
            image,
            status,
            ..instance("")
        },
    )
    .await;
}

/// The capability report of `composeCapabilityFixture`: the project, eligible or with the
/// pinned plugin's reason.
pub(crate) fn capability(eligible: bool) -> Capability {
    Capability {
        capability_complete: true,
        credentials_complete: true,
        projects: vec![Project {
            project_name: PROJECT.to_owned(),
            refresh_eligible: eligible,
            reason: if eligible {
                String::new()
            } else {
                "the pinned Compose plugin is not usable".to_owned()
            },
            ..Project::default()
        }],
        ..Capability::default()
    }
}

/// Stores `capability` as the hub does, stamped with `session` (`seedComposeCapability`).
pub(crate) async fn seed_capability(db: &sqlx::SqlitePool, capability: &Capability, session: &str) {
    sqlx::query(
        "UPDATE agents SET compose_capability = ?, compose_capability_session = ?, \
         compose_capability_at = ? WHERE agent_id = ?",
    )
    .bind(serde_json::to_string(capability).expect("encode the capability"))
    .bind(session)
    .bind(stamp::rfc3339(test_clock().now()))
    .bind(AGENT)
    .execute(db)
    .await
    .expect("store the capability");
}

/// Quarantines the workload as an unresolved refresh's settlement leaves it
/// (`quarantineComposeTarget`).
pub(crate) async fn quarantine(db: &sqlx::SqlitePool) {
    sqlx::query(
        "INSERT INTO action_quarantines (target_type, target_id, operation_id, reason, \
         created_at) VALUES ('compose_service', ?, 'op-compose-quarantine', \
         'outcome indeterminate', ?)",
    )
    .bind(workload())
    .bind(stamp::rfc3339(test_clock().now()))
    .execute(db)
    .await
    .expect("quarantine the workload");
}

/// The instance as the inventory holds it (`composeInstance`).
pub(crate) async fn instance_row(db: &sqlx::SqlitePool) -> Container {
    crate::db::repo::containers::get_container_by_id(db, INSTANCE)
        .await
        .expect("read the instance")
        .expect("the instance")
}

/// The agent's next inventory: the replacement running `digest` (`replaceInventory`).
pub(crate) async fn replace_inventory(db: &sqlx::SqlitePool, digest: &str) {
    sqlx::query("UPDATE containers SET image_digest = ? WHERE container_id = ?")
        .bind(format!("nginx@{digest}"))
        .bind(INSTANCE)
        .execute(db)
        .await
        .expect("replace the inventory");
}
