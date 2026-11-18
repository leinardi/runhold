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

//! The role check in front of a route group (`internal/auth/rbac`).

use super::identity::{Identity, Role};

/// Why a request may not use a route.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum RoleDenial {
    /// 401: no identity reached the check.
    Unauthenticated,
    /// 403: the identity's role does not grant the one required.
    Forbidden,
}

/// Lets a request through when its identity has at least `required`.
///
/// # Errors
///
/// [`RoleDenial::Unauthenticated`] without an identity, [`RoleDenial::Forbidden`] with one whose
/// role falls short.
pub fn require_role(identity: Option<&Identity>, required: Role) -> Result<(), RoleDenial> {
    let identity = identity.ok_or(RoleDenial::Unauthenticated)?;
    if identity.role.has_at_least(required) {
        Ok(())
    } else {
        Err(RoleDenial::Forbidden)
    }
}

#[cfg(test)]
mod tests;
