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

//! Re-attaching to a session (`attach_test.go`).

use std::sync::Arc;
use std::time::Duration;

use super::{
    Harness, alice, alice_via_token, await_exit, await_frame, bob, details_of, enabled_config,
    exit_reason, far, output_env,
};
use crate::terminal::{AttachParams, Frame, TerminalError, reason};

/// Attach parameters for `session_id` at `cols`x`rows`.
pub(super) fn attach_params(session_id: &str, cols: u16, rows: u16) -> AttachParams {
    AttachParams {
        session_id: session_id.to_owned(),
        cols,
        rows,
        ..AttachParams::default()
    }
}

/// Output that arrived while nobody looked is there when someone comes back.
/// Go: `TestAttach_ReplaysBufferedOutput`
#[tokio::test]
async fn attach_replays_buffered_output() {
    let harness = Harness::new(enabled_config()).await;
    let first = harness.start_started(&alice()).await;
    harness
        .manager
        .detach(&first.session_id, &first.id, reason::CLIENT_DISCONNECTED)
        .await;
    harness.hub.deliver(
        &first.session_id,
        output_env(&first.session_id, b"while-detached"),
    );
    let second = harness
        .manager
        .attach(&alice(), attach_params(&first.session_id, 80, 24))
        .await
        .expect("Attach");
    let attached = await_frame(&second, Duration::from_secs(3)).await;
    let Frame::Attached {
        replay_truncated, ..
    } = attached
    else {
        panic!("first frame {attached:?}, want attached");
    };
    assert!(!replay_truncated, "replayTruncated set well under the ring");
    let output = await_frame(&second, Duration::from_secs(3)).await;
    assert!(
        matches!(&output, Frame::Output { data, .. } if data == b"while-detached"),
        "replayed {output:?}"
    );
}

/// After a re-attach the size is told twice, a row off and then right, so a full-screen program
/// redraws.
/// Go: `TestAttach_NudgesResizeTwice`
#[tokio::test]
async fn attach_nudges_resize_twice() {
    let harness = Harness::new(enabled_config()).await;
    let first = harness.start_started(&alice()).await;
    harness
        .manager
        .detach(&first.session_id, &first.id, reason::CLIENT_DISCONNECTED)
        .await;
    harness
        .manager
        .attach(&alice(), attach_params(&first.session_id, 100, 40))
        .await
        .expect("Attach");
    assert_eq!(harness.wait_for_resize_rows(2).await, [41, 40]);
}

/// Nothing to attach to until the agent reports the shell.
/// Go: `TestAttach_StartingIsRefused`
#[tokio::test]
async fn attach_starting_is_refused() {
    let harness = Harness::new(enabled_config()).await;
    let attachment = harness.start(&alice()).await;
    let result = harness
        .manager
        .attach(&alice(), attach_params(&attachment.session_id, 0, 0))
        .await;
    assert!(
        matches!(result, Err(TerminalError::SessionStarting)),
        "Attach: {result:?}"
    );
}

/// Ownership is the (source, actor) pair.
/// Go: `TestAttach_OwnershipIsTheIdentityPair`
#[tokio::test]
async fn attach_ownership_is_the_identity_pair() {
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
    for identity in [bob(), alice_via_token()] {
        let result = harness
            .manager
            .attach(&identity, attach_params(&attachment.session_id, 0, 0))
            .await;
        assert!(
            matches!(result, Err(TerminalError::NotOwner)),
            "Attach as {identity:?}: {result:?}"
        );
    }
}

/// A live attachment is displaced only by the client holding it or by an explicit takeover.
/// Go: `TestAttach_LiveAttachmentNeedsTakeover`
#[tokio::test]
async fn attach_live_attachment_needs_takeover() {
    let harness = Harness::new(enabled_config()).await;
    let first = harness.start_started(&alice()).await;
    let session_id = first.session_id.clone();
    let result = harness
        .manager
        .attach(&alice(), attach_params(&session_id, 0, 0))
        .await;
    assert!(
        matches!(result, Err(TerminalError::AlreadyAttached)),
        "Attach: {result:?}"
    );

    let same = harness
        .manager
        .attach(
            &alice(),
            AttachParams {
                previous_attachment_id: first.id.clone(),
                ..attach_params(&session_id, 80, 24)
            },
        )
        .await
        .expect("same-client Attach");
    let attach = harness
        .auditor
        .last_of("terminal.attach")
        .expect("an attach");
    assert_eq!(details_of(&attach)["sameClient"], true);

    let result = harness
        .manager
        .attach(&alice(), attach_params(&session_id, 0, 0))
        .await;
    assert!(
        matches!(result, Err(TerminalError::AlreadyAttached)),
        "Attach: {result:?}"
    );
    let third = harness
        .manager
        .attach(
            &alice(),
            AttachParams {
                takeover: true,
                ..attach_params(&session_id, 80, 24)
            },
        )
        .await
        .expect("takeover Attach");
    assert_ne!(third.id, same.id, "takeover reused the displaced ID");
    let attach = harness
        .auditor
        .last_of("terminal.attach")
        .expect("an attach");
    assert_eq!(details_of(&attach)["superseded"], true);

    let (exit, _) = await_exit(&same).await;
    assert_eq!(exit_reason(&exit), "superseded");
    assert_eq!(harness.auditor.count_of("terminal.detach"), 0);
}

/// A browser that lost its socket comes back naming its attachment and is attached.
/// Go: `TestAttach_AfterAnOrdinaryDropIsAdmitted`
#[tokio::test]
async fn attach_after_an_ordinary_drop_is_admitted() {
    for why in [reason::CLIENT_DISCONNECTED, reason::READ_DEADLINE] {
        let harness = Harness::new(enabled_config()).await;
        let first = harness.start_started(&alice()).await;
        harness
            .manager
            .detach(&first.session_id, &first.id, why)
            .await;
        let second = harness
            .manager
            .attach(
                &alice(),
                AttachParams {
                    previous_attachment_id: first.id.clone(),
                    ..attach_params(&first.session_id, 80, 24)
                },
            )
            .await
            .unwrap_or_else(|error| panic!("Attach after {why}: {error}"));
        assert_ne!(second.id, first.id);
    }
}

/// The client coming back with the ID taken from it learns it was superseded.
/// Go: `TestAttach_PreviousAbortedReportsWhy`
#[tokio::test]
async fn attach_previous_aborted_reports_why() {
    let harness = Harness::new(enabled_config()).await;
    let first = harness.start_started(&alice()).await;
    harness
        .manager
        .attach(
            &alice(),
            AttachParams {
                takeover: true,
                ..attach_params(&first.session_id, 80, 24)
            },
        )
        .await
        .expect("takeover Attach");
    let result = harness
        .manager
        .attach(
            &alice(),
            AttachParams {
                previous_attachment_id: first.id.clone(),
                ..attach_params(&first.session_id, 0, 0)
            },
        )
        .await;
    assert!(
        matches!(&result, Err(TerminalError::PreviousAborted(why)) if why == "superseded"),
        "Attach: {result:?}"
    );
}

/// The replacement becomes real only once its record is written.
/// Go: `TestAttach_AuditFailureLeavesTheOldAttachment`
#[tokio::test]
async fn attach_audit_failure_leaves_the_old_attachment() {
    let harness = Harness::new(enabled_config()).await;
    let first = harness.start_started(&alice()).await;
    harness.auditor.fail_next("terminal.attach", 1);
    let takeover = AttachParams {
        takeover: true,
        ..attach_params(&first.session_id, 80, 24)
    };
    let result = harness.manager.attach(&alice(), takeover.clone()).await;
    assert!(result.is_err(), "Attach succeeded despite a failing audit");
    assert!(!first.is_aborted(), "a failed attach aborted the old one");
    harness
        .manager
        .attach(&alice(), takeover)
        .await
        .expect("Attach after a released reservation");
}

/// The browser is told when earlier output is gone.
/// Go: `TestAttach_ReplayTruncatedIsReported`
#[tokio::test]
async fn attach_replay_truncated_is_reported() {
    const CHUNK: usize = 64 * 1024;
    const CHUNKS: usize = 6;
    let harness = Harness::new(enabled_config()).await;
    let first = harness.start_started(&alice()).await;
    // Each chunk is read before the next is delivered: on one thread the actor would otherwise
    // take all six before the reader ran and detach it as slow, which Go's parallel reader
    // outran.
    let chunk = vec![0; CHUNK];
    for _ in 0..CHUNKS {
        harness
            .hub
            .deliver(&first.session_id, output_env(&first.session_id, &chunk));
        let mut read = 0;
        while read < CHUNK {
            if let Frame::Output { data, .. } = await_frame(&first, Duration::from_secs(5)).await {
                read += data.len();
            }
        }
    }
    harness
        .manager
        .detach(&first.session_id, &first.id, reason::CLIENT_DISCONNECTED)
        .await;
    let second = harness
        .manager
        .attach(&alice(), attach_params(&first.session_id, 80, 24))
        .await
        .expect("Attach");
    let attached = await_frame(&second, Duration::from_secs(3)).await;
    assert!(
        matches!(
            attached,
            Frame::Attached {
                replay_truncated: true,
                ..
            }
        ),
        "{attached:?}"
    );
}

/// An attach in the orderly-end window is refused, not admitted and shut at once.
/// Go: `TestAttach_ClosingIsRefused`
#[tokio::test]
async fn attach_closing_is_refused() {
    let harness = Arc::new(Harness::new(enabled_config()).await);
    let attachment = harness.start_started(&alice()).await;
    harness
        .manager
        .detach(
            &attachment.session_id,
            &attachment.id,
            reason::CLIENT_DISCONNECTED,
        )
        .await;
    let closing = {
        let harness = Arc::clone(&harness);
        tokio::spawn(async move { harness.manager.close(far()).await })
    };
    harness.wait_for_closing().await;
    let result = harness
        .manager
        .attach(&alice(), attach_params(&attachment.session_id, 80, 24))
        .await;
    assert!(
        matches!(
            result,
            Err(TerminalError::Closing
                | TerminalError::SessionNotFound
                | TerminalError::SessionEnding)
        ),
        "Attach: {result:?}"
    );
    closing.await.expect("the close task").expect("Close");
}
