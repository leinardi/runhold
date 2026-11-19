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

//! A reader that falls behind (`slow_client_test.go`).

use std::time::Duration;

use tokio::time::Instant;

use super::attach::attach_params;
use super::{Harness, alice, detail_str, enabled_config, far, output_env};
use crate::terminal::{AttachParams, SessionState, TerminalError};

/// A reader that never acknowledges falls out of the ring and is detached, while the agent's
/// frames keep flowing.
/// Go: `TestSlowClient_DetachesWithoutStallingTheAgent`
#[tokio::test]
async fn slow_client_detaches_without_stalling_the_agent() {
    let harness = Harness::new(enabled_config()).await;
    let attachment = harness.start_started(&alice()).await;
    // 512 KiB through a 256 KiB ring, nothing acknowledged.
    let chunk = vec![0; 32 * 1024];
    for _ in 0..16 {
        let start = Instant::now();
        assert!(harness.hub.deliver(
            &attachment.session_id,
            output_env(&attachment.session_id, &chunk)
        ));
        assert!(
            start.elapsed() < Duration::from_secs(3),
            "delivering output blocked on a slow browser"
        );
    }
    tokio::time::timeout(Duration::from_secs(3), attachment.aborted())
        .await
        .expect("a reader that never acknowledged was not detached");
    let sessions = harness.manager.sessions(far()).await;
    assert!(
        sessions.len() == 1 && sessions[0].state == SessionState::Detached,
        "{sessions:?}"
    );
    harness.wait_for_audit("terminal.detach").await;
    let detach = harness
        .auditor
        .last_of("terminal.detach")
        .expect("a detach");
    assert_eq!(detail_str(&detach, "reason"), "slow_client");
    let result = harness
        .manager
        .attach(
            &alice(),
            AttachParams {
                previous_attachment_id: attachment.id.clone(),
                ..attach_params(&attachment.session_id, 0, 0)
            },
        )
        .await;
    assert!(
        matches!(&result, Err(TerminalError::PreviousAborted(why)) if why == "slow_client"),
        "Attach: {result:?}"
    );
}
