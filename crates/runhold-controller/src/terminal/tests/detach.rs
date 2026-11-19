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

//! Detaching (`detach_test.go`).

use std::time::Duration;

use super::attach::attach_params;
use super::{Harness, alice, detail_str, details_of, enabled_config, end_env, far};
use crate::terminal::{SessionState, reason};

/// Closing the tab detaches; the session runs on.
/// Go: `TestDetach_KeepsSessionAliveAndAudits`
#[tokio::test]
async fn detach_keeps_session_alive_and_audits() {
    let harness = Harness::new(enabled_config()).await;
    let attachment = harness.start_started(&alice()).await;
    harness
        .manager
        .detach(
            &attachment.session_id,
            &attachment.id,
            reason::CLIENT_DISCONNECTED,
        )
        .await;
    tokio::time::timeout(Duration::from_secs(3), attachment.aborted())
        .await
        .expect("the attachment was not aborted on detach");
    let sessions = harness.manager.sessions(far()).await;
    assert!(
        sessions.len() == 1 && sessions[0].state == SessionState::Detached,
        "{sessions:?}"
    );
    assert!(harness.hub.sink_registered(&attachment.session_id));
    harness.wait_for_audit("terminal.detach").await;
    let detach = harness
        .auditor
        .last_of("terminal.detach")
        .expect("a detach");
    assert_eq!(detail_str(&detach, "reason"), "client_disconnected");
}

/// Nobody can resume a session that never started, so a detach before it ends it, through a
/// stop the agent is asked for.
/// Go: `TestDetach_BeforeStartedEndsSession`
#[tokio::test]
async fn detach_before_started_ends_session() {
    let harness = Harness::new(enabled_config()).await;
    let attachment = harness.start(&alice()).await;
    harness
        .manager
        .detach(
            &attachment.session_id,
            &attachment.id,
            reason::CLIENT_DISCONNECTED,
        )
        .await;
    harness.wait_for_stop().await;
    harness.hub.deliver(
        &attachment.session_id,
        end_env(&attachment.session_id, "stopped", None),
    );
    harness.wait_for_no_sessions().await;
    harness.manager.close(far()).await.expect("Close");
    let end = harness.auditor.last_of("terminal.end").expect("an end");
    let details = details_of(&end);
    assert_eq!(details["reason"], "client_disconnected");
    assert_eq!(details["agentReportedStopped"], true);
}

/// A replaced connection's late cleanup does not detach whoever is attached now.
/// Go: `TestDetach_StaleAttachmentIsNoop`
#[tokio::test]
async fn detach_stale_attachment_is_noop() {
    let harness = Harness::new(enabled_config()).await;
    let first = harness.start_started(&alice()).await;
    harness
        .manager
        .detach(&first.session_id, &first.id, reason::SLOW_CLIENT)
        .await;
    let second = harness
        .manager
        .attach(&alice(), attach_params(&first.session_id, 80, 24))
        .await
        .expect("Attach");
    harness
        .manager
        .detach(&first.session_id, &first.id, reason::CLIENT_DISCONNECTED)
        .await;
    let sessions = harness.manager.sessions(far()).await;
    assert!(
        sessions.len() == 1 && sessions[0].state == SessionState::Attached,
        "{sessions:?}"
    );
    assert!(
        !second.is_aborted(),
        "a stale detach aborted the current one"
    );
}
