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

use jiff::Timestamp;

use super::{parse, rfc3339, rfc3339_fixed_nanos, rfc3339_nano};

fn at(text: &str) -> Timestamp {
    text.parse().unwrap()
}

#[test]
fn rfc3339_writes_whole_seconds_in_utc() {
    assert_eq!(
        rfc3339(at("2026-11-18T10:11:12.987654321Z")),
        "2026-11-18T10:11:12Z"
    );
    assert_eq!(rfc3339(at("2026-11-18T10:11:12Z")), "2026-11-18T10:11:12Z");
}

#[test]
fn rfc3339_nano_trims_the_fraction() {
    assert_eq!(
        rfc3339_nano(at("2026-11-18T10:11:12.500Z")),
        "2026-11-18T10:11:12.5Z"
    );
    assert_eq!(
        rfc3339_nano(at("2026-11-18T10:11:12Z")),
        "2026-11-18T10:11:12Z"
    );
}

#[test]
fn parse_reads_both_forms_back() {
    assert_eq!(
        parse("2026-11-18T10:11:12Z").unwrap(),
        at("2026-11-18T10:11:12Z")
    );
    assert_eq!(
        parse("2026-11-18T10:11:12.5+01:00").unwrap(),
        at("2026-11-18T09:11:12.5Z")
    );
    assert!(parse("yesterday").is_err());
}

#[test]
fn rfc3339_fixed_nanos_always_writes_nine_digits() {
    assert_eq!(
        rfc3339_fixed_nanos(at("2026-11-18T10:11:12.5Z")),
        "2026-11-18T10:11:12.500000000Z"
    );
    assert_eq!(
        rfc3339_fixed_nanos(at("2026-11-18T10:11:12Z")),
        "2026-11-18T10:11:12.000000000Z"
    );
}

/// Before 1970 the dropped fraction still lands on the earlier second, as Go's `Format` writes
/// it (Go: `time.Unix(-1, 500_000_000).UTC().Format(time.RFC3339)` is `1969-12-31T23:59:59Z`).
#[test]
fn rfc3339_before_1970_keeps_the_second_the_instant_falls_in() {
    assert_eq!(
        rfc3339(at("1969-12-31T23:59:59.5Z")),
        "1969-12-31T23:59:59Z"
    );
    assert_eq!(
        rfc3339_fixed_nanos(at("1969-12-31T23:59:59.5Z")),
        "1969-12-31T23:59:59.500000000Z"
    );
}
