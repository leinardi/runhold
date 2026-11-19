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
 *
 */

//! Timestamps as the Go controller stores them: text columns written with `Format(time.RFC3339)`
//! (whole seconds) or `Format(time.RFC3339Nano)` in UTC, and read back with `time.Parse`.
//!
//! The Go query wrappers read the clock themselves; here every query that stamps a row takes the
//! time as a parameter (finding 106), from the injected clock.

use jiff::Timestamp;
use runhold_protocol::go_json::GoTime;

#[cfg(test)]
mod tests;

/// Go's `t.UTC().Format(time.RFC3339)`: whole seconds, `Z`.
#[must_use]
pub fn rfc3339(at: Timestamp) -> String {
    // The fraction is dropped toward the past, as Go's layout without a fraction writes the
    // second the instant falls in (`as_second` rounds toward zero, a second late before 1970).
    let second = at.as_second() - i64::from(at.subsec_nanosecond() < 0);
    let whole = Timestamp::from_second(second).unwrap_or(at);
    GoTime::utc(whole).rfc3339_nano()
}

/// Go's `t.UTC().Format(time.RFC3339Nano)`: the fraction with its trailing zeros trimmed.
#[must_use]
pub fn rfc3339_nano(at: Timestamp) -> String {
    GoTime::utc(at).rfc3339_nano()
}

/// Go's `t.UTC().Format("2006-01-02T15:04:05.000000000Z07:00")` (`dockerEventTimeFormat`): always
/// nine fraction digits, so the stamps of one column sort as text in time order.
#[must_use]
pub fn rfc3339_fixed_nanos(at: Timestamp) -> String {
    let seconds = rfc3339(at);
    let base = seconds.strip_suffix('Z').unwrap_or(&seconds);
    format!(
        "{base}.{:09}Z",
        at.subsec_nanosecond().rem_euclid(1_000_000_000)
    )
}

/// Go's `time.Parse(time.RFC3339, text)` of a stored stamp (a fraction is accepted, as Go's
/// parser accepts one after the seconds).
///
/// # Errors
///
/// [`StampError`] when `text` is not such a stamp, or lies outside jiff's range.
pub fn parse(text: &str) -> Result<Timestamp, StampError> {
    GoTime::parse_rfc3339(text)
        .ok()
        .and_then(|stamp| stamp.timestamp())
        .ok_or_else(|| StampError(text.to_owned()))
}

/// A stored stamp that does not read as RFC 3339 (Go's `parsing time "…" as …` error).
#[derive(Debug, Clone, PartialEq, Eq, thiserror::Error)]
#[error("parsing time {0:?} as RFC 3339")]
pub struct StampError(pub String);
