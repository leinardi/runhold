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

//! The session's own clocks and the close budget (`manager_internal_test.go`).

use std::time::Duration;

use jiff::SignedDuration;
use tokio::time::Instant;

use super::{
    Harness, STARTUP_TIMEOUT, alice, await_frame, enabled_config, exit_reason, far, started_env,
};
use crate::config::Terminal;
use crate::terminal::shutdown::budgets;
use crate::terminal::timers::FORCED_CLOSE_WAIT;
use crate::terminal::{CLOSE_BUDGET, ENDING_TIMEOUT, Frame, Timing, reason};

const FRAME_WAIT: Duration = Duration::from_secs(3);

/// An agent that takes the start and never answers: the startup timeout ends the session,
/// through ending like every deliberate end.
/// Go: `TestManager_StartupTimeout`
#[tokio::test]
async fn manager_startup_timeout() {
    let harness = Harness::with_timing(
        enabled_config(),
        &[],
        Timing {
            startup: Duration::from_millis(50),
            ending: super::HARNESS_ENDING,
        },
    )
    .await;
    let attachment = harness.start(&alice()).await;
    let frame = await_frame(&attachment, FRAME_WAIT).await;
    assert_eq!(exit_reason(&frame), reason::START_TIMEOUT);
    harness.manager.close(far()).await.expect("Close");
    assert_eq!(
        harness.auditor.actions(),
        ["terminal.start", "terminal.end"]
    );
}

/// Idle is measured from admitted stdin: typing keeps a session alive, silence ends it.
/// Go: `TestManager_IdleTimeoutEndsSession`
#[tokio::test]
async fn manager_idle_timeout_ends_session() {
    let harness = Harness::new(Terminal {
        max_idle: SignedDuration::from_millis(80),
        ..enabled_config()
    })
    .await;
    let attachment = harness.start(&alice()).await;
    harness.hub.deliver(
        &attachment.session_id,
        started_env(&attachment.session_id, "/bin/sh"),
    );
    let started = await_frame(&attachment, FRAME_WAIT).await;
    assert!(matches!(started, Frame::Started { .. }), "{started:?}");
    for _ in 0..6 {
        tokio::time::sleep(Duration::from_millis(20)).await;
        harness
            .manager
            .input(&attachment.session_id, &attachment.id, Some(b"x".to_vec()))
            .await
            .expect("Input");
    }
    let frame = await_frame(&attachment, FRAME_WAIT).await;
    assert_eq!(exit_reason(&frame), reason::IDLE_TIMEOUT);
}

/// Zero disables the idle clock rather than expiring at once.
/// Go: `TestManager_MaxIdleZeroNeverFires`
#[tokio::test]
async fn manager_max_idle_zero_never_fires() {
    let harness = Harness::new(enabled_config()).await;
    let attachment = harness.start(&alice()).await;
    harness.hub.deliver(
        &attachment.session_id,
        started_env(&attachment.session_id, "/bin/sh"),
    );
    await_frame(&attachment, FRAME_WAIT).await;
    tokio::time::sleep(Duration::from_millis(200)).await;
    assert_eq!(harness.manager.sessions(far()).await.len(), 1);
}

/// The orderly share of the shutdown's budget holds an unanswered end: the whole end wait, then
/// the aborted writer's.
/// Go: `TestCloseBudget_OrderlyShareHoldsAnUnansweredEnd`
#[tokio::test]
async fn close_budget_orderly_share_holds_an_unanswered_end() {
    let (orderly, _) = budgets(Instant::now() + CLOSE_BUDGET);
    // A tick of the clock passes between the deadline and the split; Go's test has the same.
    assert!(
        orderly + Duration::from_millis(10) >= ENDING_TIMEOUT + FORCED_CLOSE_WAIT,
        "orderly {orderly:?}"
    );
}

/// The list reports the last input as an instant: a `Timestamp` has no zone, so Go's
/// UTC-location check holds by its type; what is left to check is that it is the session's.
/// Go: `TestManager_SessionInfoReportsLastInputInUTC`
#[tokio::test]
async fn manager_session_info_reports_last_input_in_utc() {
    let harness = Harness::with_timing(
        enabled_config(),
        &[],
        Timing {
            startup: STARTUP_TIMEOUT,
            ending: Duration::from_millis(50),
        },
    )
    .await;
    let _attachment = harness.start(&alice()).await;
    let sessions = harness.manager.sessions(far()).await;
    assert_eq!(sessions.len(), 1);
    assert!(sessions[0].last_input_at >= sessions[0].started_at);
}
