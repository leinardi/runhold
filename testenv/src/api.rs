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
 * Adapted from swarm-scheduler-exporter/testenv/tests/integration/http.rs at 2b6846a0f521, originally MIT, Copyright (c) 2026 Roberto Leinardi.
 */

//! A typed client of the controller's REST API, for the endpoints the suite asserts on. Each
//! response type carries only the fields a test reads; checking whole bodies against
//! `api/openapi.yaml` is left to the contract tests (M5, M6). The one HTTP client of the
//! harness.

use std::time::Duration;

use serde::de::DeserializeOwned;
use serde::{Deserialize, Serialize};
use testenv_core::context::Context;
use testenv_core::redact::Secret;

use crate::Error;

mod completion;

pub use completion::{
    Accepted, AuditEvent, AuditResult, COMPLETION_WAIT, MaintenanceRun, RunAccepted, RunStatus,
};

/// Bounds one request.
pub const HTTP_TIMEOUT: Duration = Duration::from_secs(10);

/// An error with its sources, as Go prints a wrapped one: reqwest's own text shows one level.
#[must_use]
pub fn error_chain(error: &dyn std::error::Error) -> String {
    let mut text = error.to_string();
    let mut source = error.source();
    while let Some(cause) = source {
        text.push_str(": ");
        text.push_str(&cause.to_string());
        source = cause.source();
    }
    text
}

/// The controller's API at one base URL, with an optional bearer token.
#[derive(Clone)]
pub struct Api {
    client: reqwest::Client,
    base_url: String,
    token: Option<Secret>,
}

impl std::fmt::Debug for Api {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        formatter
            .debug_struct("Api")
            .field("base_url", &self.base_url)
            .field("token", &self.token)
            .finish_non_exhaustive()
    }
}

/// An agent as `GET /api/agents` lists it.
#[derive(Debug, Clone, PartialEq, Eq, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct Agent {
    /// Its ID.
    pub agent_id: String,
    /// The hostname it enrolled with.
    pub hostname: String,
    /// Its connection status.
    pub status: AgentStatus,
}

/// `Agent.status` (`api/openapi.yaml`).
#[derive(Debug, Clone, Copy, PartialEq, Eq, Deserialize)]
#[serde(rename_all = "lowercase")]
pub enum AgentStatus {
    /// Connected.
    Online,
    /// Connected, with a problem.
    Degraded,
    /// Not connected.
    Offline,
}

/// The body of `POST /api/agents/enroll`.
#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct EnrollRequest {
    /// The node's hostname.
    pub hostname: String,
    /// Its OS.
    pub os: String,
    /// Its architecture.
    pub arch: String,
    /// Its Docker Engine version.
    pub engine_version: String,
    /// Its Swarm role.
    pub swarm_role: String,
}

/// What a successful enrollment returns.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Enrollment {
    /// The new agent's ID.
    pub agent_id: String,
    /// Its token, for `agentId:token` bearer authentication.
    pub agent_token: Secret,
}

#[derive(Deserialize)]
#[serde(rename_all = "camelCase")]
struct EnrollResponse {
    agent_id: String,
    agent_token: String,
}

/// The `{items, total}` envelope of the inventory lists.
#[derive(Debug, Clone, Deserialize)]
pub struct List<T> {
    /// The page.
    pub items: Vec<T>,
}

/// A container as `GET /api/containers` lists it.
#[derive(Debug, Clone, PartialEq, Eq, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct Container {
    /// Its ID.
    pub container_id: String,
    /// The reference it was declared with.
    pub image_ref: String,
    /// The ID of the image it runs.
    pub image_id: Option<String>,
    /// Its health verdict, when it has a healthcheck.
    pub health_status: Option<String>,
    /// How often the engine restarted it.
    pub restart_count: i64,
}

/// A Swarm node as `GET /api/nodes` lists it.
#[derive(Debug, Clone, PartialEq, Eq, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct ClusterNode {
    /// Its Swarm node ID.
    pub node_id: String,
    /// Its hostname.
    pub hostname: String,
    /// The agent bound to it: the one running on that node, if any.
    pub agent_id: Option<String>,
}

impl Api {
    /// The API at `base_url` (`http://127.0.0.1:<port>`), unauthenticated.
    ///
    /// # Errors
    ///
    /// The HTTP client could not be built.
    pub fn new(base_url: &str) -> Result<Self, Error> {
        let client = reqwest::Client::builder()
            .timeout(HTTP_TIMEOUT)
            // The controller is on the loopback; a proxy from the developer's shell must not
            // route the suite's requests.
            .no_proxy()
            .build()
            .map_err(|error| Error::new(format!("build HTTP client: {}", error_chain(&error))))?;
        Ok(Self {
            client,
            base_url: base_url.trim_end_matches('/').to_owned(),
            token: None,
        })
    }

    /// This API with `token` as the bearer of every request.
    #[must_use]
    pub fn with_token(mut self, token: Secret) -> Self {
        self.token = Some(token);
        self
    }

    /// The bearer token, when it has one.
    #[must_use]
    pub fn token(&self) -> Option<&Secret> {
        self.token.as_ref()
    }

    /// The base URL.
    #[must_use]
    pub fn base_url(&self) -> &str {
        &self.base_url
    }

    /// The status `GET url` answers with, on a client of its own.
    ///
    /// # Errors
    ///
    /// The request failed or `ctx` ended.
    pub async fn status_of(ctx: &Context, url: &str) -> Result<u16, String> {
        let api = Self::new(url).map_err(|error| error.to_string())?;
        let response = ctx
            .run(api.client.get(url).send())
            .await
            .map_err(|ended| format!("GET {url}: {ended}"))?
            .map_err(|error| format!("GET {url}: {}", error_chain(&error)))?;
        Ok(response.status().as_u16())
    }

    fn request(&self, method: reqwest::Method, path: &str) -> reqwest::RequestBuilder {
        let builder = self
            .client
            .request(method, format!("{}{path}", self.base_url));
        match &self.token {
            Some(token) => builder.bearer_auth(token.expose()),
            None => builder,
        }
    }

    async fn send<T: DeserializeOwned>(
        ctx: &Context,
        what: &str,
        want: u16,
        builder: reqwest::RequestBuilder,
    ) -> Result<T, String> {
        let response = ctx
            .run(builder.send())
            .await
            .map_err(|ended| format!("{what}: {ended}"))?
            .map_err(|error| format!("{what}: {}", error_chain(&error)))?;
        let status = response.status().as_u16();
        let body = ctx
            .run(response.text())
            .await
            .map_err(|ended| format!("{what}: {ended}"))?
            .map_err(|error| format!("{what}: read body: {}", error_chain(&error)))?;
        if status != want {
            return Err(format!("{what}: answered {status}, want {want}: {body}"));
        }
        serde_json::from_str(&body).map_err(|error| format!("{what}: decode {body:?}: {error}"))
    }

    /// `method path`, with `body` as JSON when given: the status and the body as text.
    ///
    /// # Errors
    ///
    /// The request failed or `ctx` ended.
    pub async fn call(
        &self,
        ctx: &Context,
        method: reqwest::Method,
        path: &str,
        body: Option<&serde_json::Value>,
    ) -> Result<(u16, String), String> {
        self.call_with(ctx, method, path, body, &[]).await
    }

    /// [`Api::call`] with extra request headers (`X-Runhold-Override: true`, say).
    ///
    /// # Errors
    ///
    /// The request failed or `ctx` ended.
    pub async fn call_with(
        &self,
        ctx: &Context,
        method: reqwest::Method,
        path: &str,
        body: Option<&serde_json::Value>,
        headers: &[(&str, &str)],
    ) -> Result<(u16, String), String> {
        let what = format!("{method} {path}");
        let mut builder = self.request(method, path);
        if let Some(body) = body {
            builder = builder.json(body);
        }
        for (name, value) in headers {
            builder = builder.header(*name, *value);
        }
        let response = ctx
            .run(builder.send())
            .await
            .map_err(|ended| format!("{what}: {ended}"))?
            .map_err(|error| format!("{what}: {}", error_chain(&error)))?;
        let status = response.status().as_u16();
        let text = ctx
            .run(response.text())
            .await
            .map_err(|ended| format!("{what}: {ended}"))?
            .map_err(|error| format!("{what}: read body: {}", error_chain(&error)))?;
        Ok((status, text))
    }

    /// The status `GET path` answers with.
    ///
    /// # Errors
    ///
    /// The request failed or `ctx` ended.
    pub async fn get_status(&self, ctx: &Context, path: &str) -> Result<u16, String> {
        self.call(ctx, reqwest::Method::GET, path, None)
            .await
            .map(|(status, _)| status)
    }

    /// `GET path`, which must answer 200, decoded as `T`.
    ///
    /// # Errors
    ///
    /// The request failed, answered other than 200, or its body did not decode.
    pub async fn get_json<T: DeserializeOwned>(
        &self,
        ctx: &Context,
        path: &str,
    ) -> Result<T, String> {
        Self::send(
            ctx,
            &format!("GET {path}"),
            200,
            self.request(reqwest::Method::GET, path),
        )
        .await
    }

    /// The status `POST /api/agents/enroll` answers with, `bearer` as the bootstrap token.
    ///
    /// # Errors
    ///
    /// The request failed or `ctx` ended.
    pub async fn enroll_status(
        &self,
        ctx: &Context,
        bearer: &Secret,
        body: &EnrollRequest,
    ) -> Result<u16, String> {
        let builder = self
            .client
            .post(format!("{}/api/agents/enroll", self.base_url))
            .bearer_auth(bearer.expose())
            .json(body);
        ctx.run(builder.send())
            .await
            .map_err(|ended| format!("POST /api/agents/enroll: {ended}"))?
            .map(|response| response.status().as_u16())
            .map_err(|error| format!("POST /api/agents/enroll: {}", error_chain(&error)))
    }

    /// `GET /api/agents`.
    ///
    /// # Errors
    ///
    /// The request failed, answered other than 200, or its body did not decode.
    pub async fn agents(&self, ctx: &Context) -> Result<Vec<Agent>, String> {
        // A bare array (`api/openapi.yaml`), not the `{items,total}` envelope of the other lists.
        Self::send(
            ctx,
            "GET /api/agents",
            200,
            self.request(reqwest::Method::GET, "/api/agents"),
        )
        .await
    }

    /// `GET /api/nodes`.
    ///
    /// # Errors
    ///
    /// The request failed, answered other than 200, or its body did not decode.
    pub async fn nodes(&self, ctx: &Context) -> Result<Vec<ClusterNode>, String> {
        // A bare array (`api/openapi.yaml`), as `/api/agents`.
        Self::send(
            ctx,
            "GET /api/nodes",
            200,
            self.request(reqwest::Method::GET, "/api/nodes"),
        )
        .await
    }

    /// `POST /api/agents/enroll` with `bootstrap_token` as the bearer.
    ///
    /// # Errors
    ///
    /// The request failed, answered other than 201, or its body did not decode.
    pub async fn enroll(
        &self,
        ctx: &Context,
        bootstrap_token: &Secret,
        body: &EnrollRequest,
    ) -> Result<Enrollment, String> {
        let builder = self
            .client
            .post(format!("{}/api/agents/enroll", self.base_url))
            .bearer_auth(bootstrap_token.expose())
            .json(body);
        let enrolled: EnrollResponse =
            Self::send(ctx, "POST /api/agents/enroll", 201, builder).await?;
        Ok(Enrollment {
            agent_id: enrolled.agent_id,
            agent_token: Secret::new(enrolled.agent_token),
        })
    }
}
