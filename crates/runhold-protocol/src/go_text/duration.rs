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

//! Go's `time.Duration.String` (`72h3m0.5s`), moved here from the docker crate and the agent,
//! which each held a copy.

use std::fmt::Write as _;
use std::time::Duration;

/// Go's `time.Duration.String`: `72h3m0.5s`, a span under a second in the largest unit that keeps
/// it at one or more (`1.5ms`, `999ns`, `µs` with the micro sign), `0s` for zero.
#[must_use]
pub fn format_duration(duration: Duration) -> String {
    let nanos = duration.as_nanos();
    if nanos == 0 {
        return "0s".to_owned();
    }
    let mut text = String::new();
    if nanos < 1_000_000_000 {
        let (precision, unit) = match nanos {
            0..1_000 => (0, "ns"),
            1_000..1_000_000 => (3, "\u{b5}s"),
            _ => (6, "ms"),
        };
        let (fraction, whole) = fraction(nanos, precision);
        let _ = write!(text, "{whole}{fraction}{unit}");
        return text;
    }
    let (fraction, seconds) = fraction(nanos, 9);
    let minutes = seconds / 60;
    let hours = minutes / 60;
    if hours > 0 {
        let _ = write!(text, "{hours}h");
    }
    if minutes > 0 {
        let _ = write!(text, "{}m", minutes % 60);
    }
    let _ = write!(text, "{}{fraction}s", seconds % 60);
    text
}

/// Go's `fmtFrac`: the last `precision` digits of `value` as a fraction with its trailing zeros
/// dropped (empty when all are zero), and what is left of `value`.
fn fraction(value: u128, precision: u32) -> (String, u128) {
    let divisor = 10_u128.pow(precision);
    let digits = value % divisor;
    if digits == 0 {
        return (String::new(), value / divisor);
    }
    let width = usize::try_from(precision).unwrap_or_default();
    let written = format!("{digits:0width$}");
    (
        format!(".{}", written.trim_end_matches('0')),
        value / divisor,
    )
}

#[cfg(test)]
mod tests {
    use super::*;

    /// Go's `Duration.String`, the values from a Go run (the docker crate's portgen).
    #[test]
    fn durations_are_written_as_go_writes_them() {
        for (nanos, want) in [
            (0, "0s"),
            (1, "1ns"),
            (999, "999ns"),
            (1_000, "1\u{b5}s"),
            (1_500, "1.5\u{b5}s"),
            (999_999, "999.999\u{b5}s"),
            (1_000_000, "1ms"),
            (1_500_000, "1.5ms"),
            (999_999_999, "999.999999ms"),
            (1_000_000_000, "1s"),
            (1_500_000_000, "1.5s"),
            (60_000_000_000, "1m0s"),
            (90_000_000_000, "1m30s"),
            (3_600_000_000_000, "1h0m0s"),
            (604_800_000_000_000, "168h0m0s"),
            (93_784_000_000_005, "26h3m4.000000005s"),
            (9_223_372_036_854_775_807, "2562047h47m16.854775807s"),
        ] {
            assert_eq!(
                format_duration(Duration::from_nanos(nanos)),
                want,
                "{nanos}"
            );
        }
    }
}
