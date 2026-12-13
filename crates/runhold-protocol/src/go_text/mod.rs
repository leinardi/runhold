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

//! Go's text functions where Rust's differ: `strconv.Quote` (the `%q` of an error text),
//! `strings.ToLower`, `unicode.ToUpper`, `time.Duration.String`, and the parsers `time.ParseDuration`
//! and `strconv.ParseBool`.
//!
//! Both follow Go's Unicode 15 tables, generated from Go into `tables.rs`. Rust's own
//! `to_lowercase` maps `İ` to two characters and lowercases a final sigma by context, and its
//! `escape_debug` escapes by other rules than `strconv.IsPrint`.

mod duration;
mod parse;
mod tables;

use std::fmt::Write as _;

pub use self::duration::format_duration;
pub use self::parse::{BoolError, DurationError, parse_bool, parse_duration};

/// Go's `strings.Fields` over bytes: the runs between Unicode white space, an invalid byte
/// counting as a character of its own.
#[must_use]
pub fn fields(value: &[u8]) -> Vec<&[u8]> {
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

/// Go's `strconv.Quote`: `text` in double quotes, with Go's escapes.
#[must_use]
pub fn quote(text: &str) -> String {
    let mut out = String::with_capacity(text.len() + 2);
    out.push('"');
    for character in text.chars() {
        match character {
            '"' => out.push_str("\\\""),
            '\\' => out.push_str("\\\\"),
            '\u{07}' => out.push_str("\\a"),
            '\u{08}' => out.push_str("\\b"),
            '\u{0c}' => out.push_str("\\f"),
            '\n' => out.push_str("\\n"),
            '\r' => out.push_str("\\r"),
            '\t' => out.push_str("\\t"),
            '\u{0b}' => out.push_str("\\v"),
            printable if is_print(printable) => out.push(printable),
            other => {
                let code = u32::from(other);
                // write! to a String cannot fail.
                let _ = match code {
                    0..0x80 => write!(out, "\\x{code:02x}"),
                    0x80..0x1_0000 => write!(out, "\\u{code:04x}"),
                    _ => write!(out, "\\U{code:08x}"),
                };
            }
        }
    }
    out.push('"');
    out
}

/// Go's `strconv.IsPrint`: letters, marks, numbers, punctuation, symbols and the ASCII space.
#[must_use]
pub fn is_print(character: char) -> bool {
    let code = u32::from(character);
    if code < 0x80 {
        return (0x20..0x7f).contains(&code);
    }
    let index = tables::PRINTABLE.partition_point(|&(_, last)| last < code);
    tables::PRINTABLE
        .get(index)
        .is_some_and(|&(first, _)| first <= code)
}

/// Go's `strings.ToLower`: each code point mapped on its own by `unicode.ToLower`.
#[must_use]
pub fn to_lower(text: &str) -> String {
    text.chars().map(lower).collect()
}

/// Go's `unicode.ToUpper` of one code point: its simple upper case, never two characters (Rust's
/// `to_uppercase` maps `ß` to `SS` and `ᾳ` to `ΑΙ`).
#[must_use]
pub fn upper(character: char) -> char {
    let code = u32::from(character);
    tables::TO_UPPER
        .binary_search_by_key(&code, |&(lower, _)| lower)
        .ok()
        .and_then(|index| tables::TO_UPPER.get(index))
        .and_then(|&(_, raised)| char::from_u32(raised))
        .unwrap_or(character)
}

fn lower(character: char) -> char {
    let code = u32::from(character);
    tables::TO_LOWER
        .binary_search_by_key(&code, |&(upper, _)| upper)
        .ok()
        .and_then(|index| tables::TO_LOWER.get(index))
        .and_then(|&(_, lowered)| char::from_u32(lowered))
        .unwrap_or(character)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn quote_escapes_as_go() {
        // Go: strconv.Quote of each input (go1.26.11).
        let cases = [
            ("plain", "\"plain\""),
            ("q\"b\\", "\"q\\\"b\\\\\""),
            (
                "\u{07}\u{08}\u{0c}\n\r\t\u{0b}",
                "\"\\a\\b\\f\\n\\r\\t\\v\"",
            ),
            ("\u{01}\u{1f}\u{7f}", "\"\\x01\\x1f\\x7f\""),
            ("é日本😀", "\"é日本😀\""),
            (
                "\u{a0}\u{200b}\u{2028}\u{e000}",
                "\"\\u00a0\\u200b\\u2028\\ue000\"",
            ),
            ("\u{10ffff}\u{e0001}", "\"\\U0010ffff\\U000e0001\""),
            (" ", "\" \""),
        ];
        for (input, want) in cases {
            assert_eq!(quote(input), want, "input {input:?}");
        }
    }

    #[test]
    fn upper_maps_one_code_point_to_one() {
        // Go: unicode.ToUpper of each (go1.26.11, target/portgen-phase-m5-4/go_to_upper.txt).
        let cases = [
            ('a', 'A'),
            ('é', 'É'),
            ('ǆ', 'Ǆ'),
            ('ǅ', 'Ǆ'),
            ('ß', 'ß'),
            ('ﬁ', 'ﬁ'),
            ('ᾳ', 'ᾼ'),
            ('1', '1'),
            ('A', 'A'),
            ('\u{1e943}', '\u{1e921}'),
        ];
        for (input, want) in cases {
            assert_eq!(upper(input), want, "input {input:?}");
        }
    }

    #[test]
    fn to_lower_maps_each_code_point_alone() {
        assert_eq!(to_lower("ÉTOILE.IO"), "étoile.io");
        assert_eq!(to_lower("İ"), "i", "Go maps U+0130 to a plain i");
        assert_eq!(to_lower("ΣΑΣ"), "σασ", "no final sigma");
        assert_eq!(to_lower("ﬁ"), "ﬁ");
    }
}
