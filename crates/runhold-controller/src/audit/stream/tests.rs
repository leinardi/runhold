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
use super::*;
use crate::audit::tests::event;
use crate::audit::{
    ErrorCode, ReasonOutcome, ReasonPhase, ReasonSlug, TerminalEvent, TerminalOutcome,
};

fn terminal_start(custom: bool, node: &str) -> Outcome {
    Outcome::Terminal(TerminalOutcome {
        event: TerminalEvent::Start,
        node: node.to_owned(),
        custom,
        takeover: false,
        duration_ms: 0,
        exit_code: None,
        end_reason: None,
        process_outcome: None,
    })
}

/// An outcome Rust's types can hold that does not validate: Go's prose error code cannot be
/// built, so its counterpart is a registry host holding a credential.
fn invalid_outcome() -> Outcome {
    Outcome::Reason(ReasonOutcome {
        phase: ReasonPhase::Policy,
        reason: ReasonSlug::AuthFailed,
        registry_host: "connect tcp://user:secret@host:2376 failed".to_owned(),
    })
}

/// Go: `TestNewStreamEvent_OmitsPrevState`
#[test]
fn new_stream_event_omits_prev_state() {
    let mut source = event("terminal.start");
    source.operation_id = "op-1".to_owned();
    source.prev_state = r#"{"cmd":"mysql -psecret"}"#.to_owned();
    let encoded = serde_json::to_string(&StreamEvent::new(&source)).unwrap();
    assert!(!encoded.to_lowercase().contains("prevstate"), "{encoded}");
    assert!(!encoded.contains("mysql -psecret"), "{encoded}");
}

/// Go: `TestNewStreamEvent_DropsInvalidOutcome`
#[test]
fn new_stream_event_drops_invalid_outcome() {
    let mut invalid = event("container.restart");
    invalid.outcome = Some(invalid_outcome());
    assert_eq!(StreamEvent::new(&invalid).outcome, None);

    // A terminal outcome is carried, unlike on the sink path: it names no command, and the
    // console renders every Activity row from it.
    let mut terminal = event("terminal.start");
    terminal.outcome = Some(terminal_start(false, "pollux"));
    assert!(StreamEvent::new(&terminal).outcome.is_some());
}

/// Go: `TestNewStreamEvent_RedactsURLUserinfo`
#[test]
fn new_stream_event_redacts_url_userinfo() {
    let mut source = event("container.restart");
    source.error_details =
        "Cannot connect to the Docker daemon at tcp://user:secret@host:2376".to_owned();
    let payload = StreamEvent::new(&source);
    assert!(
        !payload.error_details.contains("secret"),
        "{}",
        payload.error_details
    );
    assert!(
        payload.error_details.contains("tcp://***@host:2376"),
        "{}",
        payload.error_details
    );
}

/// Go: `TestNewStreamEvent_TerminalOutcomeCarriesNoCommand`
#[test]
fn new_stream_event_terminal_outcome_carries_no_command() {
    let mut source = event("terminal.start");
    source.operation_id = "op-terminal".to_owned();
    source.prev_state = r#"{"cmd":"mysql -phunter2","shell":"/bin/bash,/bin/sh"}"#.to_owned();
    source.outcome = Some(terminal_start(true, ""));
    let encoded = serde_json::to_string(&StreamEvent::new(&source)).unwrap();
    for forbidden in ["mysql -phunter2", "hunter2", "/bin/bash", "/bin/sh"] {
        assert!(
            !encoded.contains(forbidden),
            "{encoded} carries {forbidden}"
        );
    }
    assert!(encoded.contains(r#""custom":true"#), "{encoded}");
}

/// Go: `TestNewSinkPayload_RedactsURLUserinfo`
#[test]
fn new_sink_payload_redacts_url_userinfo() {
    let mut source = event("container.restart");
    source.error_details =
        "Cannot connect to the Docker daemon at tcp://user:secret@host:2376".to_owned();
    let payload = SinkPayload::new(&source);
    assert!(
        !payload.error_details.contains("secret"),
        "{}",
        payload.error_details
    );
    assert!(
        payload.error_details.contains("tcp://***@host:2376"),
        "{}",
        payload.error_details
    );
}

/// Go: `TestNewSinkPayload_StripsTerminalOutcome`
#[test]
fn new_sink_payload_strips_terminal_outcome() {
    let mut terminal = event("terminal.start");
    terminal.outcome = Some(terminal_start(true, "pollux"));
    assert_eq!(SinkPayload::new(&terminal).outcome, None);

    // Every other action keeps its phrase.
    let mut removal = event("container.remove");
    removal.outcome = Some(Outcome::lifecycle(
        crate::audit::LifecycleOp::Remove,
        crate::audit::TargetType::Container,
        None,
        None,
    ));
    assert!(SinkPayload::new(&removal).outcome.is_some());
}

/// Go: `TestNewSinkPayload_DropsInvalidOutcome`
#[test]
fn new_sink_payload_drops_invalid_outcome() {
    let mut source = event("container.restart");
    source.outcome = Some(invalid_outcome());
    assert_eq!(SinkPayload::new(&source).outcome, None);
    source.outcome = Some(Outcome::error(ErrorCode::Timeout));
    assert!(SinkPayload::new(&source).outcome.is_some());
}

/// Go: `TestNewSinkPayload_RedactsTerminalContents`
#[test]
fn new_sink_payload_redacts_terminal_contents() {
    let mut terminal = event("terminal.start");
    terminal.prev_state = r#"{"cmd":"mysql -psecret"}"#.to_owned();
    terminal.error_details = "exec failed: mysql -psecret".to_owned();
    let payload = SinkPayload::new(&terminal);
    assert_eq!(payload.prev_state, "");
    assert_eq!(payload.error_details, "");

    // Every other event keeps its state for correlation.
    let mut service = event("service.restart");
    service.prev_state = "running".to_owned();
    assert_eq!(SinkPayload::new(&service).prev_state, "running");
}

/// Go: `TestNewSinkPayload_TerminalCommandNeverExported`
#[test]
fn new_sink_payload_terminal_command_never_exported() {
    let mut source = event("terminal.start");
    source.operation_id = "op-terminal".to_owned();
    source.target_type = crate::audit::TargetType::Container;
    source.target_id = "ctr-1".to_owned();
    source.prev_state = r#"{"cmd":"mysql -phunter2","shell":"/bin/bash,/bin/sh"}"#.to_owned();
    source.outcome = Some(terminal_start(true, ""));
    let encoded = serde_json::to_string(&SinkPayload::new(&source)).unwrap();
    for forbidden in ["mysql -phunter2", "hunter2", "/bin/bash", "/bin/sh"] {
        assert!(
            !encoded.contains(forbidden),
            "{encoded} carries {forbidden}"
        );
    }
}

/// The browser projection is Go's `json.Marshal` of `StreamEvent`: its fields in Go's order, the
/// empty optional ones left out, the times in RFC 3339 with nanoseconds trimmed. The expected
/// bytes are a Go run's (`target/portgen-phase6/audit_stream_zz_portgen_test.go`).
#[test]
fn the_stream_event_is_written_as_go_writes_it() {
    let mut source = event("service.restart");
    source.operation_id = "op-1".to_owned();
    source.actor = "admin".to_owned();
    source.target_id = "svc-1".to_owned();
    source.ended_at = Some("2026-11-19T10:00:01.5Z".parse().unwrap());
    source.outcome = Some(Outcome::error(ErrorCode::Timeout));
    assert_eq!(
        runhold_protocol::go_json::to_string(&StreamEvent::new(&source)).unwrap(),
        r#"{"operationId":"op-1","trigger":"manual","actor":"admin","targetType":"service","targetId":"svc-1","action":"service.restart","result":"success","outcome":{"kind":"error","error":{"code":"timeout"}},"startedAt":"2026-11-19T10:00:00Z","endedAt":"2026-11-19T10:00:01.5Z"}"#
    );
}
