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

//! A session's recent output, kept for replay on re-attach (`outputlog.go`).
//!
//! The log is memory only. It is never persisted, logged, audited, exported, served over REST or
//! published on the event bus: it holds PTY contents, which leave the controller only through an
//! authenticated owner's terminal WebSocket.

use std::sync::{Mutex, MutexGuard, PoisonError};

#[cfg(test)]
mod tests;

/// How much of a session's recent output is kept (`outputLogSize`): enough that a full-screen
/// program's last frame usually survives a reconnect, small enough that the controller-wide worst
/// case (`terminal.max_sessions` times this) stays bounded.
pub const OUTPUT_LOG_SIZE: usize = 256 * 1024;

/// The requested offset was already overwritten (`ErrOverrun`): the reader fell far enough behind
/// that the bytes it asked for are gone.
#[derive(Debug, Clone, Copy, PartialEq, Eq, thiserror::Error)]
#[error("terminal output log overrun")]
pub struct Overrun;

/// A fixed ring of a session's output, addressed by monotonic offsets into the session's whole
/// output stream (`outputLog`). One writer (the session's actor) and any number of readers, each
/// with its own cursor; the lock covers short copies only.
#[derive(Debug)]
pub struct OutputLog {
    ring: Mutex<Ring>,
}

#[derive(Debug)]
struct Ring {
    buf: Vec<u8>,
    /// The offset of the oldest byte still held.
    start: u64,
    /// The offset one past the newest.
    end: u64,
    /// Whether anything was ever dropped.
    truncated: bool,
}

impl Default for OutputLog {
    fn default() -> Self {
        Self::new()
    }
}

impl OutputLog {
    /// An empty log of [`OUTPUT_LOG_SIZE`] bytes.
    #[must_use]
    pub fn new() -> Self {
        Self::with_size(OUTPUT_LOG_SIZE)
    }

    fn with_size(size: usize) -> Self {
        Self {
            ring: Mutex::new(Ring {
                buf: vec![0; size],
                start: 0,
                end: 0,
                truncated: false,
            }),
        }
    }

    fn ring(&self) -> MutexGuard<'_, Ring> {
        // A panic inside a copy leaves the offsets as they were before it.
        self.ring.lock().unwrap_or_else(PoisonError::into_inner)
    }

    /// Adds `data`, dropping the oldest bytes to make room (`Append`). The offsets advance by the
    /// whole of `data` even when only its tail is kept, so a reader asking for a dropped offset is
    /// told [`Overrun`] rather than handed the wrong bytes.
    pub fn append(&self, data: &[u8]) {
        if data.is_empty() {
            return;
        }
        let mut ring = self.ring();
        let size = ring.buf.len();
        let kept = data.get(data.len().saturating_sub(size)..).unwrap_or(data);
        ring.end += data.len() as u64;
        let write_at = ring.end - kept.len() as u64;
        let index = usize::try_from(write_at % size as u64).unwrap_or_default();
        let first = kept.len().min(size - index);
        let (head, tail) = kept.split_at(first);
        if let Some(slot) = ring.buf.get_mut(index..index + first) {
            slot.copy_from_slice(head);
        }
        if let Some(slot) = ring.buf.get_mut(..tail.len()) {
            slot.copy_from_slice(tail);
        }
        if ring.end - ring.start > size as u64 {
            ring.start = ring.end - size as u64;
            ring.truncated = true;
        }
    }

    /// Everything from `offset` to the end, and the offset to ask for next (`ReadFrom`). An offset
    /// at or past the end yields nothing and `offset` itself.
    ///
    /// # Errors
    ///
    /// [`Overrun`] when `offset` is older than the oldest byte held.
    pub fn read_from(&self, offset: u64) -> Result<(Vec<u8>, u64), Overrun> {
        let ring = self.ring();
        if offset < ring.start {
            return Err(Overrun);
        }
        if offset >= ring.end {
            return Ok((Vec::new(), offset));
        }
        let size = ring.buf.len();
        let length = usize::try_from(ring.end - offset).unwrap_or_default();
        let index = usize::try_from(offset % size as u64).unwrap_or_default();
        let first = length.min(size - index);
        let mut out = Vec::with_capacity(length);
        out.extend_from_slice(ring.buf.get(index..index + first).unwrap_or_default());
        out.extend_from_slice(ring.buf.get(..length - first).unwrap_or_default());
        Ok((out, ring.end))
    }

    /// The oldest offset held and the one past the newest (`Bounds`).
    #[must_use]
    pub fn bounds(&self) -> (u64, u64) {
        let ring = self.ring();
        (ring.start, ring.end)
    }

    /// Whether any output was ever dropped (`Truncated`).
    #[must_use]
    pub fn truncated(&self) -> bool {
        self.ring().truncated
    }
}
