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

//! The reader: a Compose file's bytes as the text the parser reads, or why they are none.
//!
//! UTF-8 only. libyaml, which Compose reads the file with, also reads UTF-16, and reads NEL
//! (U+0085), LINE SEPARATOR (U+2028) and PARAGRAPH SEPARATOR (U+2029) as line breaks, where
//! granit, a YAML 1.2 parser, reads them as text. NEL becomes a line feed, as libyaml's reader
//! makes it; a file that holds U+2028 or U+2029, which libyaml keeps as they are, is refused
//! rather than read as something other than what Compose reads.

use super::YamlError;

/// NEL, which libyaml's reader turns into a line feed.
const NEL: char = '\u{85}';

/// The characters libyaml reads as line breaks and keeps, and granit reads as text.
const LINE_BREAKS_TO_COMPOSE: [(char, &str); 2] = [
    ('\u{2028}', "LINE SEPARATOR (U+2028)"),
    ('\u{2029}', "PARAGRAPH SEPARATOR (U+2029)"),
];

/// The text of `source`.
///
/// # Errors
///
/// [`YamlError::Unsupported`] for UTF-16 and for U+2028 or U+2029, which Compose reads as a line
/// break and granit as text; [`YamlError::Syntax`] for bytes that are not UTF-8 and for a character YAML
/// does not allow.
pub(super) fn decode(source: &[u8]) -> Result<String, YamlError> {
    if source.starts_with(&[0xFF, 0xFE]) || source.starts_with(&[0xFE, 0xFF]) {
        return Err(YamlError::Unsupported(
            "is UTF-16: save it as UTF-8, the only encoding the scan reads".to_owned(),
        ));
    }
    let text = std::str::from_utf8(source).map_err(|error| {
        let valid = source.get(..error.valid_up_to()).unwrap_or_default();
        let line = line_of(std::str::from_utf8(valid).unwrap_or_default());
        YamlError::Syntax(format!("line {line}: the text is not UTF-8"))
    })?;
    let mut decoded = String::with_capacity(text.len());
    let mut line = 1;
    let mut column = 0;
    let mut previous = None;
    for character in text.chars() {
        let character = if character == NEL { '\n' } else { character };
        column += 1;
        if let Some((_, name)) = LINE_BREAKS_TO_COMPOSE
            .iter()
            .find(|(breaking, _)| *breaking == character)
        {
            return Err(YamlError::Unsupported(format!(
                "has a {name} on line {line}, which Compose reads as a line break and the scan \
                 as text: write a line feed instead"
            )));
        }
        if !printable(character) {
            return Err(YamlError::Syntax(format!(
                "line {line}, column {column}: control character U+{:04X} is not allowed",
                u32::from(character)
            )));
        }
        if breaks_line(previous, character) {
            line += 1;
        }
        if matches!(character, '\r' | '\n') {
            column = 0;
        }
        previous = Some(character);
        decoded.push(character);
    }
    Ok(decoded)
}

/// YAML's printable set (`c-printable`), which libyaml's reader enforces. go.yaml.in/yaml/v4,
/// which compose-go reads the file with, also takes the C1 controls (U+0080 to U+009F): here the
/// scan is stricter than Compose, on the safe side.
fn printable(character: char) -> bool {
    matches!(
        u32::from(character),
        0x09 | 0x0A | 0x0D | 0x20..=0x7E | 0xA0..=0xD7FF | 0xE000..=0xFFFD | 0x1_0000..
    )
}

/// Whether `character` (NEL already a line feed) ends a line after `previous`, as the parser
/// breaks lines: a carriage return, or a line feed but the one of a CRLF, whose CR already did.
fn breaks_line(previous: Option<char>, character: char) -> bool {
    match character {
        '\r' => true,
        '\n' => previous != Some('\r'),
        _ => false,
    }
}

/// The 1-based line the end of `text` is on.
fn line_of(text: &str) -> usize {
    let mut line = 1;
    let mut previous = None;
    for character in text.chars() {
        let character = if character == NEL { '\n' } else { character };
        if breaks_line(previous, character) {
            line += 1;
        }
        previous = Some(character);
    }
    line
}
