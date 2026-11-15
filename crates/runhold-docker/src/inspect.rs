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

//! Inspect documents as the daemon writes them (`internal/dockerclient/inspect.go` and the
//! container and service inspects of `actions.go`), and one container's health.
//!
//! Each is the `docker <kind> inspect` answer passed through as it came, so the console shows what
//! Docker says; the one exception is a config's payload, redacted here before it leaves the node.
//! Nothing here writes.

use serde::Deserialize;
use serde::de::DeserializeOwned;

use crate::client::{Client, first_value, path_id};
use crate::context::CallContext;
use crate::error::Error;

/// One container's healthcheck state (`ContainerHealth`): whether one is configured is not the
/// same answer as its status, since a container without one can never be unhealthy.
#[derive(Clone, Debug, Default, PartialEq, Eq)]
pub struct ContainerHealth {
    /// Whether the container has a healthcheck.
    pub configured: bool,
    /// `starting`, `healthy` or `unhealthy`; empty when none is configured.
    pub status: String,
    /// Whether the container runs.
    pub running: bool,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct HealthInspect {
    state: Option<HealthState>,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct HealthState {
    running: bool,
    health: Option<Health>,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct Health {
    status: String,
}

impl Client {
    /// `GET /<collection>/{id}<suffix>` as the daemon answered it, checked to be JSON as moby's
    /// client decodes it, with the error prefixed `inspect <kind> "<id>"`.
    async fn inspect_raw(
        &self,
        cx: &CallContext,
        kind: &str,
        collection: &str,
        suffix: &str,
        id: &str,
    ) -> Result<Vec<u8>, Error> {
        let (context, body) = self.inspect_body(cx, kind, collection, suffix, id).await?;
        first_value::<serde_json::Value>(&body).map_err(|error| Error::decode(&context, &error))?;
        Ok(body)
    }

    /// The same document decoded as moby's typed inspect decodes it.
    pub(crate) async fn inspect<T: DeserializeOwned>(
        &self,
        cx: &CallContext,
        kind: &str,
        collection: &str,
        suffix: &str,
        id: &str,
    ) -> Result<T, Error> {
        let (context, body) = self.inspect_body(cx, kind, collection, suffix, id).await?;
        first_value(&body).map_err(|error| Error::decode(&context, &error))
    }

    async fn inspect_body(
        &self,
        cx: &CallContext,
        kind: &str,
        collection: &str,
        suffix: &str,
        id: &str,
    ) -> Result<(String, Vec<u8>), Error> {
        let context = format!("inspect {kind} {}", runhold_protocol::go_text::quote(id));
        let path = format!("/{collection}/{}{suffix}", path_id(&context, kind, id)?);
        let body = self.get_raw(cx, &context, &path, "").await?;
        Ok((context, body))
    }

    /// The container's inspect document (`InspectContainerJSON`).
    ///
    /// # Errors
    ///
    /// When the inspect fails.
    pub async fn inspect_container_json(
        &self,
        cx: &CallContext,
        container_id: &str,
    ) -> Result<Vec<u8>, Error> {
        self.inspect_raw(cx, "container", "containers", "/json", container_id)
            .await
    }

    /// The service's inspect document (`InspectServiceJSON`).
    ///
    /// # Errors
    ///
    /// When the inspect fails.
    pub async fn inspect_service_json(
        &self,
        cx: &CallContext,
        service_id: &str,
    ) -> Result<Vec<u8>, Error> {
        self.inspect_raw(cx, "service", "services", "", service_id)
            .await
    }

    /// The network's inspect document (`InspectNetworkJSON`).
    ///
    /// # Errors
    ///
    /// When the inspect fails.
    pub async fn inspect_network_json(
        &self,
        cx: &CallContext,
        network_id: &str,
    ) -> Result<Vec<u8>, Error> {
        self.inspect_raw(cx, "network", "networks", "", network_id)
            .await
    }

    /// The volume's inspect document (`InspectVolumeJSON`). A volume name means a volume only on
    /// its node, so this runs on that node's agent.
    ///
    /// # Errors
    ///
    /// When the inspect fails.
    pub async fn inspect_volume_json(
        &self,
        cx: &CallContext,
        volume_name: &str,
    ) -> Result<Vec<u8>, Error> {
        self.inspect_raw(cx, "volume", "volumes", "", volume_name)
            .await
    }

    /// The config's inspect document with its payload, `Spec.Data`, redacted before it leaves the
    /// node (`InspectConfigJSON`): a config is often a credential file.
    ///
    /// # Errors
    ///
    /// When the inspect fails, or its document cannot be redacted (`redact config "<id>": …`).
    pub async fn inspect_config_json(
        &self,
        cx: &CallContext,
        config_id: &str,
    ) -> Result<Vec<u8>, Error> {
        let raw = self
            .inspect_raw(cx, "config", "configs", "", config_id)
            .await?;
        runhold_protocol::redact::config_data(&raw).map_err(|error| {
            Error::new(
                crate::error::ErrorKind::Other,
                format!(
                    "redact config {}: {error}",
                    runhold_protocol::go_text::quote(config_id)
                ),
            )
        })
    }

    /// The secret's inspect document (`InspectSecretJSON`): metadata only, since the daemon never
    /// returns a secret's value on any read.
    ///
    /// # Errors
    ///
    /// When the inspect fails.
    pub async fn inspect_secret_json(
        &self,
        cx: &CallContext,
        secret_id: &str,
    ) -> Result<Vec<u8>, Error> {
        self.inspect_raw(cx, "secret", "secrets", "", secret_id)
            .await
    }

    /// One container's healthcheck state and whether it runs (`InspectContainerHealth`), without
    /// the rest of its inspect, which holds its environment and command line.
    ///
    /// # Errors
    ///
    /// When the inspect fails (`inspect container "<id>": …`).
    pub async fn inspect_container_health(
        &self,
        cx: &CallContext,
        container_id: &str,
    ) -> Result<ContainerHealth, Error> {
        let inspected: HealthInspect = self
            .inspect(cx, "container", "containers", "/json", container_id)
            .await?;
        let Some(state) = inspected.state else {
            return Ok(ContainerHealth::default());
        };
        Ok(ContainerHealth {
            configured: state.health.is_some(),
            status: state.health.map(|health| health.status).unwrap_or_default(),
            running: state.running,
        })
    }
}

#[cfg(test)]
mod tests {
    use docker_client::test_util::Reply;

    use crate::test_support::Engine;

    /// Go: `TestInspectConfigJSON_RedactsThePayload`
    #[tokio::test]
    async fn inspect_config_json_redacts_the_payload() {
        let body = r#"{"ID":"cfg-1","Version":{"Index":4},"Spec":{"Name":"app.conf","Labels":{"team":"a"},"Data":"cGFzc3dvcmQ9aHVudGVyMg=="}}"#;
        let engine = Engine::start(&[("/configs/cfg-1", Reply::ok(body))]);
        let raw = engine
            .client()
            .inspect_config_json(&engine.cx(), "cfg-1")
            .await
            .unwrap();
        let doc: serde_json::Value = serde_json::from_slice(&raw).unwrap();
        assert_eq!(doc["Spec"]["Data"], "[redacted]");
        assert_eq!(doc["ID"], "cfg-1");
        assert_eq!(doc["Spec"]["Name"], "app.conf");
        assert_eq!(doc["Spec"]["Labels"]["team"], "a");
    }
}
