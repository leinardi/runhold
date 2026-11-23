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

//! `api/configs`'s removal: the cases every removable kind shares.

use sqlx::SqlitePool;

use super::super::Handler;
use crate::api::common::inspect::Reader;
use crate::api::common::{Mutation, Response};
use crate::api::testing::actions::{AGENT, RemovalKind, removal_conformance};
use crate::audit::Auditor;
use crate::db::stamp;
use crate::hub::testing::test_clock;
use crate::inventory::consumers::Projector;

/// Configs as the shared removal cases drive them.
struct Configs;

impl RemovalKind for Configs {
    type Handler = Handler;
    const ID_PREFIX: &'static str = "cfg";
    const ACTION: &'static str = "config.remove";
    const MANAGER_ONLY: bool = true;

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
            "INSERT INTO configs (config_id, agent_id, name, labels, collected_at) \
             VALUES (?1, ?2, ?1, ?3, ?4)",
        )
        .bind(id)
        .bind(AGENT)
        .bind(labels)
        .bind(stamp::rfc3339(test_clock().now()))
        .execute(db)
        .await
        .expect("seed the config");
    }

    async fn remove(handler: &Handler, mutation: Mutation<'_>, id: &str) -> Response {
        handler.remove(mutation, id).await
    }
}

/// The removal cases every removable kind shares; a config lives in the Raft store, so
/// its removal also needs a confirmed manager.
/// Go: `TestConfigs_Conformance`
#[tokio::test]
async fn configs_conformance_removals() {
    removal_conformance::<Configs>().await;
}
