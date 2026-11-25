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

//! What a session sends its agent (`frames.go`): the outbound queue the actor fills and the one
//! task that drains it into the hub, so a blocked send stalls this session's queue and nothing
//! else, neither the actor nor another session.

use std::collections::VecDeque;
use std::sync::{Arc, Mutex, MutexGuard, PoisonError};

use runhold_protocol::wire::{Envelope, MessageType, TerminalInputPayload, TerminalResizePayload};
use service_kit::tokio_util::sync::CancellationToken;
use tokio::sync::Notify;

use super::super::{AgentHub, TerminalError, envelopes};
use super::{Session, State};

/// How many input and resize envelopes may wait for the agent (`outboundQueueSize`): a burst of
/// typing while the agent's socket is briefly busy, and no more, so a saturated socket is
/// reported rather than absorbed.
const OUTBOUND_QUEUE_SIZE: usize = 256;

/// One queued envelope (`outboundEnvelope`). `generation` ties it to the attachment that produced
/// it, so a replacement can purge what the previous one had not sent; a stop carries 0 and
/// belongs to the session. `cancel` is what the sender rechecks before sending.
struct Entry {
    envelope: Envelope,
    generation: u64,
    cancel: CancellationToken,
}

/// The session's outbound queue: the actor pushes, the sender pops one at a time.
#[derive(Default)]
pub(in crate::terminal) struct Outbound {
    queue: Mutex<VecDeque<Entry>>,
    ready: Notify,
}

impl Outbound {
    /// Every critical section is one queue operation, so a poisoned lock is still consistent.
    fn queue(&self) -> MutexGuard<'_, VecDeque<Entry>> {
        self.queue.lock().unwrap_or_else(PoisonError::into_inner)
    }

    fn pop(&self) -> Option<Entry> {
        self.queue().pop_front()
    }
}

/// The one task allowed to hand a session's envelopes to the hub (`runSender`).
pub(in crate::terminal) struct Sender {
    pub(in crate::terminal) outbound: Arc<Outbound>,
    pub(in crate::terminal) hub: Arc<dyn AgentHub>,
    pub(in crate::terminal) agent_id: String,
    /// Cancelled as the actor exits; without it the sender, and the session's output ring with
    /// it, would stay alive for the life of the process.
    pub(in crate::terminal) ended: CancellationToken,
    pub(in crate::terminal) lifecycle: CancellationToken,
}

impl Sender {
    pub(in crate::terminal) async fn run(self) {
        loop {
            while let Some(entry) = self.outbound.pop() {
                // Rechecked here and not only at enqueue: an attachment can be replaced while
                // its envelope waits, and that is exactly the input that must not land.
                if !entry.cancel.is_cancelled() {
                    let _ = self
                        .hub
                        .send_wait(&entry.cancel, &self.agent_id, entry.envelope)
                        .await;
                }
                if self.ended.is_cancelled() || self.lifecycle.is_cancelled() {
                    return;
                }
            }
            tokio::select! {
                () = self.outbound.ready.notified() => {}
                () = self.ended.cancelled() => return,
                () = self.lifecycle.cancelled() => return,
            }
        }
    }
}

impl Session {
    /// Puts a `terminal.stop` at the head of the queue (`enqueueStop`): what is ahead of it is
    /// typing for a session that is over.
    pub(super) fn enqueue_stop(&mut self) {
        let Ok(envelope) = envelopes::stop(&self.facts.id, self.now()) else {
            return;
        };
        // Deliberately not the ops token: the close cancels that before it ends the sessions,
        // and a stop queued under it would be dropped by the sender's recheck, so shutdown would
        // forget every session without asking an agent to end it. The lifecycle is cancelled
        // only as the final forced cleanup.
        self.outbound.queue().push_front(Entry {
            envelope,
            generation: 0,
            cancel: self.mgr.lifecycle.clone(),
        });
        self.outbound.ready.notify_one();
    }

    /// Adds an envelope for the current attachment's generation (`enqueue`).
    fn enqueue(&self, envelope: Envelope) -> Result<(), TerminalError> {
        let cancel = match (&self.attachment, &self.generation_token) {
            (Some(_), Some(token)) => token.clone(),
            _ => self.mgr.ops.clone(),
        };
        let mut queue = self.outbound.queue();
        if queue.len() >= OUTBOUND_QUEUE_SIZE {
            return Err(TerminalError::OutboundFull);
        }
        queue.push_back(Entry {
            envelope,
            generation: self.generation,
            cancel,
        });
        drop(queue);
        self.outbound.ready.notify_one();
        Ok(())
    }

    /// Drops what the outgoing attachment queued and the sender has not taken
    /// (`purgeGeneration`). Input admitted before a replacement may still reach the agent; input
    /// ordered after it cannot. Absolute prevention would need fencing on the agent.
    pub(super) fn purge_generation(&self, generation: u64) {
        self.outbound
            .queue()
            .retain(|entry| entry.generation != generation);
    }

    /// Cancels the current attachment's token, so its send in flight stops too
    /// (`cancelGeneration`).
    pub(super) fn cancel_generation(&mut self) {
        if let Some(token) = self.generation_token.take() {
            token.cancel();
        }
    }

    /// Whether `attachment_id` may still speak for the session: it is the current attachment,
    /// and the session is not ending.
    fn check_current(&self, attachment_id: &str) -> Result<(), TerminalError> {
        if self
            .attachment
            .as_ref()
            .is_none_or(|attachment| attachment.id != attachment_id)
        {
            return Err(TerminalError::StaleAttachment);
        }
        if matches!(self.state, State::Ending | State::Ended) {
            return Err(TerminalError::SessionEnding);
        }
        Ok(())
    }

    /// Queues stdin (`onInput`). Idle is measured from admitted stdin only: output does not
    /// reset it (a session running `top` unattended is idle in every sense that matters), and
    /// neither does a resize.
    pub(super) fn on_input(
        &mut self,
        attachment_id: &str,
        data: Option<Vec<u8>>,
    ) -> Result<(), TerminalError> {
        self.check_current(attachment_id)?;
        let envelope = envelopes::frame(
            MessageType::TerminalInput,
            &TerminalInputPayload {
                session_id: self.facts.id.clone(),
                data,
            },
            self.now(),
        )
        .map_err(|error| TerminalError::Build(error.to_string()))?;
        self.enqueue(envelope)?;
        self.last_input = tokio::time::Instant::now();
        self.last_input_at = self.now();
        self.timers.reset_idle();
        Ok(())
    }

    /// Queues a TTY size (`onResize`).
    pub(super) fn on_resize(
        &mut self,
        attachment_id: &str,
        cols: u16,
        rows: u16,
    ) -> Result<(), TerminalError> {
        self.check_current(attachment_id)?;
        self.enqueue(self.resize_envelope(cols, rows)?)
    }

    fn resize_envelope(&self, cols: u16, rows: u16) -> Result<Envelope, TerminalError> {
        envelopes::frame(
            MessageType::TerminalResize,
            &TerminalResizePayload {
                session_id: self.facts.id.clone(),
                cols,
                rows,
            },
            self.now(),
        )
        .map_err(|error| TerminalError::Build(error.to_string()))
    }

    /// Sends the size twice, a row off and then right (`nudgeResize`): a full-screen program
    /// redraws only when told the terminal changed, and after a re-attach the size it is told is
    /// the size it had, so the nudge makes a change it reacts to.
    pub(super) fn nudge_resize(&self, cols: u16, rows: u16) {
        if cols == 0 || rows == 0 {
            return;
        }
        let nudged = if rows == u16::MAX { rows - 1 } else { rows + 1 };
        for size in [nudged, rows] {
            let Ok(envelope) = self.resize_envelope(cols, size) else {
                return;
            };
            if self.enqueue(envelope).is_err() {
                return;
            }
        }
    }
}
