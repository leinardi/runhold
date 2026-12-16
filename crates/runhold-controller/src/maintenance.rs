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

//! Scheduled maintenance (`internal/maintenance` and `internal/scheduler`): the jobs the
//! configuration defines ([`jobs`]), when they fire ([`cron`], [`scheduler`]), the job-type
//! locks ([`lock`]) and the runner the scheduler and the manual trigger share ([`runner`]), with
//! the vocabulary the read routes serve ([`model`]).
//!
//! The engines the runner and the manual routes share are the digest refresh ([`refresh`]) and
//! the node prune ([`prune`]).

pub mod cron;
pub mod dispatched;
pub mod jobs;
pub mod lock;
pub mod model;
pub mod prune;
pub mod refresh;
pub mod report;
pub mod runner;
pub mod scan;
pub mod scheduler;
pub mod self_targets;
pub mod targets;
#[cfg(test)]
pub(crate) mod testing;
