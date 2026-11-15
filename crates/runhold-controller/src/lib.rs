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

//! The controller: the REST API, auth, inventory, audit log and agent hub.
//!
//! A stub until the milestone that ports it (docs/rust-port.md, Workspace layout). It will hold
//! the REST API, auth, inventory, the audit log, the agent hub and the embedded web UI. It never
//! links the Docker SDK: the Docker types it needs live in `runhold-protocol`.
