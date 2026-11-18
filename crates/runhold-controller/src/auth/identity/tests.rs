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

//! The Go identity tests, ported.

use super::*;

/// Go: `TestHasAtLeast`
#[test]
fn has_at_least() {
    for (role, required, want) in [
        (Role::Viewer, Role::Viewer, true),
        (Role::Viewer, Role::Admin, false),
        (Role::Admin, Role::Viewer, true),
        (Role::Admin, Role::Admin, true),
    ] {
        assert_eq!(
            role.has_at_least(required),
            want,
            "{role:?} for {required:?}"
        );
    }
}

/// The role names the configuration and the API use, and nothing else.
#[test]
fn roles_parse_as_written() {
    for role in [Role::Viewer, Role::Admin] {
        assert_eq!(Role::parse(role.as_str()), Some(role));
    }
    for text in ["", "Admin", "owner", " viewer"] {
        assert_eq!(Role::parse(text), None, "{text:?}");
    }
}
