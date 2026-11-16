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

//! What this binary says it is (`internal/buildinfo`), so the console can compare the agent's
//! build with the controller's.

/// What a build without a stamped version reports.
const DEVEL_VERSION: &str = "devel";

/// The version stamped at build time through `RUNHOLD_VERSION`, else `devel`. Go falls back to
/// the module version or VCS revision its toolchain recorded; cargo records neither.
#[must_use]
pub const fn version() -> &'static str {
    match option_env!("RUNHOLD_VERSION") {
        Some(version) if !version.is_empty() => version,
        _ => DEVEL_VERSION,
    }
}
