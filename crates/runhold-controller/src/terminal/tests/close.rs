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

//! The drain (`close_test.go`).

use std::sync::Arc;
use std::time::Duration;

use tokio::time::{Instant, timeout_at};

use super::{
    CONTAINER, HARNESS_ENDING, Harness, SHORT_ENDING, alice, await_entered, details_of,
    enabled_config, end_env, far, start_params, started_env,
};
use crate::audit::{Outcome, ProcessOutcome};
use crate::terminal::{CloseError, TerminalError, reason};

/// Every live session ends, every end is written, and all of it fits the budget.
/// Go: `TestClose_EndsEverySessionAndDrainsAudits`
#[tokio::test]
async fn close_ends_every_session_and_drains_audits() {
    let harness =
        Arc::new(Harness::with(enabled_config(), &["cont-b", "cont-c"], HARNESS_ENDING).await);
    let first = harness.start_started(&alice()).await;
    let second = harness.start_on(&alice(), "cont-b").await;
    harness.hub.deliver(
        &second.session_id,
        started_env(&second.session_id, "/bin/sh"),
    );
    let closing = {
        let harness = Arc::clone(&harness);
        tokio::spawn(async move { harness.manager.close(far()).await })
    };
    // The agents answer the stop, so the orderly path completes rather than timing out.
    for attachment in [&first, &second] {
        harness.hub.deliver(
            &attachment.session_id,
            end_env(&attachment.session_id, "stopped", None),
        );
    }
    tokio::time::timeout(Duration::from_secs(15), closing)
        .await
        .expect("Close did not return within its budget")
        .expect("the close task")
        .expect("Close");
    assert_eq!(harness.auditor.count_of("terminal.end"), 2);
    assert!(harness.manager.sessions(far()).await.is_empty());
}

/// Once closing, nothing new is accepted.
/// Go: `TestClose_RefusesNewWork`
#[tokio::test]
async fn close_refuses_new_work() {
    let harness = Harness::new(enabled_config()).await;
    harness.manager.close(far()).await.expect("Close");
    let result = harness
        .manager
        .start(&alice(), start_params(CONTAINER, ""))
        .await;
    assert!(
        matches!(result, Err(TerminalError::Closing)),
        "Start after Close: {result:?}"
    );
}

/// A session whose agent never answers the stop is closed on the controller's own account, and
/// the stop still reached the agent.
/// Go: `TestClose_UnansweredSessionStillEnds`
#[tokio::test]
async fn close_unanswered_session_still_ends() {
    let harness = Harness::with(enabled_config(), &[], SHORT_ENDING).await;
    let _attachment = harness.start_started(&alice()).await;
    harness.manager.close(far()).await.expect("Close");
    assert!(harness.stop_sent(), "no terminal.stop reached the agent");
    let end = harness
        .auditor
        .last_of("terminal.end")
        .unwrap_or_else(|| panic!("actions {:?}", harness.auditor.actions()));
    let details = details_of(&end);
    assert_eq!(details["reason"], "controller_shutdown");
    assert_ne!(details["agentReportedStopped"], true);
    assert_eq!(details["processOutcome"], "unknown");
    assert!(
        matches!(&end.outcome, Some(Outcome::Terminal(arm))
            if arm.process_outcome == Some(ProcessOutcome::Unknown)),
        "{:?}",
        end.outcome
    );
}

/// A close whose orderly phase used its whole share, with the audit drain stuck, still reports
/// the incomplete drain before the shutdown step cuts it at its deadline, and cancels the audit
/// and lifecycle tokens (finding 141).
#[tokio::test]
async fn close_reports_a_stuck_drain_before_the_step_is_cut() {
    let harness = Harness::with(enabled_config(), &[], HARNESS_ENDING).await;
    let attachment = harness.start_started(&alice()).await;
    let (entered, _release) = harness.auditor.hold_on("terminal.detach");
    harness
        .manager
        .detach(
            &attachment.session_id,
            &attachment.id,
            reason::CLIENT_DISCONNECTED,
        )
        .await;
    await_entered(&entered, "the held detach record").await;
    // The agent never answers the stop and its ending wait outlasts the orderly share, so the
    // drain starts late; the step cuts the close at the deadline, as `shutdown::run` does.
    let deadline = Instant::now() + Duration::from_millis(600);
    let closed = timeout_at(deadline, harness.manager.close(deadline)).await;
    assert_eq!(
        closed.ok(),
        Some(Err(CloseError)),
        "the close was cut before it reported"
    );
    assert!(harness.manager.inner.audit_closed.is_cancelled());
    assert!(harness.manager.inner.lifecycle.is_cancelled());
}

/// A close the shutdown step drops in its orderly phase still cancels the audit and lifecycle
/// tokens, so no audit writer and no session outlives the shutdown (finding 141).
#[tokio::test]
async fn a_dropped_close_still_cancels_its_tokens() {
    let harness = Harness::with(enabled_config(), &[], HARNESS_ENDING).await;
    let _attachment = harness.start_started(&alice()).await;
    let cut = Instant::now() + Duration::from_millis(100);
    let closed = timeout_at(cut, harness.manager.close(far())).await;
    assert!(
        closed.is_err(),
        "the close finished within its cut: {closed:?}"
    );
    assert!(harness.manager.inner.audit_closed.is_cancelled());
    assert!(harness.manager.inner.lifecycle.is_cancelled());
}
