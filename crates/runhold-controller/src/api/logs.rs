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

//! The log streams (`internal/api/logs`): a container's, a Swarm service's and an agent's own,
//! each started on the agent that can serve it and registered with the hub, which routes its
//! frames to the browser's event stream; and the stop and the lease renewal.
//!
//! Every stream is a read, so none records an audit event. The lines themselves are never logged
//! or stored here: they travel agent to hub to browser, and this module only starts and stops
//! them.

use std::collections::BTreeMap;
use std::sync::Arc;

use axum::body::Body;
use clock::Clock;
use http::StatusCode;
use runhold_protocol::go_json::GoTime;
use runhold_protocol::wire::{
    AGENT_LOGS_START_PARAM, ActionRequestPayload, ActionType, AgentLogsStartPayload, Envelope,
    MessageType, PROTOCOL_VERSION_AGENT_LOGS, PROTOCOL_VERSION_SERVICE_LOGS,
};
use serde::Serialize;
use sqlx::SqlitePool;
use tokio::time::Instant;

use super::common::{self, Response};
use crate::db::repo::{agents, containers, services};
use crate::dispatcher::SharedRouter;
use crate::http::body::{self, json};
use crate::hub::Hub;
use crate::hub::streams::{MAX_AGENT_LOG_STREAMS_PER_AGENT, StreamError, StreamKind};

#[cfg(test)]
mod tests;

/// The parameter keys of `logs.start` and `servicelogs.start` (`logParam*`).
const PARAM_STREAM_ID: &str = "stream_id";
const PARAM_TAIL: &str = "tail";
const PARAM_FOLLOW: &str = "follow";
const PARAM_TIMESTAMPS: &str = "timestamps";
const PARAM_SINCE: &str = "since";
const PARAM_UNTIL: &str = "until";

/// The defaults of a container or service stream (`logDefault*`).
const DEFAULT_TAIL: &str = "100";
const DEFAULT_FOLLOW: &str = "true";
const DEFAULT_TIMESTAMPS: &str = "true";
/// The one tail that is not a number (`logTailAll`).
const TAIL_ALL: &str = "all";

/// How many of the agent's retained lines a stream of its own logs starts with when the request
/// does not say (`agentLogsDefaultTail`): a screenful of recent history, not the whole ring.
const AGENT_LOGS_DEFAULT_TAIL: i64 = 500;

const CODE_INVALID_PARAM: &str = "invalid_param";
const CODE_INVALID_BODY: &str = "invalid_body";
const ERR_TAIL: &str = r#"tail must be "all" or a non-negative integer"#;
const ERR_SINCE: &str = "since must be RFC3339 date-time";
const ERR_UNTIL: &str = "until must be RFC3339 date-time";
const ERR_RANGE: &str = "since must not be after until";
const ERR_AGENT_TAIL: &str = "tail must be a non-negative integer";

/// The options body's cap. Go's handlers wrap no `MaxBytesReader` around it, so none is set
/// here either: only the request's read deadline bounds it, as Go's `ReadTimeout` does.
const NO_CAP: usize = usize::MAX - 1;

/// The fields of a container or service stream's body (`logsStartOptions`); an unknown key is
/// ignored.
const START_FIELDS: [(&str, json::Kind); 5] = [
    ("tail", json::Kind::String),
    ("since", json::Kind::String),
    ("until", json::Kind::String),
    ("follow", json::Kind::Bool),
    ("timestamps", json::Kind::Bool),
];

/// The fields of an agent stream's body (`agentLogsStartOptions`); an unknown key is refused,
/// since the agent's logs have no window and no timestamps switch.
const AGENT_START_FIELDS: [(&str, json::Kind); 2] =
    [("tail", json::Kind::Int), ("follow", json::Kind::Bool)];

/// The optional body of a container or service stream (`logsStartOptions`): an absent field
/// takes its default, and `follow` and `timestamps` are unset, not false, when absent.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
struct StartOptions {
    tail: String,
    since: String,
    until: String,
    follow: Option<bool>,
    timestamps: Option<bool>,
}

/// The optional body of an agent stream (`agentLogsStartOptions`).
#[derive(Debug, Clone, Copy, Default, PartialEq, Eq)]
struct AgentStartOptions {
    tail: Option<i64>,
    follow: Option<bool>,
}

/// The answer to a started stream (`stream.LogStreamRequest`).
#[derive(Debug, Serialize)]
#[serde(rename_all = "camelCase")]
struct StartedJson<'stream> {
    stream_id: &'stream str,
}

/// The log stream handlers (`logs.Handler`).
#[derive(Clone)]
pub struct Handler {
    db: SqlitePool,
    hub: Hub,
    /// Picks the manager a service's logs are read from: only a manager's engine serves them.
    router: SharedRouter,
    clock: Arc<dyn Clock>,
    /// How long an options body may take to arrive (the server's body deadline).
    body_deadline: std::time::Duration,
}

impl std::fmt::Debug for Handler {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        formatter
            .debug_struct("Handler")
            .field("router", &self.router)
            .finish_non_exhaustive()
    }
}

impl Handler {
    /// The handlers over `db`, starting streams on `hub`'s sessions, a service's on the agent
    /// `router` picks (`New`).
    #[must_use]
    pub fn new(
        db: SqlitePool,
        hub: Hub,
        router: SharedRouter,
        clock: Arc<dyn Clock>,
        body_deadline: std::time::Duration,
    ) -> Self {
        Self {
            db,
            hub,
            router,
            clock,
            body_deadline,
        }
    }

    /// `POST /api/containers/{id}/logs` (`StartContainerLogs`): a `logs.start` on the
    /// container's own agent, answered with the stream's ID.
    pub async fn start_container(&self, container_id: &str, body: Body) -> Response {
        let options = match self.start_options(body).await {
            Ok(options) => options,
            Err(refused) => return *refused,
        };
        let row = match containers::get_container_by_id(&self.db, container_id).await {
            Ok(Some(row)) => row,
            Ok(None) => return common::not_found(),
            Err(error) => {
                return common::internal("look up container to stream logs from", &error);
            }
        };
        let Some(agent_id) = row.agent_id.filter(|agent_id| !agent_id.is_empty()) else {
            return common::error(
                StatusCode::BAD_GATEWAY,
                "no_agent",
                "no agent is managing this container",
            );
        };
        let stream_id = uuid::Uuid::new_v4().to_string();
        let envelope =
            match self.start_envelope(ActionType::LogsStart, &stream_id, container_id, &options) {
                Ok(envelope) => envelope,
                Err(error) => {
                    return common::internal("build container logs start request", &error);
                }
            };
        match self.hub.send_and_register_stream(
            &stream_id,
            &agent_id,
            StreamKind::Container,
            envelope,
        ) {
            Ok(()) => started(&stream_id),
            Err(_) => agent_unavailable(),
        }
    }

    /// `POST /api/services/{id}/logs` (`StartServiceLogs`): a `servicelogs.start` on the leader
    /// claimant, since only a manager's engine serves a service's logs. A read, so it records
    /// nothing and need not wait for the confirmation a removal does: the worst a stale claim does
    /// is an error from that node.
    pub async fn start_service(&self, service_id: &str, body: Body) -> Response {
        let options = match self.start_options(body).await {
            Ok(options) => options,
            Err(refused) => return *refused,
        };
        match services::get_service_by_id(&self.db, service_id).await {
            Ok(Some(_)) => {}
            Ok(None) => return common::not_found(),
            Err(error) => return common::internal("look up service to stream logs from", &error),
        }
        let agent_id = match self.router.swarm_reader() {
            Ok(agent_id) => agent_id,
            Err(refused) => return common::route_error(&refused),
        };
        let stream_id = uuid::Uuid::new_v4().to_string();
        let envelope = match self.start_envelope(
            ActionType::ServiceLogsStart,
            &stream_id,
            service_id,
            &options,
        ) {
            Ok(envelope) => envelope,
            Err(error) => return common::internal("build service logs start request", &error),
        };
        // The manager's live session decides whether it can serve the stream: an agent build
        // older than service logs would ignore the action and the browser would wait forever.
        match self.hub.send_and_register_stream_at_least(
            &stream_id,
            &agent_id,
            StreamKind::Service,
            envelope,
            PROTOCOL_VERSION_SERVICE_LOGS,
        ) {
            Ok(()) => started(&stream_id),
            Err(StreamError::Unsupported(_)) => common::error(
                StatusCode::CONFLICT,
                "agent_unsupported",
                "the manager agent's build cannot stream service logs; upgrade the agent",
            ),
            Err(_) => agent_unavailable(),
        }
    }

    /// `POST /api/agents/{agentId}/logs` (`StartAgentLogs`): a stream of the agent's own log
    /// output. The agent's live session decides whether it can serve it, not its stored row: a
    /// downgraded agent's row still says what the previous build spoke until its new hello.
    pub async fn start_agent(&self, agent_id: &str, body: Body) -> Response {
        let options = match self.agent_start_options(body).await {
            Ok(options) => options,
            Err(refused) => return *refused,
        };
        match agents::get_agent_by_id(&self.db, agent_id).await {
            Ok(Some(_)) => {}
            Ok(None) => return common::not_found(),
            Err(error) => return common::internal("look up agent to stream logs from", &error),
        }
        let start = AgentLogsStartPayload {
            stream_id: uuid::Uuid::new_v4().to_string(),
            tail: options.tail.unwrap_or(AGENT_LOGS_DEFAULT_TAIL),
            follow: options.follow.unwrap_or(true),
        };
        let envelope = match self.agent_start_envelope(agent_id, &start) {
            Ok(envelope) => envelope,
            Err(error) => return common::internal("build agent logs start request", &error),
        };
        match self.hub.send_and_register_stream_if(
            &start.stream_id,
            agent_id,
            StreamKind::Agent,
            envelope,
            PROTOCOL_VERSION_AGENT_LOGS,
            MAX_AGENT_LOG_STREAMS_PER_AGENT,
        ) {
            Ok(()) => started(&start.stream_id),
            Err(StreamError::Unsupported(_)) => common::error(
                StatusCode::CONFLICT,
                "agent_unsupported",
                "this agent's build cannot stream its own logs; upgrade the agent",
            ),
            Err(StreamError::TooMany(_)) => common::error(
                StatusCode::TOO_MANY_REQUESTS,
                "too_many_streams",
                "too many streams of this agent's logs are open; close one and retry",
            ),
            Err(_) => agent_unavailable(),
        }
    }

    /// `DELETE /api/streams/{streamId}` (`StopStream`): the stream unregistered and its agent
    /// told to stop, when the stop can be queued.
    #[must_use]
    pub fn stop(&self, stream_id: &str) -> Response {
        let Some(agent_id) = self.hub.stream_agent_id(stream_id) else {
            return common::not_found();
        };
        self.hub.unregister_stream(stream_id);
        if let Ok(stop) = self.hub.logs_stop_envelope(stream_id) {
            // Best effort: an agent that went away has no reader left to stop.
            let _refused = self.hub.send(&agent_id, stop);
        }
        common::no_content()
    }

    /// `POST /api/streams/{streamId}/keepalive` (`RenewStream`): the stream's lease extended,
    /// so an open agent-logs view keeps its slot while an abandoned one is reclaimed.
    #[must_use]
    pub fn renew(&self, stream_id: &str) -> Response {
        if self.hub.renew_stream(stream_id) {
            common::no_content()
        } else {
            common::not_found()
        }
    }

    /// The options of a container or service stream, validated (`parseLogsStartOptions`); an
    /// absent body is every default.
    ///
    /// # Errors
    ///
    /// The 400 to answer: `invalid_body` for a body Go's decoder refuses or one with trailing
    /// data, `invalid_param` for a tail, a window bound or a window that is not valid.
    async fn start_options(&self, body: Body) -> Result<StartOptions, Box<Response>> {
        let deadline = Instant::now() + self.body_deadline;
        let read = json::read_optional_value(body, NO_CAP, deadline).await;
        let decoded = read.value.and_then(|value| {
            value.map_or(Ok(Default::default()), |value| {
                json::decode_fields(&value, START_FIELDS, json::UnknownFields::Skip)
            })
        });
        let Ok([tail, since, until, follow, timestamps]) = decoded else {
            return Err(Box::new(invalid_body(read.close)));
        };
        let options = StartOptions {
            tail: text(tail),
            since: text(since),
            until: text(until),
            follow: flag(follow.as_ref()),
            timestamps: flag(timestamps.as_ref()),
        };
        validate(&options).map_err(|message| Box::new(invalid_param(message)))?;
        Ok(options)
    }

    /// The options of an agent stream, validated (`parseAgentLogsStartOptions`).
    ///
    /// # Errors
    ///
    /// The 400 to answer: `invalid_body` for a body Go's decoder refuses, an unknown key or
    /// trailing data, `invalid_param` for a negative tail.
    async fn agent_start_options(&self, body: Body) -> Result<AgentStartOptions, Box<Response>> {
        let deadline = Instant::now() + self.body_deadline;
        let read = json::read_optional_value(body, NO_CAP, deadline).await;
        let decoded = read.value.and_then(|value| {
            value.map_or(Ok(Default::default()), |value| {
                json::decode_fields(&value, AGENT_START_FIELDS, json::UnknownFields::Refuse)
            })
        });
        let Ok([tail, follow]) = decoded else {
            return Err(Box::new(invalid_body(read.close)));
        };
        let tail = match tail {
            Some(json::Scalar::Number(literal)) => literal.parse::<i64>().ok(),
            _ => None,
        };
        if tail.is_some_and(i64::is_negative) {
            return Err(Box::new(invalid_param(ERR_AGENT_TAIL)));
        }
        Ok(AgentStartOptions {
            tail,
            follow: flag(follow.as_ref()),
        })
    }

    /// A `logs.start` or `servicelogs.start` request, which take the same parameters
    /// (`buildLogsStartEnvelope`).
    fn start_envelope(
        &self,
        action: ActionType,
        stream_id: &str,
        target_id: &str,
        options: &StartOptions,
    ) -> Result<Envelope, runhold_protocol::wire::PayloadError> {
        let mut params = BTreeMap::from([
            (PARAM_STREAM_ID.to_owned(), stream_id.to_owned()),
            (PARAM_TAIL.to_owned(), DEFAULT_TAIL.to_owned()),
            (PARAM_FOLLOW.to_owned(), DEFAULT_FOLLOW.to_owned()),
            (PARAM_TIMESTAMPS.to_owned(), DEFAULT_TIMESTAMPS.to_owned()),
        ]);
        if !options.tail.is_empty() {
            params.insert(PARAM_TAIL.to_owned(), options.tail.clone());
        }
        if let Some(follow) = options.follow {
            params.insert(PARAM_FOLLOW.to_owned(), follow.to_string());
        }
        if let Some(timestamps) = options.timestamps {
            params.insert(PARAM_TIMESTAMPS.to_owned(), timestamps.to_string());
        }
        if !options.since.is_empty() {
            params.insert(PARAM_SINCE.to_owned(), options.since.clone());
        }
        if !options.until.is_empty() {
            params.insert(PARAM_UNTIL.to_owned(), options.until.clone());
        }
        self.request(&ActionRequestPayload {
            action,
            target_id: target_id.to_owned(),
            params,
            ..ActionRequestPayload::default()
        })
    }

    /// An `agentlogs.start` request, its payload carried in one parameter
    /// (`buildAgentLogsStartEnvelope`).
    fn agent_start_envelope(
        &self,
        agent_id: &str,
        start: &AgentLogsStartPayload,
    ) -> Result<Envelope, runhold_protocol::wire::PayloadError> {
        let start = runhold_protocol::go_json::to_string(start)
            .map_err(runhold_protocol::wire::PayloadError::from)?;
        self.request(&ActionRequestPayload {
            action: ActionType::AgentLogsStart,
            target_id: agent_id.to_owned(),
            params: BTreeMap::from([(AGENT_LOGS_START_PARAM.to_owned(), start)]),
            ..ActionRequestPayload::default()
        })
    }

    /// `payload` as an action request stamped now.
    fn request(
        &self,
        payload: &ActionRequestPayload,
    ) -> Result<Envelope, runhold_protocol::wire::PayloadError> {
        Envelope::new(
            MessageType::ActionRequest,
            uuid::Uuid::new_v4().to_string(),
            GoTime::utc(self.clock.now()),
            payload,
        )
    }
}

/// The checks of `parseLogsStartOptions` past the decode: a tail of `all` or a non-negative
/// integer, RFC 3339 bounds, and a window that does not end before it starts.
fn validate(options: &StartOptions) -> Result<(), &'static str> {
    if !options.tail.is_empty()
        && options.tail != TAIL_ALL
        && !matches!(options.tail.parse::<i64>(), Ok(tail) if tail >= 0)
    {
        return Err(ERR_TAIL);
    }
    let since = optional_time(&options.since, ERR_SINCE)?;
    let until = optional_time(&options.until, ERR_UNTIL)?;
    // A zero time (Go's `IsZero`, year 1) counts as no bound, as Go's check reads it.
    if let (Some(since), Some(until)) = (since, until)
        && !since.is_zero()
        && !until.is_zero()
        && since.timestamp() > until.timestamp()
    {
        return Err(ERR_RANGE);
    }
    Ok(())
}

/// `raw` read with Go's `time.Parse(time.RFC3339, …)`, `None` when it is empty
/// (`parseOptionalTime`).
fn optional_time(raw: &str, message: &'static str) -> Result<Option<GoTime>, &'static str> {
    if raw.is_empty() {
        return Ok(None);
    }
    GoTime::parse_rfc3339(raw).map(Some).map_err(|_| message)
}

/// A string field's value, empty when absent.
fn text(value: Option<json::Scalar>) -> String {
    match value {
        Some(json::Scalar::String(text)) => text,
        _ => String::new(),
    }
}

/// A boolean field's value, `None` when absent.
fn flag(value: Option<&json::Scalar>) -> Option<bool> {
    match value {
        Some(json::Scalar::Bool(flag)) => Some(*flag),
        _ => None,
    }
}

/// 200 with the started stream's ID (`stream.WriteLogStreamResponse`).
fn started(stream_id: &str) -> Response {
    common::json_status(
        StatusCode::OK,
        "encode log stream",
        &StartedJson { stream_id },
    )
}

/// 502 `agent_unavailable`: the start action could not reach the agent.
fn agent_unavailable() -> Response {
    common::error(
        StatusCode::BAD_GATEWAY,
        "agent_unavailable",
        "agent not connected",
    )
}

/// 400 `invalid_body`, closing the connection when the read did not reach the body's end.
fn invalid_body(close: bool) -> Response {
    let refused = common::error(
        StatusCode::BAD_REQUEST,
        CODE_INVALID_BODY,
        "invalid request body",
    );
    if close {
        body::closing(refused)
    } else {
        refused
    }
}

/// 400 `invalid_param` with `message`.
fn invalid_param(message: &str) -> Response {
    common::error(StatusCode::BAD_REQUEST, CODE_INVALID_PARAM, message)
}
