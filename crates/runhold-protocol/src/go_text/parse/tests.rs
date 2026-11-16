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

//! Every case against go1.26.11's own answer, from the phase's portgen run.

use super::{parse_bool, parse_duration};

/// Go: `time.ParseDuration` of each input, its nanoseconds or its error's text.
#[test]
fn durations_parse_as_go() {
    let cases: &[(&str, Result<i64, &str>)] = &[
        ("", Err("time: invalid duration \"\"")),
        ("0", Ok(0)),
        ("+0", Ok(0)),
        ("-0", Ok(0)),
        ("168h", Ok(604_800_000_000_000)),
        ("168h0m0s", Ok(604_800_000_000_000)),
        ("1.5h", Ok(5_400_000_000_000)),
        (".5s", Ok(500_000_000)),
        ("5.", Err("time: missing unit in duration \"5.\"")),
        ("1h2m3.5s", Ok(3_723_500_000_000)),
        ("300ms", Ok(300_000_000)),
        ("1us", Ok(1000)),
        ("1µs", Ok(1000)),
        ("1μs", Ok(1000)),
        ("1ns", Ok(1)),
        ("-1.5h", Ok(-5_400_000_000_000)),
        ("10", Err("time: missing unit in duration \"10\"")),
        ("10x", Err("time: unknown unit \"x\" in duration \"10x\"")),
        ("s", Err("time: invalid duration \"s\"")),
        (".s", Err("time: invalid duration \".s\"")),
        ("-.s", Err("time: invalid duration \"-.s\"")),
        ("1..5s", Err("time: missing unit in duration \"1..5s\"")),
        ("1s2", Err("time: missing unit in duration \"1s2\"")),
        ("9223372036854775807ns", Ok(9_223_372_036_854_775_807)),
        (
            "9223372036854775808ns",
            Err("time: invalid duration \"9223372036854775808ns\""),
        ),
        ("-9223372036854775808ns", Ok(-9_223_372_036_854_775_808)),
        ("2562047h47m16.854775807s", Ok(9_223_372_036_854_775_807)),
        ("2562048h", Err("time: invalid duration \"2562048h\"")),
        ("1.0000000000000000000001s", Ok(1_000_000_000)),
        ("0.123456789123h", Ok(444_444_440_842)),
        ("1e3s", Err("time: unknown unit \"e\" in duration \"1e3s\"")),
        (" 1s", Err("time: invalid duration \" 1s\"")),
        ("1s ", Err("time: unknown unit \"s \" in duration \"1s \"")),
        ("1H", Err("time: unknown unit \"H\" in duration \"1H\"")),
        ("1hh", Err("time: unknown unit \"hh\" in duration \"1hh\"")),
        ("-", Err("time: invalid duration \"-\"")),
        ("+", Err("time: invalid duration \"+\"")),
        (
            "1h-1m",
            Err("time: unknown unit \"h-\" in duration \"1h-1m\""),
        ),
        (
            "1\x00s",
            Err("time: unknown unit \"\\x00s\" in duration \"1\\x00s\""),
        ),
        (
            "1é",
            Err("time: unknown unit \"\\xc3\\xa9\" in duration \"1\\xc3\\xa9\""),
        ),
        (
            "not-a-duration",
            Err("time: invalid duration \"not-a-duration\""),
        ),
        ("00000000000000000000001s", Ok(1_000_000_000)),
    ];
    for &(input, want) in cases {
        let got = parse_duration(input)
            .map(|duration| i64::try_from(duration.as_nanos()).expect("in range"))
            .map_err(|error| error.to_string());
        assert_eq!(got, want.map_err(str::to_owned), "input {input:?}");
    }
}

/// Go: `strconv.ParseBool` of each input.
#[test]
fn booleans_parse_as_go() {
    let cases: &[(&str, Result<bool, &str>)] = &[
        ("x", Err("strconv.ParseBool: parsing \"x\": invalid syntax")),
        (
            "yes",
            Err("strconv.ParseBool: parsing \"yes\": invalid syntax"),
        ),
        ("", Err("strconv.ParseBool: parsing \"\": invalid syntax")),
        ("TRUE", Ok(true)),
        (
            "tRuE",
            Err("strconv.ParseBool: parsing \"tRuE\": invalid syntax"),
        ),
        ("t", Ok(true)),
        ("False", Ok(false)),
        ("0", Ok(false)),
    ];
    for &(input, want) in cases {
        let got = parse_bool(input).map_err(|error| error.to_string());
        assert_eq!(got, want.map_err(str::to_owned), "input {input:?}");
    }
}
