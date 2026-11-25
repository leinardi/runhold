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

//! Who a caller is and what it may do (`internal/auth`): the identity and its roles, the role
//! check, the admission gate in front of every credential comparison, and the three credential
//! checks (`local_admin`, `api_tokens`, `reverse_proxy`), plus the agents' persistent tokens.
//!
//! Each check decides on a [`Request`] and answers an [`Identity`] or a [`Denial`]; the router
//! (M4 phase 4) turns a denial into its HTTP answer, as Go's middleware wrote it.

use std::net::SocketAddr;

use http::{HeaderMap, Method};

use crate::config::{Auth, AuthMode};

pub mod admission;
pub mod agent_token;
pub mod api_token;
pub mod bearer;
pub mod identity;
pub mod local_admin;
pub mod rbac;
pub mod reverse_proxy;

pub use admission::Refusal;
pub use identity::Identity;

#[cfg(test)]
pub(crate) mod tests;

/// What a credential check reads of a request. The peer is the TCP peer, `None` when it is not
/// known (Go: a `RemoteAddr` that does not parse).
#[derive(Debug, Clone, Copy)]
pub struct Request<'req> {
    /// The method, for the failure log.
    pub method: &'req Method,
    /// The path, for the failure log.
    pub path: &'req str,
    /// The TCP peer.
    pub peer: Option<SocketAddr>,
    /// The headers.
    pub headers: &'req HeaderMap,
}

impl Request<'_> {
    /// The first `Authorization` header, as Go's `Header.Get` reads it; empty when there is none.
    #[must_use]
    pub fn authorization(&self) -> &[u8] {
        self.headers
            .get(http::header::AUTHORIZATION)
            .map_or(&[], |value| value.as_bytes())
    }
}

/// Why a check did not authenticate a request.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Denial {
    /// 401, with the `WWW-Authenticate` challenge to send, if any.
    Unauthenticated {
        /// The challenge.
        challenge: Option<&'static str>,
    },
    /// 429: the admission gate refused before any comparison.
    Refused(Refusal),
}

/// Why the credential files of the configured mode cannot authenticate anyone (Go's
/// `checkAuthFiles`). It names the configuration key and the file, never what the file holds.
#[derive(Debug, thiserror::Error)]
pub enum AuthFilesError {
    /// The local admin's password file.
    #[error("auth.local_admin.password_file: {0}")]
    LocalAdmin(#[source] local_admin::LoadHashError),
    /// One or more API token files.
    #[error("auth.api_tokens: {0}")]
    ApiTokens(#[source] api_token::LoadTokensError),
}

/// Refuses a configuration whose credential files cannot authenticate anyone, so the controller
/// stops before it opens the database. Only the configured mode's files are read. In
/// `api_tokens` mode this is the one read of the token files: the tokens it returns are what
/// the router's check compares against, and it is empty in every other mode.
///
/// # Errors
///
/// The configured mode's files that cannot be used, by key and path.
pub fn load_auth_files(auth: &Auth) -> Result<api_token::LoadedTokens, AuthFilesError> {
    match auth.mode {
        AuthMode::LocalAdmin => local_admin::load_hash(&auth.local_admin.password_file)
            .map(|_| api_token::LoadedTokens::default())
            .map_err(AuthFilesError::LocalAdmin),
        AuthMode::ApiTokens => api_token::load(&auth.api_tokens).map_err(AuthFilesError::ApiTokens),
        AuthMode::None | AuthMode::ReverseProxy => Ok(api_token::LoadedTokens::default()),
    }
}

/// Go's `strings.TrimSpace`: Unicode white space off both ends; an invalid UTF-8 byte stops the
/// trim.
pub(crate) fn trim_space(value: &[u8]) -> &[u8] {
    let leading = value.utf8_chunks().next().map_or(0, |chunk| {
        let valid = chunk.valid();
        valid.len() - valid.trim_start().len()
    });
    let rest = value.get(leading..).unwrap_or_default();
    let trailing = rest
        .utf8_chunks()
        .last()
        .filter(|chunk| chunk.invalid().is_empty())
        .map_or(0, |chunk| {
            let valid = chunk.valid();
            valid.len() - valid.trim_end().len()
        });
    rest.get(..rest.len() - trailing).unwrap_or_default()
}
