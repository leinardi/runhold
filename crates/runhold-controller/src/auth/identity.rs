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

//! The authenticated caller (`internal/auth/identity`): who it is, the role it was granted and
//! the auth mode that vouched for it.

/// An authorization level.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
pub enum Role {
    /// Read-only access to the inventory.
    Viewer,
    /// Viewer plus the actions.
    Admin,
}

impl Role {
    /// The role `text` names (`viewer` or `admin`), exactly as written.
    #[must_use]
    pub fn parse(text: &str) -> Option<Self> {
        match text {
            "viewer" => Some(Self::Viewer),
            "admin" => Some(Self::Admin),
            _ => None,
        }
    }

    /// The wire and configuration value.
    #[must_use]
    pub const fn as_str(self) -> &'static str {
        match self {
            Self::Viewer => "viewer",
            Self::Admin => "admin",
        }
    }

    /// Whether this role grants `required`: an admin has every role, any other role only itself.
    #[must_use]
    pub fn has_at_least(self, required: Self) -> bool {
        self == Self::Admin || self == required
    }
}

/// The auth mode, or the internal caller, that produced an identity.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
pub enum Source {
    /// `auth.mode: none`'s anonymous admin.
    None,
    /// A user header from a trusted proxy.
    ReverseProxy,
    /// The local admin's password.
    LocalAdmin,
    /// A configured API token.
    ApiToken,
    /// The maintenance scheduler acting on its own.
    Scheduler,
}

impl Source {
    /// The value the audit log and the terminal owners record.
    #[must_use]
    pub const fn as_str(self) -> &'static str {
        match self {
            Self::None => "none",
            Self::ReverseProxy => "reverse_proxy",
            Self::LocalAdmin => "local_admin",
            Self::ApiToken => "api_token",
            Self::Scheduler => "scheduler",
        }
    }
}

/// An authenticated caller.
#[derive(Debug, Clone, PartialEq, Eq, Hash)]
pub struct Identity {
    /// The user name or token name.
    pub actor: String,
    /// The authorization level granted.
    pub role: Role,
    /// What vouched for it.
    pub source: Source,
}

#[cfg(test)]
mod tests;
