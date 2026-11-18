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

//! The `api_tokens` mode (`internal/auth/apitoken`): Bearer tokens read from files at startup and
//! compared in constant time. A token is read from the `Authorization` header only, never from
//! the query string: a long-lived token in a URL ends up in proxy logs and browser history.

use std::fmt;
use std::path::{Path, PathBuf};
use std::sync::Arc;

use subtle::ConstantTimeEq;

use super::admission::{Cost, Gate, Reason};
use super::identity::{Identity, Role, Source};
use super::{Denial, Request, bearer, trim_space};
use crate::config::{self, AuthMode};

/// The challenge of a request that carried no token (RFC 6750 §3).
pub const CHALLENGE_MISSING: &str = r#"Bearer realm="runhold""#;
/// The challenge of a request whose token matched nothing.
pub const CHALLENGE_INVALID: &str = r#"Bearer realm="runhold", error="invalid_token""#;

/// One configured token.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct TokenConfig {
    /// The token's name, the actor of its requests.
    pub name: String,
    /// The role it grants.
    pub role: Role,
    /// The file holding it.
    pub token_file: PathBuf,
}

/// One configured token, loaded. The value is compared and never read back out.
#[derive(Clone)]
pub struct Token {
    name: String,
    role: Role,
    raw: Vec<u8>,
}

impl fmt::Debug for Token {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        formatter
            .debug_struct("Token")
            .field("name", &self.name)
            .field("role", &self.role)
            .finish_non_exhaustive()
    }
}

/// Why a token file cannot be used. It names the token and the path, never the content.
#[derive(Debug, thiserror::Error)]
pub enum TokenFileError {
    /// The file could not be read.
    #[error("api token {name:?}: read token file {path:?}: {source}")]
    Read {
        /// The token.
        name: String,
        /// The file.
        path: PathBuf,
        /// Why.
        #[source]
        source: std::io::Error,
    },
    /// The file holds nothing but white space.
    #[error("api token {name:?}: api token file is empty: {path:?}")]
    Empty {
        /// The token.
        name: String,
        /// The file.
        path: PathBuf,
    },
}

/// Every token file that cannot be used, one per line, as Go's `errors.Join`.
#[derive(Debug)]
pub struct LoadTokensError(pub Vec<TokenFileError>);

impl fmt::Display for LoadTokensError {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        for (index, error) in self.0.iter().enumerate() {
            if index > 0 {
                formatter.write_str("\n")?;
            }
            write!(formatter, "{error}")?;
        }
        Ok(())
    }
}

impl std::error::Error for LoadTokensError {}

/// Reads one token file: its content trimmed of white space.
fn read_token(name: &str, path: &Path) -> Result<Vec<u8>, TokenFileError> {
    let data = std::fs::read(path).map_err(|source| TokenFileError::Read {
        name: name.to_owned(),
        path: path.to_owned(),
        source,
    })?;
    let raw = trim_space(&data);
    if raw.is_empty() {
        return Err(TokenFileError::Empty {
            name: name.to_owned(),
            path: path.to_owned(),
        });
    }
    Ok(raw.to_vec())
}

/// Reads every configured token from its file. The tokens that loaded come back beside the
/// error, which lists every file that did not.
#[must_use]
pub fn load_tokens(configs: &[TokenConfig]) -> (Vec<Token>, Option<LoadTokensError>) {
    let mut tokens = Vec::with_capacity(configs.len());
    let mut problems = Vec::new();
    for config in configs {
        match read_token(&config.name, &config.token_file) {
            Ok(raw) => tokens.push(Token {
                name: config.name.clone(),
                role: config.role,
                raw,
            }),
            Err(error) => problems.push(error),
        }
    }
    (
        tokens,
        (!problems.is_empty()).then_some(LoadTokensError(problems)),
    )
}

/// The startup check: every configured token file loads.
///
/// # Errors
///
/// Every file that cannot be used.
pub fn check_files(tokens: &[config::ApiToken]) -> Result<(), LoadTokensError> {
    let problems: Vec<TokenFileError> = tokens
        .iter()
        .filter_map(|token| read_token(&token.name, &token.token_file).err())
        .collect();
    if problems.is_empty() {
        Ok(())
    } else {
        Err(LoadTokensError(problems))
    }
}

/// The `api_tokens` check.
#[derive(Clone)]
pub struct ApiTokens {
    tokens: Arc<[Token]>,
    gate: Arc<dyn Gate>,
}

impl fmt::Debug for ApiTokens {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        formatter
            .debug_struct("ApiTokens")
            .field("tokens", &self.tokens)
            .finish_non_exhaustive()
    }
}

impl ApiTokens {
    /// The check over the configured tokens, read now, with each comparison admitted by `gate`.
    ///
    /// The controller refuses to start on an unusable token file ([`check_files`]); this is the
    /// second lock: a token whose file cannot be used is logged and left out, so it
    /// authenticates nobody, while the tokens that loaded keep working.
    #[must_use]
    pub fn new(configs: &[TokenConfig], gate: Arc<dyn Gate>) -> Self {
        let (tokens, problems) = load_tokens(configs);
        if let Some(problems) = problems {
            tracing::warn!(err = %problems, "api_token file unusable; token skipped");
        }
        Self {
            tokens: tokens.into(),
            gate,
        }
    }

    /// Authenticates a request by its Bearer token.
    ///
    /// # Errors
    ///
    /// Unauthenticated with [`CHALLENGE_MISSING`] without a token, refused when the gate refuses
    /// the comparison, and unauthenticated with [`CHALLENGE_INVALID`] when it matches nothing.
    pub fn authenticate(&self, request: &Request<'_>) -> Result<Identity, Denial> {
        let Some(raw) = bearer::token(request.authorization()) else {
            return Err(Denial::Unauthenticated {
                challenge: Some(CHALLENGE_MISSING),
            });
        };
        let attempt = self
            .gate
            .admit(request, AuthMode::ApiTokens, Cost::Cheap)
            .map_err(Denial::Refused)?;
        let found = self
            .tokens
            .iter()
            .find(|token| bool::from(token.raw.ct_eq(raw)));
        let Some(token) = found else {
            attempt.failed(Reason::UnknownToken);
            return Err(Denial::Unauthenticated {
                challenge: Some(CHALLENGE_INVALID),
            });
        };
        attempt.succeeded();
        Ok(Identity {
            actor: token.name.clone(),
            role: token.role,
            source: Source::ApiToken,
        })
    }
}

#[cfg(test)]
mod tests;
