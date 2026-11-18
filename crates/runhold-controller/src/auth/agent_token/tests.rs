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

//! The Go agenttoken tests, ported to the SHA-256 token of difference 10. Go's tests checked
//! a bcrypt hash of a UUID; what they assert, a fresh token verifies, a wrong one does not and
//! two are never equal, holds unchanged.

use super::*;

/// Go: `TestGenerate_ProducesVerifiableToken`
#[test]
fn generate_produces_verifiable_token() {
    let (raw, digest) = generate().expect("a token");
    assert_eq!(raw.len(), 64, "{raw}");
    assert!(raw.bytes().all(|byte| byte.is_ascii_hexdigit()), "{raw}");
    assert_eq!(digest.len(), 64);
    assert_ne!(raw, digest);
    assert!(verify(&raw, &digest));
}

/// Go: `TestVerify_RejectsWrongToken`
#[test]
fn verify_rejects_wrong_token() {
    let (raw, digest) = generate().expect("a token");
    assert!(!verify("wrong-token", &digest));
    assert!(!verify(&raw[1..], &digest));
    // The revocation sentinel (`RevokeAgent`) is no digest, so nothing verifies against it.
    assert!(!verify(&raw, "!revoked"));
    assert!(!verify("", ""));
}

/// Go: `TestGenerate_TokensAreUnique`
#[test]
fn generate_tokens_are_unique() {
    let (first, _) = generate().expect("a token");
    let (second, _) = generate().expect("a token");
    assert_ne!(first, second);
}

/// The digest is SHA-256 of the token text, in lowercase hex: what `agents.token_hash` holds.
#[test]
fn the_digest_is_sha256_hex() {
    assert_eq!(
        digest("abc"),
        "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"
    );
}
