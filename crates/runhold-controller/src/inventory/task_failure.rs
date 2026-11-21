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

//! Whether a long-running Swarm service's failed tasks mean it is failing now
//! (`internal/taskfailure`). The problems feed and the workloads list both ask, and must answer
//! alike.
//!
//! The window is for crash loops in services meant to stay up, and nothing else: a
//! run-to-completion job's newest failure is its answer for as long as Swarm retains the task, so
//! the two questions stay separate.

use jiff::{SignedDuration, Timestamp};

use crate::db::repo::tasks::Task;
use crate::db::stamp;

#[cfg(test)]
mod tests;

/// How long a long-running service's failed tasks count as it failing now (`Window`). Not a
/// setting: without a window a service that recovered last week would stay on the dashboard until
/// task retention expired, since a terminal task's state is never rewritten.
pub const WINDOW: SignedDuration = SignedDuration::from_mins(30);

const STATE_FAILED: &str = "failed";
const STATE_REJECTED: &str = "rejected";

/// Whether a task's attempt ended failed, or was rejected before it could start (`IsFailure`).
#[must_use]
pub fn is_failure(task: &Task) -> bool {
    task.current_state == STATE_FAILED || task.current_state == STATE_REJECTED
}

/// Whether a task finished inside [`WINDOW`] before `now` (`FinishedRecently`). A task with no
/// finish time does not: treating an unknown time as recent is how a long-dead task becomes a
/// permanent failure.
#[must_use]
pub fn finished_recently(task: &Task, now: Timestamp) -> bool {
    let Some(finished) = parse_time(task.finished_at.as_deref()) else {
        return false;
    };
    now.checked_sub(WINDOW)
        .is_ok_and(|cutoff| finished >= cutoff)
}

/// The tasks that finished inside [`WINDOW`] before `now` (`Recent`).
#[must_use]
pub fn recent(tasks: &[Task], now: Timestamp) -> Vec<Task> {
    tasks
        .iter()
        .filter(|task| finished_recently(task, now))
        .cloned()
        .collect()
}

fn parse_time(value: Option<&str>) -> Option<Timestamp> {
    let value = value?;
    if value.trim().is_empty() {
        return None;
    }
    stamp::parse(value).ok()
}
