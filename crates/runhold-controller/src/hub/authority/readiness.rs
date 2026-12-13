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

use std::collections::BTreeMap;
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
    /// The task IDs that inventory listed, each with the node it named (empty when it named
    /// none): only those rows describe a task the authority still lists, whichever session wrote
    /// a row last, and the listing, not the row, says where each one runs.
    pub tasks: Arc<BTreeMap<String, String>>,
    /// The services that inventory listed, as it listed them: what is judged from the mark is
    /// judged from the report itself, never from a stored row another report may have kept.
    pub services: Arc<BTreeMap<String, ListedService>>,
    /// Its place in the controller's count, unique across sessions.
    pub seq: u64,
}

/// One service as a complete inventory listed it.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct ListedService {
    /// The reference its spec declares, the deployed one when the spec's was not collected.
    pub spec_ref: String,
    /// The digest it runs.
    pub digest: String,
}

/// What a waiter reads the signal through; the hub in production.
pub trait InventoryReadiness: Send + Sync {
    /// The newest mark, while the session that sent it still holds confirmed authority; `None`
    /// otherwise.
    fn current_mark(&self) -> Option<InventoryMark>;

    /// The highest sequence issued so far: a baseline that only a later mark exceeds.
    fn mark_baseline(&self) -> u64;

    /// Whether `session_id` holds confirmed Swarm authority now, whatever its mark.
    fn holds_authority(&self, session_id: &str) -> bool {
        self.current_mark()
            .is_some_and(|mark| mark.session_id == session_id)
    }

    /// How many inventory writes have finished, while none is under way; `None` while one is.
    /// A snapshot is stored row by row, not in one transaction, so a reader between two marks
    /// can meet half of the next inventory: rows read between two equal readings were written by
    /// stored inventories only.
    fn settled_writes(&self) -> Option<u64>;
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
    /// The last mark published, kept when its session's later rows clear [`Self::sender`]:
    /// what that complete inventory listed stays a true report of its moment, so a reader that
    /// judges from the listing alone still sees it. Cleared only with the authority.
    published: watch::Sender<Option<InventoryMark>>,
    seq: AtomicU64,
    /// Inventory writes begun and finished: equal when none is under way.
    writes_started: AtomicU64,
    writes_finished: AtomicU64,
}

/// One snapshot's rows being stored. Dropping it ends the write, a failed step included, so an
/// error never leaves the signal reading "under way" for good.
#[derive(Debug)]
pub(in crate::hub) struct InventoryWrite<'hub>(&'hub Marks);

impl Drop for InventoryWrite<'_> {
    fn drop(&mut self) {
        self.0.writes_finished.fetch_add(1, Ordering::SeqCst);
    }
}

impl Default for Marks {
    fn default() -> Self {
        Self {
            sender: watch::channel(None).0,
            published: watch::channel(None).0,
            seq: AtomicU64::new(0),
            writes_started: AtomicU64::new(0),
            writes_finished: AtomicU64::new(0),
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
        tasks: BTreeMap<String, String>,
        services: BTreeMap<String, ListedService>,
    ) {
        // Checked and published under the claim lock, which every change of holder takes: a
        // session displaced in between can never publish over its successor's mark.
        let claim = lock(&self.inner.authority.claim);
        let confirmed = claim
            .holder
            .as_ref()
            .is_some_and(|holder| Arc::ptr_eq(holder, session))
            && claim.streak >= CONFIRM_THRESHOLD;
        if !confirmed {
            return;
        }
        let marks = &self.inner.authority.marks;
        let seq = marks.seq.fetch_add(1, Ordering::SeqCst) + 1;
        let mark = InventoryMark {
            session_id: session.session_id().to_owned(),
            tasks: Arc::new(tasks),
            services: Arc::new(services),
            seq,
        };
        marks.published.send_replace(Some(mark.clone()));
        marks.sender.send_replace(Some(mark));
        drop(claim);
    }

    /// Clears the mark when `session` sent it: that session has since stored services or tasks
    /// outside a complete inventory, so the rows no longer stand for the one inventory the mark
    /// names. Another session's rows leave it alone: only the holder writes services, and any
    /// manager's task rows are already judged by whether the marked listing named them.
    pub(in crate::hub) fn invalidate_inventory_mark_from(&self, session: &Session) {
        self.inner.authority.marks.sender.send_if_modified(|mark| {
            let sent_it = mark
                .as_ref()
                .is_some_and(|mark| mark.session_id == session.session_id());
            if sent_it {
                *mark = None;
            }
            sent_it
        });
    }

    /// Begins storing one snapshot's rows; the write lasts until the guard is dropped.
    pub(in crate::hub) fn begin_inventory_write(&self) -> InventoryWrite<'_> {
        let marks = &self.inner.authority.marks;
        marks.writes_started.fetch_add(1, Ordering::SeqCst);
        InventoryWrite(marks)
    }

    /// Clears the signal: the authority it described is gone or changed hands.
    pub(in crate::hub) fn reset_inventory_mark(&self) {
        let marks = &self.inner.authority.marks;
        marks.published.send_replace(None);
        marks.sender.send_replace(None);
    }

    /// A receiver of every mark and reset, for a waiter that would rather be woken than poll.
    #[must_use]
    pub fn subscribe_inventory_marks(&self) -> watch::Receiver<Option<InventoryMark>> {
        self.inner.authority.marks.sender.subscribe()
    }

    /// A receiver of every mark published, which a later partial snapshot from the same session
    /// does not clear: for a reader that judges from the marked listing alone, and checks the
    /// authority itself through [`InventoryReadiness::holds_authority`].
    #[must_use]
    pub fn subscribe_published_marks(&self) -> watch::Receiver<Option<InventoryMark>> {
        self.inner.authority.marks.published.subscribe()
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

    fn holds_authority(&self, session_id: &str) -> bool {
        let claim = lock(&self.inner.authority.claim);
        claim.holder.as_ref().is_some_and(|holder| {
            holder.session_id() == session_id && claim.streak >= CONFIRM_THRESHOLD
        })
    }

    fn mark_baseline(&self) -> u64 {
        self.inner.authority.marks.seq.load(Ordering::SeqCst)
    }

    fn settled_writes(&self) -> Option<u64> {
        let marks = &self.inner.authority.marks;
        // Started first: a write that begins after this load is caught by the caller's second
        // reading, and one that began before it is still counted as under way here.
        let started = marks.writes_started.load(Ordering::SeqCst);
        let finished = marks.writes_finished.load(Ordering::SeqCst);
        (started == finished).then_some(finished)
    }
}
