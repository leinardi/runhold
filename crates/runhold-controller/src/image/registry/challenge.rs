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
//! `WWW-Authenticate` challenges as go-containerregistry reads them
//! (`remote/internal/authchallenge`, from docker/distribution).

use std::collections::BTreeMap;

/// One challenge: its scheme, lower-cased, and its parameters, keys lower-cased.
#[derive(Debug, Clone, PartialEq, Eq)]
pub(super) struct Challenge {
    pub(super) scheme: String,
    pub(super) parameters: BTreeMap<String, String>,
}

/// The challenges of a 401's `WWW-Authenticate` headers (`ResponseChallenges`); none for any
/// other status.
pub(super) fn response_challenges(
    status: u16,
    headers: &reqwest::header::HeaderMap,
) -> Vec<Challenge> {
    if status != 401 {
        return Vec::new();
    }
    headers
        .get_all(reqwest::header::WWW_AUTHENTICATE)
        .iter()
        .filter_map(|value| {
            let (scheme, parameters) = parse_value_and_params(value.as_bytes());
            (!scheme.is_empty()).then_some(Challenge { scheme, parameters })
        })
        .collect()
}

/// The first `basic` or `bearer` challenge, else the first (`pickFromMultipleChallenges`).
pub(super) fn pick(challenges: &[Challenge]) -> Option<&Challenge> {
    challenges
        .iter()
        .find(|challenge| matches!(challenge.scheme.as_str(), "basic" | "bearer"))
        .or_else(|| challenges.first())
}

/// A token byte: ASCII, not a control, not a separator.
const fn is_token(byte: u8) -> bool {
    byte.is_ascii()
        && !byte.is_ascii_control()
        && !matches!(
            byte,
            b' ' | b'\t'
                | b'"'
                | b'('
                | b')'
                | b','
                | b'/'
                | b':'
                | b';'
                | b'<'
                | b'='
                | b'>'
                | b'?'
                | b'@'
                | b'['
                | b']'
                | b'\\'
                | b'{'
                | b'}'
        )
}

const fn is_space(byte: u8) -> bool {
    matches!(byte, b' ' | b'\t' | b'\r' | b'\n')
}

/// `parseValueAndParams`: the scheme and the parameters up to the first malformed one.
fn parse_value_and_params(header: &[u8]) -> (String, BTreeMap<String, String>) {
    let mut parameters = BTreeMap::new();
    let (value, rest) = expect_token(header);
    if value.is_empty() {
        return (String::new(), parameters);
    }
    let scheme = String::from_utf8_lossy(value).to_ascii_lowercase();
    let mut with_comma = Vec::with_capacity(rest.len() + 1);
    with_comma.push(b',');
    with_comma.extend_from_slice(skip_space(rest));
    let mut rest: &[u8] = &with_comma;
    while let Some(after_comma) = rest.strip_prefix(b",") {
        let (key, after_key) = expect_token(skip_space(after_comma));
        if key.is_empty() {
            break;
        }
        let Some(after_equals) = after_key.strip_prefix(b"=") else {
            break;
        };
        let (value, after_value) = expect_token_or_quoted(after_equals);
        if value.is_empty() {
            break;
        }
        parameters.insert(
            String::from_utf8_lossy(key).to_ascii_lowercase(),
            String::from_utf8_lossy(&value).into_owned(),
        );
        rest = skip_space(after_value);
    }
    (scheme, parameters)
}

fn skip_space(text: &[u8]) -> &[u8] {
    let start = text.iter().take_while(|byte| is_space(**byte)).count();
    &text[start..]
}

fn expect_token(text: &[u8]) -> (&[u8], &[u8]) {
    let end = text.iter().take_while(|byte| is_token(**byte)).count();
    text.split_at(end)
}

/// `expectTokenOrQuoted`: a token, or a quoted string with its backslash escapes removed; an
/// unterminated quote yields nothing.
fn expect_token_or_quoted(text: &[u8]) -> (Vec<u8>, &[u8]) {
    let Some(quoted) = text.strip_prefix(b"\"") else {
        let (token, rest) = expect_token(text);
        return (token.to_vec(), rest);
    };
    let mut value = Vec::with_capacity(quoted.len());
    let mut escape = false;
    for (index, byte) in quoted.iter().enumerate() {
        match (escape, *byte) {
            (true, other) => {
                escape = false;
                value.push(other);
            }
            (false, b'\\') => escape = true,
            (false, b'"') => return (value, &quoted[index + 1..]),
            (false, other) => value.push(other),
        }
    }
    (Vec::new(), &[])
}
