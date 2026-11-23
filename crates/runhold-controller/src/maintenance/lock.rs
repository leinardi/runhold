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

//! The job-type lock (`lock.go`, maintenance.md §10.11): a job type never runs beside itself,
//! except the read-only scan, which conflicts with nothing; the prune and the digest refresh also
//! exclude each other (edge-cases.md §15.9). Scheduled and manual runs arbitrate through the same
//! lock, and the loser is recorded as skipped, never queued.

#[cfg(test)]
mod tests;

use std::collections::HashMap;
use std::sync::{Arc, Mutex};

use jiff::Timestamp;

use super::model::JobType;
use crate::hub::lock;

/// The run holding a job-type lock (`HolderInfo`).
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct HolderInfo {
    /// Its run.
    pub run_id: String,
    /// Its job.
    pub job_name: String,
    /// What started it.
    pub trigger: String,
    /// Since when.
    pub since: Timestamp,
}

/// The locks held, one per job type (`LockManager`).
#[derive(Debug, Clone, Default)]
pub struct LockManager {
    held: Arc<Mutex<HashMap<JobType, HolderInfo>>>,
}

/// A held lock, released when dropped (Go's `release`).
#[derive(Debug)]
#[must_use = "the lock is released when the guard drops"]
pub struct LockGuard {
    held: Arc<Mutex<HashMap<JobType, HolderInfo>>>,
    job_type: JobType,
}

impl Drop for LockGuard {
    fn drop(&mut self) {
        lock(&self.held).remove(&self.job_type);
    }
}

/// Whether `job_type` conflicts with a run of `other` in flight (`conflictsWith`).
fn conflicts(job_type: JobType, other: JobType) -> bool {
    if job_type == JobType::Scan || other == JobType::Scan {
        return false;
    }
    // Every other pair conflicts: a type with itself, and the prune with the digest refresh.
    true
}

impl LockManager {
    /// No lock held (`NewLockManager`).
    #[must_use]
    pub fn new() -> Self {
        Self::default()
    }

    /// Takes the lock for `job_type` (`TryAcquire`), or answers the run holding a conflicting
    /// one; the caller records a skipped run rather than waiting.
    ///
    /// # Errors
    ///
    /// The holder of a conflicting lock.
    pub fn try_acquire(
        &self,
        job_type: JobType,
        info: HolderInfo,
    ) -> Result<LockGuard, HolderInfo> {
        let mut held = lock(&self.held);
        if let Some(holder) = held
            .iter()
            .find(|(held_type, _)| conflicts(job_type, **held_type))
            .map(|(_, holder)| holder.clone())
        {
            return Err(holder);
        }
        held.insert(job_type, info);
        Ok(LockGuard {
            held: Arc::clone(&self.held),
            job_type,
        })
    }
}
