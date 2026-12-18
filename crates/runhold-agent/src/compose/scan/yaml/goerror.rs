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

//! libyaml's reader, the refusals libyaml makes that granit does not, worded as yaml.v3 does,
//! and the repair for a comment glued to the token before it.
//!
//! yaml.v3 (`decode.go`, `parser.fail`) prints `yaml: line N: <problem>`; a parser error prints
//! the 0-based line, a scanner error the 1-based one, and a line of 0 is not printed.

use granit_parser::{ErrorKind, ScanError, Span};

use super::{Located, Repair, YamlError, byte_of};

/// A reader error: libyaml gives it no mark, so it has no line.
pub(super) fn plain(problem: &str) -> YamlError {
    YamlError::Syntax(format!("yaml: {problem}"))
}

/// A parser error at these 0-based lines.
pub(super) fn parser(problem: &str, context_line0: usize, problem_line0: usize) -> YamlError {
    located(problem, false, context_line0, problem_line0)
}

/// A scanner error at these 0-based lines.
pub(super) fn scanner(problem: &str, context_line0: usize, problem_line0: usize) -> YamlError {
    located(problem, true, context_line0, problem_line0)
}

fn located(problem: &str, scanner: bool, context_line0: usize, problem_line0: usize) -> YamlError {
    let line = if context_line0 == 0 {
        problem_line0
    } else {
        context_line0
    };
    if line == 0 {
        return plain(problem);
    }
    let printed = if scanner { line + 1 } else { line };
    YamlError::Syntax(format!("yaml: line {printed}: {problem}"))
}

/// libyaml's reader (`yaml_parser_update_buffer`): UTF-16 when the input starts with its byte
/// order mark, else UTF-8; each character checked against YAML's printable set, the first failure
/// reported; and NEL read as the line break it is to YAML 1.1 (libyaml's `read_line` makes it a
/// `\n`, which granit, a YAML 1.2 parser, would otherwise read as text).
///
/// libyaml decodes in 512-byte chunks as the scanner asks for them, so a syntax error more than
/// a chunk before a bad byte is reported first there; here the bad byte always wins.
pub(super) fn decode(source: &[u8]) -> Result<String, YamlError> {
    let characters = match source {
        [0xFF, 0xFE, rest @ ..] => utf16(rest, true)?,
        [0xFE, 0xFF, rest @ ..] => utf16(rest, false)?,
        _ => utf8(source)?,
    };
    let mut text = String::with_capacity(characters.len());
    for value in characters {
        let printable = matches!(value, 0x09 | 0x0A | 0x0D | 0x20..=0x7E | 0x85)
            || (0xA0..=0xD7FF).contains(&value)
            || (0xE000..=0xFFFD).contains(&value)
            || (0x1_0000..=0x10_FFFF).contains(&value);
        if !printable {
            return Err(plain("control characters are not allowed"));
        }
        let character = if value == 0x85 {
            '\n'
        } else {
            char::from_u32(value).ok_or_else(|| plain("invalid Unicode character"))?
        };
        text.push(character);
    }
    Ok(text)
}

fn utf8(source: &[u8]) -> Result<Vec<u32>, YamlError> {
    let mut characters = Vec::with_capacity(source.len());
    let mut index = 0;
    while let Some(&octet) = source.get(index) {
        let width = match octet {
            _ if octet & 0x80 == 0x00 => 1,
            _ if octet & 0xE0 == 0xC0 => 2,
            _ if octet & 0xF0 == 0xE0 => 3,
            _ if octet & 0xF8 == 0xF0 => 4,
            _ => return Err(plain("invalid leading UTF-8 octet")),
        };
        if width > source.len() - index {
            return Err(plain("incomplete UTF-8 octet sequence"));
        }
        let mut value = u32::from(match width {
            1 => octet & 0x7F,
            2 => octet & 0x1F,
            3 => octet & 0x0F,
            _ => octet & 0x07,
        });
        for offset in 1..width {
            let trailing = source.get(index + offset).copied().unwrap_or_default();
            if trailing & 0xC0 != 0x80 {
                return Err(plain("invalid trailing UTF-8 octet"));
            }
            value = (value << 6) + u32::from(trailing & 0x3F);
        }
        let shortest = match width {
            1 => true,
            2 => value >= 0x80,
            3 => value >= 0x800,
            _ => value >= 0x1_0000,
        };
        if !shortest {
            return Err(plain("invalid length of a UTF-8 sequence"));
        }
        if (0xD800..=0xDFFF).contains(&value) || value > 0x10_FFFF {
            return Err(plain("invalid Unicode character"));
        }
        characters.push(value);
        index += width;
    }
    Ok(characters)
}

fn utf16(source: &[u8], little_endian: bool) -> Result<Vec<u32>, YamlError> {
    let unit = |pair: &[u8]| -> u32 {
        let (low, high) = match pair {
            [first, second] if little_endian => (*first, *second),
            [first, second] => (*second, *first),
            _ => (0, 0),
        };
        u32::from(low) | (u32::from(high) << 8)
    };
    let mut characters = Vec::with_capacity(source.len() / 2);
    let mut index = 0;
    while index < source.len() {
        let Some(first) = source.get(index..index + 2) else {
            return Err(plain("incomplete UTF-16 character"));
        };
        let value = unit(first);
        if value & 0xFC00 == 0xDC00 {
            return Err(plain("unexpected low surrogate area"));
        }
        if value & 0xFC00 == 0xD800 {
            let Some(second) = source.get(index + 2..index + 4) else {
                return Err(plain("incomplete UTF-16 surrogate pair"));
            };
            let low = unit(second);
            if low & 0xFC00 != 0xDC00 {
                return Err(plain("expected low surrogate area"));
            }
            characters.push(0x1_0000 + ((value & 0x3FF) << 10) + (low & 0x3FF));
            index += 4;
        } else {
            characters.push(value);
            index += 2;
        }
    }
    Ok(characters)
}

/// libyaml decodes each `\u`/`\U` escape on its own and refuses a surrogate, where granit joins a
/// JSON-style surrogate pair into one character.
pub(super) fn check_unicode_escapes(text: &str, span: &Span) -> Result<(), Located> {
    let Some(source) = span.slice(text) else {
        return Ok(());
    };
    let mut chars = source.chars();
    while let Some(character) = chars.next() {
        if character != '\\' {
            continue;
        }
        let digits = match chars.next() {
            Some('u') => 4,
            Some('U') => 8,
            _ => continue,
        };
        let hex: String = chars.by_ref().take(digits).collect();
        let Ok(value) = u32::from_str_radix(&hex, 16) else {
            continue;
        };
        if (0xD800..=0xDFFF).contains(&value) || value > 0x10_FFFF {
            let line0 = span.start.line().saturating_sub(1);
            return Err(Located {
                index: span.start.index(),
                error: scanner("found invalid Unicode character escape code", line0, line0),
            });
        }
    }
    Ok(())
}

/// The repair that lets granit read on where libyaml does, if `error` is one.
pub(super) fn repair(error: &ScanError, text: &str) -> Option<Repair> {
    matches!(error.kind(), ErrorKind::CommentNotSeparated).then(|| {
        Repair::SeparateComment(
            error
                .marker()
                .byte_offset()
                .unwrap_or_else(|| byte_of(text, error.marker().index())),
        )
    })
}
