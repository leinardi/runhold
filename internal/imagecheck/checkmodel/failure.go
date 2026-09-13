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

package checkmodel

import "fmt"

// FailureClassDigestOnlyPinned is set by CheckForce when the image ref is a
// digest-only pin (repo/img@sha256:…) with no mutable tag to resolve.
// The caller uses this to return a clean "digest_only_pinned" 409 rather than
// the generic no_remote_digest path.
const FailureClassDigestOnlyPinned = "digest_only_pinned"

// Failure class strings returned by imagecheck's classifyFailure and stored in image_update_history.
const (
	FailureClassAuth             = "auth"
	FailureClassForbidden        = "forbidden"
	FailureClassManifestMismatch = "manifest_mismatch"
	FailureClassNotFound         = "not_found"
	FailureClassRateLimited      = "rate_limited"
	FailureClassTLS              = "tls"
	FailureClassTransport        = "transport"
	FailureClassNoCredential     = "no_credential" //nolint:gosec // failure-class name, not a credential value
)

// FailureState maps a classified failure class to an update-state constant. Anything it does not
// recognize reads as a registry error, which is a serviceable state to display and not a claim that
// a registry failed — a caller acting on that distinction wants FailureStateOK.
func FailureState(failureClass string) string {
	state, _ := FailureStateOK(failureClass)

	return state
}

// FailureStateOK is FailureState plus whether the class is one imagecheck's classifyFailure assigns —
// that is, whether it describes a failed registry round trip at all.
//
// The two exist separately because neither column that stores a failure class holds only those.
// image_checks.failure_class also carries FailureClassDigestOnlyPinned, which describes the
// reference rather than any failure to reach the registry; image_update_history.failure_class also
// carries the refresh layer's own outcomes (`refresh_error`, `no_remote_digest`, a Compose failure
// string). FailureState maps both kinds to StateRegistryError, which is right for a caller that
// only needs a state to display and wrong for one deciding whether a registry is failing. The
// second kind of caller uses FailureStateOK and skips what it cannot map.
func FailureStateOK(failureClass string) (state string, ok bool) {
	switch failureClass {
	case FailureClassNoCredential:
		return StateNoCredential, true
	case FailureClassAuth:
		return StateAuthFailed, true
	case FailureClassForbidden:
		return StateForbidden, true
	case FailureClassManifestMismatch:
		return StateManifestMismatch, true
	case FailureClassNotFound, FailureClassRateLimited, FailureClassTLS, FailureClassTransport:
		return StateRegistryError, true
	default:
		return StateRegistryError, false
	}
}

// FailureReason returns an operator-facing explanation for a classified failure. host names the
// registry the check was resolved against; it is only used by the no_credential class, whose
// message must name the host so the fix is obvious without cross-referencing anything else
// (images.md §9.10.2).
func FailureReason(failureClass, host string) string {
	switch failureClass {
	case FailureClassNoCredential:
		return fmt.Sprintf("no credential configured for %q", host)
	case FailureClassAuth:
		return "registry auth failed (401)"
	case FailureClassForbidden:
		return "registry token lacks pull permission (403)"
	case FailureClassNotFound:
		return "repository or tag not found in registry (404)"
	case FailureClassRateLimited:
		return "registry rate limit reached (429)"
	case FailureClassTLS:
		return "registry certificate not trusted (TLS error)"
	case FailureClassManifestMismatch:
		return "no image found for this node's platform"
	default:
		return "registry connection failed"
	}
}
