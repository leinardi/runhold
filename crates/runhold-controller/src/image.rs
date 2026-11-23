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
//! Image checks: the engine that resolves digests and detects releases ([`check`], Go's
//! `imagecheck`), what a check row means ([`checkmodel`]), the update state a surface derives
//! from it ([`state`], Go's `imagestate`), the registry client ([`registry`]) and the version
//! comparison release detection reads ([`semver_tag`]).

pub mod check;
pub mod checkmodel;
pub mod registry;
pub mod semver_tag;
pub mod state;
