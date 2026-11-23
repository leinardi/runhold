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
//! Semver-like image tags and the newer releases of the one a workload runs (`semvertag`).
//!
//! Informational only: it answers "what else exists" and never decides that anything should be
//! adopted. A tag it cannot parse is not an error but a versioning scheme Runhold does not
//! understand, which the caller reports as `scheme-not-understood`. Digest-only references never
//! reach it: they are digest-pinned, and no tag list is fetched for them.

use std::cmp::Ordering;
use std::collections::HashMap;
use std::fmt;
use std::sync::LazyLock;

use regex::Regex;

/// The tag shapes Runhold understands: an optional `v`, one to three dot-separated numbers, and
/// an optional suffix after the first hyphen. Build metadata cannot appear: an OCI tag has no
/// `+`. Go's `\d` is ASCII, hence `[0-9]`.
static TAG: LazyLock<Regex> =
    LazyLock::new(|| compile("^(v)?([0-9]+)(?:\\.([0-9]+))?(?:\\.([0-9]+))?(?:-(.+))?$"));

/// A suffix's prerelease token and the flavor after it: one of the known prerelease words plus
/// the version-ish text right after it (digits, dots, hyphenated digit groups, so `rc-1` and
/// `rc10` stay whole); anything after the next hyphen is the flavor. A suffix it does not match
/// is all flavor (`devel-ubuntu22.04` names a variant, not a step before a release).
static PRERELEASE: LazyLock<Regex> = LazyLock::new(|| {
    compile(
        "(?i)^((?:alpha|beta|rc|pre|preview|dev|snapshot|nightly|canary)[0-9.]*(?:-[0-9]+)*)(?:-(.+))?$",
    )
});

/// Above this a "major" is a build date (`20240115`), not a version.
const MAX_MAJOR: i64 = 9999;
/// A three-component tag inside these ranges is a calendar date (YYYY.MM.DD).
const MIN_DATE_YEAR: i64 = 1900;
const MAX_DATE_YEAR: i64 = 2999;
const MAX_DATE_MONTH: i64 = 12;
const MAX_DATE_DAY: i64 = 31;
/// The component count of `major.minor.patch`.
const COMPONENTS_FULL: u8 = 3;
/// An alphanumeric prerelease identifier without trailing digits sorts below every numbered
/// sibling (`rc` < `rc1`).
const NO_TRAILING_NUMBER: i64 = -1;

#[expect(
    clippy::expect_used,
    reason = "the patterns are constants, and the tests run both"
)]
fn compile(pattern: &str) -> Regex {
    Regex::new(pattern).expect("a constant pattern compiles")
}

/// How far a candidate is from the running tag (`Kind`); persisted and rendered as written.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
pub enum Kind {
    /// `patch`.
    Patch,
    /// `minor`.
    Minor,
    /// `major`.
    Major,
}

impl Kind {
    /// The wire word.
    #[must_use]
    pub const fn as_str(self) -> &'static str {
        match self {
            Self::Patch => "patch",
            Self::Minor => "minor",
            Self::Major => "major",
        }
    }
}

impl fmt::Display for Kind {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        formatter.write_str(self.as_str())
    }
}

/// A parsed semver-like tag (`Version`).
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct Version {
    /// `v` when the tag carried one: tags with and without it are separate series.
    pub prefix: String,
    /// The major component.
    pub major: i64,
    /// The minor component, zero when absent.
    pub minor: i64,
    /// The patch component, zero when absent.
    pub patch: i64,
    /// How many numeric components the tag carried (1, 2 or 3): `3`, `3.1` and `3.1.0` are
    /// different tags and never compared with each other.
    pub components: u8,
    /// The raw text after the first hyphen.
    pub suffix: String,
    /// The part of `suffix` naming a step before the release (`rc1`, `beta.2`).
    pub prerelease_id: String,
    /// The part of `suffix` naming a variant of the release (`alpine`, `bookworm`).
    pub flavor: String,
    /// Whether `suffix` names a step before a release rather than only a flavor.
    pub prerelease: bool,
}

/// A tag newer than the running one, with its distance from it (`Candidate`).
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Candidate {
    /// The tag.
    pub tag: String,
    /// Its distance.
    pub kind: Kind,
}

/// Parses a semver-like tag (`Parse`); `None` when the tag uses a scheme this module does not
/// understand (`latest`, a build date, anything the shape does not match), a fact about the
/// repository rather than a failure.
#[must_use]
pub fn parse(tag: &str) -> Option<Version> {
    let captures = TAG.captures(tag)?;
    let text = |index: usize| captures.get(index).map_or("", |found| found.as_str());
    let mut version = Version {
        prefix: text(1).to_owned(),
        components: 1,
        suffix: text(5).to_owned(),
        ..Version::default()
    };
    // Go's strconv.Atoi: a number beyond the 64-bit range is not a version.
    version.major = text(2).parse().ok()?;
    if !text(3).is_empty() {
        version.minor = text(3).parse().ok()?;
        version.components = 2;
    }
    if !text(4).is_empty() {
        version.patch = text(4).parse().ok()?;
        version.components = COMPONENTS_FULL;
    }
    let (prerelease_id, flavor) = split_suffix(&version.suffix);
    version.prerelease = !prerelease_id.is_empty();
    version.prerelease_id = prerelease_id;
    version.flavor = flavor;
    if version.major > MAX_MAJOR || looks_like_date(&version) {
        return None;
    }
    Some(version)
}

/// Every tag that is a newer release of `running`, newest first (`Candidates`): same prefix,
/// flavor and component count; prereleases only when `running` is one itself.
///
/// `None` means `running` itself is not understood (`scheme-not-understood`); an empty list
/// means it was understood and nothing newer exists (`none`). The two must not be conflated.
#[must_use]
pub fn candidates(running: &str, tags: &[String]) -> Option<Vec<Candidate>> {
    let run = parse(running)?;
    let mut found = Vec::with_capacity(tags.len());
    let mut parsed: HashMap<&str, Version> = HashMap::with_capacity(tags.len());
    for tag in tags {
        let Some(version) = parse(tag) else { continue };
        if !same_series(&run, &version) || compare(&version, &run) != Ordering::Greater {
            continue;
        }
        found.push(Candidate {
            tag: tag.clone(),
            kind: kind_of(&run, &version),
        });
        parsed.insert(tag, version);
    }
    // Go's SortStableFunc: newest first, then by tag.
    found.sort_by(|left, right| {
        compare(&parsed[right.tag.as_str()], &parsed[left.tag.as_str()])
            .then_with(|| left.tag.cmp(&right.tag))
    });
    Some(found)
}

/// The highest candidate of `kind` (`Latest`), re-deriving the order rather than trusting the
/// slice's, so it is right for any candidate set.
#[must_use]
pub fn latest(candidates: &[Candidate], kind: Kind) -> Option<Candidate> {
    let mut best: Option<(&Candidate, Version)> = None;
    for candidate in candidates {
        if candidate.kind != kind {
            continue;
        }
        let Some(version) = parse(&candidate.tag) else {
            continue;
        };
        if let Some((current, current_version)) = &best {
            let order = compare(&version, current_version);
            if order == Ordering::Less || (order == Ordering::Equal && candidate.tag >= current.tag)
            {
                continue;
            }
        }
        best = Some((candidate, version));
    }
    best.map(|(candidate, _)| candidate.clone())
}

/// Orders two versions by their numbers, then by prerelease rank (`Compare`): a release outranks
/// its prereleases, and prerelease identifiers compare per semantic versioning §11 (`rc10` above `rc9`). The
/// prefix and the flavor are not compared: tags differing in either are never ordered.
#[must_use]
pub fn compare(left: &Version, right: &Version) -> Ordering {
    left.major
        .cmp(&right.major)
        .then(left.minor.cmp(&right.minor))
        .then(left.patch.cmp(&right.patch))
        .then_with(|| match (left.prerelease, right.prerelease) {
            (false, false) => Ordering::Equal,
            (false, true) => Ordering::Greater,
            (true, false) => Ordering::Less,
            (true, true) => compare_prerelease(&left.prerelease_id, &right.prerelease_id),
        })
}

/// Whether `candidate` is in `run`'s naming series (`sameSeries`): the flavor is compared, not
/// the whole suffix, so `2.0.0-rc2` sees `2.0.0` while `3.13-rc-alpine` never sees
/// `3.13-rc-slim`.
fn same_series(run: &Version, candidate: &Version) -> bool {
    run.prefix == candidate.prefix
        && run.components == candidate.components
        && run.flavor == candidate.flavor
        && (run.prerelease || !candidate.prerelease)
}

/// `candidate`'s distance from `run`, which it is newer than (`kindOf`): a step inside the same
/// numbers is a patch.
const fn kind_of(run: &Version, candidate: &Version) -> Kind {
    if candidate.major > run.major {
        Kind::Major
    } else if candidate.minor > run.minor {
        Kind::Minor
    } else {
        Kind::Patch
    }
}

/// A suffix's prerelease token and flavor (`splitSuffix`); a suffix naming no prerelease is all
/// flavor.
fn split_suffix(suffix: &str) -> (String, String) {
    if suffix.is_empty() {
        return (String::new(), String::new());
    }
    PRERELEASE.captures(suffix).map_or_else(
        || (String::new(), suffix.to_owned()),
        |captures| {
            let text = |index: usize| captures.get(index).map_or("", |found| found.as_str());
            (text(1).to_owned(), text(2).to_owned())
        },
    )
}

/// Whether a three-component version is a calendar date (`looksLikeDate`).
const fn looks_like_date(version: &Version) -> bool {
    version.components == COMPONENTS_FULL
        && version.major >= MIN_DATE_YEAR
        && version.major <= MAX_DATE_YEAR
        && version.minor >= 1
        && version.minor <= MAX_DATE_MONTH
        && version.patch >= 1
        && version.patch <= MAX_DATE_DAY
}

/// Two prerelease suffixes per semantic versioning §11 (`comparePrerelease`): identifier by identifier, then
/// the longer list above the shorter one it starts with.
fn compare_prerelease(left: &str, right: &str) -> Ordering {
    let left_ids: Vec<&str> = left.split('.').collect();
    let right_ids: Vec<&str> = right.split('.').collect();
    left_ids
        .iter()
        .zip(&right_ids)
        .map(|(left, right)| compare_identifier(left, right))
        .find(|order| order.is_ne())
        .unwrap_or_else(|| left_ids.len().cmp(&right_ids.len()))
}

/// One prerelease identifier against another (`compareIdentifier`): numbers numerically and below
/// words, a word split at its trailing digits so `rc10` ranks above `rc9`.
fn compare_identifier(left: &str, right: &str) -> Ordering {
    match (numeric_identifier(left), numeric_identifier(right)) {
        (Some(left), Some(right)) => left.cmp(&right),
        (Some(_), None) => Ordering::Less,
        (None, Some(_)) => Ordering::Greater,
        (None, None) => {
            let (left_text, left_number) = split_trailing_number(left);
            let (right_text, right_number) = split_trailing_number(right);
            left_text
                .cmp(right_text)
                .then(left_number.cmp(&right_number))
        }
    }
}

/// The value of an all-digit identifier (`numericIdentifier`); `None` for any other, and for
/// one beyond the 64-bit range, as Go's `strconv.Atoi` refuses it.
fn numeric_identifier(identifier: &str) -> Option<i64> {
    if identifier.is_empty() || !identifier.bytes().all(|byte| byte.is_ascii_digit()) {
        return None;
    }
    identifier.parse().ok()
}

/// An identifier's leading text and trailing number (`splitTrailingNumber`),
/// [`NO_TRAILING_NUMBER`] when it has none (or one beyond the 64-bit range).
fn split_trailing_number(identifier: &str) -> (&str, i64) {
    let end = identifier
        .trim_end_matches(|character: char| character.is_ascii_digit())
        .len();
    if end == identifier.len() {
        return (identifier, NO_TRAILING_NUMBER);
    }
    identifier[end..]
        .parse()
        .map_or((identifier, NO_TRAILING_NUMBER), |value| {
            (&identifier[..end], value)
        })
}

#[cfg(test)]
mod tests;
