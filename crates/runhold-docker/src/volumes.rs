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

//! Volumes (`internal/dockerclient/volumes.go`).

use std::collections::BTreeMap;

use serde::Deserialize;

use crate::client::{Client, rfc3339};
use crate::context::CallContext;
use crate::error::Error;

/// One named volume's facts (`VolumeInfo`).
#[derive(Clone, Debug, Default, PartialEq, Eq)]
pub struct VolumeInfo {
    /// The volume's name, its only identity.
    pub volume_name: String,
    /// Its driver.
    pub driver: String,
    /// `local` or `global`.
    pub scope: String,
    /// Where the driver keeps it.
    pub mountpoint: String,
    /// The labels; `None` when the engine sent none.
    pub labels: Option<BTreeMap<String, String>>,
    /// The driver options; `None` when the engine sent none.
    pub options: Option<BTreeMap<String, String>>,
    /// When this was read, RFC 3339 UTC.
    pub collected_at: String,
    /// When the daemon created it, as it reports it: what tells a volume from a new one wearing
    /// its name.
    pub created_at: String,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct ListResponse {
    volumes: Option<Vec<Option<Volume>>>,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct Volume {
    name: String,
    driver: String,
    scope: String,
    mountpoint: String,
    labels: Option<BTreeMap<String, String>>,
    options: Option<BTreeMap<String, String>>,
    created_at: String,
}

impl Client {
    /// Every named volume (`ListVolumes`).
    ///
    /// # Errors
    ///
    /// When the list fails (`volume list: …`).
    pub async fn list_volumes(&self, cx: &CallContext) -> Result<Vec<VolumeInfo>, Error> {
        let response: ListResponse = self.get(cx, "volume list", "/volumes", "").await?;
        let now = rfc3339(self.now());
        // moby's list holds pointers, so a null entry reads as a zero volume.
        Ok(response
            .volumes
            .unwrap_or_default()
            .into_iter()
            .map(|volume| {
                let volume = volume.unwrap_or_default();
                VolumeInfo {
                    volume_name: volume.name,
                    driver: volume.driver,
                    scope: volume.scope,
                    mountpoint: volume.mountpoint,
                    labels: volume.labels,
                    options: volume.options,
                    collected_at: now.clone(),
                    created_at: volume.created_at,
                }
            })
            .collect())
    }
}
