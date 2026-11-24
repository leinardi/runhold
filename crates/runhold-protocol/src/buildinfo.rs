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
//! What a Runhold binary says it is (`internal/buildinfo`). The controller and the agent read the
//! same stamp, so both report their build the same way and the console can compare them.

/// What a build without a stamped version reports (`develVersion`).
const DEVEL_VERSION: &str = "devel";

/// The version stamped at build time through `RUNHOLD_VERSION`, else `devel` (`Version`). Go
/// falls back to the module version or VCS revision its toolchain recorded; cargo records neither
/// (finding 73).
#[must_use]
pub const fn version() -> &'static str {
    from_stamp(option_env!("RUNHOLD_VERSION"))
}

/// The version `stamp` gives: the stamp itself, or `devel` when it is absent or empty.
const fn from_stamp(stamp: Option<&'static str>) -> &'static str {
    match stamp {
        Some(version) if !version.is_empty() => version,
        _ => DEVEL_VERSION,
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    /// Go: `TestVersionPrefersTheStampedVersion`
    #[test]
    fn version_prefers_the_stamped_version() {
        assert_eq!(from_stamp(Some("v0.9.0")), "v0.9.0");
    }

    /// Go: `TestFromBuildInfo` (`no build info`, `nothing recorded`): without a stamp the build
    /// is `devel`, as is an empty one. The module-version and VCS-revision cases have no cargo
    /// counterpart (finding 73).
    #[test]
    fn an_unstamped_build_is_devel() {
        assert_eq!(from_stamp(None), "devel");
        assert_eq!(from_stamp(Some("")), "devel");
    }

    /// The binary reports the stamp it was built with.
    #[test]
    fn version_reads_the_build_stamp() {
        let stamp = option_env!("RUNHOLD_VERSION").filter(|stamp| !stamp.is_empty());
        assert_eq!(version(), stamp.unwrap_or("devel"));
    }
}
