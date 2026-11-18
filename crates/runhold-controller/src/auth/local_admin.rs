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

//! The `local_admin` mode (`internal/auth/localadmin`): HTTP Basic against a bcrypt hash read
//! from a file, granting the admin role.
//!
//! Only a password not verified before costs a bcrypt, and only that one asks the gate: the
//! console polls, and a throttle on every request would throttle the operator. A password bcrypt
//! accepted is remembered as an HMAC under a key drawn at startup, for the clients that proved
//! it; concurrent requests from one client carrying the same password share one admission and
//! one comparison.

use std::collections::{HashMap, VecDeque};
use std::fmt;
use std::path::{Path, PathBuf};
use std::sync::{Arc, Mutex, MutexGuard, PoisonError};

use base64::Engine as _;
use base64::engine::DecodePaddingMode;
use base64::engine::general_purpose::{GeneralPurpose, GeneralPurposeConfig};
use hmac::{Hmac, KeyInit, Mac};
use sha2::Sha256;
use subtle::ConstantTimeEq;
use tokio::sync::watch;

use super::admission::{Cost, Gate, Reason, Refusal};
use super::identity::{Identity, Role, Source};
use super::{Denial, Request, trim_space};
use crate::config::AuthMode;

mod bcrypt_hash;

#[cfg(test)]
pub(crate) use bcrypt_hash::matches as bcrypt_matches;

/// The challenge of every refusal alike: a browser prompts again after a typo only when it is
/// there, and its absence would tell a guesser which branch refused.
pub const CHALLENGE: &str = r#"Basic realm="runhold""#;

/// The actor of the local admin.
const ACTOR: &str = "admin";

/// The size of the cache's HMAC key: SHA-256's output size.
const CACHE_KEY_BYTES: usize = 32;

/// The clients the verified password is remembered for: an operator's few browsers and devices,
/// the least recently verified one forgotten first.
const CACHE_MAX_CLIENTS: usize = 16;

/// Go's `base64.StdEncoding`: padding required, trailing bits ignored.
const BASIC_ENCODING: GeneralPurpose = GeneralPurpose::new(
    &base64::alphabet::STANDARD,
    GeneralPurposeConfig::new()
        .with_decode_allow_trailing_bits(true)
        .with_decode_padding_mode(DecodePaddingMode::RequireCanonical),
);

/// Why a password file cannot be used. It names the path, never the content: bcrypt's own parse
/// error quotes the file's first byte, which for a plaintext password written in place of its
/// hash is a byte of the password.
#[derive(Debug, thiserror::Error)]
pub enum LoadHashError {
    /// The file could not be read.
    #[error("read password file {path:?}: {source}")]
    Read {
        /// The file.
        path: PathBuf,
        /// Why.
        #[source]
        source: std::io::Error,
    },
    /// The file holds nothing but white space.
    #[error("password file is empty: {path:?}")]
    Empty {
        /// The file.
        path: PathBuf,
    },
    /// The file holds something other than a bcrypt hash, most often the password itself.
    #[error("password file does not hold a bcrypt hash: {path:?}")]
    NotBcrypt {
        /// The file.
        path: PathBuf,
    },
}

/// A bcrypt hash as the password file holds it, trimmed of white space.
#[derive(Clone, PartialEq, Eq)]
pub struct PasswordHash(Vec<u8>);

impl fmt::Debug for PasswordHash {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        formatter.write_str("PasswordHash(..)")
    }
}

/// Reads the bcrypt hash `local_admin` verifies passwords against, with Go's `bcrypt.Cost` check.
///
/// # Errors
///
/// A file that cannot be read, holds nothing, or holds something other than a bcrypt hash.
pub fn load_hash(path: &Path) -> Result<PasswordHash, LoadHashError> {
    let data = std::fs::read(path).map_err(|source| LoadHashError::Read {
        path: path.to_owned(),
        source,
    })?;
    let hash = trim_space(&data);
    if hash.is_empty() {
        return Err(LoadHashError::Empty {
            path: path.to_owned(),
        });
    }
    if bcrypt_hash::Parsed::parse(hash).is_none() {
        return Err(LoadHashError::NotBcrypt {
            path: path.to_owned(),
        });
    }
    Ok(PasswordHash(hash.to_vec()))
}

/// Compares a password with a hash: whether it matches. bcrypt by default; a test swaps it.
type Compare = Arc<dyn Fn(&[u8], &[u8]) -> bool + Send + Sync>;

/// A check's answer: authenticated, refused before any comparison, or neither.
#[derive(Debug, Clone, PartialEq, Eq)]
enum Outcome {
    Authenticated,
    Denied,
    Refused(Refusal),
}

/// The `local_admin` check. It is cheap to clone: every clone is the same check.
#[derive(Clone)]
pub struct LocalAdmin {
    inner: Arc<Inner>,
}

impl fmt::Debug for LocalAdmin {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        formatter
            .debug_struct("LocalAdmin")
            .field("usable", &self.inner.hash.is_some())
            .finish_non_exhaustive()
    }
}

struct Inner {
    hash: Option<PasswordHash>,
    gate: Arc<dyn Gate>,
    compare: Compare,
    verified: VerifiedCache,
    flights: Mutex<HashMap<Vec<u8>, watch::Receiver<Option<Outcome>>>>,
}

impl LocalAdmin {
    /// The check against `password_file`, read now, with each bcrypt admitted by `gate`.
    ///
    /// The controller refuses to start on an unusable file ([`load_hash`]); this is the second
    /// lock: a check whose file cannot be used logs it and rejects every request.
    #[must_use]
    pub fn new(password_file: &Path, gate: Arc<dyn Gate>) -> Self {
        Self::with_compare(password_file, gate, Arc::new(bcrypt_hash::matches))
    }

    /// The check with another comparison than bcrypt, for tests.
    pub(crate) fn with_compare(
        password_file: &Path,
        gate: Arc<dyn Gate>,
        compare: Compare,
    ) -> Self {
        let hash = load_hash(password_file)
            .inspect_err(|error| {
                tracing::warn!(
                    err = %error,
                    "local_admin password file unusable; all requests will be rejected"
                );
            })
            .ok();
        Self {
            inner: Arc::new(Inner {
                hash,
                gate,
                compare,
                verified: VerifiedCache::new(),
                flights: Mutex::new(HashMap::new()),
            }),
        }
    }

    /// Authenticates a request by its Basic password, as the admin.
    ///
    /// # Errors
    ///
    /// Refused when the gate refuses the comparison; otherwise unauthenticated with
    /// [`CHALLENGE`], whatever the reason.
    pub async fn authenticate(&self, request: &Request<'_>) -> Result<Identity, Denial> {
        let challenge = Denial::Unauthenticated {
            challenge: Some(CHALLENGE),
        };
        if self.inner.hash.is_none() {
            return Err(challenge);
        }
        let Some(password) = basic_password(request.authorization()) else {
            return Err(challenge);
        };
        match self.verify(request, password).await {
            Outcome::Authenticated => Ok(Identity {
                actor: ACTOR.to_owned(),
                role: Role::Admin,
                source: Source::LocalAdmin,
            }),
            Outcome::Denied => Err(challenge),
            Outcome::Refused(refusal) => Err(Denial::Refused(refusal)),
        }
    }

    /// Answers from the verified cache when it can; otherwise concurrent requests from one
    /// client with the same password share one admission and one bcrypt: the console's first
    /// page load sends a dozen requests at once, before any has been verified.
    async fn verify(&self, request: &Request<'_>, password: Vec<u8>) -> Outcome {
        let inner = &self.inner;
        let client = inner.gate.client(request);
        let mac = inner.verified.sum(&password);
        if mac.is_some_and(|mac| inner.verified.holds(&mac, &client)) {
            return Outcome::Authenticated;
        }
        let Some(mac) = mac else {
            let (sender, receiver) = watch::channel(None);
            self.compare_admitted(request, password, None, &client, sender);
            return wait(receiver).await;
        };
        let flight = flight_key(&mac, &client);
        let receiver = {
            let mut flights = lock(&inner.flights);
            if let Some(receiver) = flights.get(&flight) {
                receiver.clone()
            } else {
                let (sender, receiver) = watch::channel(None);
                flights.insert(flight.clone(), receiver.clone());
                drop(flights);
                if inner.verified.holds(&mac, &client) {
                    self.finish(Some(&flight), &sender, Outcome::Authenticated);
                } else {
                    let flight = Some((mac, flight));
                    self.compare_admitted(request, password, flight, &client, sender);
                }
                receiver
            }
        };
        wait(receiver).await
    }

    /// Runs bcrypt once the gate has admitted it, on a task of its own, so a request dropped
    /// mid-comparison neither stops the comparison nor leaves its attempt or its flight open.
    fn compare_admitted(
        &self,
        request: &Request<'_>,
        password: Vec<u8>,
        flight: Option<([u8; 32], Vec<u8>)>,
        client: &str,
        sender: watch::Sender<Option<Outcome>>,
    ) {
        let attempt = match self
            .inner
            .gate
            .admit(request, AuthMode::LocalAdmin, Cost::Expensive)
        {
            Ok(attempt) => attempt,
            Err(refusal) => {
                let key = flight.as_ref().map(|(_, key)| key.as_slice());
                self.finish(key, &sender, Outcome::Refused(refusal));
                return;
            }
        };
        let check = self.clone();
        let client = client.to_owned();
        let flight_guard = Flight {
            check: self.clone(),
            key: flight.as_ref().map(|(_, key)| key.clone()),
            sender,
        };
        tokio::spawn(async move {
            let compare = Arc::clone(&check.inner.compare);
            let hash = check.inner.hash.clone();
            let matched = tokio::task::spawn_blocking(move || {
                hash.is_some_and(|hash| compare(&hash.0, &password))
            })
            .await
            .unwrap_or(false);
            let outcome = if matched {
                attempt.succeeded();
                if let Some((mac, _)) = &flight {
                    check.inner.verified.remember(mac, &client);
                }
                Outcome::Authenticated
            } else {
                attempt.failed(Reason::BadPassword);
                Outcome::Denied
            };
            flight_guard.finish(outcome);
        });
    }

    /// Ends a flight: it is forgotten, then its waiters get the outcome.
    fn finish(
        &self,
        flight: Option<&[u8]>,
        sender: &watch::Sender<Option<Outcome>>,
        outcome: Outcome,
    ) {
        if let Some(flight) = flight {
            lock(&self.inner.flights).remove(flight);
        }
        sender.send_replace(Some(outcome));
    }
}

/// A flight's comparison task's hold on it: finished with an outcome, or forgotten when the task
/// ends without one (the runtime shutting down mid-comparison, a panic), so later requests start a
/// flight of their own instead of waiting on one nobody will finish. Its waiters then deny.
struct Flight {
    check: LocalAdmin,
    key: Option<Vec<u8>>,
    sender: watch::Sender<Option<Outcome>>,
}

impl Flight {
    fn finish(mut self, outcome: Outcome) {
        let key = self.key.take();
        self.check.finish(key.as_deref(), &self.sender, outcome);
    }
}

impl Drop for Flight {
    fn drop(&mut self) {
        if let Some(key) = self.key.take() {
            lock(&self.check.inner.flights).remove(&key);
        }
    }
}

/// The outcome a flight publishes; a flight whose task ended without one denies.
async fn wait(mut receiver: watch::Receiver<Option<Outcome>>) -> Outcome {
    match receiver.wait_for(Option::is_some).await {
        Ok(outcome) => outcome.clone().unwrap_or(Outcome::Denied),
        Err(_) => Outcome::Denied,
    }
}

/// Names the verification of one password for one client.
fn flight_key(mac: &[u8; 32], client: &str) -> Vec<u8> {
    let mut key = Vec::with_capacity(mac.len() + 1 + client.len());
    key.extend_from_slice(mac);
    key.push(0);
    key.extend_from_slice(client.as_bytes());
    key
}

fn lock<T>(mutex: &Mutex<T>) -> MutexGuard<'_, T> {
    // Every change under these locks is a single insert, remove or push, so a poisoned lock
    // still guards a consistent value.
    mutex.lock().unwrap_or_else(PoisonError::into_inner)
}

/// The password of an `Authorization: Basic` value, as Go's `Request.BasicAuth` reads it: the
/// scheme in any ASCII case, then standard base64 (line breaks skipped), then the text after the
/// first colon.
fn basic_password(authorization: &[u8]) -> Option<Vec<u8>> {
    const PREFIX: &[u8] = b"Basic ";
    let (scheme, encoded) = authorization.split_at_checked(PREFIX.len())?;
    if !scheme.eq_ignore_ascii_case(PREFIX) {
        return None;
    }
    let encoded: Vec<u8> = encoded
        .iter()
        .copied()
        .filter(|byte| *byte != b'\r' && *byte != b'\n')
        .collect();
    let decoded = BASIC_ENCODING.decode(encoded).ok()?;
    let colon = decoded.iter().position(|byte| *byte == b':')?;
    Some(decoded.get(colon + 1..).unwrap_or_default().to_vec())
}

/// The one password bcrypt last accepted, as an HMAC under a key drawn at startup, and the
/// clients that proved it. It holds a MAC, never the password. Matching a MAC is cheap, so an
/// entry that answered anyone would let a client whose failure budget is spent keep guessing at
/// full speed; bound to the verifying clients, a guess from anywhere else still meets the gate.
struct VerifiedCache {
    /// `None` when no key could be drawn: every request then pays a bcrypt.
    key: Option<[u8; CACHE_KEY_BYTES]>,
    state: Mutex<CacheState>,
}

#[derive(Default)]
struct CacheState {
    mac: Option<[u8; 32]>,
    /// The least recently verified first.
    clients: VecDeque<String>,
}

impl VerifiedCache {
    fn new() -> Self {
        let mut key = [0; CACHE_KEY_BYTES];
        let key = match getrandom::fill(&mut key) {
            Ok(()) => Some(key),
            Err(error) => {
                tracing::warn!(err = %error, "local_admin verified-password cache disabled");
                None
            }
        };
        Self {
            key,
            state: Mutex::default(),
        }
    }

    fn sum(&self, password: &[u8]) -> Option<[u8; 32]> {
        let mut mac = <Hmac<Sha256> as KeyInit>::new_from_slice(self.key.as_ref()?).ok()?;
        mac.update(password);
        Some(mac.finalize().into_bytes().into())
    }

    fn holds(&self, mac: &[u8; 32], client: &str) -> bool {
        let state = lock(&self.state);
        state.mac.is_some_and(|known| bool::from(known.ct_eq(mac)))
            && state.clients.iter().any(|known| known == client)
    }

    fn remember(&self, mac: &[u8; 32], client: &str) {
        let mut state = lock(&self.state);
        if !state.mac.is_some_and(|known| bool::from(known.ct_eq(mac))) {
            state.mac = Some(*mac);
            state.clients.clear();
        }
        state.clients.retain(|known| known != client);
        if state.clients.len() == CACHE_MAX_CLIENTS {
            state.clients.pop_front();
        }
        state.clients.push_back(client.to_owned());
    }
}

#[cfg(test)]
mod tests;
