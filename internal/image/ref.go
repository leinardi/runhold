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

// Package image provides image-reference parsing and update-eligibility predicates.
package image

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/distribution/reference"
)

// semverTagRe matches tags that look like semantic versions.
// Covers major.minor and major.minor.patch forms, with optional prerelease
// identifiers (e.g. -rc-1, -alpha.1, -alpine3.19). Hyphens are allowed inside
// prerelease identifiers because many Docker image tags use them.
// Build metadata (+build.5) is not included: the OCI tag spec forbids '+', so
// such tags cannot appear as valid image references.
var semverTagRe = regexp.MustCompile(
	`^v?\d+(\.\d+){1,2}(-[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?$`,
)

// Ref is a parsed, normalised image reference.
type Ref struct {
	// Registry is the hostname (and optional port) of the registry.
	Registry string
	// Repository is the path component without the registry prefix (e.g. "library/nginx").
	Repository string
	// Tag is the mutable tag, if present (e.g. "latest", "3").
	Tag string
	// Digest is the content-addressable digest, if present (e.g. "sha256:abc…").
	Digest string
	// HasTag is true when a tag component was part of the original reference.
	HasTag bool
	// HasDigest is true when a digest component was part of the original reference.
	HasDigest bool
}

// Parse normalises and parses an image reference string.
// It handles all common forms:
//   - bare tag:          "nginx" → "docker.io/library/nginx:latest"
//   - tag only:          "nginx:1.27"
//   - digest only:       "nginx@sha256:abc…"
//   - tag+digest:        "nginx:1.27@sha256:abc…"
//   - private registry:  "registry.example.com:5000/ns/app:v1.0"
func Parse(imageStr string) (Ref, error) {
	named, err := reference.ParseNormalizedNamed(imageStr)
	if err != nil {
		return Ref{}, fmt.Errorf("parse image reference %q: %w", imageStr, err)
	}
	// Add default :latest tag for bare images (mirrors Docker client behavior).
	named = reference.TagNameOnly(named)

	ref := Ref{
		Registry:   reference.Domain(named),
		Repository: reference.Path(named),
	}

	if tagged, ok := named.(reference.Tagged); ok {
		ref.Tag = tagged.Tag()
		ref.HasTag = true
	}

	if digested, ok := named.(reference.Digested); ok {
		ref.Digest = digested.Digest().String()
		ref.HasDigest = true
	}

	return ref, nil
}

// IsSameReferenceUpgrade reports whether next is a valid same-reference digest
// upgrade of prev.  This is the core IaC-safety predicate: the registry, repository,
// and tag must be identical; only the digest component may differ.
//
// Returns false if prev or next lack a tag (bare digest-only refs cannot be
// same-reference upgraded because there is no mutable tag to re-resolve).
func IsSameReferenceUpgrade(prev, next Ref) bool {
	if !prev.HasTag || !next.HasTag {
		return false
	}

	if prev.Registry != next.Registry {
		return false
	}

	if prev.Repository != next.Repository {
		return false
	}

	if prev.Tag != next.Tag {
		return false
	}

	// Digests must differ; identical digests mean no upgrade is needed.
	return prev.Digest != next.Digest
}

// IsDigestPinned reports whether the reference contains an explicit digest.
// Digest-pinned images are treated as monitor-only by default because their
// declared intent is to run a specific immutable manifest.
//
// Note: Docker Swarm sometimes resolves floating tags to "tag@sha256:digest"
// internally — use the runhold.update label to override inferred policy when
// Swarm-resolved pinning is unintentional.
func IsDigestPinned(ref Ref) bool {
	return ref.HasDigest
}

// IsSemverPinned reports whether the tag looks like a semantic version pin
// (e.g. "v1.2.3", "1.2.3", "1.2.3-alpine").  Such images are candidates for
// release-detection (v0.7) but are not eligible for automatic same-reference
// digest refresh.
//
// This is a heuristic based on tag shape, not registry catalog look-up.
func IsSemverPinned(ref Ref) bool {
	if !ref.HasTag {
		return false
	}

	return semverTagRe.MatchString(ref.Tag)
}

// BaseRef returns a string representing the registry+repository+tag portion of
// ref, without any digest.  Useful for grouping services that run the same image
// reference regardless of which digest they are currently on.
func BaseRef(ref Ref) string {
	builder := strings.Builder{}
	builder.WriteString(ref.Registry)
	builder.WriteByte('/')
	builder.WriteString(ref.Repository)

	if ref.HasTag {
		builder.WriteByte(':')
		builder.WriteString(ref.Tag)
	}

	return builder.String()
}

// BaseRefOf is BaseRef for a reference that has not been parsed: its normalized registry,
// repository and tag, or the reference itself when it does not parse. It is the identity of one
// image as the Images tab and its per-image actions name it, so `repo:tag` and
// `repo:tag@sha256:…` — the form `docker stack deploy` writes into a spec — are one image, and so
// are `nginx:1` and `docker.io/library/nginx:1`.
func BaseRefOf(imageRef string) string {
	parsed, err := Parse(imageRef)
	if err != nil {
		return imageRef
	}

	return BaseRef(parsed)
}

// DigestOf returns the bare digest (algorithm:hex) a value names, whether the value is already bare
// or is a repo digest of the form repo@algorithm:hex. Empty in, empty out.
//
// Digests reach the controller in both forms: a container's comes from its image's RepoDigests and
// names the repository, while a Swarm task's, a service's and a registry's are bare. Equal digests
// in different forms are still the same image, so every comparison goes through this one spelling.
func DigestOf(value string) string {
	at := strings.LastIndexByte(value, '@')
	if at < 0 {
		return value
	}

	return value[at+1:]
}

// bareImageID matches an image ID rather than a name, with or without its algorithm prefix and at
// either the short or the full length Docker prints.
var bareImageID = regexp.MustCompile(`^(sha256:)?[0-9a-f]{12,64}$`)

// IsImageID reports whether value is an image ID rather than a reference anyone could pull. Docker
// puts the ID where a container's reference belongs once the tag it was created from moved on, and
// a container run from an ID has nothing else; the ID parses as a reference, badly, naming the
// repository docker.io/library/sha256.
func IsImageID(value string) bool {
	return bareImageID.MatchString(value)
}
