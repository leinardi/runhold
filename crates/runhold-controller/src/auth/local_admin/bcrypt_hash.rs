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

//! A stored bcrypt hash as golang.org/x/crypto v0.58.0's `bcrypt` reads it (`newFromHash`, which
//! `Cost` and `CompareHashAndPassword` share), with the `bcrypt` crate's Blowfish for the hash
//! itself. The `bcrypt` crate's own parser takes only 60-byte `$2a$`, `$2b$`, `$2x$` and `$2y$`
//! hashes with canonical base64; Go reads any major version up to `2`, an optional minor byte, a
//! signed two-byte cost, a salt whose trailing bits are ignored, and compares the first 31
//! characters of the stored hash text, so this is what decides which files load and which passwords match.

use base64::Engine as _;
use base64::engine::DecodePaddingMode;
use base64::engine::general_purpose::{GeneralPurpose, GeneralPurposeConfig};
use subtle::ConstantTimeEq;

/// Go's `minHashSize`.
const MIN_HASH_SIZE: usize = 59;
/// Go's `encodedSaltSize`.
const ENCODED_SALT_SIZE: usize = 22;
/// The length of the encoded hash a comparison computes (23 bytes in bcrypt's base64).
const ENCODED_HASH_SIZE: usize = 31;
/// Go's `majorVersion`: a newer one is refused.
const MAJOR_VERSION: u8 = b'2';
/// Go's `MinCost` and `MaxCost`.
const COSTS: std::ops::RangeInclusive<i64> = 4..=31;

/// Go's `bcEncoding` as `base64Decode` uses it: bcrypt's alphabet, trailing bits ignored.
const SALT_ENCODING: GeneralPurpose = GeneralPurpose::new(
    &base64::alphabet::BCRYPT,
    GeneralPurposeConfig::new()
        .with_decode_allow_trailing_bits(true)
        .with_decode_padding_mode(DecodePaddingMode::Indifferent),
);

/// The parts of a stored hash.
pub(super) struct Parsed<'stored> {
    cost: u32,
    salt: &'stored [u8],
    hash: &'stored [u8],
}

impl<'stored> Parsed<'stored> {
    /// Go's `newFromHash`; `None` where it fails.
    pub(super) fn parse(stored: &'stored [u8]) -> Option<Self> {
        if stored.len() < MIN_HASH_SIZE {
            return None;
        }
        let (&dollar, rest) = stored.split_first()?;
        let (&major, rest) = rest.split_first()?;
        if dollar != b'$' || major > MAJOR_VERSION {
            return None;
        }
        // An optional minor byte, then the `$` Go skips without looking at it.
        let rest = if rest.first() == Some(&b'$') {
            rest.get(1..)?
        } else {
            rest.get(2..)?
        };
        let cost = atoi(rest.get(..2)?).filter(|cost| COSTS.contains(cost))?;
        let rest = rest.get(3..)?;
        let (salt, hash) = rest.split_at_checked(ENCODED_SALT_SIZE)?;
        Some(Self {
            cost: u32::try_from(cost).ok()?,
            salt,
            hash,
        })
    }
}

/// Go's `strconv.Atoi` on the two cost bytes: an optional sign, then decimal digits.
fn atoi(text: &[u8]) -> Option<i64> {
    let (negative, digits) = match text.split_first()? {
        (b'+', digits) => (false, digits),
        (b'-', digits) => (true, digits),
        _ => (false, text),
    };
    if digits.is_empty() || !digits.iter().all(u8::is_ascii_digit) {
        return None;
    }
    let value: i64 = std::str::from_utf8(digits).ok()?.parse().ok()?;
    Some(if negative { -value } else { value })
}

/// Go's `CompareHashAndPassword(stored, password) == nil`: the password, hashed with the stored
/// cost and salt, gives the stored hash text.
pub(crate) fn matches(stored: &[u8], password: &[u8]) -> bool {
    let Some(parsed) = Parsed::parse(stored) else {
        return false;
    };
    let Ok(salt) = SALT_ENCODING.decode(parsed.salt) else {
        return false;
    };
    let Ok(salt) = <[u8; 16]>::try_from(salt) else {
        return false;
    };
    let Ok(parts) = bcrypt::hash_with_salt(password, parsed.cost, salt) else {
        return false;
    };
    let formatted = parts.format_for_version(bcrypt::Version::TwoB);
    let computed = formatted
        .as_bytes()
        .get(formatted.len().saturating_sub(ENCODED_HASH_SIZE)..)
        .unwrap_or_default();
    // Go rebuilds both hashes in a 60-byte array, so only the first 31 stored characters count:
    // more are cut off, and fewer leave zero bytes no encoded hash holds.
    parsed
        .hash
        .get(..ENCODED_HASH_SIZE)
        .is_some_and(|stored| bool::from(computed.ct_eq(stored)))
}
