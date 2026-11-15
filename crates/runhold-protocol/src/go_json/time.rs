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

//! Go's `time.Time` on the wire: RFC 3339 with nanoseconds, trailing zeros trimmed.

use std::fmt;
use std::fmt::Write as _;

use jiff::Timestamp;
use jiff::civil::DateTime;
use jiff::tz::Offset;
use serde::de::{self, Visitor};
use serde::{Deserialize, Deserializer, Serialize, Serializer};

/// An instant with the UTC offset it was written in, as a Go `time.Time` is marshalled.
///
/// It holds the civil date and time at the offset, so every stamp of a four-digit year at any
/// offset is representable, as in Go (jiff's `Timestamp` stops a day short of the year's ends).
/// The default is Go's zero time, `0001-01-01T00:00:00Z`, which is what an absent stamp decodes
/// to. The offset is kept so that a stamp read from a peer is written back as it came.
#[derive(Clone, Copy, Debug, PartialEq, Eq, Hash)]
pub struct GoTime {
    civil: DateTime,
    offset: Offset,
}

impl GoTime {
    /// `timestamp` in UTC, as `time.Now().UTC()` gives it.
    #[must_use]
    pub fn utc(timestamp: Timestamp) -> Self {
        Self::with_offset(timestamp, Offset::UTC)
    }

    /// `timestamp` as seen at `offset`.
    #[must_use]
    pub fn with_offset(timestamp: Timestamp, offset: Offset) -> Self {
        Self {
            civil: offset.to_datetime(timestamp),
            offset,
        }
    }

    /// The instant, unless it lies beyond jiff's range (within a day of the year 9999's end or
    /// the year -9999's start).
    #[must_use]
    pub fn timestamp(&self) -> Option<Timestamp> {
        self.offset.to_timestamp(self.civil).ok()
    }

    /// The offset the instant is written in.
    #[must_use]
    pub const fn offset(&self) -> Offset {
        self.offset
    }

    /// Whether this is Go's zero time, at whatever offset (`time.Time.IsZero`).
    #[must_use]
    pub fn is_zero(&self) -> bool {
        self.timestamp() == Self::default().timestamp()
    }

    /// Go's `Format(time.RFC3339Nano)`: the date and time at the offset, the fraction with its
    /// trailing zeros trimmed (none when zero), and `Z` for a zero offset.
    #[must_use]
    pub fn rfc3339_nano(&self) -> String {
        let civil = self.civil;
        let mut out = String::with_capacity(35);
        let year = i32::from(civil.year());
        // write! to a String cannot fail.
        let _ = if year < 0 {
            write!(out, "-{:04}", -year)
        } else {
            write!(out, "{year:04}")
        };
        let _ = write!(
            out,
            "-{:02}-{:02}T{:02}:{:02}:{:02}",
            civil.month(),
            civil.day(),
            civil.hour(),
            civil.minute(),
            civil.second()
        );
        let nanos = civil.subsec_nanosecond();
        if nanos != 0 {
            let digits = format!("{nanos:09}");
            out.push('.');
            out.push_str(digits.trim_end_matches('0'));
        }
        let seconds = self.offset.seconds();
        if seconds == 0 {
            out.push('Z');
        } else {
            // Go writes the offset in whole minutes, truncated toward zero.
            let mut minutes = seconds / 60;
            if minutes < 0 {
                out.push('-');
                minutes = -minutes;
            } else {
                out.push('+');
            }
            let _ = write!(out, "{:02}:{:02}", minutes / 60, minutes % 60);
        }
        out
    }

    /// What Go's `Time.UnmarshalJSON` accepts: `parseRFC3339`, then its fallback
    /// `time.Parse(time.RFC3339, …)`, whose looser rules decide (go1.26.11: a one-digit hour, a
    /// comma before the fraction, an offset hour of 24 and minute of 60; nine fraction digits
    /// read).
    ///
    /// # Errors
    ///
    /// When `text` is not such a stamp, or names a day the month does not have.
    pub fn parse_rfc3339(text: &str) -> Result<Self, ParseTimeError> {
        parse(text.as_bytes()).ok_or_else(|| ParseTimeError(text.to_owned()))
    }
}

impl Default for GoTime {
    fn default() -> Self {
        Self {
            civil: jiff::civil::datetime(1, 1, 1, 0, 0, 0, 0),
            offset: Offset::UTC,
        }
    }
}

impl fmt::Display for GoTime {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        formatter.write_str(&self.rfc3339_nano())
    }
}

/// A stamp that is not RFC 3339 as Go reads it.
#[derive(Clone, Debug, PartialEq, Eq, thiserror::Error)]
#[error("parsing time {0:?} as RFC 3339")]
pub struct ParseTimeError(String);

impl Serialize for GoTime {
    /// Go's `Time.MarshalJSON`, with its two refusals.
    fn serialize<S: Serializer>(&self, serializer: S) -> Result<S::Ok, S::Error> {
        let text = self.rfc3339_nano();
        let year = self.civil.year();
        if !(0..=9999).contains(&year) {
            return Err(serde::ser::Error::custom(
                "json: error calling MarshalJSON for type time.Time: Time.MarshalJSON: year \
                 outside of range [0,9999]",
            ));
        }
        if self.offset.seconds().abs() / 3600 >= 24 {
            return Err(serde::ser::Error::custom(
                "json: error calling MarshalJSON for type time.Time: Time.MarshalJSON: timezone \
                 hour outside of range [0,23]",
            ));
        }
        serializer.serialize_str(&text)
    }
}

impl<'de> Deserialize<'de> for GoTime {
    /// Go's `Time.UnmarshalJSON`: `null` is the zero time, anything else an RFC 3339 string.
    fn deserialize<D: Deserializer<'de>>(deserializer: D) -> Result<Self, D::Error> {
        struct TimeVisitor;

        impl Visitor<'_> for TimeVisitor {
            type Value = GoTime;

            fn expecting(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
                formatter.write_str("an RFC 3339 time or null")
            }

            fn visit_str<E: de::Error>(self, text: &str) -> Result<GoTime, E> {
                GoTime::parse_rfc3339(text).map_err(E::custom)
            }

            fn visit_unit<E: de::Error>(self) -> Result<GoTime, E> {
                Ok(GoTime::default())
            }
        }

        deserializer.deserialize_any(TimeVisitor)
    }
}

/// Go's `time.Parse` with the layout `2006-01-02T15:04:05Z07:00`, element by element.
fn parse(text: &[u8]) -> Option<GoTime> {
    let mut rest = text;
    // 2006: four bytes, read by Go's atoi (an optional sign, then digits).
    let year = go_atoi(rest.get(..4)?)?;
    rest = literal(&rest[4..], b'-')?;
    let (month, after) = number(rest, Width::Two)?;
    rest = literal(after, b'-')?;
    let (day, after) = number(rest, Width::Two)?;
    rest = literal(after, b'T')?;
    let (hour, after) = number(rest, Width::OneOrTwo)?;
    rest = literal(after, b':')?;
    let (minute, after) = number(rest, Width::Two)?;
    rest = literal(after, b':')?;
    let (second, after) = number(rest, Width::Two)?;
    rest = after;
    let mut nanos = 0_i32;
    if rest.len() >= 2 && matches!(rest[0], b'.' | b',') && rest[1].is_ascii_digit() {
        let count = rest[1..]
            .iter()
            .take_while(|byte| byte.is_ascii_digit())
            .count();
        let mut scale = 100_000_000;
        for &digit in rest[1..=count].iter().take(9) {
            nanos += i32::from(digit - b'0') * scale;
            scale /= 10;
        }
        rest = &rest[1 + count..];
    }
    let offset = if rest.first() == Some(&b'Z') {
        rest = &rest[1..];
        0
    } else {
        if rest.len() < 6 || rest[3] != b':' {
            return None;
        }
        let (hours, _) = number(&rest[1..3], Width::Two)?;
        let (minutes, _) = number(&rest[4..6], Width::Two)?;
        // Go's range checks use > here: an offset of 24 hours, or 60 minutes, parses.
        if hours > 24 || minutes > 60 {
            return None;
        }
        let seconds = (hours * 60 + minutes) * 60;
        let signed = match rest[0] {
            b'+' => seconds,
            b'-' => -seconds,
            _ => return None,
        };
        rest = &rest[6..];
        signed
    };
    if !rest.is_empty() || !(1..=12).contains(&month) || hour >= 24 || minute >= 60 || second >= 60
    {
        return None;
    }
    let year = i16::try_from(year).ok()?;
    let month = i8::try_from(month).ok()?;
    let days = jiff::civil::Date::new(year, month, 1).ok()?.days_in_month();
    if day < 1 || day > i32::from(days) {
        return None;
    }
    let civil = DateTime::new(
        year,
        month,
        i8::try_from(day).ok()?,
        i8::try_from(hour).ok()?,
        i8::try_from(minute).ok()?,
        i8::try_from(second).ok()?,
        nanos,
    )
    .ok()?;
    let offset = Offset::from_seconds(offset).ok()?;
    Some(GoTime { civil, offset })
}

/// How many digits Go's `getnum` takes: exactly two (`fixed`), or one or two.
#[derive(Clone, Copy)]
enum Width {
    Two,
    OneOrTwo,
}

/// Go's `getnum`.
fn number(text: &[u8], width: Width) -> Option<(i32, &[u8])> {
    let first = *text.first().filter(|byte| byte.is_ascii_digit())?;
    match text.get(1) {
        Some(second) if second.is_ascii_digit() => Some((
            i32::from(first - b'0') * 10 + i32::from(second - b'0'),
            &text[2..],
        )),
        _ => match width {
            Width::Two => None,
            Width::OneOrTwo => Some((i32::from(first - b'0'), &text[1..])),
        },
    }
}

/// Go's `atoi`: an optional sign, then only digits.
fn go_atoi(text: &[u8]) -> Option<i32> {
    let (negative, digits) = match text.split_first() {
        Some((b'-', digits)) => (true, digits),
        Some((b'+', digits)) => (false, digits),
        _ => (false, text),
    };
    if digits.is_empty() || !digits.iter().all(u8::is_ascii_digit) {
        return None;
    }
    let value = digits
        .iter()
        .fold(0_i32, |value, digit| value * 10 + i32::from(digit - b'0'));
    Some(if negative { -value } else { value })
}

fn literal(text: &[u8], expected: u8) -> Option<&[u8]> {
    text.split_first()
        .filter(|(first, _)| **first == expected)
        .map(|(_, rest)| rest)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn the_zero_time_is_go_s() {
        assert_eq!(GoTime::default().rfc3339_nano(), "0001-01-01T00:00:00Z");
        assert!(GoTime::default().is_zero());
    }

    #[test]
    fn parse_refuses_what_go_refuses() {
        for text in [
            "2026-01-02t03:04:05Z",
            "2026-01-02T03:04:05z",
            "2026-02-30T03:04:05Z",
            "2026-01-02T24:00:00Z",
            "2026-01-02T03:04:60Z",
            "2026-01-02T03:04:05",
            "2026-01-02T03:04:05.Z",
            "2026-01-02T03:04:05+0100",
            "26-01-02T03:04:05Z",
        ] {
            assert!(GoTime::parse_rfc3339(text).is_err(), "{text}");
        }
    }

    /// Go: `Time.UnmarshalJSON` of each input (go1.26.11), which falls back to `time.Parse`.
    #[test]
    fn parse_accepts_what_go_s_fallback_accepts() {
        let cases = [
            ("2026-01-02T03:04:05+01:60", "2026-01-02T03:04:05+02:00"),
            ("2026-01-02T03:04:05,5Z", "2026-01-02T03:04:05.5Z"),
            ("2026-01-02T3:04:05Z", "2026-01-02T03:04:05Z"),
        ];
        for (input, want) in cases {
            assert_eq!(GoTime::parse_rfc3339(input).unwrap().rfc3339_nano(), want);
        }
        let past_a_day = GoTime::parse_rfc3339("2026-01-02T03:04:05+24:00").unwrap();
        assert!(
            crate::go_json::to_vec(&past_a_day).is_err(),
            "Go reads it, then cannot write it"
        );
    }

    #[test]
    fn parse_reads_nine_fraction_digits() {
        let parsed = GoTime::parse_rfc3339("2026-01-02T03:04:05.1234567899Z").unwrap();
        assert_eq!(parsed.rfc3339_nano(), "2026-01-02T03:04:05.123456789Z");
        let leap = GoTime::parse_rfc3339("2024-02-29T00:00:00-01:30").unwrap();
        assert_eq!(leap.rfc3339_nano(), "2024-02-29T00:00:00-01:30");
    }
}
