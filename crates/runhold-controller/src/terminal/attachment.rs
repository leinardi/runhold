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

//! One browser connection's handle on a session (`attachment.go`, `frames.go`).
//!
//! Exactly one attachment is live at a time; the session outlives all of them. Three signals,
//! distinct on purpose: [`Attachment::notified`] says something is available, so the writer
//! polls until nothing is; [`Attachment::aborted`] says stop writing now and close the socket,
//! the only one that interrupts a write in flight; [`Attachment::writer_done`] is the writer
//! telling the actor its loop returned, which a forced close waits for.

use std::collections::VecDeque;
use std::sync::atomic::{AtomicU64, Ordering};
use std::sync::{Arc, Mutex, MutexGuard, PoisonError};

use runhold_protocol::wire::TerminalShellProbe;
use service_kit::tokio_util::sync::CancellationToken;
use tokio::sync::{Notify, mpsc};

use super::output_log::OutputLog;

/// One browser-facing message (`Frame`); the WebSocket handler owns its JSON shape.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Frame {
    /// The agent reported the session started; always first on a starting attachment.
    Started {
        /// The session.
        session_id: String,
        /// The shell the agent resolved.
        shell: String,
        /// The agent's shell probe trace.
        tried: Vec<TerminalShellProbe>,
        /// The browser asked for its own command.
        custom: bool,
        /// `terminal.max_idle` in milliseconds; 0 when none.
        idle_timeout_ms: i64,
    },
    /// A re-attach was admitted; always first on a resumed attachment.
    Attached {
        /// The session.
        session_id: String,
        /// The shell the agent resolved.
        shell: String,
        /// The agent's shell probe trace.
        tried: Vec<TerminalShellProbe>,
        /// The browser asked for its own command.
        custom: bool,
        /// `terminal.max_idle` in milliseconds; 0 when none.
        idle_timeout_ms: i64,
        /// Output older than the replay ring was dropped.
        replay_truncated: bool,
    },
    /// Output; acknowledge `offset` once it reached the socket.
    Output {
        /// The bytes.
        data: Vec<u8>,
        /// The log offset read through.
        offset: u64,
    },
    /// The session, or this attachment, is over.
    Exit {
        /// Why.
        reason: String,
        /// The session.
        session_id: String,
        /// The process's exit code, when one was reported.
        exit_code: Option<i64>,
    },
    /// The agent classified a failure: nothing ran, so there is no exit to report.
    Error {
        /// The agent's code.
        code: String,
        /// Its detail.
        message: String,
        /// The probe trace of a `shell_not_found`.
        tried: Vec<TerminalShellProbe>,
        /// The session.
        session_id: String,
    },
}

/// What the attachment's reader has not read yet.
#[derive(Debug, Default)]
struct Pending {
    /// The frame before everything else (started or attached).
    first: Option<Frame>,
    /// Control frames at the offsets they happened at.
    controls: VecDeque<(u64, Frame)>,
    /// The reader's position in the output log.
    cursor: u64,
}

/// The shared half of an attachment (`attachment`): the actor records control frames and reads
/// `acked`; the reader polls and acknowledges.
#[derive(Debug)]
pub(crate) struct AttachmentState {
    pub(super) id: String,
    pub(super) generation: u64,
    pending: Mutex<Pending>,
    /// The offset the reader actually wrote to its socket. It starts at the replay cursor: the
    /// reader is not behind before it wrote anything.
    acked: AtomicU64,
    notify: Notify,
    abort: CancellationToken,
}

impl AttachmentState {
    /// The reader state for one connection, its cursor at `replay_from`: the oldest byte held for
    /// a re-attach, the current end for a fresh start (`newAttachment`).
    pub(super) fn new(id: String, generation: u64, replay_from: u64) -> Self {
        Self {
            id,
            generation,
            pending: Mutex::new(Pending {
                cursor: replay_from,
                ..Pending::default()
            }),
            acked: AtomicU64::new(replay_from),
            notify: Notify::new(),
            abort: CancellationToken::new(),
        }
    }

    fn pending(&self) -> MutexGuard<'_, Pending> {
        self.pending.lock().unwrap_or_else(PoisonError::into_inner)
    }

    /// Wakes the reader; a wake already pending says everything a second would (`signal`).
    pub(super) fn signal(&self) {
        self.notify.notify_one();
    }

    /// Ends the attachment's writing; idempotent (`abortNow`).
    pub(super) fn abort_now(&self) {
        self.abort.cancel();
    }

    /// The offset the reader wrote through.
    pub(super) fn acked(&self) -> u64 {
        self.acked.load(Ordering::SeqCst)
    }

    /// Records the frame that precedes everything else (`pushFirst`).
    pub(super) fn push_first(&self, frame: Frame) {
        self.pending().first = Some(frame);
        self.signal();
    }

    /// Records a control frame at the offset it happened at (`pushControl`).
    pub(super) fn push_control(&self, offset: u64, frame: Frame) {
        self.pending().controls.push_back((offset, frame));
        self.signal();
    }

    /// The next frame, or `None` when there is nothing to send yet (`poll`). The order is fixed:
    /// the first frame, then output strictly below the next control's offset, then that control.
    /// An exit recorded before the session ever started has no first frame before it, which is
    /// how a start failure reaches the browser as its only frame.
    fn poll(&self, log: &OutputLog) -> Option<Frame> {
        let mut pending = self.pending();
        if let Some(first) = pending.first.take() {
            return Some(first);
        }
        let limit = pending.controls.front().map(|(offset, _)| *offset);
        if let Some(output) = poll_output(&mut pending.cursor, log, limit) {
            return Some(output);
        }
        match limit {
            Some(offset) if pending.cursor >= offset => {
                pending.controls.pop_front().map(|(_, frame)| frame)
            }
            Some(_) | None => None,
        }
    }
}

/// Output from `cursor` below `limit`, when a control waits there (`pollOutput`). A reader that
/// fell out of the ring gets nothing: advancing would serve the wrong bytes, and the actor's own
/// check is about to detach it.
fn poll_output(cursor: &mut u64, log: &OutputLog, limit: Option<u64>) -> Option<Frame> {
    let (mut data, mut next) = log.read_from(*cursor).ok()?;
    if let Some(limit) = limit
        && next > limit
    {
        if limit <= *cursor {
            return None;
        }
        data.truncate(usize::try_from(limit - *cursor).unwrap_or_default());
        next = limit;
    }
    if data.is_empty() {
        return None;
    }
    *cursor = next;
    Some(Frame::Output { data, offset: next })
}

/// One browser WebSocket's handle on a session (`Attachment`).
#[derive(Debug, Clone)]
pub struct Attachment {
    /// The attachment.
    pub id: String,
    /// Its session.
    pub session_id: String,
    /// The agent the session runs on.
    pub agent_id: String,
    /// The shell; empty while the session starts, the started frame carries it then.
    pub shell: String,
    /// Output older than the replay ring was dropped.
    pub replay_truncated: bool,
    /// `terminal.max_idle` in milliseconds; 0 when none.
    pub idle_timeout_ms: i64,
    pub(super) state: Arc<AttachmentState>,
    pub(super) log: Arc<OutputLog>,
    pub(super) writer_done: mpsc::Sender<()>,
}

impl Attachment {
    /// Resolves once something may be available to [`Self::poll`].
    pub async fn notified(&self) {
        self.state.notify.notified().await;
    }

    /// Resolves once the attachment is aborted: the writer stops and closes the socket.
    pub async fn aborted(&self) {
        self.state.abort.cancelled().await;
    }

    /// Whether the attachment was aborted.
    #[must_use]
    pub fn is_aborted(&self) -> bool {
        self.state.abort.is_cancelled()
    }

    /// The token cancelled when the attachment is aborted.
    #[must_use]
    pub fn abort_token(&self) -> &CancellationToken {
        &self.state.abort
    }

    /// The next frame to write, or `None` when there is nothing yet.
    #[must_use]
    pub fn poll(&self) -> Option<Frame> {
        self.state.poll(&self.log)
    }

    /// Records that output through `offset` reached the socket; the actor detaches a reader
    /// that falls out of the ring by what it did not acknowledge.
    pub fn ack(&self, offset: u64) {
        self.state.acked.store(offset, Ordering::SeqCst);
    }

    /// Tells the actor the writer returned.
    pub fn writer_done(&self) {
        let _ = self.writer_done.try_send(());
    }
}
