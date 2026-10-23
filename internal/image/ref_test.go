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

package image_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/image"
)

func TestParse(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		input      string
		wantReg    string
		wantRepo   string
		wantTag    string
		wantDigest string
		wantHasTag bool
		wantHasDig bool
		wantErr    bool
	}{
		{
			name:       "bare image normalises to latest",
			input:      "nginx",
			wantReg:    "docker.io",
			wantRepo:   "library/nginx",
			wantTag:    "latest",
			wantHasTag: true,
		},
		{
			name:       "image with tag",
			input:      "nginx:1.27",
			wantReg:    "docker.io",
			wantRepo:   "library/nginx",
			wantTag:    "1.27",
			wantHasTag: true,
		},
		{
			// Digest-only refs do NOT get :latest added — the digest already identifies
			// the image unambiguously.  TagNameOnly only adds :latest to refs with
			// neither a tag nor a digest.
			name:       "image with digest only — no implicit tag",
			input:      "nginx@sha256:abcdef1234567890abcdef1234567890abcdef1234567890abcdef1234567890",
			wantReg:    "docker.io",
			wantRepo:   "library/nginx",
			wantDigest: "sha256:abcdef1234567890abcdef1234567890abcdef1234567890abcdef1234567890",
			wantHasTag: false,
			wantHasDig: true,
		},
		{
			name:       "image with tag and digest (Swarm-resolved form)",
			input:      "traefik:3@sha256:abcdef1234567890abcdef1234567890abcdef1234567890abcdef1234567890",
			wantReg:    "docker.io",
			wantRepo:   "library/traefik",
			wantTag:    "3",
			wantDigest: "sha256:abcdef1234567890abcdef1234567890abcdef1234567890abcdef1234567890",
			wantHasTag: true,
			wantHasDig: true,
		},
		{
			name:       "private registry with port and namespace",
			input:      "registry.example.com:5000/myorg/myapp:v2.1.0",
			wantReg:    "registry.example.com:5000",
			wantRepo:   "myorg/myapp",
			wantTag:    "v2.1.0",
			wantHasTag: true,
		},
		{
			name:       "GHCR image",
			input:      "ghcr.io/owner/repo:latest",
			wantReg:    "ghcr.io",
			wantRepo:   "owner/repo",
			wantTag:    "latest",
			wantHasTag: true,
		},
		{
			name:    "invalid reference",
			input:   "INVALID:tag!@#$",
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			ref, err := image.Parse(tc.input)

			if tc.wantErr {
				require.Error(t, err)

				return
			}

			require.NoError(t, err)
			assert.Equal(t, tc.wantReg, ref.Registry)
			assert.Equal(t, tc.wantRepo, ref.Repository)
			assert.Equal(t, tc.wantTag, ref.Tag)
			assert.Equal(t, tc.wantDigest, ref.Digest)
			assert.Equal(t, tc.wantHasTag, ref.HasTag)
			assert.Equal(t, tc.wantHasDig, ref.HasDigest)
		})
	}
}

func TestIsSameReferenceUpgrade(t *testing.T) {
	t.Parallel()

	const (
		digestA = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		digestB = "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	)

	tests := []struct {
		name string
		prev string
		next string
		want bool
	}{
		{
			name: "same tag different digest is eligible",
			prev: "traefik:3@" + digestA,
			next: "traefik:3@" + digestB,
			want: true,
		},
		{
			name: "same tag same digest is not an upgrade",
			prev: "traefik:3@" + digestA,
			next: "traefik:3@" + digestA,
			want: false,
		},
		{
			name: "different tags are not same-reference",
			prev: "nginx:1.26",
			next: "nginx:1.27",
			want: false,
		},
		{
			name: "different repositories",
			prev: "nginx:latest",
			next: "traefik:latest",
			want: false,
		},
		{
			name: "different registries",
			prev: "docker.io/library/nginx:latest",
			next: "ghcr.io/nginxinc/nginx:latest",
			want: false,
		},
		{
			// Digest-only refs cannot be same-reference upgraded (no mutable tag).
			name: "digest only prev — not eligible",
			prev: "nginx@" + digestA,
			next: "nginx@" + digestB,
			want: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			prev, err := image.Parse(tc.prev)
			require.NoError(t, err)
			next, err := image.Parse(tc.next)
			require.NoError(t, err)

			got := image.IsSameReferenceUpgrade(prev, next)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestIsImageID(t *testing.T) {
	t.Parallel()

	cases := map[string]bool{
		"sha256:" + strings.Repeat("a", 64): true,
		strings.Repeat("a", 64):             true,
		"0123456789ab":                      true,
		"0123456789a":                       false,
		"sha256:XYZ":                        false,
		"nginx":                             false,
		"nginx:1.27":                        false,
		"nginx@sha256:" + strings.Repeat("a", 64): false,
		"": false,
	}

	for value, want := range cases {
		if got := image.IsImageID(value); got != want {
			t.Errorf("IsImageID(%q) = %v, want %v", value, got, want)
		}
	}
}

func TestIsDigestPinned(t *testing.T) {
	t.Parallel()

	const digest = "sha256:abcdef1234567890abcdef1234567890abcdef1234567890abcdef1234567890"

	tests := []struct {
		name  string
		input string
		want  bool
	}{
		{"floating tag is not pinned", "traefik:3", false},
		{"tag+digest is pinned (Swarm-resolved)", "traefik:3@" + digest, true},
		{"digest only is pinned", "nginx@" + digest, true},
		{"bare image is not pinned", "nginx", false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			ref, err := image.Parse(tc.input)
			require.NoError(t, err)
			assert.Equal(t, tc.want, image.IsDigestPinned(ref))
		})
	}
}

func TestIsSemverPinned(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		input string
		want  bool
	}{
		{"v-prefixed major.minor.patch", "nginx:v1.27.0", true},
		{"major.minor.patch without v", "nginx:1.27.0", true},
		{"major.minor only", "nginx:1.27", true},
		{"major only is not semver", "nginx:1", false},
		{"floating tag latest", "nginx:latest", false},
		{"floating tag edge", "nginx:edge", false},
		{"date-based tag", "nginx:20240115", false},
		{"suffix variant", "nginx:v1.27.0-alpine", true},
		// Prerelease identifiers with hyphens (was false-negative before fix).
		// Note: Docker/OCI tag spec forbids '+', so SemVer build-metadata form
		// (1.2.3+build.5) is not a valid image tag and cannot appear here.
		{"prerelease with internal hyphen", "nginx:1.2.3-rc-1", true},
		{"prerelease with dot separator", "nginx:1.2.3-alpha.1", true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			ref, err := image.Parse(tc.input)
			require.NoError(t, err)
			assert.Equal(t, tc.want, image.IsSemverPinned(ref))
		})
	}
}

func TestBaseRef(t *testing.T) {
	t.Parallel()

	const digest = "sha256:abcdef1234567890abcdef1234567890abcdef1234567890abcdef1234567890"

	ref1, err := image.Parse("traefik:3@" + digest)
	require.NoError(t, err)
	ref2, err := image.Parse(
		"traefik:3@" + "sha256:cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc",
	)
	require.NoError(t, err)

	// Both have the same base ref regardless of digest.
	assert.Equal(t, image.BaseRef(ref1), image.BaseRef(ref2))
}

// TestBaseRefOf: every spelling of one image names one row, and a string that is no reference
// keeps its own.
func TestBaseRefOf(t *testing.T) {
	t.Parallel()

	const digest = "sha256:abcdef1234567890abcdef1234567890abcdef1234567890abcdef1234567890"

	for _, spelling := range []string{
		"nginx:1.27",
		"nginx:1.27@" + digest,
		"docker.io/library/nginx:1.27",
	} {
		assert.Equal(t, "docker.io/library/nginx:1.27", image.BaseRefOf(spelling), spelling)
	}

	assert.Equal(t, "::not a ref::", image.BaseRefOf("::not a ref::"))
}

func TestDigestOf(t *testing.T) {
	t.Parallel()

	const digest = "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "bare digest", input: digest, want: digest},
		{name: "repo digest", input: "nginx@" + digest, want: digest},
		{name: "registry with a port", input: "localhost:5000/team/app@" + digest, want: digest},
		{name: "empty", input: "", want: ""},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tc.want, image.DigestOf(tc.input))
		})
	}
}
