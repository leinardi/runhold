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

//! The inventory readiness signal (maintenance.md §10.14): a count of the complete inventories
//! the confirmed Swarm authority has had stored. A digest refresh that has just replaced Runhold's
//! own agents waits for a mark newer than the one it took before, so it decides from tasks and
//! services the leader listed after the replacement, never from rows a restart left behind.

use std::collections::BTreeSet;
use std::sync::Arc;
use std::sync::atomic::{AtomicU64, Ordering};

use tokio::sync::watch;

use super::super::session::Session;
use super::super::{Hub, lock};
use super::CONFIRM_THRESHOLD;

/// One complete inventory the confirmed authority had stored.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct InventoryMark {
    /// The session that sent it.
    pub session_id: String,
    /// The task IDs that inventory listed: only those rows describe a task the authority still
    /// lists, whichever session wrote a row last.
    pub tasks: Arc<BTreeSet<String>>,
    /// Its place in the controller's count, unique across sessions.
    pub seq: u64,
}

/// What a waiter reads the signal through; the hub in production.
pub trait InventoryReadiness: Send + Sync {
    /// The newest mark, while the session that sent it still holds confirmed authority; `None`
    /// otherwise.
    fn current_mark(&self) -> Option<InventoryMark>;

    /// The highest sequence issued so far: a baseline that only a later mark exceeds.
    fn mark_baseline(&self) -> u64;
}

/// Whether `current` was published after `baseline` was taken.
#[must_use]
pub fn is_fresh(current: Option<&InventoryMark>, baseline: u64) -> bool {
    current.is_some_and(|mark| mark.seq > baseline)
}

/// The signal's state, beside the authority it describes.
#[derive(Debug)]
pub(crate) struct Marks {
    sender: watch::Sender<Option<InventoryMark>>,
    seq: AtomicU64,
}

impl Default for Marks {
    fn default() -> Self {
        Self {
            sender: watch::channel(None).0,
            seq: AtomicU64::new(0),
        }
    }
}

impl Hub {
    /// Publishes a mark for `session`'s inventory, listing `tasks`, once its services and tasks
    /// are stored, when
    /// the session still holds confirmed authority: a decision taken before the task upserts can
    /// have been overtaken by another claim since.
    pub(in crate::hub) fn publish_inventory_mark(
        &self,
        session: &Arc<Session>,
        tasks: BTreeSet<String>,
    ) {
        let confirmed = {
            let claim = lock(&self.inner.authority.claim);
            claim
                .holder
                .as_ref()
                .is_some_and(|holder| Arc::ptr_eq(holder, session))
                && claim.streak >= CONFIRM_THRESHOLD
        };
        if !confirmed {
            return;
        }
        let marks = &self.inner.authority.marks;
        let seq = marks.seq.fetch_add(1, Ordering::SeqCst) + 1;
        marks.sender.send_replace(Some(InventoryMark {
            session_id: session.session_id().to_owned(),
            tasks: Arc::new(tasks),
            seq,
        }));
    }

    /// Clears the signal: the authority it described is gone or changed hands.
    pub(in crate::hub) fn reset_inventory_mark(&self) {
        self.inner.authority.marks.sender.send_replace(None);
    }

    /// A receiver of every mark and reset, for a waiter that would rather be woken than poll.
    #[must_use]
    pub fn subscribe_inventory_marks(&self) -> watch::Receiver<Option<InventoryMark>> {
        self.inner.authority.marks.sender.subscribe()
    }
}

impl InventoryReadiness for Hub {
    fn current_mark(&self) -> Option<InventoryMark> {
        let mark = self.inner.authority.marks.sender.borrow().clone()?;
        let claim = lock(&self.inner.authority.claim);
        let current = claim.holder.as_ref().is_some_and(|holder| {
            holder.session_id() == mark.session_id && claim.streak >= CONFIRM_THRESHOLD
        });
        current.then_some(mark)
    }

    fn mark_baseline(&self) -> u64 {
        self.inner.authority.marks.seq.load(Ordering::SeqCst)
    }
}
