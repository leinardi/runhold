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
//! The image-check vocabulary the controller reads back: what a check row means
//! ([`checkmodel`], Go's `imagecheck/checkmodel`) and the update state a surface derives from it
//! ([`state`], Go's `imagestate`). The engine that runs the checks arrives with its own phase.

pub mod checkmodel;
pub mod registry;
pub mod semver_tag;
pub mod state;
