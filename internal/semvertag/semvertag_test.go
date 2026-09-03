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

package semvertag_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/semvertag"
)

func TestParse(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		tag  string
		want semvertag.Version
	}{
		{
			"three components",
			"1.2.3",
			semvertag.Version{Major: 1, Minor: 2, Patch: 3, Components: 3},
		},
		{
			"v prefix is kept",
			"v1.2.3",
			semvertag.Version{Prefix: "v", Major: 1, Minor: 2, Patch: 3, Components: 3},
		},
		{
			"two components",
			"1.2",
			semvertag.Version{Major: 1, Minor: 2, Components: 2},
		},
		{
			"one component (floating major)",
			"3",
			semvertag.Version{Major: 3, Components: 1},
		},
		{
			"ubuntu-style two components",
			"22.04",
			semvertag.Version{Major: 22, Minor: 4, Components: 2},
		},
		{
			"flavor suffix",
			"1.2.3-alpine",
			semvertag.Version{
				Major: 1, Minor: 2, Patch: 3, Components: 3,
				Suffix: "alpine", Flavor: "alpine",
			},
		},
		{
			"flavor suffix with its own version",
			"1.2.3-alpine3.19",
			semvertag.Version{
				Major: 1, Minor: 2, Patch: 3, Components: 3,
				Suffix: "alpine3.19", Flavor: "alpine3.19",
			},
		},
		{
			"debian flavor",
			"1.2.3-bookworm",
			semvertag.Version{
				Major: 1, Minor: 2, Patch: 3, Components: 3,
				Suffix: "bookworm", Flavor: "bookworm",
			},
		},
		{
			"slim flavor",
			"1.2.3-slim",
			semvertag.Version{
				Major: 1, Minor: 2, Patch: 3, Components: 3,
				Suffix: "slim", Flavor: "slim",
			},
		},
		{
			"release candidate",
			"2.0.0-rc1",
			semvertag.Version{
				Major: 2, Components: 3,
				Suffix: "rc1", PrereleaseID: "rc1", Prerelease: true,
			},
		},
		{
			"dotted release candidate",
			"2.0.0-rc.1",
			semvertag.Version{
				Major: 2, Components: 3,
				Suffix: "rc.1", PrereleaseID: "rc.1", Prerelease: true,
			},
		},
		{
			"hyphenated release candidate number",
			"2.0.0-rc-1",
			semvertag.Version{
				Major: 2, Components: 3,
				Suffix: "rc-1", PrereleaseID: "rc-1", Prerelease: true,
			},
		},
		{
			"prerelease matching is case-insensitive",
			"2.0.0-RC1",
			semvertag.Version{
				Major: 2, Components: 3,
				Suffix: "RC1", PrereleaseID: "RC1", Prerelease: true,
			},
		},
		{
			"prerelease carrying a flavor",
			"3.13-rc-alpine",
			semvertag.Version{
				Major: 3, Minor: 13, Components: 2,
				Suffix: "rc-alpine", PrereleaseID: "rc", Flavor: "alpine", Prerelease: true,
			},
		},
		{
			"numbered prerelease carrying a flavor",
			"2.0.0-rc10-alpine",
			semvertag.Version{
				Major: 2, Components: 3,
				Suffix: "rc10-alpine", PrereleaseID: "rc10", Flavor: "alpine", Prerelease: true,
			},
		},
		{
			"a flavor that merely starts like a prerelease word",
			"12.3.1-devel-ubuntu22.04",
			semvertag.Version{
				Major: 12, Minor: 3, Patch: 1, Components: 3,
				Suffix: "devel-ubuntu22.04", Flavor: "devel-ubuntu22.04",
			},
		},
		{
			"alpha prerelease",
			"1.0.0-alpha.1",
			semvertag.Version{
				Major: 1, Components: 3,
				Suffix: "alpha.1", PrereleaseID: "alpha.1", Prerelease: true,
			},
		},
		{
			"beta prerelease",
			"1.0.0-beta",
			semvertag.Version{
				Major: 1, Components: 3,
				Suffix: "beta", PrereleaseID: "beta", Prerelease: true,
			},
		},
		{
			"nightly prerelease",
			"1.0.0-nightly",
			semvertag.Version{
				Major: 1, Components: 3,
				Suffix: "nightly", PrereleaseID: "nightly", Prerelease: true,
			},
		},
		{
			"preview is not truncated to pre",
			"1.0.0-preview2",
			semvertag.Version{
				Major: 1, Components: 3,
				Suffix: "preview2", PrereleaseID: "preview2", Prerelease: true,
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, ok := semvertag.Parse(tc.tag)
			require.True(t, ok, "expected %q to parse", tc.tag)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestParseSchemeNotUnderstood(t *testing.T) {
	t.Parallel()

	tags := []string{
		"latest",
		"stable",
		"edge",
		"main",
		"",
		"20240115",        // YYYYMMDD build date
		"2024.01.15",      // YYYY.MM.DD calendar version
		"1996.10.5",       // same shape, older year
		"10000.0.0",       // major beyond the version/date boundary
		"1.2.3.4",         // four components
		"1.2.3-",          // empty suffix
		"v",               // prefix without a number
		"release-1.2.3",   // leading text
		"sha256:deadbeef", // not a tag shape at all
		"nightly",         // word, not a version
		"1.2.3+build.5",   // build metadata is not a legal OCI tag
	}

	for _, tag := range tags {
		t.Run(tag, func(t *testing.T) {
			t.Parallel()

			_, ok := semvertag.Parse(tag)
			assert.False(t, ok, "expected %q not to parse as semver", tag)
		})
	}
}

func TestParseAcceptsMaxMajor(t *testing.T) {
	t.Parallel()

	// The boundary itself is a version; one past it is a date.
	got, ok := semvertag.Parse("9999.1.1")
	require.True(t, ok)
	assert.Equal(t, 9999, got.Major)
}

func TestCompare(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		left  string
		right string
		want  int
	}{
		{"single-digit rollover", "10", "9", 1},
		{"minor rollover", "1.10.0", "1.9.9", 1},
		{"patch rollover", "1.2.10", "1.2.9", 1},
		{"equal", "1.2.3", "1.2.3", 0},
		{"v prefix is not compared", "v1.2.3", "1.2.3", 0},
		{"flavor is not compared", "1.2.3-alpine", "1.2.3", 0},
		{"missing components are zero", "2", "2.0.0", 0},
		{"stable outranks its prerelease", "2.0.0", "2.0.0-rc1", 1},
		{"prerelease is older than stable", "2.0.0-rc1", "2.0.0", -1},
		{"prerelease of a higher tuple wins", "2.1.0-rc1", "2.0.0", 1},
		{"rc10 is newer than rc9", "2.0.0-rc10", "2.0.0-rc9", 1},
		{"dotted rc.10 is newer than rc.9", "2.0.0-rc.10", "2.0.0-rc.9", 1},
		{"rc11 is newer than rc10", "2.0.0-rc11", "2.0.0-rc10", 1},
		{"flavored rc10 is newer than flavored rc9", "2.0.0-rc10-alpine", "2.0.0-rc9-alpine", 1},
		{"a flavor is not a prerelease step", "12.3.1-devel-ubuntu22.04", "12.3.1", 0},
		{"rc1 is older than rc2", "2.0.0-rc1", "2.0.0-rc2", -1},
		{"unnumbered rc is oldest", "2.0.0-rc", "2.0.0-rc1", -1},
		{"alpha is older than beta", "1.0.0-alpha", "1.0.0-beta", -1},
		{"beta is older than rc", "1.0.0-beta", "1.0.0-rc", -1},
		{"numeric identifier ranks below alphanumeric", "1.0.0-rc.1", "1.0.0-rc.alpha", -1},
		{"more identifiers rank higher", "1.0.0-rc.1", "1.0.0-rc.1.1", -1},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			left, ok := semvertag.Parse(tc.left)
			require.True(t, ok)
			right, ok := semvertag.Parse(tc.right)
			require.True(t, ok)

			assert.Equal(t, tc.want, sign(semvertag.Compare(left, right)))
			assert.Equal(
				t,
				-tc.want,
				sign(semvertag.Compare(right, left)),
				"comparison must be symmetric",
			)
		})
	}
}

func TestCandidates(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		running string
		tags    []string
		want    []semvertag.Candidate
	}{
		{
			name:    "patch, minor and major from one list, newest first",
			running: "1.2.3",
			tags:    []string{"1.2.3", "1.2.4", "1.3.0", "2.0.0", "latest", "1.2.2"},
			want: []semvertag.Candidate{
				{Tag: "2.0.0", Kind: semvertag.KindMajor},
				{Tag: "1.3.0", Kind: semvertag.KindMinor},
				{Tag: "1.2.4", Kind: semvertag.KindPatch},
			},
		},
		{
			name:    "stable running ignores prereleases",
			running: "2.0.0",
			tags:    []string{"2.1.0-rc1", "2.1.0", "3.0.0-beta"},
			want: []semvertag.Candidate{
				{Tag: "2.1.0", Kind: semvertag.KindMinor},
			},
		},
		{
			name:    "one-component running tag yields only majors",
			running: "3",
			tags:    []string{"3", "4", "5", "3.1", "3.1.1"},
			want: []semvertag.Candidate{
				{Tag: "5", Kind: semvertag.KindMajor},
				{Tag: "4", Kind: semvertag.KindMajor},
			},
		},
		{
			name:    "two-component running tag yields only majors and minors",
			running: "3.1",
			tags:    []string{"3.2", "4.0", "3.1.1", "3.1"},
			want: []semvertag.Candidate{
				{Tag: "4.0", Kind: semvertag.KindMajor},
				{Tag: "3.2", Kind: semvertag.KindMinor},
			},
		},
		{
			name:    "flavors are separate series",
			running: "1.2.3-alpine",
			tags:    []string{"1.2.4-alpine", "1.2.4", "1.2.4-alpine3.19", "1.3.0-alpine"},
			want: []semvertag.Candidate{
				{Tag: "1.3.0-alpine", Kind: semvertag.KindMinor},
				{Tag: "1.2.4-alpine", Kind: semvertag.KindPatch},
			},
		},
		{
			name:    "alpine3.19 is its own series",
			running: "1.2.3-alpine3.19",
			tags:    []string{"1.2.4-alpine3.19", "1.2.4-alpine", "1.2.4"},
			want: []semvertag.Candidate{
				{Tag: "1.2.4-alpine3.19", Kind: semvertag.KindPatch},
			},
		},
		{
			name:    "v prefix is its own series",
			running: "v1.2.3",
			tags:    []string{"v1.2.4", "1.2.4", "v2.0.0"},
			want: []semvertag.Candidate{
				{Tag: "v2.0.0", Kind: semvertag.KindMajor},
				{Tag: "v1.2.4", Kind: semvertag.KindPatch},
			},
		},
		{
			name:    "prerelease running sees the next prerelease and the stable release",
			running: "2.0.0-rc1",
			tags:    []string{"2.0.0-rc1", "2.0.0-rc2", "2.0.0", "2.1.0-rc1", "1.9.9"},
			want: []semvertag.Candidate{
				{Tag: "2.1.0-rc1", Kind: semvertag.KindMinor},
				{Tag: "2.0.0", Kind: semvertag.KindPatch},
				{Tag: "2.0.0-rc2", Kind: semvertag.KindPatch},
			},
		},
		{
			name:    "rc2 sees only the stable release",
			running: "2.0.0-rc2",
			tags:    []string{"2.0.0-rc1", "2.0.0"},
			want: []semvertag.Candidate{
				{Tag: "2.0.0", Kind: semvertag.KindPatch},
			},
		},
		{
			name:    "a prerelease keeps its flavor",
			running: "3.13-rc-alpine",
			tags: []string{
				"3.13-rc-slim",
				"3.13-rc2-alpine",
				"3.13-alpine",
				"3.13",
				"3.13-rc-alpine",
			},
			want: []semvertag.Candidate{
				{Tag: "3.13-alpine", Kind: semvertag.KindPatch},
				{Tag: "3.13-rc2-alpine", Kind: semvertag.KindPatch},
			},
		},
		{
			name:    "flavored rc numbering is numeric, not lexical",
			running: "2.0.0-rc9-alpine",
			tags: []string{
				"2.0.0-rc10-alpine",
				"2.0.0-rc11-alpine",
				"2.0.0-rc8-alpine",
				"2.0.0-rc10",
			},
			want: []semvertag.Candidate{
				{Tag: "2.0.0-rc11-alpine", Kind: semvertag.KindPatch},
				{Tag: "2.0.0-rc10-alpine", Kind: semvertag.KindPatch},
			},
		},
		{
			name:    "rc numbering is numeric, not lexical",
			running: "2.0.0-rc9",
			tags:    []string{"2.0.0-rc10", "2.0.0-rc11", "2.0.0-rc8"},
			want: []semvertag.Candidate{
				{Tag: "2.0.0-rc11", Kind: semvertag.KindPatch},
				{Tag: "2.0.0-rc10", Kind: semvertag.KindPatch},
			},
		},
		{
			name:    "date tags and floating tags are ignored",
			running: "1.2.3",
			tags:    []string{"latest", "stable", "edge", "20240115", "2024.01.15", "1.2.4"},
			want: []semvertag.Candidate{
				{Tag: "1.2.4", Kind: semvertag.KindPatch},
			},
		},
		{
			name:    "nothing newer",
			running: "2.0.0",
			tags:    []string{"1.9.9", "2.0.0", "latest"},
			want:    []semvertag.Candidate{},
		},
		{
			name:    "running tag is not semver",
			running: "latest",
			tags:    []string{"1.2.3", "2.0.0"},
			want:    nil,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got := semvertag.Candidates(tc.running, tc.tags)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestCandidatesIsDeterministic(t *testing.T) {
	t.Parallel()

	tags := []string{"2.0.0", "1.3.0", "1.2.4", "1.2.5", "latest", "1.2.3"}

	first := semvertag.Candidates("1.2.3", tags)
	for range 5 {
		assert.Equal(t, first, semvertag.Candidates("1.2.3", tags))
	}
}

func TestLatest(t *testing.T) {
	t.Parallel()

	cands := semvertag.Candidates(
		"1.2.3",
		[]string{"1.2.4", "1.2.5", "1.3.0", "1.4.0", "2.0.0", "3.0.0"},
	)

	patch, ok := semvertag.Latest(cands, semvertag.KindPatch)
	require.True(t, ok)
	assert.Equal(t, "1.2.5", patch.Tag)

	minor, ok := semvertag.Latest(cands, semvertag.KindMinor)
	require.True(t, ok)
	assert.Equal(t, "1.4.0", minor.Tag)

	major, ok := semvertag.Latest(cands, semvertag.KindMajor)
	require.True(t, ok)
	assert.Equal(t, "3.0.0", major.Tag)
}

func TestLatestIgnoresSliceOrder(t *testing.T) {
	t.Parallel()

	// Deliberately unsorted: Latest must re-derive the ordering.
	cands := []semvertag.Candidate{
		{Tag: "1.2.4", Kind: semvertag.KindPatch},
		{Tag: "1.2.10", Kind: semvertag.KindPatch},
		{Tag: "1.2.9", Kind: semvertag.KindPatch},
	}

	got, ok := semvertag.Latest(cands, semvertag.KindPatch)
	require.True(t, ok)
	assert.Equal(t, "1.2.10", got.Tag)
}

func TestLatestMissingKind(t *testing.T) {
	t.Parallel()

	cands := semvertag.Candidates("1.2.3", []string{"1.2.4"})

	_, ok := semvertag.Latest(cands, semvertag.KindMajor)
	assert.False(t, ok)
}

func sign(value int) int {
	switch {
	case value < 0:
		return -1
	case value > 0:
		return 1
	default:
		return 0
	}
}
