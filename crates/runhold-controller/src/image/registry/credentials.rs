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
//! Per-host registry credentials, read from files or the environment at startup (`creds.go`,
//! `secret.go`). Never logged, stored or returned: [`Secret`] prints and serializes as `***`.

use std::collections::HashMap;
use std::fmt;
use std::fs::File;
use std::io::Read as _;
use std::path::Path;

use runhold_protocol::go_text::quote;
use runhold_protocol::registry::hostnorm;

use crate::config::Registry;
use crate::http::server::errno_text;

/// `auth.type` for file-backed credentials.
const AUTH_TYPE_FILE: &str = "file";
/// `auth.type` for environment-backed credentials.
const AUTH_TYPE_ENV: &str = "env";
/// What `String()` and `MarshalJSON` write for a secret.
const REDACTED: &str = "***";

/// A sensitive value (`Secret`): its `Debug`, `Display` and JSON form are always `***`, so it
/// cannot leak through a log, a JSON body or a format string. The bytes are Go's string's: a
/// file or variable is taken as it is, whatever its encoding.
#[derive(Clone, Default, PartialEq, Eq)]
pub struct Secret(Vec<u8>);

impl Secret {
    /// Reads a secret from `path`, trailing white space trimmed (`SecretFromFile`).
    ///
    /// # Errors
    ///
    /// The file cannot be opened or read, in Go's words.
    pub fn from_file(path: &Path) -> Result<Self, CredentialError> {
        let quoted = quote(&path.to_string_lossy());
        let failed = |op: &str, error: &std::io::Error| {
            CredentialError(format!(
                "read secret file {quoted}: {op} {}: {}",
                path.display(),
                errno_text(error)
            ))
        };
        let mut data = Vec::new();
        File::open(path)
            .map_err(|error| failed("open", &error))?
            .read_to_end(&mut data)
            .map_err(|error| failed("read", &error))?;
        let end = data
            .iter()
            .rposition(|byte| !matches!(byte, b' ' | b'\t' | b'\r' | b'\n'))
            .map_or(0, |last| last + 1);
        data.truncate(end);
        Ok(Self(data))
    }

    /// Reads a secret from the variable `name`, which must be set and non-empty
    /// (`SecretFromEnv`).
    ///
    /// # Errors
    ///
    /// The variable is unset or empty.
    pub fn from_env(name: &str) -> Result<Self, CredentialError> {
        match std::env::var_os(name) {
            Some(value) if !value.is_empty() => Ok(Self(value.into_encoded_bytes())),
            _ => Err(CredentialError(format!(
                "env var {}: env var is not set or empty",
                quote(name)
            ))),
        }
    }

    /// The raw value (`Value`). Never log it, store it or return it to a caller.
    #[must_use]
    pub fn expose(&self) -> &[u8] {
        &self.0
    }
}

impl fmt::Debug for Secret {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        formatter.write_str(REDACTED)
    }
}

impl fmt::Display for Secret {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        formatter.write_str(REDACTED)
    }
}

impl serde::Serialize for Secret {
    fn serialize<S: serde::Serializer>(&self, serializer: S) -> Result<S::Ok, S::Error> {
        serializer.serialize_str(REDACTED)
    }
}

/// One host's credential (`credential`).
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Credential {
    /// The user name. Not a secret, but read the same way.
    pub(super) username: Secret,
    /// The password or token.
    pub(super) password: Secret,
}

impl Credential {
    /// The user name's bytes.
    #[must_use]
    pub fn username(&self) -> &[u8] {
        self.username.expose()
    }
}

/// A registry configuration Runhold refuses (`NewCredentialStore`'s error), in Go's words.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct CredentialError(String);

impl fmt::Display for CredentialError {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        formatter.write_str(&self.0)
    }
}

impl std::error::Error for CredentialError {}

/// The credentials of every configured registry, by canonical host (`CredentialStore`). A host
/// it does not hold is asked anonymously.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct CredentialStore {
    entries: HashMap<String, Credential>,
}

impl CredentialStore {
    /// Builds the store from `registries` (`NewCredentialStore`), refusing an inline password,
    /// an unknown `auth.type`, a host that does not normalize, and two entries for one registry.
    ///
    /// # Errors
    ///
    /// The first entry refused, with Go's text.
    pub fn new(registries: &[Registry]) -> Result<Self, CredentialError> {
        let mut entries = HashMap::with_capacity(registries.len());
        for registry in registries {
            let host = quote(&registry.host);
            let canonical = hostnorm::normalize(&registry.host)
                .map_err(|error| CredentialError(format!("registry {host}: {error}")))?;
            if entries.contains_key(&canonical) {
                return Err(CredentialError(format!(
                    "registry {host}: normalizes to {}, which is already configured by another registries[] entry",
                    quote(&canonical)
                )));
            }
            if !registry.auth.password.is_empty() {
                return Err(CredentialError(format!(
                    "registry {host}: plaintext password is not allowed; use password_file or password_env instead"
                )));
            }
            let credential = match registry.auth.kind.as_str() {
                AUTH_TYPE_FILE => from_files(registry),
                AUTH_TYPE_ENV => from_env(registry),
                other => {
                    return Err(CredentialError(format!(
                        "registry {host}: unsupported auth type {}; supported types are {} and {}",
                        quote(other),
                        quote(AUTH_TYPE_FILE),
                        quote(AUTH_TYPE_ENV)
                    )));
                }
            }
            .map_err(|error| CredentialError(format!("registry {host}: {error}")))?;
            entries.insert(canonical, credential);
        }
        Ok(Self { entries })
    }

    /// The credential for `host` (`AuthFor`); `None` means anonymous and unmatched, also for a
    /// host that does not normalize, so a caller can tell a deliberate anonymous lookup from a
    /// configuration gap.
    #[must_use]
    pub fn credential_for(&self, host: &str) -> Option<&Credential> {
        hostnorm::normalize(host)
            .ok()
            .and_then(|canonical| self.entries.get(&canonical))
    }
}

/// `loadCredential`.
fn from_files(registry: &Registry) -> Result<Credential, CredentialError> {
    let auth = &registry.auth;
    if auth.username_file.as_os_str().is_empty() {
        return Err(CredentialError(
            r#"username_file is required for auth type "file""#.to_owned(),
        ));
    }
    if auth.password_file.as_os_str().is_empty() {
        return Err(CredentialError(
            r#"password_file is required for auth type "file""#.to_owned(),
        ));
    }
    let username = Secret::from_file(&auth.username_file)
        .map_err(|error| CredentialError(format!("load username: {error}")))?;
    let password = Secret::from_file(&auth.password_file)
        .map_err(|error| CredentialError(format!("load password: {error}")))?;
    Ok(Credential { username, password })
}

/// `loadCredentialFromEnv`.
fn from_env(registry: &Registry) -> Result<Credential, CredentialError> {
    let auth = &registry.auth;
    if auth.username_env.is_empty() {
        return Err(CredentialError(
            r#"username_env is required for auth type "env""#.to_owned(),
        ));
    }
    if auth.password_env.is_empty() {
        return Err(CredentialError(
            r#"password_env is required for auth type "env""#.to_owned(),
        ));
    }
    let username = Secret::from_env(&auth.username_env)
        .map_err(|error| CredentialError(format!("load username from env: {error}")))?;
    let password = Secret::from_env(&auth.password_env)
        .map_err(|error| CredentialError(format!("load password from env: {error}")))?;
    Ok(Credential { username, password })
}
