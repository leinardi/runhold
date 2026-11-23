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
 *
 */

//! `api/volumes`'s removal (`remove_test.go`) and the cases every removable kind shares.

use sqlx::SqlitePool;

use super::super::Handler;
use crate::api::common::inspect::Reader;
use crate::api::common::{Mutation, Response};
use crate::api::testing::actions::{
    AGENT, RemovalKind, admin, enroll_manager, honoring, removal_conformance, unreachable_reader,
};
use crate::api::testing::resources::sessionless_projector;
use crate::api::testing::{FakePresence, audit_rows, read};
use crate::audit::Auditor;
use crate::db::stamp;
use crate::db::testing::memory;
use crate::hub::testing::test_clock;
use crate::inventory::consumers::Projector;

/// Volumes as the shared removal cases drive them.
struct Volumes;

impl RemovalKind for Volumes {
    type Handler = Handler;
    const ID_PREFIX: &'static str = "vol";
    const ACTION: &'static str = "volume.remove";
    const MANAGER_ONLY: bool = false;

    fn handler(
        db: &SqlitePool,
        projector: Projector,
        reader: Reader,
        auditor: Option<Auditor>,
    ) -> Handler {
        let handler = Handler::new(db.clone(), projector, reader);
        match auditor {
            Some(auditor) => handler.with_auditor(auditor),
            None => handler,
        }
    }

    async fn seed(db: &SqlitePool, id: &str, labels: Option<&str>) {
        sqlx::query(
            "INSERT INTO volumes (volume_name, agent_id, driver, scope, labels, collected_at) \
             VALUES (?1, ?2, 'local', 'local', ?3, ?4)",
        )
        .bind(id)
        .bind(AGENT)
        .bind(labels)
        .bind(stamp::rfc3339(test_clock().now()))
        .execute(db)
        .await
        .expect("seed the volume");
    }

    async fn remove(handler: &Handler, mutation: Mutation<'_>, id: &str) -> Response {
        handler
            .remove(mutation, id, Some(&format!("agentId={AGENT}")))
            .await
    }

    fn audit_target(id: &str) -> String {
        format!("{AGENT}:{id}")
    }
}

/// The removal cases every removable kind shares, the override naming the node-qualified target.
/// Go: `TestVolumes_Conformance`
#[tokio::test]
async fn volumes_conformance_removals() {
    removal_conformance::<Volumes>().await;
}

/// A volume name is not an identity: a removal that does not say which node it means is refused
/// rather than resolved to whichever row matches first.
/// Go: `TestVolumesRemove_RequiresAgentID`
#[tokio::test]
async fn volumes_remove_requires_agent_id() {
    let db = memory().await;
    enroll_manager(&db, AGENT).await;
    Volumes::seed(&db, "vol-1", None).await;
    let handler = Handler::new(
        db.clone(),
        sessionless_projector(&db),
        unreachable_reader(&db, FakePresence::authority(AGENT)),
    );
    for query in [None, Some("agentId="), Some("agent_id=agent-1")] {
        let answer = read(handler.remove(honoring(&admin()), "vol-1", query).await).await;
        assert_eq!(
            (answer.status, answer.code()),
            (400, "agent_id_required".to_owned()),
            "{query:?}"
        );
    }
    assert_eq!(audit_rows(&db).await, 0);
}

/// The right name on the wrong node is a miss, not a fallback to the volume that exists
/// elsewhere.
/// Go: `TestVolumesRemove_WrongAgentIsNotFound`
#[tokio::test]
async fn volumes_remove_wrong_agent_is_not_found() {
    let db = memory().await;
    enroll_manager(&db, AGENT).await;
    Volumes::seed(&db, "vol-1", None).await;
    let handler = Handler::new(
        db.clone(),
        sessionless_projector(&db),
        unreachable_reader(&db, FakePresence::authority(AGENT)),
    );
    let answer = read(
        handler
            .remove(honoring(&admin()), "vol-1", Some("agentId=agent-2"))
            .await,
    )
    .await;
    assert_eq!(answer.status, 404);
}
