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

//! Agent enrollment, the agents list (`internal/api/agents/handler.go`) and the revocation
//! ([`revoke`]).

use std::net::SocketAddr;
use std::sync::Arc;
use std::time::Duration;

use axum::body::Body;
use clock::Clock;
use http::header::{AUTHORIZATION, RETRY_AFTER};
use http::{HeaderMap, HeaderValue, Request, StatusCode};
use serde::Serialize;
use service_kit::http::Peer;
use sqlx::SqlitePool;
use subtle::ConstantTimeEq as _;
use tokio::time::Instant;

use crate::api::common::{self, Response};
use crate::auth::{agent_token, bearer};
use crate::config::Secret;
use crate::db::repo::agents::{self, Agent, InsertAgent, InsertAgentError, ReenrollAgent};
use crate::db::stamp;
use crate::http::auth::retry_after_seconds;
use crate::http::body::{self, json};
use crate::ratelimit::enroll::EnrollLimiter;

pub mod revoke;

#[cfg(test)]
pub(crate) mod tests;

pub use revoke::Revoker;

/// The largest enrollment body (`maxEnrollBodyBytes`); a real one is a few hundred bytes.
pub const MAX_ENROLL_BODY_BYTES: usize = 4 << 10;

/// The longest hostname (RFC 1035).
const MAX_HOSTNAME_LEN: usize = 253;

/// The longest OS, architecture or engine version.
const MAX_FIELD_LEN: usize = 128;

/// The enrollment body's fields, in `enrollRequest`'s order.
const ENROLL_FIELDS: [&str; 5] = ["hostname", "os", "arch", "engineVersion", "swarmRole"];

/// Decides whether an enrollment attempt may proceed (`EnrollLimiter`): enrollment is public in
/// every auth mode, so it is throttled per client before the bootstrap token is checked.
pub trait EnrollGate: Send + Sync + std::fmt::Debug {
    /// Whether the request's client may attempt an enrollment now.
    fn allow_enroll(&self, peer: Option<SocketAddr>, headers: &HeaderMap) -> bool;
    /// How long a throttled client should wait.
    fn retry_after(&self) -> Duration;
}

impl EnrollGate for EnrollLimiter {
    fn allow_enroll(&self, peer: Option<SocketAddr>, headers: &HeaderMap) -> bool {
        Self::allow_enroll(self, peer, headers)
    }

    fn retry_after(&self) -> Duration {
        Self::retry_after(self)
    }
}

/// The `/api/agents` handlers (`agents.Handler`).
#[derive(Clone)]
pub struct Handler {
    db: SqlitePool,
    clock: Arc<dyn Clock>,
    bootstrap_token: Secret,
    limiter: Arc<dyn EnrollGate>,
    body_deadline: Duration,
}

impl std::fmt::Debug for Handler {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        formatter
            .debug_struct("Handler")
            .field("bootstrap_token", &self.bootstrap_token)
            .field("limiter", &self.limiter)
            .finish_non_exhaustive()
    }
}

/// A validated enrollment body (`enrollRequest`).
#[derive(Debug, Clone, Default, PartialEq, Eq)]
struct EnrollRequest {
    hostname: String,
    os: String,
    arch: String,
    engine_version: String,
    swarm_role: String,
}

/// A successful enrollment's answer (`enrollResponse`).
#[derive(Serialize)]
struct EnrollResponse<'a> {
    #[serde(rename = "agentId")]
    agent_id: &'a str,
    #[serde(rename = "agentToken")]
    agent_token: &'a str,
}

/// One agent of `GET /api/agents` (`agentJSON`).
#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
struct AgentJson<'a> {
    agent_id: &'a str,
    hostname: &'a str,
    /// What an operator calls this host, the hostname until someone names it.
    display_name: &'a str,
    os: &'a str,
    arch: &'a str,
    engine_version: &'a str,
    swarm_role: &'a str,
    status: &'a str,
    /// When the credential was withdrawn; the status keeps its connection meaning.
    revoked_at: Option<String>,
    enrolled_at: String,
    last_seen_at: Option<String>,
    last_error: Option<&'a str>,
    node_id: Option<&'a str>,
    /// The Runhold build the agent reported, `null` when it said none.
    version: Option<&'a str>,
}

impl<'a> AgentJson<'a> {
    fn new(row: &'a Agent) -> Self {
        Self {
            agent_id: &row.agent_id,
            hostname: &row.hostname,
            display_name: if row.display_name.is_empty() {
                &row.hostname
            } else {
                &row.display_name
            },
            os: &row.os,
            arch: &row.arch,
            engine_version: &row.engine_version,
            swarm_role: &row.swarm_role,
            status: &row.status,
            revoked_at: row.revoked_at.map(stamp::rfc3339),
            enrolled_at: stamp::rfc3339(row.enrolled_at),
            last_seen_at: row.last_seen_at.map(stamp::rfc3339),
            last_error: row.last_error.as_deref(),
            node_id: row.node_id.as_deref(),
            version: (!row.agent_version.is_empty()).then_some(row.agent_version.as_str()),
        }
    }
}

/// Why an enrollment wrote nothing.
#[derive(Debug, thiserror::Error)]
enum EnrollError {
    /// The hostname belongs to a live agent (`errHostnameEnrolled`).
    #[error("hostname already enrolled")]
    HostnameEnrolled,
    #[error("insert agent: {0}")]
    Insert(#[source] sqlx::Error),
    #[error("reenroll revoked agent: {0}")]
    Reenroll(#[source] sqlx::Error),
}

impl Handler {
    /// The handlers over `db`, enrolling with `bootstrap_token` (empty: enrollment closed),
    /// throttled by `limiter`, reading each body within `body_deadline`.
    #[must_use]
    pub fn new(
        db: SqlitePool,
        clock: Arc<dyn Clock>,
        bootstrap_token: Secret,
        limiter: Arc<dyn EnrollGate>,
        body_deadline: Duration,
    ) -> Self {
        Self {
            db,
            clock,
            bootstrap_token,
            limiter,
            body_deadline,
        }
    }

    /// `POST /api/agents/enroll`: the rate limit first, so guessing the bootstrap token is
    /// throttled, then the token, then the body. A hostname is enrolled at most once: a new one
    /// is inserted, a revoked one reclaimed with its agent ID, and any other is a conflict until
    /// an admin revokes it; the database arbitrates concurrent attempts, so exactly one wins.
    pub async fn enroll(&self, request: Request<Body>) -> Response {
        let (head, body) = request.into_parts();
        let peer = head.extensions.get::<Peer>().map(|peer| peer.0);
        if !self.limiter.allow_enroll(peer, &head.headers) {
            let mut response = common::error(
                StatusCode::TOO_MANY_REQUESTS,
                "rate_limited",
                "too many enrollment attempts; retry later",
            );
            response.headers_mut().insert(
                RETRY_AFTER,
                HeaderValue::from(retry_after_seconds(self.limiter.retry_after())),
            );
            return response;
        }
        if !self.bootstrap_token_valid(&head.headers) {
            return common::unauthenticated();
        }
        let enroll = match self.decode(body).await {
            Ok(enroll) => enroll,
            Err(refused) => return *refused,
        };
        let (raw_token, digest) = match agent_token::generate() {
            Ok(generated) => generated,
            Err(error) => return common::internal("generate agent token", &error),
        };
        match self.enroll_hostname(&enroll, &digest).await {
            Ok(agent_id) => {
                tracing::info!(agent_id, hostname = enroll.hostname, "agent enrolled");
                common::json_status(
                    StatusCode::CREATED,
                    "encode enroll response",
                    &EnrollResponse {
                        agent_id: &agent_id,
                        agent_token: &raw_token,
                    },
                )
            }
            Err(EnrollError::HostnameEnrolled) => common::error(
                StatusCode::CONFLICT,
                "hostname_enrolled",
                "this hostname already has an enrolled agent; an admin must revoke it before it \
                 can enroll again",
            ),
            Err(error) => common::internal("enroll agent", &error),
        }
    }

    /// `GET /api/agents`: every agent, as a bare array.
    pub async fn list(&self) -> Response {
        let rows = match agents::list_agents(&self.db).await {
            Ok(rows) => rows,
            Err(error) => return common::internal("list agents", &error),
        };
        let listed: Vec<AgentJson<'_>> = rows.iter().map(AgentJson::new).collect();
        common::json_status(StatusCode::OK, "encode agents list", &listed)
    }

    /// Whether the request carries the configured bootstrap token as its bearer token; with
    /// none configured, enrollment is closed.
    fn bootstrap_token_valid(&self, headers: &HeaderMap) -> bool {
        let authorization = headers
            .get(AUTHORIZATION)
            .map_or(&[][..], HeaderValue::as_bytes);
        let configured = self.bootstrap_token.expose().as_bytes();
        bearer::token(authorization).is_some_and(|presented| {
            !configured.is_empty() && bool::from(presented.ct_eq(configured))
        })
    }

    /// Reads and checks the body (`decodeEnrollRequest`): capped, strict about unknown fields
    /// and trailing data, every field checked; a refusal is the answer to write.
    async fn decode(&self, body: Body) -> Result<EnrollRequest, Box<Response>> {
        let deadline = Instant::now() + self.body_deadline;
        let read = json::read_value(body, MAX_ENROLL_BODY_BYTES, deadline).await;
        let close = |response: Response| {
            if read.close {
                body::closing(response)
            } else {
                response
            }
        };
        let fields = read
            .value
            .clone()
            .and_then(|value| json::decode_strings(&value, ENROLL_FIELDS));
        let [hostname, os, arch, engine_version, swarm_role] = match fields {
            Ok(fields) => fields.map(Option::unwrap_or_default),
            Err(json::JsonBodyError::TooLarge) => {
                return Err(Box::new(close(common::error(
                    StatusCode::PAYLOAD_TOO_LARGE,
                    "body_too_large",
                    "request body too large",
                ))));
            }
            Err(json::JsonBodyError::Invalid) => {
                return Err(Box::new(close(common::error(
                    StatusCode::BAD_REQUEST,
                    "invalid_body",
                    "invalid request body",
                ))));
            }
        };
        let enroll = EnrollRequest {
            hostname,
            os,
            arch,
            engine_version,
            swarm_role: if swarm_role.is_empty() {
                "none".to_owned()
            } else {
                swarm_role
            },
        };
        match problem(&enroll) {
            Some(problem) => Err(Box::new(close(common::error(
                StatusCode::BAD_REQUEST,
                "invalid_field",
                &problem,
            )))),
            None => Ok(enroll),
        }
    }

    /// Inserts a new agent for the hostname or, when it exists, reclaims it if and only if its
    /// agent is revoked (`enrollHostname`); the agent ID the token was issued for.
    async fn enroll_hostname(
        &self,
        enroll: &EnrollRequest,
        digest: &str,
    ) -> Result<String, EnrollError> {
        let now = self.clock.now();
        let agent_id = uuid::Uuid::new_v4().to_string();
        let inserted = agents::insert_agent(
            &self.db,
            &InsertAgent {
                agent_id: &agent_id,
                token_hash: digest,
                hostname: &enroll.hostname,
                // Named by its host until an operator says otherwise.
                display_name: &enroll.hostname,
                os: &enroll.os,
                arch: &enroll.arch,
                engine_version: &enroll.engine_version,
                swarm_role: &enroll.swarm_role,
                enrolled_at: now,
            },
        )
        .await;
        match inserted {
            Ok(()) => return Ok(agent_id),
            Err(InsertAgentError::HostnameTaken { .. }) => {}
            Err(InsertAgentError::Query(error)) => return Err(EnrollError::Insert(error)),
        }
        agents::reenroll_revoked_agent(
            &self.db,
            &ReenrollAgent {
                hostname: &enroll.hostname,
                token_hash: digest,
                os: &enroll.os,
                arch: &enroll.arch,
                engine_version: &enroll.engine_version,
                swarm_role: &enroll.swarm_role,
                enrolled_at: now,
            },
        )
        .await
        .map_err(EnrollError::Reenroll)?
        .ok_or(EnrollError::HostnameEnrolled)
    }
}

/// The first invalid field's description (`validateEnrollRequest`). Go checks `os`, `arch` and
/// `engineVersion` in map order, which is random; they are checked here in that order (finding
/// 123).
fn problem(enroll: &EnrollRequest) -> Option<String> {
    if !valid_hostname(&enroll.hostname) {
        return Some(
            "hostname must be 1-253 characters of letters, digits, '.', '_' or '-', starting with \
             a letter or digit"
                .to_owned(),
        );
    }
    for (name, value) in [
        ("os", &enroll.os),
        ("arch", &enroll.arch),
        ("engineVersion", &enroll.engine_version),
    ] {
        if value.len() > MAX_FIELD_LEN || value.chars().any(control_or_space_other_than_blank) {
            return Some(format!("{name} must be at most 128 printable characters"));
        }
    }
    if !matches!(enroll.swarm_role.as_str(), "manager" | "worker" | "none") {
        return Some("swarmRole must be manager, worker or none".to_owned());
    }
    None
}

/// `^[A-Za-z0-9][A-Za-z0-9._-]*$`, at most 253 bytes. `~` is excluded on purpose: a revoked
/// duplicate is renamed with a `~revoked-` suffix, and no live enrollment may claim that shape.
fn valid_hostname(hostname: &str) -> bool {
    let bytes = hostname.as_bytes();
    bytes.len() <= MAX_HOSTNAME_LEN
        && bytes.first().is_some_and(u8::is_ascii_alphanumeric)
        && bytes
            .iter()
            .all(|byte| byte.is_ascii_alphanumeric() || matches!(byte, b'.' | b'_' | b'-'))
}

/// A control character, or white space other than a plain space (`unicode.IsControl`,
/// `unicode.IsSpace`: Rust's `is_control` and `is_whitespace` are the same sets).
fn control_or_space_other_than_blank(rune: char) -> bool {
    rune.is_control() || (rune.is_whitespace() && rune != ' ')
}
