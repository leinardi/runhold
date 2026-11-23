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
//! Go's `internal/semvertag/semvertag_test.go`.

use std::cmp::Ordering;

use super::*;

fn version(prefix: &str, numbers: (i64, i64, i64), components: u8) -> Version {
    Version {
        prefix: prefix.to_owned(),
        major: numbers.0,
        minor: numbers.1,
        patch: numbers.2,
        components,
        ..Version::default()
    }
}

fn suffixed(
    numbers: (i64, i64, i64),
    components: u8,
    suffix: &str,
    id: &str,
    flavor: &str,
) -> Version {
    Version {
        suffix: suffix.to_owned(),
        prerelease_id: id.to_owned(),
        flavor: flavor.to_owned(),
        prerelease: !id.is_empty(),
        ..version("", numbers, components)
    }
}

fn tags(list: &[&str]) -> Vec<String> {
    list.iter().map(|tag| (*tag).to_owned()).collect()
}

fn candidate(tag: &str, kind: Kind) -> Candidate {
    Candidate {
        tag: tag.to_owned(),
        kind,
    }
}

/// Go: `TestParse`
#[test]
fn parse_cases() {
    let cases = [
        ("1.2.3", version("", (1, 2, 3), 3)),
        ("v1.2.3", version("v", (1, 2, 3), 3)),
        ("1.2", version("", (1, 2, 0), 2)),
        ("3", version("", (3, 0, 0), 1)),
        ("22.04", version("", (22, 4, 0), 2)),
        (
            "1.2.3-alpine",
            suffixed((1, 2, 3), 3, "alpine", "", "alpine"),
        ),
        (
            "1.2.3-alpine3.19",
            suffixed((1, 2, 3), 3, "alpine3.19", "", "alpine3.19"),
        ),
        (
            "1.2.3-bookworm",
            suffixed((1, 2, 3), 3, "bookworm", "", "bookworm"),
        ),
        ("1.2.3-slim", suffixed((1, 2, 3), 3, "slim", "", "slim")),
        ("2.0.0-rc1", suffixed((2, 0, 0), 3, "rc1", "rc1", "")),
        ("2.0.0-rc.1", suffixed((2, 0, 0), 3, "rc.1", "rc.1", "")),
        ("2.0.0-rc-1", suffixed((2, 0, 0), 3, "rc-1", "rc-1", "")),
        ("2.0.0-RC1", suffixed((2, 0, 0), 3, "RC1", "RC1", "")),
        (
            "3.13-rc-alpine",
            suffixed((3, 13, 0), 2, "rc-alpine", "rc", "alpine"),
        ),
        (
            "2.0.0-rc10-alpine",
            suffixed((2, 0, 0), 3, "rc10-alpine", "rc10", "alpine"),
        ),
        (
            "12.3.1-devel-ubuntu22.04",
            suffixed((12, 3, 1), 3, "devel-ubuntu22.04", "", "devel-ubuntu22.04"),
        ),
        (
            "1.0.0-alpha.1",
            suffixed((1, 0, 0), 3, "alpha.1", "alpha.1", ""),
        ),
        ("1.0.0-beta", suffixed((1, 0, 0), 3, "beta", "beta", "")),
        (
            "1.0.0-nightly",
            suffixed((1, 0, 0), 3, "nightly", "nightly", ""),
        ),
        (
            "1.0.0-preview2",
            suffixed((1, 0, 0), 3, "preview2", "preview2", ""),
        ),
    ];
    for (tag, want) in cases {
        assert_eq!(parse(tag), Some(want), "{tag:?}");
    }
}

/// Go: `TestParseSchemeNotUnderstood`
#[test]
fn parse_scheme_not_understood() {
    for tag in [
        "latest",
        "stable",
        "edge",
        "main",
        "",
        "20240115",
        "2024.01.15",
        "1996.10.5",
        "10000.0.0",
        "1.2.3.4",
        "1.2.3-",
        "v",
        "release-1.2.3",
        "sha256:deadbeef",
        "nightly",
        "1.2.3+build.5",
    ] {
        assert_eq!(parse(tag), None, "{tag:?} parsed as semver");
    }
}

/// Go: `TestParseAcceptsMaxMajor`
#[test]
fn parse_accepts_max_major() {
    assert_eq!(parse("9999.1.1").map(|version| version.major), Some(9999));
}

/// Go: `TestCompare`
#[test]
fn compare_cases() {
    let cases = [
        ("10", "9", Ordering::Greater),
        ("1.10.0", "1.9.9", Ordering::Greater),
        ("1.2.10", "1.2.9", Ordering::Greater),
        ("1.2.3", "1.2.3", Ordering::Equal),
        ("v1.2.3", "1.2.3", Ordering::Equal),
        ("1.2.3-alpine", "1.2.3", Ordering::Equal),
        ("2", "2.0.0", Ordering::Equal),
        ("2.0.0", "2.0.0-rc1", Ordering::Greater),
        ("2.0.0-rc1", "2.0.0", Ordering::Less),
        ("2.1.0-rc1", "2.0.0", Ordering::Greater),
        ("2.0.0-rc10", "2.0.0-rc9", Ordering::Greater),
        ("2.0.0-rc.10", "2.0.0-rc.9", Ordering::Greater),
        ("2.0.0-rc11", "2.0.0-rc10", Ordering::Greater),
        ("2.0.0-rc10-alpine", "2.0.0-rc9-alpine", Ordering::Greater),
        ("12.3.1-devel-ubuntu22.04", "12.3.1", Ordering::Equal),
        ("2.0.0-rc1", "2.0.0-rc2", Ordering::Less),
        ("2.0.0-rc", "2.0.0-rc1", Ordering::Less),
        ("1.0.0-alpha", "1.0.0-beta", Ordering::Less),
        ("1.0.0-beta", "1.0.0-rc", Ordering::Less),
        ("1.0.0-rc.1", "1.0.0-rc.alpha", Ordering::Less),
        ("1.0.0-rc.1", "1.0.0-rc.1.1", Ordering::Less),
    ];
    for (left, right, want) in cases {
        let (left_version, right_version) = (parse(left).unwrap(), parse(right).unwrap());
        assert_eq!(
            compare(&left_version, &right_version),
            want,
            "{left} vs {right}"
        );
        assert_eq!(
            compare(&right_version, &left_version),
            want.reverse(),
            "{right} vs {left}: comparison must be symmetric"
        );
    }
}

/// One `TestCandidates` row: the running tag, the listed tags and the candidates expected.
type CandidateCase = (
    &'static str,
    &'static [&'static str],
    Option<Vec<Candidate>>,
);

/// `TestCandidates`'s rows on release tags.
fn release_cases() -> Vec<CandidateCase> {
    use Kind::{Major, Minor, Patch};
    vec![
        (
            "1.2.3",
            &["1.2.3", "1.2.4", "1.3.0", "2.0.0", "latest", "1.2.2"],
            Some(vec![
                candidate("2.0.0", Major),
                candidate("1.3.0", Minor),
                candidate("1.2.4", Patch),
            ]),
        ),
        (
            "2.0.0",
            &["2.1.0-rc1", "2.1.0", "3.0.0-beta"],
            Some(vec![candidate("2.1.0", Minor)]),
        ),
        (
            "3",
            &["3", "4", "5", "3.1", "3.1.1"],
            Some(vec![candidate("5", Major), candidate("4", Major)]),
        ),
        (
            "3.1",
            &["3.2", "4.0", "3.1.1", "3.1"],
            Some(vec![candidate("4.0", Major), candidate("3.2", Minor)]),
        ),
        (
            "1.2.3-alpine",
            &["1.2.4-alpine", "1.2.4", "1.2.4-alpine3.19", "1.3.0-alpine"],
            Some(vec![
                candidate("1.3.0-alpine", Minor),
                candidate("1.2.4-alpine", Patch),
            ]),
        ),
        (
            "1.2.3-alpine3.19",
            &["1.2.4-alpine3.19", "1.2.4-alpine", "1.2.4"],
            Some(vec![candidate("1.2.4-alpine3.19", Patch)]),
        ),
        (
            "v1.2.3",
            &["v1.2.4", "1.2.4", "v2.0.0"],
            Some(vec![candidate("v2.0.0", Major), candidate("v1.2.4", Patch)]),
        ),
    ]
}

/// `TestCandidates`'s rows on prereleases, suffixes and tags that are no version.
fn prerelease_cases() -> Vec<CandidateCase> {
    use Kind::{Minor, Patch};
    vec![
        (
            "2.0.0-rc1",
            &["2.0.0-rc1", "2.0.0-rc2", "2.0.0", "2.1.0-rc1", "1.9.9"],
            Some(vec![
                candidate("2.1.0-rc1", Minor),
                candidate("2.0.0", Patch),
                candidate("2.0.0-rc2", Patch),
            ]),
        ),
        (
            "2.0.0-rc2",
            &["2.0.0-rc1", "2.0.0"],
            Some(vec![candidate("2.0.0", Patch)]),
        ),
        (
            "3.13-rc-alpine",
            &[
                "3.13-rc-slim",
                "3.13-rc2-alpine",
                "3.13-alpine",
                "3.13",
                "3.13-rc-alpine",
            ],
            Some(vec![
                candidate("3.13-alpine", Patch),
                candidate("3.13-rc2-alpine", Patch),
            ]),
        ),
        (
            "2.0.0-rc9-alpine",
            &[
                "2.0.0-rc10-alpine",
                "2.0.0-rc11-alpine",
                "2.0.0-rc8-alpine",
                "2.0.0-rc10",
            ],
            Some(vec![
                candidate("2.0.0-rc11-alpine", Patch),
                candidate("2.0.0-rc10-alpine", Patch),
            ]),
        ),
        (
            "2.0.0-rc9",
            &["2.0.0-rc10", "2.0.0-rc11", "2.0.0-rc8"],
            Some(vec![
                candidate("2.0.0-rc11", Patch),
                candidate("2.0.0-rc10", Patch),
            ]),
        ),
        (
            "1.2.3",
            &[
                "latest",
                "stable",
                "edge",
                "20240115",
                "2024.01.15",
                "1.2.4",
            ],
            Some(vec![candidate("1.2.4", Patch)]),
        ),
        ("2.0.0", &["1.9.9", "2.0.0", "latest"], Some(Vec::new())),
        ("latest", &["1.2.3", "2.0.0"], None),
    ]
}

/// Go: `TestCandidates`
#[test]
fn candidates_cases() {
    for (running, list, want) in release_cases().into_iter().chain(prerelease_cases()) {
        assert_eq!(candidates(running, &tags(list)), want, "running {running}");
    }
}

/// Go: `TestCandidatesIsDeterministic`
#[test]
fn candidates_is_deterministic() {
    let list = tags(&["2.0.0", "1.3.0", "1.2.4", "1.2.5", "latest", "1.2.3"]);
    let first = candidates("1.2.3", &list);
    for _ in 0..5 {
        assert_eq!(candidates("1.2.3", &list), first);
    }
}

/// Go: `TestLatest`
#[test]
fn latest_per_kind() {
    let found = candidates(
        "1.2.3",
        &tags(&["1.2.4", "1.2.5", "1.3.0", "1.4.0", "2.0.0", "3.0.0"]),
    )
    .unwrap();
    let tag = |kind| latest(&found, kind).map(|candidate| candidate.tag);
    assert_eq!(tag(Kind::Patch).as_deref(), Some("1.2.5"));
    assert_eq!(tag(Kind::Minor).as_deref(), Some("1.4.0"));
    assert_eq!(tag(Kind::Major).as_deref(), Some("3.0.0"));
}

/// Go: `TestLatestIgnoresSliceOrder`
#[test]
fn latest_ignores_slice_order() {
    let found = [
        candidate("1.2.4", Kind::Patch),
        candidate("1.2.10", Kind::Patch),
        candidate("1.2.9", Kind::Patch),
    ];
    assert_eq!(
        latest(&found, Kind::Patch)
            .map(|candidate| candidate.tag)
            .as_deref(),
        Some("1.2.10")
    );
}

/// Go: `TestLatestMissingKind`
#[test]
fn latest_missing_kind() {
    let found = candidates("1.2.3", &tags(&["1.2.4"])).unwrap();
    assert_eq!(latest(&found, Kind::Major), None);
}

/// A number beyond the 64-bit range is not a version, as Go's `strconv.Atoi` refuses it, and a
/// prerelease identifier that long ranks as a word; the wire words are Go's.
#[test]
fn out_of_range_numbers_and_wire_words() {
    assert_eq!(parse("99999999999999999999"), None);
    let long = parse("1.0.0-rc.99999999999999999999").unwrap();
    let word = parse("1.0.0-rc.alpha").unwrap();
    assert_eq!(
        compare(&long, &word),
        Ordering::Less,
        "digits sort below letters"
    );
    assert_eq!(
        [Kind::Patch, Kind::Minor, Kind::Major].map(Kind::as_str),
        ["patch", "minor", "major"]
    );
}
