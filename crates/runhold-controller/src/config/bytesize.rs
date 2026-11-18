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

//! A byte size such as `5GB` (`internal/config/bytesize.go`): a number, then an optional SI unit
//! in any case. The number is Go's `strconv.ParseFloat` syntax, so `1_000`, `0x1p4`, `inf` and
//! `nan` read as Go reads them; Rust's `f64` parser takes none of the first two and also a signed
//! `nan`, which Go refuses.

/// The units, longest suffix first, as Go tries them.
const UNITS: &[(&str, f64)] = &[
    ("PB", 1e15),
    ("TB", 1e12),
    ("GB", 1e9),
    ("MB", 1e6),
    ("KB", 1e3),
    ("B", 1.0),
];

/// Why a byte size could not be read, in Go's words.
#[derive(Debug, Clone, PartialEq, Eq, thiserror::Error)]
#[non_exhaustive]
pub enum ByteSizeError {
    /// A negative amount.
    #[error("byte size {0:?}: must not be negative")]
    Negative(String),
    /// A unit suffix after something that is not a number.
    #[error("parse byte size {text:?}: strconv.ParseFloat: parsing {number:?}: {reason}")]
    InvalidNumber {
        /// The size given.
        text: String,
        /// The part before the unit.
        number: String,
        /// `invalid syntax` or `value out of range`.
        reason: &'static str,
    },
    /// Neither a number nor a number with a known unit.
    #[error("byte size {0:?}: unrecognized unit")]
    UnrecognizedUnit(String),
}

/// Go's `ParseByteSize`: `text` trimmed, as a plain number of bytes or a number followed by `PB`,
/// `TB`, `GB`, `MB`, `KB` or `B` (decimal multiples, any case, space allowed before the unit). A
/// fraction is cut. An amount beyond `u64` (or an infinity) is `u64::MAX` and a NaN 0, as Go's
/// conversion gives on arm64 (amd64 gives 2^63 for both).
///
/// # Errors
///
/// A [`ByteSizeError`] for a negative amount, a unit after something that is not a number, or a
/// text that is neither.
pub fn parse_byte_size(text: &str) -> Result<u64, ByteSizeError> {
    let trimmed = text.trim();
    let negative = || ByteSizeError::Negative(text.to_owned());
    if let Ok(amount) = parse_float(trimmed) {
        if amount < 0.0 {
            return Err(negative());
        }
        return Ok(to_bytes(amount));
    }
    let upper = trimmed.to_uppercase();
    for (suffix, multiplier) in UNITS {
        if !upper.ends_with(suffix) {
            continue;
        }
        let number = trimmed
            .len()
            .checked_sub(suffix.len())
            .and_then(|end| trimmed.get(..end))
            .unwrap_or_default()
            .trim();
        let amount = parse_float(number).map_err(|reason| ByteSizeError::InvalidNumber {
            text: text.to_owned(),
            number: number.to_owned(),
            reason,
        })?;
        if amount < 0.0 {
            return Err(negative());
        }
        return Ok(to_bytes(amount * multiplier));
    }
    Err(ByteSizeError::UnrecognizedUnit(text.to_owned()))
}

#[expect(
    clippy::cast_possible_truncation,
    clippy::cast_sign_loss,
    reason = "Go's uint64 conversion: the fraction is cut, and the amount is not negative"
)]
const fn to_bytes(amount: f64) -> u64 {
    amount as u64
}

const INVALID: &str = "invalid syntax";
const OUT_OF_RANGE: &str = "value out of range";

/// Go's `strconv.ParseFloat(text, 64)`: the error is Go's reason.
fn parse_float(text: &str) -> Result<f64, &'static str> {
    if let Some(value) = special(text) {
        return Ok(value);
    }
    let float = scan(text).ok_or(INVALID)?;
    let value = if float.hex {
        hex_value(&float)
    } else {
        // The digits without their separators are Rust's float syntax, read with the same
        // correct rounding as Go's.
        let digits: String = text.chars().filter(|&char| char != '_').collect();
        digits.parse::<f64>().map_err(|_| INVALID)?
    };
    if value.is_infinite() {
        return Err(OUT_OF_RANGE);
    }
    Ok(value)
}

/// Go's `special`: `inf` or `infinity` with an optional sign, or `nan` without one, in any case.
fn special(text: &str) -> Option<f64> {
    let (sign, rest) = match text.as_bytes().first() {
        Some(b'+') => (1.0, &text[1..]),
        Some(b'-') => (-1.0, &text[1..]),
        _ => (1.0, text),
    };
    if rest.eq_ignore_ascii_case("inf") || rest.eq_ignore_ascii_case("infinity") {
        return Some(sign * f64::INFINITY);
    }
    text.eq_ignore_ascii_case("nan").then_some(f64::NAN)
}

/// A number's parts, as `readFloat` scans them.
struct Scanned {
    negative: bool,
    hex: bool,
    /// The mantissa's digits in order, without the point.
    digits: Vec<u8>,
    /// How many of them come after the point.
    fraction: usize,
    /// The exponent: of 10, or of 2 for a hex mantissa.
    exponent: i64,
}

/// Go's `readFloat` (and `underscoreOK`): `None` unless all of `text` is a number.
fn scan(text: &str) -> Option<Scanned> {
    let bytes = text.as_bytes();
    let mut index = 0;
    let negative = match bytes.first() {
        Some(b'-') => {
            index = 1;
            true
        }
        Some(b'+') => {
            index = 1;
            false
        }
        _ => false,
    };
    let hex = index + 2 < bytes.len()
        && bytes[index] == b'0'
        && bytes[index + 1].eq_ignore_ascii_case(&b'x');
    if hex {
        index += 2;
    }
    let (mut digits, mut fraction, mut dot, mut underscores) = (Vec::new(), 0, false, false);
    while let Some(&byte) = bytes.get(index) {
        match byte {
            b'_' => underscores = true,
            b'.' if !dot => dot = true,
            b'0'..=b'9' => digits.push(byte - b'0'),
            b'a'..=b'f' | b'A'..=b'F' if hex => {
                digits.push(byte.to_ascii_lowercase() - b'a' + 10);
            }
            _ => break,
        }
        if dot && byte != b'.' && byte != b'_' {
            fraction += 1;
        }
        index += 1;
    }
    if digits.is_empty() {
        return None;
    }
    let mut exponent: i64 = 0;
    let marker = if hex { b'p' } else { b'e' };
    if bytes
        .get(index)
        .is_some_and(|byte| byte.eq_ignore_ascii_case(&marker))
    {
        index += 1;
        let sign = match bytes.get(index) {
            Some(b'-') => {
                index += 1;
                -1
            }
            Some(b'+') => {
                index += 1;
                1
            }
            _ => 1,
        };
        if !bytes.get(index).is_some_and(u8::is_ascii_digit) {
            return None;
        }
        while let Some(&byte) = bytes.get(index) {
            match byte {
                b'_' => underscores = true,
                b'0'..=b'9' if exponent < 100_000 => {
                    exponent = exponent * 10 + i64::from(byte - b'0');
                }
                b'0'..=b'9' => {}
                _ => break,
            }
            index += 1;
        }
        exponent *= sign;
    } else if hex {
        // A hex mantissa needs its `p` exponent.
        return None;
    }
    if index != bytes.len() || (underscores && !underscore_ok(&text[..index])) {
        return None;
    }
    Some(Scanned {
        negative,
        hex,
        digits,
        fraction,
        exponent,
    })
}

/// Go's `underscoreOK`: a `_` only between digits, or between a base prefix and a digit.
fn underscore_ok(text: &str) -> bool {
    let mut bytes = text.as_bytes();
    if let Some(b'+' | b'-') = bytes.first() {
        bytes = &bytes[1..];
    }
    // `^` the start, `0` a digit or the base prefix, `_` an underscore, `!` anything else.
    let mut saw = b'^';
    let mut hex = false;
    let mut index = 0;
    if bytes.len() >= 2
        && bytes[0] == b'0'
        && matches!(bytes[1].to_ascii_lowercase(), b'b' | b'o' | b'x')
    {
        index = 2;
        saw = b'0';
        hex = bytes[1].eq_ignore_ascii_case(&b'x');
    }
    for &byte in &bytes[index..] {
        if byte.is_ascii_digit() || (hex && byte.is_ascii_hexdigit()) {
            saw = b'0';
        } else if byte == b'_' {
            if saw != b'0' {
                return false;
            }
            saw = b'_';
        } else if saw == b'_' {
            return false;
        } else {
            saw = b'!';
        }
    }
    saw != b'_'
}

/// A hex mantissa times two to its exponent, rounded to nearest even as Go's `atofHex` does.
fn hex_value(float: &Scanned) -> f64 {
    let mut mantissa: u64 = 0;
    // Binary digits dropped (each hex digit is four) and whether any of them was set.
    let mut dropped: i64 = 0;
    let mut sticky = false;
    for &digit in &float.digits {
        if mantissa >> 60 == 0 {
            mantissa = mantissa * 16 + u64::from(digit);
        } else {
            dropped += 4;
            sticky |= digit != 0;
        }
    }
    if mantissa == 0 {
        return if float.negative { -0.0 } else { 0.0 };
    }
    if sticky {
        // Below the 53 bits kept, so it only breaks a tie upward, as the dropped digits would.
        mantissa |= 1;
    }
    let fraction = i64::try_from(float.fraction).unwrap_or(i64::MAX);
    let exponent = float.exponent + dropped - fraction.saturating_mul(4);
    #[expect(
        clippy::cast_precision_loss,
        reason = "the one rounding to 53 bits, to nearest even"
    )]
    let rounded = mantissa as f64;
    let magnitude = scale(rounded, exponent);
    if float.negative {
        -magnitude
    } else {
        magnitude
    }
}

/// `value` times two to `exponent`, in steps that cannot overflow on the way.
fn scale(mut value: f64, mut exponent: i64) -> f64 {
    const STEP: i32 = 1000;
    while exponent > i64::from(STEP) && value.is_finite() {
        value *= 2f64.powi(STEP);
        exponent -= i64::from(STEP);
    }
    while exponent < -i64::from(STEP) && value != 0.0 {
        value *= 2f64.powi(-STEP);
        exponent += i64::from(STEP);
    }
    let last = i32::try_from(exponent).unwrap_or_default();
    value * 2f64.powi(last)
}
