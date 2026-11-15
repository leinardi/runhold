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

//! Swarm secrets, metadata only (`internal/dockerclient/secrets.go`): the payload,
//! `Spec.Data`, is never decoded, so it cannot be stored, logged or sent.

use std::collections::BTreeMap;

use runhold_protocol::go_json::GoTime;
use serde::Deserialize;

use crate::client::{Client, ObjectVersion, rfc3339, swarm_time};
use crate::context::CallContext;
use crate::error::Error;

/// One Swarm secret's metadata, never its value (`SecretInfo`). Manager-only.
#[derive(Clone, Debug, Default, PartialEq, Eq)]
pub struct SecretInfo {
    /// The secret's ID.
    pub secret_id: String,
    /// Its name.
    pub name: String,
    /// The labels; `None` when the engine sent none.
    pub labels: Option<BTreeMap<String, String>>,
    /// When it was created, RFC 3339 UTC.
    pub created_at: String,
    /// When it was last updated, RFC 3339 UTC.
    pub updated_at: String,
    /// When this was read, RFC 3339 UTC.
    pub collected_at: String,
    /// Swarm's raft object version.
    pub version: i64,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct Secret {
    #[serde(rename = "ID")]
    id: String,
    version: ObjectVersion,
    created_at: GoTime,
    updated_at: GoTime,
    spec: Spec,
}

/// The spec without `Data`, which is never read.
#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct Spec {
    name: String,
    labels: Option<BTreeMap<String, String>>,
}

impl Client {
    /// Every Swarm secret's metadata (`ListSecrets`). Manager-only.
    ///
    /// # Errors
    ///
    /// When the list fails (`secret list: …`), on a worker among others.
    pub async fn list_secrets(&self, cx: &CallContext) -> Result<Vec<SecretInfo>, Error> {
        let listed = self
            .get::<Option<Vec<Secret>>>(cx, "secret list", "/secrets", "")
            .await?
            .unwrap_or_default();
        let now = rfc3339(self.now());
        Ok(listed
            .into_iter()
            .map(|object| SecretInfo {
                secret_id: object.id,
                name: object.spec.name,
                labels: object.spec.labels,
                created_at: swarm_time(&object.created_at),
                updated_at: swarm_time(&object.updated_at),
                collected_at: now.clone(),
                version: object.version.as_i64(),
            })
            .collect())
    }
}

#[cfg(test)]
mod tests {
    use docker_client::test_util::Reply;

    use crate::test_support::Engine;

    /// Go: `TestSecretInfo_NoDataField`: the payload the engine sends is never read, so nothing
    /// built from the list can carry it.
    #[tokio::test]
    async fn secret_info_no_data_field() {
        let body = r#"[{"ID": "secret-1", "Version": {"Index": 4},
            "CreatedAt": "2026-01-01T00:00:00Z", "UpdatedAt": "2026-01-02T00:00:00Z",
            "Spec": {"Name": "app.conf", "Labels": {"env": "prod"}, "Data": "cGFzcz1odW50ZXIy"}}]"#;
        let engine = Engine::start(&[("/secrets", Reply::ok(body))]);
        let infos = engine.client().list_secrets(&engine.cx()).await.unwrap();
        assert_eq!(infos.len(), 1);
        let printed = format!("{infos:?}");
        assert!(!printed.contains("cGFzcz1odW50ZXIy"), "{printed}");
        assert_eq!(infos[0].secret_id, "secret-1");
        assert_eq!(infos[0].name, "app.conf");
        assert_eq!(infos[0].version, 4);
    }
}
