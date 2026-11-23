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
//! Go's `internal/retryafter/retryafter_test.go`, and the HTTP date layouts against Go's
//! `http.ParseTime`.

use std::time::Duration;

use jiff::Timestamp;

use super::{parse, seconds};

fn at(text: &str) -> Timestamp {
    text.parse().expect("a test instant")
}

/// Go: `TestSet` (the value `Set` writes is `Seconds`').
#[test]
fn seconds_round_up_to_at_least_one() {
    for (delay, want) in [
        (Duration::ZERO, 1),
        (Duration::from_millis(1), 1),
        (Duration::from_secs(1), 1),
        (Duration::from_millis(1500), 2),
        (Duration::from_secs(30), 30),
        (Duration::from_secs(6), 6),
        (Duration::from_millis(1001), 2),
    ] {
        assert_eq!(seconds(delay), want, "{delay:?}");
    }
}

/// Go: `TestParse`
#[test]
fn parse_cases() {
    let now = at("2026-10-23T12:00:00Z");
    for (value, want) in [
        ("", Duration::ZERO),
        ("30", Duration::from_secs(30)),
        ("0", Duration::ZERO),
        ("-5", Duration::ZERO),
        ("soon", Duration::ZERO),
        ("Fri, 23 Oct 2026 12:01:30 GMT", Duration::from_secs(90)),
        ("Fri, 23 Oct 2026 11:59:00 GMT", Duration::ZERO),
    ] {
        assert_eq!(parse(value, now), want, "{value:?}");
    }
}
