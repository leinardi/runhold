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

//! The inventory agents report and what the controller reads from it (docs/features/technical-stack/rust.md,
//! Workspace layout: `inventory`): the [`store`] that persists the records, the [`consumers`]
//! projection and the readings every surface shares, so a container, a task or a rollout reads
//! the same on each.

pub mod consumers;
pub mod container_state;
pub mod protect_override;
pub mod rollout;
pub mod runtime_stats;
pub mod store;
pub mod task_failure;
pub mod workload_id;
