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

// Package hostnorm canonicalizes registry hostnames so that registries[].host
// config entries, resolved image references, and CredentialStore lookups all
// agree on one spelling per registry. It has no dependency on internal/config,
// so both internal/config (host syntax validation at load) and
// internal/registry (credential-store keys) can import it without forming an
// import cycle.
package hostnorm

import (
	"fmt"
	"strings"

	"github.com/google/go-containerregistry/pkg/name"
)

// dockerHubAliases are the historical spellings that all identify Docker
// Hub's registry endpoint. Config authors and image references use these
// interchangeably (distribution/reference normalizes a bare image to
// "docker.io", not name.DefaultRegistry) — without folding every spelling
// onto one canonical host, a config entry and a resolved image reference for
// the same registry would never collide as map key and lookup argument.
// A genuinely blank host is handled separately in Normalize, not here — it
// must not be confused with a malformed input that merely reduces to empty.
var dockerHubAliases = map[string]struct{}{
	"docker.io":            {},
	"index.docker.io":      {},
	"registry-1.docker.io": {},
	"index.docker.io/v1":   {}, // "https://index.docker.io/v1/" after scheme + trailing-slash stripping
}

// Normalize canonicalizes a registry host: an optional scheme and trailing
// slashes are stripped, the result is lowercased, and every known Docker Hub
// alias is folded onto name.DefaultRegistry. A genuinely blank host also
// canonicalizes to name.DefaultRegistry (mirroring an image reference with no
// explicit registry). Any other input that strips down to an empty authority
// — "https://", "http:///", "/" — is rejected rather than silently treated as
// the blank-host alias, since a config typo like that must not silently bind
// credentials to Docker Hub.
func Normalize(host string) (string, error) {
	original := strings.TrimSpace(host)

	trimmed := strings.ToLower(original)
	trimmed = strings.TrimPrefix(trimmed, "https://")
	trimmed = strings.TrimPrefix(trimmed, "http://")
	trimmed = strings.TrimRight(trimmed, "/")

	if trimmed == "" {
		if original == "" {
			return name.DefaultRegistry, nil
		}

		return "", fmt.Errorf( //nolint:err113 // dynamic value from caller input
			"registry host %q: strips down to an empty authority",
			host,
		)
	}

	if _, ok := dockerHubAliases[trimmed]; ok {
		return name.DefaultRegistry, nil
	}

	reg, err := name.NewRegistry(trimmed)
	if err != nil {
		return "", fmt.Errorf("registry host %q: %w", host, err)
	}

	return reg.RegistryStr(), nil
}
