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

//! Ending a session (`end_test.go`).

use std::time::Duration;

use runhold_protocol::wire::TERMINAL_END_BUDGET;

use super::{
    Harness, WAIT, alice, await_exit, details_of, enabled_config, end_env, exit_reason, far,
    is_stop,
};
use crate::hub::testing::wait_for;
use crate::terminal::{ENDING_TIMEOUT, TerminalError};

/// The least room the end wait leaves beyond the agent's own budget (`endTransitFloor`).
const END_TRANSIT_FLOOR: Duration = Duration::from_secs(3);

/// The controller waits for the agent's end well past the longest the agent takes to send it.
/// Go: `TestEnd_WaitOutlastsTheAgentsBudget`
#[test]
fn end_wait_outlasts_the_agents_budget() {
    assert!(
        ENDING_TIMEOUT >= TERMINAL_END_BUDGET + END_TRANSIT_FLOOR,
        "ending wait {ENDING_TIMEOUT:?}"
    );
}

/// A requested end records the reason asked for and whether the agent confirmed the stop.
/// Go: `TestEnd_AgentStoppedIsRecordedHonestly`
#[tokio::test]
async fn end_agent_stopped_is_recorded_honestly() {
    let harness = Harness::new(enabled_config()).await;
    let attachment = harness.start_started(&alice()).await;
    harness
        .manager
        .end(&alice(), &attachment.session_id)
        .await
        .expect("End");
    let (exit, _) = await_exit(&attachment).await;
    assert_eq!(exit_reason(&exit), "ended_by_operator");
    harness.hub.deliver(
        &attachment.session_id,
        end_env(&attachment.session_id, "stopped", None),
    );
    harness.wait_for_no_sessions().await;
    harness.manager.close(far()).await.expect("Close");
    let end = harness.auditor.last_of("terminal.end").expect("an end");
    let details = details_of(&end);
    assert_eq!(details["reason"], "ended_by_operator");
    assert_eq!(details["agentReportedStopped"], true);
}

/// The stop jumps the queue: what is ahead of it is typing for a session that is over.
/// Go: `TestEnd_StopIsEnqueuedAheadOfTypedInput`
#[tokio::test]
async fn end_stop_is_enqueued_ahead_of_typed_input() {
    let harness = Harness::new(enabled_config()).await;
    let release = harness.hub.block_send_waits();
    let attachment = harness.start_started(&alice()).await;
    for _ in 0..5 {
        let _ = harness
            .manager
            .input(&attachment.session_id, &attachment.id, Some(b"x".to_vec()))
            .await;
    }
    harness
        .manager
        .end(&alice(), &attachment.session_id)
        .await
        .expect("End");
    release.cancel();
    let mut stop_at = None;
    wait_for(WAIT, "the stop to reach the agent", || {
        stop_at = harness.hub.send_waits().iter().position(is_stop);
        stop_at.is_some()
    })
    .await;
    // One chunk was in the sender's hands when the stop was queued; nothing can recall it.
    assert!(
        stop_at.is_some_and(|index| index <= 1),
        "stop at {stop_at:?}"
    );
}

/// A session already ending cannot be ended again.
/// Go: `TestEnd_SecondEndIsRefused`
#[tokio::test]
async fn end_second_end_is_refused() {
    let harness = Harness::new(enabled_config()).await;
    let attachment = harness.start_started(&alice()).await;
    harness
        .manager
        .end(&alice(), &attachment.session_id)
        .await
        .expect("End");
    let result = harness.manager.end(&alice(), &attachment.session_id).await;
    assert!(
        matches!(
            result,
            Err(TerminalError::SessionEnding | TerminalError::SessionNotFound)
        ),
        "second End: {result:?}"
    );
}

/// Losing the node loses the session: resuming would be a lie.
/// Go: `TestEnd_AgentDisconnectEndsSession`
#[tokio::test]
async fn end_agent_disconnect_ends_session() {
    let harness = Harness::new(enabled_config()).await;
    let attachment = harness.start_started(&alice()).await;
    assert!(harness.hub.disconnect_agent(&attachment.session_id));
    let (exit, _) = await_exit(&attachment).await;
    assert_eq!(exit_reason(&exit), "agent_disconnected");
    harness.wait_for_no_sessions().await;
    harness.manager.close(far()).await.expect("Close");
    let end = harness.auditor.last_of("terminal.end").expect("an end");
    assert_eq!(details_of(&end)["reason"], "agent_disconnected");
}

/// A frame the hub dropped leaves a hole in the log, so the session ends, still asking the agent
/// to stop.
/// Go: `TestEnd_HubOverflowEndsWithControllerOverrun`
#[tokio::test]
async fn end_hub_overflow_ends_with_controller_overrun() {
    let harness = Harness::new(enabled_config()).await;
    let attachment = harness.start_started(&alice()).await;
    assert!(harness.hub.overflow_sink(&attachment.session_id));
    let (exit, _) = await_exit(&attachment).await;
    assert_eq!(exit_reason(&exit), "controller_overrun");
    harness.hub.deliver(
        &attachment.session_id,
        end_env(&attachment.session_id, "stopped", None),
    );
    harness.wait_for_no_sessions().await;
    harness.manager.close(far()).await.expect("Close");
    let end = harness.auditor.last_of("terminal.end").expect("an end");
    let details = details_of(&end);
    assert_eq!(details["reason"], "controller_overrun");
    assert_eq!(details["agentReportedStopped"], true);
}

/// The exec ending on its own while a stop was in flight: the agent's account wins, and the
/// request is still recorded.
/// Go: `TestEnd_AgentEofDuringEndingKeepsBothFacts`
#[tokio::test]
async fn end_agent_eof_during_ending_keeps_both_facts() {
    let harness = Harness::new(enabled_config()).await;
    let attachment = harness.start_started(&alice()).await;
    harness
        .manager
        .end(&alice(), &attachment.session_id)
        .await
        .expect("End");
    harness.hub.deliver(
        &attachment.session_id,
        end_env(&attachment.session_id, "eof", Some(0)),
    );
    harness.wait_for_no_sessions().await;
    harness.manager.close(far()).await.expect("Close");
    let end = harness.auditor.last_of("terminal.end").expect("an end");
    let details = details_of(&end);
    assert_eq!(details["reason"], "eof");
    assert_eq!(details["endRequested"], "ended_by_operator");
    assert_ne!(details["agentReportedStopped"], true);
}
