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
//! The runner carries out the image scan and a digest refresh's dry run; the refresh, Compose
//! refresh and prune engines are M5 phase 10's.

pub mod cron;
pub mod jobs;
pub mod lock;
pub mod model;
pub mod refresh;
pub mod report;
pub mod runner;
pub mod scan;
pub mod scheduler;
pub mod targets;
#[cfg(test)]
pub(crate) mod testing;
