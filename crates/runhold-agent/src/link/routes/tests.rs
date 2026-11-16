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

//! Go: `internal/transport/agent/client_logs_test.go`, and the link's refusals of malformed
//! starts.

use std::sync::Arc;

use jiff::Timestamp;
use runhold_docker::{CallContext, ServiceLogOptions};
use runhold_protocol::wire::{
    ActionRequestPayload, ActionResultPayload, ActionStatus, ActionType, Message,
};

use super::Sessions;
use crate::outbound::Outbound;
use crate::test_support::{ServiceStreamer, sessions_over, wait_for};

fn sessions(streamer: &Arc<ServiceStreamer>) -> Sessions {
    sessions_over(Arc::<ServiceStreamer>::clone(streamer))
}

/// Go's `serviceLogsRequest`.
fn service_logs_request(until: &str) -> ActionRequestPayload {
    request(
        ActionType::ServiceLogsStart,
        &[
            ("stream_id", "stream-1"),
            ("tail", "20"),
            ("follow", "true"),
            ("timestamps", "true"),
            ("since", "2026-03-01T09:00:00Z"),
            ("until", until),
        ],
    )
}

fn request(action: ActionType, params: &[(&str, &str)]) -> ActionRequestPayload {
    ActionRequestPayload {
        operation_id: "op-1".to_owned(),
        action,
        target_id: "service-1".to_owned(),
        params: params
            .iter()
            .map(|(key, value)| ((*key).to_owned(), (*value).to_owned()))
            .collect(),
        ..ActionRequestPayload::default()
    }
}

/// Serves `request`, returning every frame sent while it was served.
async fn serve(sessions: &Sessions, request: &ActionRequestPayload) -> Vec<Message> {
    let (outbound, sent) = Outbound::recording(None);
    assert!(
        sessions
            .serve(&CallContext::new(), request, &outbound)
            .await,
        "the link's own action"
    );
    sent.lock().expect("lock").clone()
}

fn only_result(frames: &[Message]) -> ActionResultPayload {
    match frames {
        [Message::ActionResult(result)] => result.clone(),
        other => panic!("frames = {other:?}, want only the result"),
    }
}

/// Go: `TestHandleServiceLogsStart_StartsTheServiceStream`
#[tokio::test]
async fn handle_service_logs_start_starts_the_service_stream() {
    let streamer = Arc::new(ServiceStreamer::default());
    let frames = serve(
        &sessions(&streamer),
        &service_logs_request("2026-03-01T10:00:00.5Z"),
    )
    .await;
    let result = frames
        .iter()
        .find_map(|frame| {
            if let Message::ActionResult(result) = frame {
                Some(result.clone())
            } else {
                None
            }
        })
        .expect("a result");
    assert_eq!(
        (result.status, result.operation_id.as_str()),
        (ActionStatus::Success, "op-1")
    );
    wait_for("the service stream to start", || {
        streamer.requested().is_some()
    })
    .await;
    let until: Timestamp = "2026-03-01T10:00:00.5Z".parse().expect("a timestamp");
    assert_eq!(
        streamer.requested(),
        Some((
            "service-1".to_owned(),
            ServiceLogOptions {
                tail: "20".to_owned(),
                follow: true,
                timestamps: true,
                since: "2026-03-01T09:00:00Z".to_owned(),
                until: Some(until),
            }
        ))
    );
}

/// Go: `TestHandleServiceLogsStart_NoUntilIsUnbounded`
#[tokio::test]
async fn handle_service_logs_start_no_until_is_unbounded() {
    let streamer = Arc::new(ServiceStreamer::default());
    serve(&sessions(&streamer), &service_logs_request("")).await;
    wait_for("the service stream to start", || {
        streamer.requested().is_some()
    })
    .await;
    assert_eq!(
        streamer.requested().and_then(|(_, options)| options.until),
        None
    );
}

/// Go: `TestHandleServiceLogsStart_RefusesAnUnreadableUntil`
#[tokio::test]
async fn handle_service_logs_start_refuses_an_unreadable_until() {
    let streamer = Arc::new(ServiceStreamer::default());
    let frames = serve(&sessions(&streamer), &service_logs_request("yesterday")).await;
    let result = only_result(&frames);
    assert_eq!(result.status, ActionStatus::Failure);
    assert_eq!(
        result.error.map(|error| error.message).as_deref(),
        Some("invalid service logs start params: until must be RFC3339")
    );
    tokio::task::yield_now().await;
    assert!(streamer.requested().is_none(), "a stream read as unbounded");
}

/// A malformed `agentlogs.start` or `terminal.start` is refused outright, in Go's words.
#[tokio::test]
async fn malformed_starts_are_refused() {
    let streamer = Arc::new(ServiceStreamer::default());
    let sessions = sessions(&streamer);
    let cases = [
        (
            request(ActionType::AgentLogsStart, &[]),
            "invalid agent logs start params",
        ),
        (
            request(
                ActionType::AgentLogsStart,
                &[("start", r#"{"streamId":"","tail":0}"#)],
            ),
            "invalid agent logs start params",
        ),
        (
            request(
                ActionType::AgentLogsStart,
                &[("start", r#"{"streamId":"s","tail":-1}"#)],
            ),
            "invalid agent logs start params",
        ),
        (
            request(
                ActionType::TerminalStart,
                &[("session_id", "s"), ("start", "{")],
            ),
            "invalid terminal start params",
        ),
    ];
    for (start, message) in cases {
        let result = only_result(&serve(&sessions, &start).await);
        assert_eq!(result.status, ActionStatus::Failure, "{start:?}");
        assert_eq!(
            result.error.map(|error| error.message).as_deref(),
            Some(message)
        );
    }
    // An agent without a ring answers the start, then ends the stream saying why.
    let frames = serve(
        &sessions,
        &request(
            ActionType::AgentLogsStart,
            &[("start", r#"{"streamId":"s","tail":0}"#)],
        ),
    )
    .await;
    assert!(
        matches!(&frames[..], [Message::LogsEnd(end), Message::ActionResult(result)]
            if end.message == "this agent does not retain its logs"
                && result.status == ActionStatus::Success),
        "{frames:?}"
    );
}

/// Every other action is the executor's.
#[tokio::test]
async fn other_actions_are_the_executors() {
    let streamer = Arc::new(ServiceStreamer::default());
    let (outbound, sent) = Outbound::recording(None);
    let restart = request(ActionType::ContainerRestart, &[]);
    assert!(
        !sessions(&streamer)
            .serve(&CallContext::new(), &restart, &outbound)
            .await
    );
    assert!(sent.lock().expect("lock").is_empty());
}
