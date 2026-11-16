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

//! The actions the link serves itself rather than the executor (`client.go`'s
//! `handleLogsStart` to `handleTerminalResize`): log streams and terminal sessions, which outlive
//! their request. Each start answers at once, in an envelope of its own ID, as Go's sends it
//! through the session's plain send; the stream or session then runs on its own task.

use runhold_docker::{CallContext, LogStreamOptions, ServiceLogOptions};
use runhold_protocol::go_json::GoTime;
use runhold_protocol::wire::{
    AGENT_LOGS_START_PARAM, ActionRequestPayload, ActionResultPayload, ActionStatus, ActionType,
    AgentLogsStartPayload, Envelope, ErrorCode, ErrorPayload, Message, TerminalInputPayload,
    TerminalResizePayload, TerminalStartParams,
};

use crate::logger::Ring;
use crate::logstream::LogStreams;
use crate::outbound::Outbound;
use crate::terminal::Terminals;

/// What serves the long-lived actions: the log streams, the agent's own log and the terminals.
#[derive(Debug, Clone)]
pub struct Sessions {
    /// Container, service and agent log streams.
    pub streams: LogStreams,
    /// The agent's retained log; `None` refuses `agentlogs.start`.
    pub ring: Option<Ring>,
    /// Terminal sessions.
    pub terminals: Terminals,
}

/// The request parameter a value is read from.
fn param<'request>(request: &'request ActionRequestPayload, key: &str) -> &'request str {
    request.params.get(key).map_or("", String::as_str)
}

/// The parameters `logs.start` and `servicelogs.start` share (`logsStartParams`).
fn logs_start_params(request: &ActionRequestPayload) -> (String, LogStreamOptions) {
    let options = LogStreamOptions {
        tail: param(request, "tail").to_owned(),
        follow: param(request, "follow") == "true",
        timestamps: param(request, "timestamps") == "true",
        since: param(request, "since").to_owned(),
        until: param(request, "until").to_owned(),
    };
    (param(request, "stream_id").to_owned(), options)
}

fn result(request: &ActionRequestPayload, refusal: Option<ErrorPayload>) -> ActionResultPayload {
    ActionResultPayload {
        operation_id: request.operation_id.clone(),
        status: if refusal.is_some() {
            ActionStatus::Failure
        } else {
            ActionStatus::Success
        },
        error: refusal,
        ..ActionResultPayload::default()
    }
}

fn internal(message: &str) -> ErrorPayload {
    ErrorPayload {
        code: ErrorCode::Internal,
        message: message.to_owned(),
    }
}

impl Sessions {
    /// Serves `request` when it is one of the link's own actions, and says whether it was.
    #[expect(
        clippy::wildcard_enum_match_arm,
        reason = "every other action, one this build does not know included, is the executor's, \
                  as Go's default case routes it"
    )]
    pub(super) async fn serve(
        &self,
        cx: &CallContext,
        request: &ActionRequestPayload,
        outbound: &Outbound,
    ) -> bool {
        match request.action {
            ActionType::LogsStart => self.logs_start(cx, request, outbound).await,
            ActionType::LogsStop => self.logs_stop(request, outbound).await,
            ActionType::AgentLogsStart => self.agent_logs_start(cx, request, outbound).await,
            ActionType::ServiceLogsStart => self.service_logs_start(cx, request, outbound).await,
            ActionType::TerminalStart => self.terminal_start(cx, request, outbound).await,
            ActionType::TerminalStop => self.terminal_stop(request, outbound).await,
            _ => return false,
        }
        true
    }

    /// `logs.start`: streams a container's log.
    async fn logs_start(
        &self,
        cx: &CallContext,
        request: &ActionRequestPayload,
        outbound: &Outbound,
    ) {
        let (stream_id, options) = logs_start_params(request);
        self.streams.start(
            cx,
            &stream_id,
            &request.target_id,
            options,
            outbound.clone(),
        );
        send_logs_start_result(request, &stream_id, None, outbound).await;
    }

    /// `servicelogs.start`: streams a Swarm service's log. The engine ignores `until` for a
    /// service, so it is parsed here and enforced by the stream.
    async fn service_logs_start(
        &self,
        cx: &CallContext,
        request: &ActionRequestPayload,
        outbound: &Outbound,
    ) {
        let (stream_id, options) = logs_start_params(request);
        let until = if options.until.is_empty() {
            None
        } else if let Some(until) = GoTime::parse_rfc3339(&options.until)
            .ok()
            .and_then(|until| until.timestamp())
        {
            Some(until)
        } else {
            // The controller validated it already; one that still does not parse is refused
            // rather than read as unbounded.
            let refusal = Some(internal(
                "invalid service logs start params: until must be RFC3339",
            ));
            send_logs_start_result(request, &stream_id, refusal, outbound).await;
            return;
        };
        let service = ServiceLogOptions {
            tail: options.tail,
            follow: options.follow,
            timestamps: options.timestamps,
            since: options.since,
            until,
        };
        self.streams.start_service(
            cx,
            &stream_id,
            &request.target_id,
            service,
            outbound.clone(),
        );
        send_logs_start_result(request, &stream_id, None, outbound).await;
    }

    /// `agentlogs.start`: streams the agent's own log; a malformed request is refused outright.
    async fn agent_logs_start(
        &self,
        cx: &CallContext,
        request: &ActionRequestPayload,
        outbound: &Outbound,
    ) {
        let start: Option<AgentLogsStartPayload> =
            serde_json::from_str(param(request, AGENT_LOGS_START_PARAM)).ok();
        let start = start.and_then(|start| {
            let tail = usize::try_from(start.tail).ok()?;
            (!start.stream_id.is_empty()).then_some((start, tail))
        });
        let Some((start, tail)) = start else {
            let refusal = result(request, Some(internal("invalid agent logs start params")));
            if let Err(error) = outbound.send(Message::ActionResult(refusal)).await {
                tracing::warn!(err = %error, "send agent logs start result");
            }
            return;
        };
        self.streams
            .start_agent_logs(
                cx,
                &start.stream_id,
                self.ring.as_ref(),
                tail,
                start.follow,
                outbound.clone(),
            )
            .await;
        if let Err(error) = outbound
            .send(Message::ActionResult(result(request, None)))
            .await
        {
            tracing::warn!(stream_id = start.stream_id, err = %error, "send agent logs start result");
        }
    }

    /// `logs.stop`: stops a stream, whichever kind.
    async fn logs_stop(&self, request: &ActionRequestPayload, outbound: &Outbound) {
        let stream_id = param(request, "stream_id");
        self.streams.stop(stream_id);
        if let Err(error) = outbound
            .send(Message::ActionResult(result(request, None)))
            .await
        {
            tracing::warn!(stream_id, err = %error, "send logs stop result");
        }
    }

    /// `terminal.start`: starts a session; its frames follow the result.
    async fn terminal_start(
        &self,
        cx: &CallContext,
        request: &ActionRequestPayload,
        outbound: &Outbound,
    ) {
        let session_id = param(request, "session_id");
        let started = match serde_json::from_str::<TerminalStartParams>(param(request, "start")) {
            Ok(params) => {
                self.terminals
                    .start(cx, session_id, &request.target_id, params, outbound.clone());
                result(request, None)
            }
            Err(error) => {
                tracing::warn!(session_id, err = %error, "terminal start: unmarshal params");
                result(request, Some(internal("invalid terminal start params")))
            }
        };
        if let Err(error) = outbound.send(Message::ActionResult(started)).await {
            tracing::warn!(session_id, err = %error, "send terminal start result");
        }
    }

    /// `terminal.stop`: asks the session to end, without waiting for its teardown.
    async fn terminal_stop(&self, request: &ActionRequestPayload, outbound: &Outbound) {
        let session_id = param(request, "session_id");
        self.terminals.stop(session_id);
        if let Err(error) = outbound
            .send(Message::ActionResult(result(request, None)))
            .await
        {
            tracing::warn!(session_id, err = %error, "send terminal stop result");
        }
    }

    /// `terminal.input`: the browser's keystrokes.
    pub(super) async fn terminal_input(&self, envelope: &Envelope) {
        match envelope.payload::<TerminalInputPayload>() {
            Ok(input) => {
                let data = input.data.unwrap_or_default();
                self.terminals.input(&input.session_id, &data).await;
            }
            Err(error) => tracing::warn!(err = %error, "unmarshal terminal input"),
        }
    }

    /// `terminal.resize`: the browser's terminal size.
    pub(super) async fn terminal_resize(&self, cx: &CallContext, envelope: &Envelope) {
        match envelope.payload::<TerminalResizePayload>() {
            Ok(resize) => {
                self.terminals
                    .resize(cx, &resize.session_id, resize.cols, resize.rows)
                    .await;
            }
            Err(error) => tracing::warn!(err = %error, "unmarshal terminal resize"),
        }
    }
}

/// A log stream's start answered: success, or failure with `refusal` (`sendLogsStartResult`).
async fn send_logs_start_result(
    request: &ActionRequestPayload,
    stream_id: &str,
    refusal: Option<ErrorPayload>,
    outbound: &Outbound,
) {
    if let Err(error) = outbound
        .send(Message::ActionResult(result(request, refusal)))
        .await
    {
        tracing::warn!(
            action = request.action.as_str(),
            stream_id,
            err = %error,
            "send logs start result"
        );
    }
}

#[cfg(test)]
mod tests;
