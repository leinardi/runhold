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

//! The Bearer credential of an `Authorization` header (`internal/auth/bearer`), shared by the API
//! tokens, the agent tokens and the enrollment token.

use super::trim_space;

/// The scheme, matched without regard to case (RFC 9110 §11.1).
const SCHEME: &[u8] = b"Bearer";

/// The token of an `Authorization` value of the Bearer scheme: the text after the first space,
/// trimmed; `None` for another scheme, no space, or an empty token. Only ASCII letters fold onto
/// `Bearer`'s, so ASCII case folding is Go's `strings.EqualFold` here.
#[must_use]
pub fn token(authorization: &[u8]) -> Option<&[u8]> {
    let space = authorization.iter().position(|byte| *byte == b' ')?;
    let (name, credential) = authorization.split_at(space);
    if !name.eq_ignore_ascii_case(SCHEME) {
        return None;
    }
    let token = trim_space(credential.get(1..).unwrap_or_default());
    (!token.is_empty()).then_some(token)
}

#[cfg(test)]
mod tests;
