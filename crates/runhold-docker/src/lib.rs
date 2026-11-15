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

//! The Docker SDK boundary.
//!
//! A stub until the milestone that ports it (docs/rust-port.md, Workspace layout). It will hold
//! the only product crate that talks to the Docker Engine, on rust-common's `docker-client`: the
//! read side, a closed list of reviewed mutations, exec, logs, stats and events. No bollard type
//! appears in its public API, and every mutation is reviewed against the IaC-safety invariant
//! (`clippy.toml` bans bollard's mutating calls outside an `#[expect]` with that review).
