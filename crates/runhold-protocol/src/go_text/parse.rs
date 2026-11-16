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

//! Go's `time.ParseDuration` and `strconv.ParseBool`, their errors' texts included: a wire
//! parameter Go parses with them reports its refusal in the action's result, which the console
//! shows. No crate reads Go's duration syntax with Go's errors (rust-port-go §2).
//!
//! `parse_duration` follows `time/format.go` of go1.26.11 line for line, its fraction arithmetic
//! in `f64` as Go's, and `time`'s own `quote`, which is not `strconv.Quote`.

use std::fmt::{self, Write as _};

use jiff::SignedDuration;

/// The largest magnitude a duration may reach before its sign, `1 << 63` nanoseconds.
const LIMIT: u64 = 1 << 63;

/// Text Go's `time.ParseDuration` refuses: `time: <message> "<text>"`.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct DurationError {
    message: String,
    text: String,
}

impl fmt::Display for DurationError {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(
            formatter,
            "time: {} {}",
            self.message,
            time_quote(&self.text)
        )
    }
}

impl std::error::Error for DurationError {}

/// Go's `time.ParseDuration`: a signed sequence of decimal numbers, each with an optional
/// fraction and a unit (`ns`, `us`, `µs`, `μs`, `ms`, `s`, `m`, `h`), such as `300ms`, `-1.5h`
/// or `2h45m`; a bare `0` is zero.
///
/// # Errors
///
/// Go's `invalid duration`, `missing unit in duration` or `unknown unit "<unit>" in duration`,
/// naming the whole text.
pub fn parse_duration(text: &str) -> Result<SignedDuration, DurationError> {
    let refuse = |message: String| DurationError {
        message,
        text: text.to_owned(),
    };
    let invalid = || refuse("invalid duration".to_owned());
    let mut rest = text.as_bytes();
    let mut negative = false;
    if let Some(&sign @ (b'-' | b'+')) = rest.first() {
        negative = sign == b'-';
        rest = &rest[1..];
    }
    if rest == b"0" {
        return Ok(SignedDuration::ZERO);
    }
    if rest.is_empty() {
        return Err(invalid());
    }
    let mut total: u64 = 0;
    while let Some(&first) = rest.first() {
        if !(first == b'.' || first.is_ascii_digit()) {
            return Err(invalid());
        }
        let before = rest.len();
        let (mut value, after) = leading_int(rest).ok_or_else(invalid)?;
        rest = after;
        let whole = before != rest.len();
        let (mut fraction, mut scale, mut decimals) = (0, 1.0, false);
        if let Some((b'.', after)) = rest.split_first() {
            let before = after.len();
            (fraction, scale, rest) = leading_fraction(after);
            decimals = before != rest.len();
        }
        if !whole && !decimals {
            return Err(invalid());
        }
        let unit_len = rest
            .iter()
            .position(|&byte| byte == b'.' || byte.is_ascii_digit())
            .unwrap_or(rest.len());
        if unit_len == 0 {
            return Err(refuse("missing unit in duration".to_owned()));
        }
        let (unit, after) = rest.split_at(unit_len);
        rest = after;
        let Some(nanos) = unit_nanos(unit) else {
            let unit = String::from_utf8_lossy(unit);
            return Err(refuse(format!(
                "unknown unit {} in duration",
                time_quote(&unit)
            )));
        };
        if value > LIMIT / nanos {
            return Err(invalid());
        }
        value *= nanos;
        if fraction > 0 {
            // Go's own arithmetic: f64 keeps a fraction of an hour exact to the nanosecond.
            value = value.saturating_add(fraction_nanos(fraction, nanos, scale));
            if value > LIMIT {
                return Err(invalid());
            }
        }
        total = total.saturating_add(value);
        if total > LIMIT {
            return Err(invalid());
        }
    }
    let signed = if negative {
        0_i64.wrapping_sub_unsigned(total)
    } else {
        i64::try_from(total).map_err(|_| invalid())?
    };
    Ok(SignedDuration::from_nanos(signed))
}

/// `leadingInt`: the leading digits' value and what follows; `None` past `1 << 63`.
fn leading_int(text: &[u8]) -> Option<(u64, &[u8])> {
    let mut value: u64 = 0;
    let digits = text.iter().take_while(|byte| byte.is_ascii_digit()).count();
    for &byte in &text[..digits] {
        if value > LIMIT / 10 {
            return None;
        }
        value = value * 10 + u64::from(byte - b'0');
        if value > LIMIT {
            return None;
        }
    }
    Some((value, &text[digits..]))
}

/// `leadingFraction`: the leading digits as far as they fit, their scale, and what follows.
fn leading_fraction(text: &[u8]) -> (u64, f64, &[u8]) {
    let mut value: u64 = 0;
    let mut scale = 1.0_f64;
    let mut overflow = false;
    let digits = text.iter().take_while(|byte| byte.is_ascii_digit()).count();
    for &byte in &text[..digits] {
        if overflow {
            continue;
        }
        if value > (LIMIT - 1) / 10 {
            overflow = true;
            continue;
        }
        let next = value * 10 + u64::from(byte - b'0');
        if next > LIMIT {
            overflow = true;
            continue;
        }
        value = next;
        scale *= 10.0;
    }
    (value, scale, &text[digits..])
}

/// `uint64(float64(f) * (float64(unit) / scale))`, saturating where Go's conversion of a value
/// past `u64` is unspecified; such a value fails the range check after it either way.
#[expect(
    clippy::cast_precision_loss,
    clippy::cast_possible_truncation,
    clippy::cast_sign_loss,
    reason = "Go's float64 arithmetic, kept for its rounding; the result is non-negative"
)]
fn fraction_nanos(fraction: u64, unit: u64, scale: f64) -> u64 {
    (fraction as f64 * (unit as f64 / scale)) as u64
}

/// `unitMap`.
fn unit_nanos(unit: &[u8]) -> Option<u64> {
    Some(match unit {
        b"ns" => 1,
        // `µs` with U+00B5, the micro sign, and with U+03BC, the Greek mu.
        b"us" | b"\xc2\xb5s" | b"\xce\xbcs" => 1_000,
        b"ms" => 1_000_000,
        b"s" => 1_000_000_000,
        b"m" => 60_000_000_000,
        b"h" => 3_600_000_000_000,
        _ => return None,
    })
}

/// `time`'s own `quote`: printable ASCII as it is (`"` and `\` escaped), every byte of anything
/// else as `\xNN`.
fn time_quote(text: &str) -> String {
    let mut quoted = String::with_capacity(text.len() + 2);
    quoted.push('"');
    for character in text.chars() {
        if character.is_ascii() && character >= ' ' {
            if matches!(character, '"' | '\\') {
                quoted.push('\\');
            }
            quoted.push(character);
        } else {
            let mut buffer = [0; 4];
            for byte in character.encode_utf8(&mut buffer).bytes() {
                let _ = write!(quoted, "\\x{byte:02x}");
            }
        }
    }
    quoted.push('"');
    quoted
}

/// Text Go's `strconv.ParseBool` refuses: `strconv.ParseBool: parsing "<text>": invalid syntax`.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct BoolError {
    text: String,
}

impl fmt::Display for BoolError {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(
            formatter,
            "strconv.ParseBool: parsing {}: invalid syntax",
            super::quote(&self.text)
        )
    }
}

impl std::error::Error for BoolError {}

/// Go's `strconv.ParseBool`: `1`, `t`, `T`, `TRUE`, `true`, `True` and their false spellings.
///
/// # Errors
///
/// [`BoolError`] for any other text.
pub fn parse_bool(text: &str) -> Result<bool, BoolError> {
    match text {
        "1" | "t" | "T" | "TRUE" | "true" | "True" => Ok(true),
        "0" | "f" | "F" | "FALSE" | "false" | "False" => Ok(false),
        _ => Err(BoolError {
            text: text.to_owned(),
        }),
    }
}

#[cfg(test)]
mod tests;
