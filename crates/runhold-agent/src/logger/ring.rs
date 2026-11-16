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
 */

//! The agent's own recent log lines (`internal/logger/ring.go`), kept in memory up to a byte
//! budget so the console can show them without shell access to the host, and fanned out to a few
//! live readers. A reader that falls behind is dropped rather than allowed to block the logger.

use std::collections::VecDeque;
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{Arc, Mutex, MutexGuard};

use clock::Clock;
use jiff::Timestamp;
use tokio::sync::mpsc;

/// How much of its own output an agent keeps: the last few thousand lines, small on any host.
pub const DEFAULT_RING_BYTES: usize = 1 << 20;

/// The cap on one retained line: a record can carry an arbitrarily long daemon error, and past
/// this it is cut and marked, so one line cannot evict the rest of the ring.
pub const MAX_LINE_BYTES: usize = 8 << 10;

/// How many live readers one ring feeds: each is a browser following the agent's logs.
pub const DEFAULT_MAX_SUBSCRIBERS: usize = 4;

/// How many lines a reader may fall behind before it is dropped.
pub const SUBSCRIBER_BUFFER: usize = 256;

const TRUNCATED_MARKER: &str = "…[truncated]";

/// One retained line. `seq` increases by one per line written, so a reader can tell a gap from
/// an eviction.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Line {
    /// The line's number, from 1.
    pub seq: u64,
    /// When it was written.
    pub ts: Timestamp,
    /// The redacted text, without its newline.
    pub text: String,
}

/// The ring already feeds its maximum number of readers.
#[derive(Debug, Clone, Copy, PartialEq, Eq, thiserror::Error)]
#[error("log ring: too many subscribers")]
pub struct TooManySubscribers;

/// The retained lines and their readers; a cheap handle, cloned into the log writer and the link.
#[derive(Clone)]
pub struct Ring {
    shared: Arc<Shared>,
}

impl std::fmt::Debug for Ring {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        formatter.debug_struct("Ring").finish_non_exhaustive()
    }
}

struct Shared {
    clock: Arc<dyn Clock>,
    max_subscribers: usize,
    state: Mutex<State>,
}

struct State {
    lines: VecDeque<Line>,
    bytes: usize,
    max_bytes: usize,
    next_seq: u64,
    next_reader: u64,
    readers: Vec<Reader>,
}

struct Reader {
    id: u64,
    sender: mpsc::Sender<Line>,
    overflowed: Arc<AtomicBool>,
}

/// One live reader. [`Subscription::lines`] yields every line appended after it joined, in order,
/// and ends when it is cancelled (or dropped) or falls behind; [`Subscription::overflowed`] says
/// which.
#[derive(Debug)]
pub struct Subscription {
    /// The lines, in order.
    pub lines: mpsc::Receiver<Line>,
    id: u64,
    overflowed: Arc<AtomicBool>,
    ring: Ring,
}

impl Ring {
    /// A ring retaining up to `max_bytes` of line text, stamping each line with `clock`.
    #[must_use]
    pub fn new(max_bytes: usize, clock: Arc<dyn Clock>) -> Self {
        Self::with_limits(max_bytes, DEFAULT_MAX_SUBSCRIBERS, clock)
    }

    fn with_limits(max_bytes: usize, max_subscribers: usize, clock: Arc<dyn Clock>) -> Self {
        Self {
            shared: Arc::new(Shared {
                clock,
                max_subscribers,
                state: Mutex::new(State {
                    lines: VecDeque::new(),
                    bytes: 0,
                    max_bytes,
                    next_seq: 1,
                    next_reader: 0,
                    readers: Vec::new(),
                }),
            }),
        }
    }

    #[expect(clippy::expect_used, reason = "lock poisoning is fatal")]
    fn state(&self) -> MutexGuard<'_, State> {
        self.shared.state.lock().expect("log ring lock poisoned")
    }

    /// Retains `text` as one line and delivers it to every reader. A reader whose buffer is full
    /// is dropped, its channel closed, rather than blocking the writer.
    pub fn append(&self, text: &str) {
        let text = truncate_line(text);
        let ts = self.shared.clock.now();
        let mut state = self.state();
        let line = Line {
            seq: state.next_seq,
            ts,
            text,
        };
        state.next_seq += 1;
        state.bytes += line.text.len();
        state.lines.push_back(line.clone());
        // The newest line always stays, however large: MAX_LINE_BYTES keeps it below the budget.
        while state.bytes > state.max_bytes && state.lines.len() > 1 {
            if let Some(evicted) = state.lines.pop_front() {
                state.bytes -= evicted.text.len();
            }
        }
        state.readers.retain(|reader| {
            let delivered = reader.sender.try_send(line.clone()).is_ok();
            if !delivered {
                reader.overflowed.store(true, Ordering::Release);
            }
            delivered
        });
    }

    /// The last `tail` retained lines, or all of them when `tail` is zero.
    #[must_use]
    pub fn snapshot(&self, tail: usize) -> Vec<Line> {
        snapshot(&self.state(), tail)
    }

    /// A reader of every line appended from now on.
    ///
    /// # Errors
    ///
    /// [`TooManySubscribers`] when the ring already feeds its maximum.
    pub fn subscribe(&self) -> Result<Subscription, TooManySubscribers> {
        self.subscribe_locked(&mut self.state())
    }

    /// The last `tail` retained lines and a reader that starts exactly after them, both under one
    /// lock, so no line written meanwhile is lost between them or delivered by both.
    ///
    /// # Errors
    ///
    /// [`TooManySubscribers`] when the ring already feeds its maximum.
    pub fn snapshot_and_subscribe(
        &self,
        tail: usize,
    ) -> Result<(Vec<Line>, Subscription), TooManySubscribers> {
        let mut state = self.state();
        let subscription = self.subscribe_locked(&mut state)?;
        Ok((snapshot(&state, tail), subscription))
    }

    fn subscribe_locked(&self, state: &mut State) -> Result<Subscription, TooManySubscribers> {
        if state.readers.len() >= self.shared.max_subscribers {
            return Err(TooManySubscribers);
        }
        let (sender, lines) = mpsc::channel(SUBSCRIBER_BUFFER);
        let id = state.next_reader;
        state.next_reader += 1;
        let overflowed = Arc::new(AtomicBool::new(false));
        state.readers.push(Reader {
            id,
            sender,
            overflowed: Arc::clone(&overflowed),
        });
        Ok(Subscription {
            lines,
            id,
            overflowed,
            ring: self.clone(),
        })
    }

    /// The same ring feeding at most `max_subscribers` readers (Go's `MaxSubscribers`).
    #[cfg(test)]
    pub(crate) fn with_max_subscribers(
        max_bytes: usize,
        max_subscribers: usize,
        clock: Arc<dyn Clock>,
    ) -> Self {
        Self::with_limits(max_bytes, max_subscribers, clock)
    }

    #[cfg(test)]
    fn subscriber_count(&self) -> usize {
        self.state().readers.len()
    }
}

impl Subscription {
    /// Ends the subscription and closes its channel; safe to call more than once and after the
    /// reader was dropped for falling behind.
    pub fn cancel(&self) {
        self.canceller().cancel();
    }

    /// What ends this subscription from elsewhere, while its reader owns the lines: a stopped
    /// stream frees its reader slot at once, not when its task gets round to it.
    #[must_use]
    pub fn canceller(&self) -> Canceller {
        Canceller {
            ring: self.ring.clone(),
            id: self.id,
        }
    }

    /// Whether the reader was dropped for falling behind; read it after the lines end.
    #[must_use]
    pub fn overflowed(&self) -> bool {
        self.overflowed.load(Ordering::Acquire)
    }
}

/// Ends one subscription ([`Subscription::canceller`]).
#[derive(Debug, Clone)]
pub struct Canceller {
    ring: Ring,
    id: u64,
}

impl Canceller {
    /// Ends the subscription and closes its channel; safe to call more than once.
    pub fn cancel(&self) {
        self.ring
            .state()
            .readers
            .retain(|reader| reader.id != self.id);
    }
}

impl Drop for Subscription {
    fn drop(&mut self) {
        self.cancel();
    }
}

fn snapshot(state: &State, tail: usize) -> Vec<Line> {
    let skip = if tail > 0 && tail < state.lines.len() {
        state.lines.len() - tail
    } else {
        0
    };
    state.lines.iter().skip(skip).cloned().collect()
}

/// `text` cut to [`MAX_LINE_BYTES`] on a character boundary, the cut marked.
fn truncate_line(text: &str) -> String {
    if text.len() <= MAX_LINE_BYTES {
        return text.to_owned();
    }
    let mut cut = MAX_LINE_BYTES;
    while !text.is_char_boundary(cut) {
        cut -= 1;
    }
    format!("{}{TRUNCATED_MARKER}", &text[..cut])
}

#[cfg(test)]
mod tests;
