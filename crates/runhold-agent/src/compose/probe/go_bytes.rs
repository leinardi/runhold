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

//! Go's string functions over bytes that need not be UTF-8: a command's output and the proc
//! files are Go strings, which hold any bytes, and each invalid byte is a rune of its own there
//! (`utf8.DecodeRune`), never a space.

use std::fmt::Write as _;

use runhold_protocol::go_text::quote;

/// How many bytes of an unexpected answer a refusal quotes (`truncate`).
const QUOTED_LIMIT: usize = 64;

/// Go's `truncate`: at most 64 bytes, then `…`. The cut is a byte count, as Go's `value[:64]`,
/// so it may split a character.
pub(super) fn truncate(value: &[u8]) -> Vec<u8> {
    match value.get(..QUOTED_LIMIT) {
        Some(kept) if value.len() > QUOTED_LIMIT => [kept, "…".as_bytes()].concat(),
        _ => value.to_vec(),
    }
}

/// Go's `strconv.Quote` (the `%q` verb) of bytes: an invalid byte is written as `\xNN`.
pub(super) fn quote_bytes(value: &[u8]) -> String {
    let mut out = String::from("\"");
    for chunk in value.utf8_chunks() {
        let quoted = quote(chunk.valid());
        out.push_str(
            quoted
                .get(1..quoted.len().saturating_sub(1))
                .unwrap_or_default(),
        );
        for byte in chunk.invalid() {
            // write! to a String cannot fail.
            let _ = write!(out, "\\x{byte:02x}");
        }
    }
    out.push('"');
    out
}

/// Bytes as text, each invalid byte replaced by U+FFFD on its own, as Go's `encoding/json` writes
/// a string holding them (`from_utf8_lossy` would replace a truncated sequence once).
pub(crate) fn text(value: &[u8]) -> String {
    let mut out = String::with_capacity(value.len());
    for chunk in value.utf8_chunks() {
        out.push_str(chunk.valid());
        out.extend(chunk.invalid().iter().map(|_| char::REPLACEMENT_CHARACTER));
    }
    out
}

/// Go's `strings.TrimSpace`: Unicode white space off both ends; an invalid byte stops the trim.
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

/// Go's `strings.Fields`: the runs between Unicode white space.
pub(crate) fn fields(value: &[u8]) -> Vec<&[u8]> {
    let mut found = Vec::new();
    let mut start: Option<usize> = None;
    let mut offset = 0;
    for chunk in value.utf8_chunks() {
        for (index, character) in chunk.valid().char_indices() {
            let at = offset + index;
            if character.is_whitespace() {
                if let Some(begin) = start.take() {
                    found.extend(value.get(begin..at));
                }
            } else if start.is_none() {
                start = Some(at);
            }
        }
        offset += chunk.valid().len();
        if !chunk.invalid().is_empty() && start.is_none() {
            start = Some(offset);
        }
        offset += chunk.invalid().len();
    }
    if let Some(begin) = start {
        found.extend(value.get(begin..));
    }
    found
}
