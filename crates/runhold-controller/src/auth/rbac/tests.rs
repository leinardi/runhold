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

//! The Go rbac test, ported on the decision the middleware made.

use super::*;
use crate::auth::identity::Source;

/// Go: `TestRequireRole`
#[test]
fn require_role_answers_as_the_middleware() {
    for (name, required, caller, want) in [
        (
            "no_identity_401",
            Role::Viewer,
            None,
            Err(RoleDenial::Unauthenticated),
        ),
        (
            "viewer_needs_viewer_200",
            Role::Viewer,
            Some(Role::Viewer),
            Ok(()),
        ),
        (
            "viewer_needs_admin_403",
            Role::Admin,
            Some(Role::Viewer),
            Err(RoleDenial::Forbidden),
        ),
        (
            "admin_needs_viewer_200",
            Role::Viewer,
            Some(Role::Admin),
            Ok(()),
        ),
        (
            "admin_needs_admin_200",
            Role::Admin,
            Some(Role::Admin),
            Ok(()),
        ),
    ] {
        let identity = caller.map(|role| Identity {
            actor: "u".to_owned(),
            role,
            source: Source::ApiToken,
        });
        assert_eq!(require_role(identity.as_ref(), required), want, "{name}");
    }
}
