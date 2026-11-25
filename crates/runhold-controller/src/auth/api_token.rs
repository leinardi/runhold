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
use std::fs::File;
use std::io::{self, Read as _};
use std::os::unix::fs::MetadataExt as _;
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
        source: io::Error,
    },
    /// The file holds nothing but white space.
    #[error("api token {name:?}: api token file is empty: {path:?}")]
    Empty {
        /// The token.
        name: String,
        /// The file.
        path: PathBuf,
    },
    /// The file is the one an earlier entry reads under another role (difference 39): its
    /// device and inode are that entry's, whatever path spells it.
    #[error(
        "api token {name:?} (entry {index}): token file {path:?} is the file of api token \
         {first_name:?} (entry {first_index}) under another role"
    )]
    SharedAcrossRoles {
        /// The later entry's index in `auth.api_tokens`.
        index: usize,
        /// Its name.
        name: String,
        /// Its file, as configured.
        path: PathBuf,
        /// The earlier entry's index.
        first_index: usize,
        /// Its name.
        first_name: String,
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

/// The configured tokens as the one startup load read them: the only input [`ApiTokens`] takes,
/// so no token file is opened again after the checks ran on what was read.
#[derive(Debug, Clone, Default)]
pub struct LoadedTokens {
    tokens: Vec<Token>,
}

impl LoadedTokens {
    /// How many tokens can authenticate.
    #[must_use]
    pub const fn len(&self) -> usize {
        self.tokens.len()
    }

    /// Whether none can.
    #[must_use]
    pub const fn is_empty(&self) -> bool {
        self.tokens.is_empty()
    }
}

/// One file as one handle read it: the trimmed token and the file's identity.
struct ReadFile {
    raw: Vec<u8>,
    identity: (u64, u64),
}

/// Opens a token file. The one place a token file is opened, so a test can count the opens.
fn open(path: &Path) -> io::Result<File> {
    #[cfg(test)]
    tests::record_open(path);
    File::open(path)
}

/// Reads one token file through one handle: its device and inode from `fstat` on that handle,
/// then its content, trimmed of white space.
fn read_token(name: &str, path: &Path) -> Result<ReadFile, TokenFileError> {
    let read = || -> io::Result<ReadFile> {
        let mut file = open(path)?;
        let metadata = file.metadata()?;
        let mut data = Vec::new();
        file.read_to_end(&mut data)?;
        Ok(ReadFile {
            raw: data,
            identity: (metadata.dev(), metadata.ino()),
        })
    };
    let ReadFile { raw, identity } = read().map_err(|source| TokenFileError::Read {
        name: name.to_owned(),
        path: path.to_owned(),
        source,
    })?;
    let trimmed = trim_space(&raw);
    if trimmed.is_empty() {
        return Err(TokenFileError::Empty {
            name: name.to_owned(),
            path: path.to_owned(),
        });
    }
    Ok(ReadFile {
        raw: trimmed.to_vec(),
        identity,
    })
}

/// The startup load (Go's `checkAuthFiles` and `LoadTokens` in one read): every configured
/// token file is opened once, and the set is refused when any file cannot be used or one file
/// (by device and inode) is read under two roles.
///
/// An entry whose role is not a role is read, so its file is still checked, but grants nothing;
/// the loader has refused such a role already.
///
/// # Errors
///
/// Every file that cannot be used and every file shared across roles, each naming its entries
/// and paths, never the content.
pub fn load(configs: &[config::ApiToken]) -> Result<LoadedTokens, LoadTokensError> {
    let mut tokens = Vec::with_capacity(configs.len());
    let mut held: Vec<(usize, Role, (u64, u64))> = Vec::with_capacity(configs.len());
    let mut problems = Vec::new();
    for (index, config) in configs.iter().enumerate() {
        let file = match read_token(&config.name, &config.token_file) {
            Ok(file) => file,
            Err(error) => {
                problems.push(error);
                continue;
            }
        };
        let Some(role) = Role::parse(&config.role) else {
            continue;
        };
        let shared = held
            .iter()
            .find(|(_, other, identity)| *identity == file.identity && *other != role);
        if let Some(&(first_index, _, _)) = shared {
            problems.push(TokenFileError::SharedAcrossRoles {
                index,
                name: config.name.clone(),
                path: config.token_file.clone(),
                first_index,
                first_name: configs
                    .get(first_index)
                    .map(|first| first.name.clone())
                    .unwrap_or_default(),
            });
        }
        held.push((index, role, file.identity));
        tokens.push(Token {
            name: config.name.clone(),
            role,
            raw: file.raw,
        });
    }
    if problems.is_empty() {
        Ok(LoadedTokens { tokens })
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
    /// The check over the tokens the startup [`load`] read, with each comparison admitted by
    /// `gate`. Startup refuses every unusable or shared file, so every configured token is here.
    #[must_use]
    pub fn new(tokens: LoadedTokens, gate: Arc<dyn Gate>) -> Self {
        Self {
            tokens: tokens.tokens.into(),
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
pub(crate) mod tests;
