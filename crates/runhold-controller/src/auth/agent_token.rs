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

//! An agent's persistent token (`internal/auth/agenttoken`): 256 random bits, handed to the
//! agent once at enrollment and stored only as its SHA-256 hex digest, compared in constant time
//! (difference 10). Go hashed a UUID with bcrypt; a token issued by the Go controller does not
//! verify here, and its agent enrolls again.

use std::fmt::Write as _;

use sha2::{Digest as _, Sha256};
use subtle::ConstantTimeEq;

/// The token's random bytes: 256 bits.
const TOKEN_BYTES: usize = 32;

/// No random bytes could be drawn for a token.
#[derive(Debug, thiserror::Error)]
#[error("generate agent token: {0}")]
pub struct GenerateError(#[source] getrandom::Error);

/// A new token: the raw value to hand to the agent (64 lowercase hex digits) and the digest to
/// store.
///
/// # Errors
///
/// The system's random source failed.
pub fn generate() -> Result<(String, String), GenerateError> {
    let mut bytes = [0; TOKEN_BYTES];
    getrandom::fill(&mut bytes).map_err(GenerateError)?;
    let raw = hex(&bytes);
    let digest = digest(&raw);
    Ok((raw, digest))
}

/// Whether `raw` is the token `stored_digest` was made from. A stored value that is not a
/// digest (the revocation sentinel) matches nothing.
#[must_use]
pub fn verify(raw: &str, stored_digest: &str) -> bool {
    bool::from(digest(raw).as_bytes().ct_eq(stored_digest.as_bytes()))
}

/// The SHA-256 hex digest stored for `raw`.
fn digest(raw: &str) -> String {
    hex(&Sha256::digest(raw.as_bytes()))
}

fn hex(bytes: &[u8]) -> String {
    bytes
        .iter()
        .fold(String::with_capacity(bytes.len() * 2), |mut out, byte| {
            let _ = write!(out, "{byte:02x}");
            out
        })
}

#[cfg(test)]
mod tests;
