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

//! The order of a browser's frames (`ordering_test.go`).

use std::time::Duration;

use runhold_protocol::wire::ErrorCode;

use super::{
    Harness, alice, await_exit, await_frame, classified_end_env, enabled_config, end_env,
    exit_reason, output_env, started_env,
};
use crate::terminal::Frame;

const FRAME_WAIT: Duration = Duration::from_secs(3);

/// The browser sees started before any output.
/// Go: `TestOrdering_StartedPrecedesOutput`
#[tokio::test]
async fn ordering_started_precedes_output() {
    let harness = Harness::new(enabled_config()).await;
    let attachment = harness.start(&alice()).await;
    let session_id = &attachment.session_id;
    harness
        .hub
        .deliver(session_id, started_env(session_id, "/bin/bash"));
    harness
        .hub
        .deliver(session_id, output_env(session_id, b"hello"));
    let first = await_frame(&attachment, FRAME_WAIT).await;
    assert!(matches!(first, Frame::Started { .. }), "{first:?}");
    let second = await_frame(&attachment, FRAME_WAIT).await;
    assert!(
        matches!(&second, Frame::Output { data, .. } if data == b"hello"),
        "{second:?}"
    );
}

/// A session that dies before it started still tells the browser, with its only frame.
/// Go: `TestOrdering_ExitMayBeTheOnlyFrame`
#[tokio::test]
async fn ordering_exit_may_be_the_only_frame() {
    let harness = Harness::new(enabled_config()).await;
    let attachment = harness.start(&alice()).await;
    harness.hub.deliver(
        &attachment.session_id,
        end_env(&attachment.session_id, "eof", None),
    );
    let frame = await_frame(&attachment, FRAME_WAIT).await;
    assert_eq!(exit_reason(&frame), "eof");
}

/// A classified failure keeps its code: nothing ran, so it is an error, not an exit.
/// Go: `TestOrdering_ClassifiedFailureIsAnErrorFrame`
#[tokio::test]
async fn ordering_classified_failure_is_an_error_frame() {
    let harness = Harness::new(enabled_config()).await;
    let attachment = harness.start(&alice()).await;
    harness.hub.deliver(
        &attachment.session_id,
        classified_end_env(
            &attachment.session_id,
            "shell_not_found",
            ErrorCode::ShellNotFound,
            "no shell found",
        ),
    );
    let frame = await_frame(&attachment, FRAME_WAIT).await;
    assert!(
        matches!(&frame, Frame::Error { code, .. } if code == ErrorCode::ShellNotFound.as_str()),
        "{frame:?}"
    );
}

/// A normal end drains every byte before the exit, and tears nothing out from under the writer.
/// Go: `TestOrdering_NormalEndDrainsThroughEndOffset`
#[tokio::test]
async fn ordering_normal_end_drains_through_end_offset() {
    let harness = Harness::new(enabled_config()).await;
    let attachment = harness.start_started(&alice()).await;
    let session_id = &attachment.session_id;
    harness
        .hub
        .deliver(session_id, output_env(session_id, b"before-"));
    harness
        .hub
        .deliver(session_id, output_env(session_id, b"the-end"));
    harness
        .hub
        .deliver(session_id, end_env(session_id, "eof", None));
    let (exit, collected) = await_exit(&attachment).await;
    assert_eq!(collected, "before-the-end");
    assert_eq!(exit_reason(&exit), "eof");
    assert!(!attachment.is_aborted(), "aborted on a normal end");
}

/// A started arriving after the end began is recorded, never forwarded.
/// Go: `TestOrdering_LateStartedWhileEndingIsNotForwarded`
#[tokio::test]
async fn ordering_late_started_while_ending_is_not_forwarded() {
    let harness = Harness::new(enabled_config()).await;
    let attachment = harness.start(&alice()).await;
    harness
        .manager
        .end(&alice(), &attachment.session_id)
        .await
        .expect("End");
    harness.hub.deliver(
        &attachment.session_id,
        started_env(&attachment.session_id, "/bin/bash"),
    );
    let frame = await_frame(&attachment, FRAME_WAIT).await;
    assert_eq!(exit_reason(&frame), "ended_by_operator");
}
