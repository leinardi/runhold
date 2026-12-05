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

//! JSON as Go's `encoding/json` writes it, which both ends of a mixed run read until the cutover
//! (docs/features/technical-stack/rust.md, Mixed-run JSON drift).
//!
//! The payload types hold the rest of the contract in their serde attributes: a Go field with
//! `omitempty` skips its zero (`skip_serializing_if`), a nil slice or map without `omitempty` is an
//! `Option` written as `null`, struct fields keep Go's order, and maps are `BTreeMap`s, which
//! iterate in Go's sorted key order. This module adds what `serde_json` does differently from Go:
//! the `<`, `>`, `&`, U+2028 and U+2029 escapes, a raw payload compacted and escaped, Go's float
//! layout, the [`GoTime`] stamp and base64 for `[]byte`.

mod bytes;
mod time;

use std::io;

use serde::Serialize;
use serde_json::ser::Formatter;
use serde_json::value::RawValue;

pub use self::bytes::{base64_bytes, base64_bytes_opt};
pub use self::time::{GoTime, ParseTimeError};

/// Go's `json.Marshal`: Go's escapes, HTML characters included.
///
/// # Errors
///
/// Whatever `value`'s `Serialize` refuses, such as a [`GoTime`] outside the four-digit year.
pub fn to_vec<T: ?Sized + Serialize>(value: &T) -> Result<Vec<u8>, serde_json::Error> {
    write(value, GoFormatter { escape_html: true })
}

/// Go's `json.Marshal`, as text.
///
/// # Errors
///
/// As [`to_vec`].
pub fn to_string<T: ?Sized + Serialize>(value: &T) -> Result<String, serde_json::Error> {
    let bytes = to_vec(value)?;
    // The formatter writes only what it is given and the escapes, all UTF-8.
    String::from_utf8(bytes).map_err(|error| serde::ser::Error::custom(error.to_string()))
}

/// `value` encoded as Go would, held as a raw message (Go's `json.RawMessage`).
///
/// # Errors
///
/// As [`to_vec`].
pub fn to_raw_value<T: ?Sized + Serialize>(value: &T) -> Result<Box<RawValue>, serde_json::Error> {
    RawValue::from_string(to_string(value)?)
}

/// An `encoding/json` `Encoder` with `SetEscapeHTML(false)`, without its trailing newline: the
/// HTML characters stay as they are, the line separators are still escaped.
pub(crate) fn to_vec_unescaped<T: ?Sized + Serialize>(
    value: &T,
) -> Result<Vec<u8>, serde_json::Error> {
    write(value, GoFormatter { escape_html: false })
}

fn write<T: ?Sized + Serialize>(
    value: &T,
    formatter: GoFormatter,
) -> Result<Vec<u8>, serde_json::Error> {
    let mut out = Vec::with_capacity(128);
    let mut serializer = serde_json::Serializer::with_formatter(&mut out, formatter);
    value.serialize(&mut serializer)?;
    Ok(out)
}

/// `serde_json`'s compact output with Go's string escapes and float layout.
///
/// `serde_json` already escapes the control characters as Go 1.26 does (`\b`, `\f`, `\n`, `\r`,
/// `\t`, the rest as lower-case `\u00xx`) and leaves DEL as it is.
struct GoFormatter {
    escape_html: bool,
}

impl Formatter for GoFormatter {
    fn write_string_fragment<W>(&mut self, writer: &mut W, fragment: &str) -> io::Result<()>
    where
        W: ?Sized + io::Write,
    {
        write_escaped(writer, fragment, self.escape_html)
    }

    /// Go's `json.RawMessage` is compacted, and its strings escaped as any other.
    fn write_raw_fragment<W>(&mut self, writer: &mut W, fragment: &str) -> io::Result<()>
    where
        W: ?Sized + io::Write,
    {
        let mut in_string = false;
        let mut escaped = false;
        let mut start = 0;
        for (index, byte) in fragment.bytes().enumerate() {
            if in_string {
                if escaped {
                    escaped = false;
                } else if byte == b'\\' {
                    escaped = true;
                } else if byte == b'"' {
                    in_string = false;
                }
                continue;
            }
            match byte {
                b'"' => in_string = true,
                b' ' | b'\t' | b'\n' | b'\r' => {
                    write_escaped(writer, &fragment[start..index], self.escape_html)?;
                    start = index + 1;
                }
                _ => {}
            }
        }
        write_escaped(writer, &fragment[start..], self.escape_html)
    }

    fn write_f64<W>(&mut self, writer: &mut W, value: f64) -> io::Result<()>
    where
        W: ?Sized + io::Write,
    {
        let magnitude = value.abs();
        let text = if magnitude != 0.0 && !(1e-6..1e21).contains(&magnitude) {
            go_exponent(&format!("{value:e}"))
        } else {
            format!("{value}")
        };
        writer.write_all(text.as_bytes())
    }

    fn write_f32<W>(&mut self, writer: &mut W, value: f32) -> io::Result<()>
    where
        W: ?Sized + io::Write,
    {
        let magnitude = value.abs();
        let text = if magnitude != 0.0 && !(1e-6..1e21).contains(&magnitude) {
            go_exponent(&format!("{value:e}"))
        } else {
            format!("{value}")
        };
        writer.write_all(text.as_bytes())
    }
}

/// Rust's `1.5e21` and `1e-7` as Go writes them, `1.5e+21` and `1e-7`.
fn go_exponent(rust: &str) -> String {
    match rust.split_once('e') {
        Some((mantissa, exponent)) if !exponent.starts_with('-') => {
            format!("{mantissa}e+{exponent}")
        }
        _ => rust.to_owned(),
    }
}

/// `text`, already free of what `serde_json` escapes itself, with Go's other escapes.
fn write_escaped<W>(writer: &mut W, text: &str, escape_html: bool) -> io::Result<()>
where
    W: ?Sized + io::Write,
{
    let mut start = 0;
    for (index, character) in text.char_indices() {
        let escape = match character {
            '<' if escape_html => "\\u003c",
            '>' if escape_html => "\\u003e",
            '&' if escape_html => "\\u0026",
            '\u{2028}' => "\\u2028",
            '\u{2029}' => "\\u2029",
            _ => continue,
        };
        writer.write_all(&text.as_bytes()[start..index])?;
        writer.write_all(escape.as_bytes())?;
        start = index + character.len_utf8();
    }
    writer.write_all(&text.as_bytes()[start..])
}

/// Go's `omitempty` for a `bool`.
#[expect(
    clippy::trivially_copy_pass_by_ref,
    reason = "serde's skip_serializing_if passes a reference"
)]
pub(crate) fn is_false(value: &bool) -> bool {
    !value
}

/// Go's `omitempty` for a number.
pub(crate) fn is_zero<T: Default + PartialEq>(value: &T) -> bool {
    *value == T::default()
}

/// A `serde_json` map written in Go's order, its keys sorted byte by byte, whatever order the map
/// itself iterates in.
pub(crate) fn sorted_map<S: serde::Serializer>(
    map: &serde_json::Map<String, serde_json::Value>,
    serializer: S,
) -> Result<S::Ok, S::Error> {
    use serde::ser::SerializeMap as _;
    let mut entries: Vec<_> = map.iter().collect();
    entries.sort_by(|left, right| left.0.cmp(right.0));
    let mut out = serializer.serialize_map(Some(entries.len()))?;
    for (key, value) in entries {
        out.serialize_entry(key, &Sorted(value))?;
    }
    out.end()
}

/// [`sorted_map`] for a map Go may leave nil.
#[expect(
    clippy::ref_option,
    reason = "serde's serialize_with passes a reference to the field"
)]
pub(crate) fn sorted_map_opt<S: serde::Serializer>(
    map: &Option<serde_json::Map<String, serde_json::Value>>,
    serializer: S,
) -> Result<S::Ok, S::Error> {
    match map {
        Some(map) => sorted_map(map, serializer),
        None => serializer.serialize_none(),
    }
}

/// A JSON value written with every object's keys in Go's sorted order, whatever order the
/// value holds them in (`serde_json` keeps insertion order once a crate in the graph enables
/// `preserve_order`).
#[derive(Clone, Copy, Debug)]
pub struct Sorted<'value>(pub &'value serde_json::Value);

impl Serialize for Sorted<'_> {
    fn serialize<S: serde::Serializer>(&self, serializer: S) -> Result<S::Ok, S::Error> {
        use serde::ser::SerializeSeq as _;
        match self.0 {
            serde_json::Value::Object(map) => sorted_map(map, serializer),
            serde_json::Value::Array(items) => {
                let mut out = serializer.serialize_seq(Some(items.len()))?;
                for item in items {
                    out.serialize_element(&Sorted(item))?;
                }
                out.end()
            }
            scalar @ (serde_json::Value::Null
            | serde_json::Value::Bool(_)
            | serde_json::Value::Number(_)
            | serde_json::Value::String(_)) => scalar.serialize(serializer),
        }
    }
}

/// A `Vec` of JSON values, each written in Go's order.
#[expect(
    clippy::ref_option,
    reason = "serde's serialize_with passes a reference to the field"
)]
pub(crate) fn sorted_values_opt<S: serde::Serializer>(
    values: &Option<Vec<serde_json::Value>>,
    serializer: S,
) -> Result<S::Ok, S::Error> {
    use serde::ser::SerializeSeq as _;
    match values {
        Some(values) => {
            let mut out = serializer.serialize_seq(Some(values.len()))?;
            for value in values {
                out.serialize_element(&Sorted(value))?;
            }
            out.end()
        }
        None => serializer.serialize_none(),
    }
}

/// Whether an object key names `field` (lower-case ASCII) under `json.Unmarshal`'s matching:
/// Unicode simple case folding, under which the only non-ASCII letters that fold to ASCII ones
/// are `ſ` (to `s`) and the Kelvin sign (to `k`). A decoder that keeps Go's answers walks the
/// keys in document order with this, since Go lets the last matching key win.
#[must_use]
pub fn field_matches(key: &str, field: &str) -> bool {
    let mut wanted = field.chars();
    for character in key.chars() {
        let folded = match character {
            '\u{17f}' => 's',
            '\u{212a}' => 'k',
            ascii if ascii.is_ascii() => ascii.to_ascii_lowercase(),
            _ => return false,
        };
        if wanted.next() != Some(folded) {
            return false;
        }
    }
    wanted.next().is_none()
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn field_names_fold_as_go_matches_them() {
        assert!(field_matches("Kind", "kind"));
        assert!(field_matches("\u{212a}IND", "kind"));
        assert!(field_matches("Ta\u{17f}k", "task"));
        assert!(!field_matches("kinds", "kind"));
        assert!(!field_matches("kin", "kind"));
        assert!(!field_matches("k\u{e9}y", "key"));
    }

    #[test]
    fn floats_follow_go_layout() {
        // Go: json.Marshal of each value (go1.26.11).
        let cases = [
            (0.0, "0"),
            (1.0, "1"),
            (20.0, "20"),
            (5.13, "5.13"),
            (-0.5, "-0.5"),
            (1e20, "100000000000000000000"),
            (1e21, "1e+21"),
            (1.5e300, "1.5e+300"),
            (1e-6, "0.000001"),
            (1e-7, "1e-7"),
            (-2.5e-10, "-2.5e-10"),
        ];
        for (value, want) in cases {
            assert_eq!(to_string(&value).unwrap(), want, "value {value}");
        }
    }

    #[test]
    fn html_escapes_only_when_asked() {
        let text = "<a>&\u{2028}";
        assert_eq!(
            to_string(text).unwrap(),
            "\"\\u003ca\\u003e\\u0026\\u2028\""
        );
        let unescaped = String::from_utf8(to_vec_unescaped(text).unwrap()).unwrap();
        assert_eq!(unescaped, "\"<a>&\\u2028\"");
    }
}
