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

//! The records a session writes (`audit_test.go`).

use std::time::Duration;

use runhold_protocol::go_json::GoTime;
use runhold_protocol::wire::Envelope;
use runhold_protocol::wire::{MessageType, ProcessOutcome as WireOutcome, TerminalEndPayload};
use tokio::time::Instant;

use super::attach::attach_params;
use super::{
    CONTAINER, Harness, SHORT_ENDING, alice, await_exit, details_of, enabled_config, end_env, far,
    output_env,
};
use crate::audit::{
    AuditResult, EndReason, Event, Outcome, ProcessOutcome, TerminalEvent, TerminalOutcome,
};
use crate::config::Terminal;
use crate::terminal::{AttachParams, reason};

/// The terminal arm of `event`'s outcome.
fn terminal_of(event: &Event) -> &TerminalOutcome {
    match &event.outcome {
        Some(Outcome::Terminal(terminal)) => terminal,
        other => panic!("outcome {other:?}, want a terminal arm"),
    }
}

/// A slow write of an automatic record never holds up a frame from the node.
/// Go: `TestAudit_SlowAuditorNeverDelaysTheAgent`
#[tokio::test]
async fn audit_slow_auditor_never_delays_the_agent() {
    let harness = Harness::new(enabled_config()).await;
    let attachment = harness.start_started(&alice()).await;
    harness
        .auditor
        .sleep_on("terminal.detach", Duration::from_secs(1));
    harness
        .manager
        .detach(
            &attachment.session_id,
            &attachment.id,
            reason::CLIENT_DISCONNECTED,
        )
        .await;
    let start = Instant::now();
    harness.hub.deliver(
        &attachment.session_id,
        output_env(&attachment.session_id, b"still-flowing"),
    );
    assert!(start.elapsed() <= Duration::from_millis(500));
}

/// Nothing is lost when every write is slow and there are more records than the queue holds.
/// Go: `TestAudit_QueueSaturationLosesNothing`
#[tokio::test]
async fn audit_queue_saturation_loses_nothing() {
    const SESSIONS: usize = 30;
    let harness = Harness::new(Terminal {
        max_sessions: 40,
        max_sessions_per_owner: 40,
        max_sessions_per_agent: 40,
        ..enabled_config()
    })
    .await;
    for _ in 0..SESSIONS {
        let attachment = harness.start_started(&alice()).await;
        harness
            .manager
            .detach(
                &attachment.session_id,
                &attachment.id,
                reason::CLIENT_DISCONNECTED,
            )
            .await;
    }
    harness.manager.close(far()).await.expect("Close");
    assert_eq!(harness.auditor.count_of("terminal.detach"), SESSIONS);
    assert_eq!(harness.auditor.count_of("terminal.end"), SESSIONS);
}

/// The attach record says a takeover happened; the detach is its own event.
/// Go: `TestAudit_AttachDetachOutcomes`
#[tokio::test]
async fn audit_attach_detach_outcomes() {
    let harness = Harness::new(enabled_config()).await;
    let attachment = harness.start_started(&alice()).await;
    let second = harness
        .manager
        .attach(
            &alice(),
            AttachParams {
                takeover: true,
                ..attach_params(&attachment.session_id, 80, 24)
            },
        )
        .await
        .expect("Attach");
    harness.wait_for_audit("terminal.attach").await;
    let attach = harness
        .auditor
        .last_of("terminal.attach")
        .expect("an attach");
    let arm = terminal_of(&attach);
    assert_eq!(arm.event, TerminalEvent::Attach);
    assert!(arm.takeover, "{arm:?}");
    harness
        .manager
        .detach(
            &attachment.session_id,
            &second.id,
            reason::CLIENT_DISCONNECTED,
        )
        .await;
    harness.wait_for_audit("terminal.detach").await;
    let detach = harness
        .auditor
        .last_of("terminal.detach")
        .expect("a detach");
    assert_eq!(terminal_of(&detach).event, TerminalEvent::Detach);
}

/// The end says how long, why, and whether an exit code was reported; none is never a zero.
/// Go: `TestAudit_EndOutcome`
#[tokio::test]
async fn audit_end_outcome() {
    for exit_code in [None, Some(0)] {
        let harness = Harness::new(enabled_config()).await;
        let attachment = harness.start_started(&alice()).await;
        harness
            .manager
            .end(&alice(), &attachment.session_id)
            .await
            .expect("End");
        await_exit(&attachment).await;
        harness.hub.deliver(
            &attachment.session_id,
            end_env(&attachment.session_id, "stopped", exit_code),
        );
        harness.wait_for_no_sessions().await;
        harness.manager.close(far()).await.expect("Close");
        let end = harness.auditor.last_of("terminal.end").expect("an end");
        let arm = terminal_of(&end);
        assert_eq!(arm.event, TerminalEvent::End);
        assert!(arm.duration_ms >= 0);
        assert_eq!(arm.end_reason, Some(EndReason::EndedByOperator));
        assert_eq!(arm.exit_code, exit_code, "{exit_code:?}");
        assert!(end.outcome.as_ref().is_some_and(Outcome::is_valid));
    }
}

/// The request is a record of its own.
/// Go: `TestAudit_EndRequestedOutcome`
#[tokio::test]
async fn audit_end_requested_outcome() {
    let harness = Harness::new(enabled_config()).await;
    let attachment = harness.start_started(&alice()).await;
    harness
        .manager
        .record_end_request(&alice(), &attachment.session_id, AuditResult::Success, None)
        .await
        .expect("RecordEndRequest");
    let event = harness
        .auditor
        .last_of("terminal.end_requested")
        .expect("an end_requested");
    assert_eq!(terminal_of(&event).event, TerminalEvent::EndRequested);
}

/// Every record is filed under the container's name as well as its ID.
/// Go: `TestAudit_EveryEventNamesTheContainer`
#[tokio::test]
async fn audit_every_event_names_the_container() {
    let harness = Harness::new(enabled_config()).await;
    let attachment = harness.start_started(&alice()).await;
    let second = harness
        .manager
        .attach(
            &alice(),
            AttachParams {
                takeover: true,
                ..attach_params(&attachment.session_id, 80, 24)
            },
        )
        .await
        .expect("Attach");
    harness
        .manager
        .detach(
            &attachment.session_id,
            &second.id,
            reason::CLIENT_DISCONNECTED,
        )
        .await;
    harness
        .manager
        .record_end_request(&alice(), &attachment.session_id, AuditResult::Success, None)
        .await
        .expect("RecordEndRequest");
    harness.manager.close(far()).await.expect("Close");
    for action in [
        "terminal.start",
        "terminal.attach",
        "terminal.detach",
        "terminal.end_requested",
        "terminal.end",
    ] {
        let event = harness
            .auditor
            .last_of(action)
            .unwrap_or_else(|| panic!("no {action} recorded"));
        assert_eq!(event.target_name, format!("{CONTAINER}-name"), "{action}");
    }
}

/// The end says what the agent said became of the process; an older agent's silence is
/// unknown.
/// Go: `TestAudit_EndRecordsTheProcessOutcome`
#[tokio::test]
async fn audit_end_records_the_process_outcome() {
    for (reported, want) in [
        (WireOutcome::default(), ProcessOutcome::Unknown),
        (WireOutcome::Exited, ProcessOutcome::Exited),
        (WireOutcome::Running, ProcessOutcome::Running),
    ] {
        let harness = Harness::new(enabled_config()).await;
        let attachment = harness.start_started(&alice()).await;
        harness
            .manager
            .end(&alice(), &attachment.session_id)
            .await
            .expect("End");
        await_exit(&attachment).await;
        let end = Envelope::new(
            MessageType::TerminalEnd,
            String::new(),
            GoTime::utc(jiff::Timestamp::UNIX_EPOCH),
            &TerminalEndPayload {
                session_id: attachment.session_id.clone(),
                reason: "stopped".to_owned(),
                process_outcome: reported,
                ..TerminalEndPayload::default()
            },
        )
        .expect("an end envelope");
        harness.hub.deliver(&attachment.session_id, end);
        harness.wait_for_no_sessions().await;
        harness.manager.close(far()).await.expect("Close");
        let end = harness.auditor.last_of("terminal.end").expect("an end");
        assert_eq!(terminal_of(&end).process_outcome, Some(want));
        assert_eq!(details_of(&end)["processOutcome"], want.as_str());
    }
}

/// An end the agent never answers is closed on the controller's own account: unknown.
/// Go: `TestAudit_EndWaitExpiryRecordsUnknown`
#[tokio::test]
async fn audit_end_wait_expiry_records_unknown() {
    let harness = Harness::with(enabled_config(), &[], SHORT_ENDING).await;
    let attachment = harness.start_started(&alice()).await;
    harness
        .manager
        .end(&alice(), &attachment.session_id)
        .await
        .expect("End");
    harness.wait_for_no_sessions().await;
    harness.manager.close(far()).await.expect("Close");
    let end = harness.auditor.last_of("terminal.end").expect("an end");
    assert_eq!(
        terminal_of(&end).process_outcome,
        Some(ProcessOutcome::Unknown)
    );
}
