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
//! The `Retry-After` header (`retryafter`): written the same way by every 429 the controller
//! answers, and read the same way by every client of one (the registry client's throttle).
//!
//! [`parse`] reads both of the header's forms: whole seconds, or an HTTP date in any of the three
//! layouts Go's `http.ParseTime` accepts (`Mon, 02 Jan 2006 15:04:05 GMT`, RFC 850 and ANSI C),
//! with `time.Parse`'s rules for those layouts ported from `time/format.go` of go1.26.

use std::time::Duration;

use jiff::Timestamp;
use jiff::civil::{Date, DateTime, Time};
use jiff::tz::TimeZone;

/// The header's name.
pub const HEADER: &str = "Retry-After";

/// `delay` in the header's whole seconds, rounded up and never below one (`retryafter.Seconds`):
/// rounding down would invite a client back before the limiter has a token for it, and zero
/// reads as "now".
#[must_use]
pub fn seconds(delay: Duration) -> u64 {
    let whole = delay.as_secs() + u64::from(delay.subsec_nanos() > 0);
    whole.max(1)
}

/// The delay a `Retry-After` value asks for (`retryafter.Parse`); zero for a missing,
/// unparseable or past value, which means "no instruction from the server".
#[must_use]
pub fn parse(value: &str, now: Timestamp) -> Duration {
    if value.is_empty() {
        return Duration::ZERO;
    }
    if let Ok(seconds) = value.parse::<i64>() {
        // Go multiplies into a time.Duration of nanoseconds, which wraps for a huge value; a
        // wrapped result is kept as Go has it, and the throttle caps whatever it reads.
        let nanos = seconds.wrapping_mul(1_000_000_000);
        return u64::try_from(nanos).map_or(Duration::ZERO, Duration::from_nanos);
    }
    let Some(when) = http_time(value) else {
        return Duration::ZERO;
    };
    let delay = when.duration_since(now);
    if delay.is_positive() {
        Duration::try_from(delay).unwrap_or(Duration::MAX)
    } else {
        Duration::ZERO
    }
}

/// One element of a Go time layout.
#[derive(Debug, Clone, Copy)]
enum Chunk {
    /// Text matched as `time.Parse`'s `skip` does: a space matches any run of spaces.
    Literal(&'static str),
    /// `Monday`.
    LongWeekday,
    /// `Mon`.
    Weekday,
    /// `Jan`.
    Month,
    /// `02`.
    ZeroDay,
    /// `_2`.
    UnderDay,
    /// `2006`.
    LongYear,
    /// `06`.
    Year,
    /// `15`.
    Hour,
    /// `04`.
    ZeroMinute,
    /// `05`, with any fraction after it.
    ZeroSecond,
}

/// `http.TimeFormat`: `Mon, 02 Jan 2006 15:04:05 GMT`.
const TIME_FORMAT: &[Chunk] = &[
    Chunk::Weekday,
    Chunk::Literal(", "),
    Chunk::ZeroDay,
    Chunk::Literal(" "),
    Chunk::Month,
    Chunk::Literal(" "),
    Chunk::LongYear,
    Chunk::Literal(" "),
    Chunk::Hour,
    Chunk::Literal(":"),
    Chunk::ZeroMinute,
    Chunk::Literal(":"),
    Chunk::ZeroSecond,
    Chunk::Literal(" GMT"),
];

/// `time.RFC850`: `Monday, 02-Jan-06 15:04:05 MST`, as `http.ParseTime` uses it with `GMT`.
const RFC850: &[Chunk] = &[
    Chunk::LongWeekday,
    Chunk::Literal(", "),
    Chunk::ZeroDay,
    Chunk::Literal("-"),
    Chunk::Month,
    Chunk::Literal("-"),
    Chunk::Year,
    Chunk::Literal(" "),
    Chunk::Hour,
    Chunk::Literal(":"),
    Chunk::ZeroMinute,
    Chunk::Literal(":"),
    Chunk::ZeroSecond,
    Chunk::Literal(" GMT"),
];

/// `time.ANSIC`: `Mon Jan _2 15:04:05 2006`.
const ANSIC: &[Chunk] = &[
    Chunk::Weekday,
    Chunk::Literal(" "),
    Chunk::Month,
    Chunk::Literal(" "),
    Chunk::UnderDay,
    Chunk::Literal(" "),
    Chunk::Hour,
    Chunk::Literal(":"),
    Chunk::ZeroMinute,
    Chunk::Literal(":"),
    Chunk::ZeroSecond,
    Chunk::Literal(" "),
    Chunk::LongYear,
];

const LONG_DAYS: [&str; 7] = [
    "Sunday",
    "Monday",
    "Tuesday",
    "Wednesday",
    "Thursday",
    "Friday",
    "Saturday",
];
const SHORT_DAYS: [&str; 7] = ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"];
const SHORT_MONTHS: [&str; 12] = [
    "Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec",
];

/// `http.ParseTime`: the first of the three layouts `value` parses in, as UTC.
fn http_time(value: &str) -> Option<Timestamp> {
    [TIME_FORMAT, RFC850, ANSIC]
        .into_iter()
        .find_map(|layout| parse_layout(value.as_bytes(), layout))
}

/// The fields one layout read.
#[derive(Debug, Default)]
struct Fields {
    year: i64,
    month: i64,
    day: i64,
    hour: i64,
    minute: i64,
    second: i64,
    nanosecond: i64,
}

/// `time.Parse` of `value` in `layout`, for the chunks above.
fn parse_layout(mut value: &[u8], layout: &[Chunk]) -> Option<Timestamp> {
    let mut fields = Fields::default();
    for chunk in layout {
        value = match *chunk {
            Chunk::Literal(text) => skip(value, text.as_bytes())?,
            Chunk::LongWeekday => lookup(value, &LONG_DAYS)?.1,
            Chunk::Weekday => lookup(value, &SHORT_DAYS)?.1,
            Chunk::Month => {
                let (index, rest) = lookup(value, &SHORT_MONTHS)?;
                fields.month = i64::try_from(index).ok()? + 1;
                rest
            }
            Chunk::ZeroDay | Chunk::UnderDay => {
                let value = match (*chunk, value.first()) {
                    (Chunk::UnderDay, Some(b' ')) => &value[1..],
                    _ => value,
                };
                let (day, rest) = number(value, matches!(*chunk, Chunk::ZeroDay))?;
                fields.day = day;
                rest
            }
            Chunk::LongYear => {
                if value.len() < 4 || !value[0].is_ascii_digit() {
                    return None;
                }
                fields.year = atoi(&value[..4])?;
                &value[4..]
            }
            Chunk::Year => {
                if value.len() < 2 {
                    return None;
                }
                let year = atoi(&value[..2])?;
                fields.year = if year >= 69 { year + 1900 } else { year + 2000 };
                &value[2..]
            }
            Chunk::Hour => {
                let (hour, rest) = number(value, false)?;
                if !(0..24).contains(&hour) {
                    return None;
                }
                fields.hour = hour;
                rest
            }
            Chunk::ZeroMinute => {
                let (minute, rest) = number(value, true)?;
                if !(0..60).contains(&minute) {
                    return None;
                }
                fields.minute = minute;
                rest
            }
            Chunk::ZeroSecond => {
                let (second, rest) = number(value, true)?;
                if !(0..60).contains(&second) {
                    return None;
                }
                fields.second = second;
                fraction(rest, &mut fields)?
            }
        };
    }
    if !value.is_empty() {
        return None;
    }
    let date = Date::new(
        i16::try_from(fields.year).ok()?,
        i8::try_from(fields.month).ok()?,
        i8::try_from(fields.day).ok()?,
    )
    .ok()?;
    let time = Time::new(
        i8::try_from(fields.hour).ok()?,
        i8::try_from(fields.minute).ok()?,
        i8::try_from(fields.second).ok()?,
        i32::try_from(fields.nanosecond).ok()?,
    )
    .ok()?;
    DateTime::from_parts(date, time)
        .to_zoned_datetime(TimeZone::UTC)
        .ok()
        .map(|zoned| zoned.timestamp())
}

/// Go's `skip`: `prefix` matched byte by byte, a space in it matching any run of spaces (and the
/// end of `value`).
fn skip<'value>(mut value: &'value [u8], mut prefix: &[u8]) -> Option<&'value [u8]> {
    while let Some(&first) = prefix.first() {
        if first == b' ' {
            if value.first().is_some_and(|byte| *byte != b' ') {
                return None;
            }
            prefix = trim_spaces(prefix);
            value = trim_spaces(value);
            continue;
        }
        if value.first() != Some(&first) {
            return None;
        }
        prefix = &prefix[1..];
        value = &value[1..];
    }
    Some(value)
}

fn trim_spaces(bytes: &[u8]) -> &[u8] {
    let start = bytes.iter().take_while(|byte| **byte == b' ').count();
    &bytes[start..]
}

/// Go's `lookup`: the first name `value` starts with, ASCII letters compared case-insensitively.
fn lookup<'value>(value: &'value [u8], names: &[&str]) -> Option<(usize, &'value [u8])> {
    names.iter().enumerate().find_map(|(index, name)| {
        let name = name.as_bytes();
        let head = value.get(..name.len())?;
        head.iter()
            .zip(name)
            .all(|(left, right)| {
                left == right || {
                    let (left, right) = (left | 0x20, right | 0x20);
                    left == right && left.is_ascii_lowercase()
                }
            })
            .then(|| (index, &value[name.len()..]))
    })
}

/// Go's `getnum`: one or two digits, exactly two when `fixed`.
fn number(value: &[u8], fixed: bool) -> Option<(i64, &[u8])> {
    let first = *value.first().filter(|byte| byte.is_ascii_digit())?;
    match value.get(1).filter(|byte| byte.is_ascii_digit()) {
        Some(second) => Some((
            i64::from(first - b'0') * 10 + i64::from(second - b'0'),
            &value[2..],
        )),
        None if fixed => None,
        None => Some((i64::from(first - b'0'), &value[1..])),
    }
}

/// Go's `atoi` on a field already cut to its width: an optional sign, then only digits.
fn atoi(text: &[u8]) -> Option<i64> {
    let (negative, digits) = match text.first() {
        Some(b'-') => (true, &text[1..]),
        Some(b'+') => (false, &text[1..]),
        _ => (false, text),
    };
    if digits.is_empty() || !digits.iter().all(u8::is_ascii_digit) {
        return None;
    }
    let value: i64 = std::str::from_utf8(digits).ok()?.parse().ok()?;
    Some(if negative { -value } else { value })
}

/// The fraction `time.Parse` accepts right after the seconds even when the layout has none: a
/// period or comma, then digits, nanoseconds from the first nine.
fn fraction<'value>(value: &'value [u8], fields: &mut Fields) -> Option<&'value [u8]> {
    let starts = value.len() >= 2 && matches!(value[0], b'.' | b',') && value[1].is_ascii_digit();
    if !starts {
        return Some(value);
    }
    let digits = value[1..]
        .iter()
        .take_while(|byte| byte.is_ascii_digit())
        .count();
    let read = digits.min(9);
    let mut nanosecond = atoi(&value[1..=read])?;
    for _ in read..9 {
        nanosecond *= 10;
    }
    fields.nanosecond = nanosecond;
    Some(&value[1 + digits..])
}

#[cfg(test)]
mod tests;
