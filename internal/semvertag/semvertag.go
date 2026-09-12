// Benchmark touch: measures what a leaf-package change costs with a warm cache.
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

// Package semvertag parses semver-like Docker image tags and reports which tags
// of a repository are newer releases of the tag a workload currently runs.
//
// The package is deliberately informational: it answers "what else exists" and
// never decides that anything should be adopted.  A tag it cannot parse is not
// an error — it means the repository uses a versioning scheme Runhold does not
// understand, which the caller reports as scheme-not-understood.  Digest-only
// references never reach this package at all: they are digest-pinned, and no
// tag list is fetched for them.
package semvertag

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// tagRe matches the semver-like tag shapes Runhold understands: an optional "v"
// prefix, one to three dot-separated numeric components, and an optional
// suffix after the first hyphen.  Build metadata ("+build.5") is absent by
// construction — the OCI tag spec forbids '+', so it cannot appear in a tag.
var tagRe = regexp.MustCompile(`^(v)?(\d+)(?:\.(\d+))?(?:\.(\d+))?(?:-(.+))?$`)

// prereleaseRe splits a tag suffix into its prerelease token and the flavor
// that may follow it.  A suffix carries both often enough ("rc-alpine",
// "rc1-alpine", "beta.2-slim") that reading the whole thing as a prerelease
// would put different base images in one series and report "-slim" as an
// upgrade of "-alpine".  The token is one of the known prerelease words plus
// whatever version-ish text follows it directly (digits, dots, and hyphenated
// digit groups, so "rc-1" and "rc10" stay whole); anything after the next
// hyphen is the flavor.  A suffix the pattern does not match is entirely a
// flavor — "devel-ubuntu22.04" names a variant, not a step before a release.
var prereleaseRe = regexp.MustCompile(
	`(?i)^((?:alpha|beta|rc|pre|preview|dev|snapshot|nightly|canary)[0-9.]*(?:-[0-9]+)*)(?:-(.+))?$`,
)

const (
	// maxMajor bounds what counts as a version number rather than a date.  A
	// tag like "20240115" parses as a major version arithmetically and is a
	// build date in practice; treating it as version 20 million would report
	// every dated build as a major release.
	maxMajor = 9999

	// A three-component tag whose components fall inside these ranges is a
	// calendar date (YYYY.MM.DD), not a version.
	minDateYear  = 1900
	maxDateYear  = 2999
	maxDateMonth = 12
	maxDateDay   = 31

	// componentsFull is the component count of a major.minor.patch tag.
	componentsFull = 3

	// noTrailingNumber marks an alphanumeric prerelease identifier that does
	// not end in digits, so it sorts below every numbered sibling ("rc" < "rc1").
	noTrailingNumber = -1
)

// Kind classifies how far a candidate tag is from the running one.  The values
// are the wire vocabulary: they are persisted and rendered as-is.
type Kind string

const (
	KindPatch Kind = "patch"
	KindMinor Kind = "minor"
	KindMajor Kind = "major"
)

// Version is a parsed semver-like tag.
type Version struct {
	// Prefix is "v" when the tag carried one, otherwise empty.  Tags with and
	// without the prefix are separate series: a repository publishing both is
	// publishing two naming conventions, not two versions.
	Prefix string
	// Major, Minor and Patch are the numeric components.  Components that the
	// tag omits are zero.
	Major int
	Minor int
	Patch int
	// Components counts how many numeric components the tag actually carried
	// (1, 2 or 3).  "3", "3.1" and "3.1.0" are different tags in a registry and
	// are never compared with each other.
	Components int
	// Suffix is the raw text after the first hyphen, empty when absent.
	Suffix string
	// PrereleaseID is the part of Suffix that names a step before the release
	// ("rc1", "rc.1", "beta.2"), empty when the tag is not a prerelease.
	PrereleaseID string
	// Flavor is the part of Suffix that names a variant of the same release
	// ("alpine", "alpine3.19", "bookworm"), empty when the tag has none.  A
	// suffix can carry both: "rc1-alpine" is a prerelease of the alpine flavor.
	Flavor string
	// Prerelease reports whether Suffix names a step before a release rather
	// than only a flavor of one.
	Prerelease bool
}

// Candidate is a tag that is newer than the running one, with its distance from it.
type Candidate struct {
	Tag  string
	Kind Kind
}

// Parse parses a semver-like tag.  The second result is false when the tag uses
// a scheme this package does not understand — "latest", "stable", "edge", a
// build date, or anything the shape does not match — which is a fact about the
// repository, not a failure.
func Parse(tag string) (Version, bool) {
	match := tagRe.FindStringSubmatch(tag)
	if match == nil {
		return Version{}, false
	}

	ver := Version{
		Prefix:     match[1],
		Components: 1,
		Suffix:     match[5],
	}

	major, err := strconv.Atoi(match[2])
	if err != nil {
		return Version{}, false
	}

	ver.Major = major

	if match[3] != "" {
		minor, convErr := strconv.Atoi(match[3])
		if convErr != nil {
			return Version{}, false
		}

		ver.Minor = minor
		ver.Components = 2
	}

	if match[4] != "" {
		patch, convErr := strconv.Atoi(match[4])
		if convErr != nil {
			return Version{}, false
		}

		ver.Patch = patch
		ver.Components = componentsFull
	}

	ver.PrereleaseID, ver.Flavor = splitSuffix(ver.Suffix)
	ver.Prerelease = ver.PrereleaseID != ""

	if ver.Major > maxMajor || looksLikeDate(&ver) {
		return Version{}, false
	}

	return ver, true
}

// Candidates returns every tag that is a newer release of running, sorted
// newest first.  Only tags in the same series are considered: identical prefix,
// identical flavor suffix and identical component count.  Prereleases are
// excluded unless running is itself a prerelease, because an operator on a
// stable tag has not asked to be told about release candidates.
//
// A one-component running tag ("traefik:3") can therefore only yield majors and
// a two-component one only majors and minors — its other components do not
// exist to move.  The exception is a prerelease running tag, where a step
// within the same numeric tuple is reported as a patch (see Kind rules below).
//
// The two empty results mean different things and callers must tell them apart:
// nil means running itself is not a tag this package understands, which is
// scheme-not-understood, while an empty non-nil slice means the tag was
// understood and nothing newer exists, which is none.  Testing len(cands) == 0
// conflates the two and would report an unreadable scheme as up to date.
func Candidates(running string, tags []string) []Candidate {
	runVer, ok := Parse(running)
	if !ok {
		return nil
	}

	cands := make([]Candidate, 0, len(tags))
	parsed := make(map[string]Version, len(tags))

	for _, tag := range tags {
		ver, parsedOK := Parse(tag)
		if !parsedOK || !sameSeries(&runVer, &ver) || Compare(ver, runVer) <= 0 {
			continue
		}

		cands = append(cands, Candidate{Tag: tag, Kind: kindOf(&runVer, &ver)})
		parsed[tag] = ver
	}

	slices.SortStableFunc(cands, func(left, right Candidate) int {
		byVersion := Compare(parsed[right.Tag], parsed[left.Tag])
		if byVersion != 0 {
			return byVersion
		}

		return strings.Compare(left.Tag, right.Tag)
	})

	return cands
}

// Latest returns the highest candidate of the given kind.  It re-derives the
// ordering rather than trusting the slice order, so it is correct for any
// candidate set, not only one Candidates just produced.
func Latest(cands []Candidate, kind Kind) (Candidate, bool) {
	var (
		best    Candidate
		bestVer Version
		found   bool
	)

	for _, cand := range cands {
		if cand.Kind != kind {
			continue
		}

		ver, ok := Parse(cand.Tag)
		if !ok {
			continue
		}

		if found {
			order := Compare(ver, bestVer)
			if order < 0 || (order == 0 && cand.Tag >= best.Tag) {
				continue
			}
		}

		best, bestVer, found = cand, ver, true
	}

	return best, found
}

// Compare orders two versions by numeric tuple and then by prerelease rank,
// returning a negative number, zero or a positive number as left is older than,
// equal to, or newer than right.  A stable release outranks every prerelease of
// the same tuple; prerelease identifiers are compared per SemVer §11, so
// "rc10" is newer than "rc9" rather than lexically older.  The prefix and any
// flavor suffix are not compared — tags that differ in either are not in the
// same series and are never ordered against each other.
// comparison entry point; a pointer signature would push &-taking onto every caller.
//
//nolint:gocritic // Version is an exported value type and Compare is its public
func Compare(left, right Version) int {
	numeric := compareInts(left.Major, right.Major)
	if numeric != 0 {
		return numeric
	}

	numeric = compareInts(left.Minor, right.Minor)
	if numeric != 0 {
		return numeric
	}

	numeric = compareInts(left.Patch, right.Patch)
	if numeric != 0 {
		return numeric
	}

	switch {
	case !left.Prerelease && !right.Prerelease:
		return 0
	case !left.Prerelease:
		return 1
	case !right.Prerelease:
		return -1
	}

	return comparePrerelease(left.PrereleaseID, right.PrereleaseID)
}

// sameSeries reports whether cand is a tag of the same naming series as run,
// and therefore comparable with it.  Only the flavor is compared, not the whole
// suffix: a prerelease and the release it precedes are the same series, which
// is what lets "2.0.0-rc2" see "2.0.0" — and what "3.13-rc-alpine" must not be
// allowed to do with "3.13-rc-slim", a different base image.
func sameSeries(run, cand *Version) bool {
	if run.Prefix != cand.Prefix || run.Components != cand.Components {
		return false
	}

	if run.Flavor != cand.Flavor {
		return false
	}

	return run.Prerelease || !cand.Prerelease
}

// kindOf classifies cand relative to run.  It assumes cand is newer, which is
// what Candidates establishes before calling it.  A step inside the same
// numeric tuple — a newer prerelease, or the stable release of the tuple the
// running prerelease belongs to — is a patch: it is the lowest informational
// bucket, and it moves neither the major nor the minor.
func kindOf(run, cand *Version) Kind {
	switch {
	case cand.Major > run.Major:
		return KindMajor
	case cand.Minor > run.Minor:
		return KindMinor
	default:
		return KindPatch
	}
}

// splitSuffix separates a tag suffix into its prerelease token and its flavor.
// A suffix that names no prerelease is entirely a flavor.
func splitSuffix(suffix string) (prerelease, flavor string) {
	if suffix == "" {
		return "", ""
	}

	match := prereleaseRe.FindStringSubmatch(suffix)
	if match == nil {
		return "", suffix
	}

	return match[1], match[2]
}

// looksLikeDate reports whether a three-component version is really a calendar
// date.  "2024.01.15" parses as a version arithmetically; reporting it as a
// release two thousand majors ahead of "1.2.3" would be a confident wrong answer.
func looksLikeDate(ver *Version) bool {
	if ver.Components != componentsFull {
		return false
	}

	if ver.Major < minDateYear || ver.Major > maxDateYear {
		return false
	}

	inMonthRange := ver.Minor >= 1 && ver.Minor <= maxDateMonth
	inDayRange := ver.Patch >= 1 && ver.Patch <= maxDateDay

	return inMonthRange && inDayRange
}

// comparePrerelease orders two prerelease suffixes per SemVer §11: identifier by
// identifier, numeric identifiers numerically and below alphanumeric ones, and
// a longer identifier list above a shorter one that it starts with.
func comparePrerelease(left, right string) int {
	leftIDs := strings.Split(left, ".")
	rightIDs := strings.Split(right, ".")

	for idx := range min(len(leftIDs), len(rightIDs)) {
		order := compareIdentifier(leftIDs[idx], rightIDs[idx])
		if order != 0 {
			return order
		}
	}

	return compareInts(len(leftIDs), len(rightIDs))
}

// compareIdentifier orders one prerelease identifier against another.  An
// alphanumeric identifier is split at its trailing digits so that "rc10" ranks
// above "rc9", which a lexical comparison gets backwards.
func compareIdentifier(left, right string) int {
	leftNum, leftIsNum := numericIdentifier(left)
	rightNum, rightIsNum := numericIdentifier(right)

	switch {
	case leftIsNum && rightIsNum:
		return compareInts(leftNum, rightNum)
	case leftIsNum:
		return -1
	case rightIsNum:
		return 1
	}

	leftAlpha, leftTrailing := splitTrailingNumber(left)
	rightAlpha, rightTrailing := splitTrailingNumber(right)

	if leftAlpha != rightAlpha {
		return strings.Compare(leftAlpha, rightAlpha)
	}

	return compareInts(leftTrailing, rightTrailing)
}

// numericIdentifier reports whether an identifier is all digits, and its value.
func numericIdentifier(identifier string) (int, bool) {
	if identifier == "" || strings.ContainsFunc(identifier, func(char rune) bool {
		return char < '0' || char > '9'
	}) {
		return 0, false
	}

	value, err := strconv.Atoi(identifier)
	if err != nil {
		return 0, false
	}

	return value, true
}

// splitTrailingNumber splits an alphanumeric identifier into its leading text
// and its trailing number, reporting noTrailingNumber when it has none.
func splitTrailingNumber(identifier string) (text string, trailing int) {
	end := len(identifier)
	for end > 0 && identifier[end-1] >= '0' && identifier[end-1] <= '9' {
		end--
	}

	if end == len(identifier) {
		return identifier, noTrailingNumber
	}

	value, err := strconv.Atoi(identifier[end:])
	if err != nil {
		return identifier, noTrailingNumber
	}

	return identifier[:end], value
}

func compareInts(left, right int) int {
	switch {
	case left < right:
		return -1
	case left > right:
		return 1
	default:
		return 0
	}
}
