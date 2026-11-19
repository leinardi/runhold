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

//! Stdin and resizes (`input_test.go`).

use std::time::Duration;

use runhold_protocol::wire::{MessageType, TerminalInputPayload};

use super::attach::attach_params;
use super::{Harness, WAIT, alice, enabled_config};
use crate::hub::testing::wait_for;
use crate::terminal::{AttachParams, TerminalError};

/// A takeover of the session started by `harness`'s first attachment.
fn takeover(session_id: &str) -> AttachParams {
    AttachParams {
        takeover: true,
        ..attach_params(session_id, 80, 24)
    }
}

/// A replaced connection cannot keep typing into the session it lost.
/// Go: `TestInput_StaleAttachmentIsRefused`
#[tokio::test]
async fn input_stale_attachment_is_refused() {
    let harness = Harness::new(enabled_config()).await;
    let first = harness.start_started(&alice()).await;
    harness
        .manager
        .attach(&alice(), takeover(&first.session_id))
        .await
        .expect("Attach");
    let input = harness
        .manager
        .input(&first.session_id, &first.id, Some(b"ls".to_vec()))
        .await;
    assert!(
        matches!(input, Err(TerminalError::StaleAttachment)),
        "Input: {input:?}"
    );
    let resize = harness
        .manager
        .resize(&first.session_id, &first.id, 100, 40)
        .await;
    assert!(
        matches!(resize, Err(TerminalError::StaleAttachment)),
        "Resize: {resize:?}"
    );
}

/// A saturated agent socket refuses the chunk rather than absorbing it.
/// Go: `TestInput_OutboundQueueFullIsReported`
#[tokio::test]
async fn input_outbound_queue_full_is_reported() {
    let harness = Harness::new(enabled_config()).await;
    let release = harness.hub.block_send_waits();
    let _release_on_return = release.drop_guard();
    let attachment = harness.start_started(&alice()).await;
    // 256 queued plus the one the sender holds; the next has nowhere to go.
    let mut last = Ok(());
    for _ in 0..300 {
        last = harness
            .manager
            .input(&attachment.session_id, &attachment.id, Some(b"x".to_vec()))
            .await;
        if last.is_err() {
            break;
        }
    }
    assert!(
        matches!(last, Err(TerminalError::OutboundFull)),
        "Input: {last:?}"
    );
}

/// Input admitted before a replacement still reaches the agent.
/// Go: `TestInput_AdmittedBeforeReplacementIsStillDelivered`
#[tokio::test]
async fn input_admitted_before_replacement_is_still_delivered() {
    let harness = Harness::new(enabled_config()).await;
    let first = harness.start_started(&alice()).await;
    harness
        .manager
        .input(&first.session_id, &first.id, Some(b"early".to_vec()))
        .await
        .expect("Input");
    wait_for(WAIT, "the first input to reach the agent", || {
        !harness.hub.send_waits().is_empty()
    })
    .await;
    harness
        .manager
        .attach(&alice(), takeover(&first.session_id))
        .await
        .expect("Attach");
    harness.wait_for_input("early").await;
}

/// What a displaced attachment queued and the sender had not taken never reaches the agent.
/// Go: `TestInput_QueuedForAnOldGenerationIsPurged`
#[tokio::test]
async fn input_queued_for_an_old_generation_is_purged() {
    let harness = Harness::new(enabled_config()).await;
    let release = harness.hub.block_send_waits();
    let first = harness.start_started(&alice()).await;
    for _ in 0..5 {
        harness
            .manager
            .input(&first.session_id, &first.id, Some(b"stale".to_vec()))
            .await
            .expect("Input");
    }
    harness
        .manager
        .attach(&alice(), takeover(&first.session_id))
        .await
        .expect("Attach");
    release.cancel();
    tokio::time::sleep(Duration::from_millis(200)).await;
    let stale = harness
        .hub
        .send_waits()
        .iter()
        .filter(|envelope| envelope.message_type == MessageType::TerminalInput)
        .filter_map(|envelope| envelope.payload::<TerminalInputPayload>().ok())
        .filter(|payload| payload.data.as_deref() == Some(b"stale".as_slice()))
        .count();
    // At most the one the sender held when the replacement happened.
    assert!(stale <= 1, "stale inputs delivered: {stale}");
}
