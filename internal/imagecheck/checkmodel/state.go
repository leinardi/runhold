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

// Package checkmodel is the image check's data model, for code that must agree with the check
// engine without depending on it: what a check target is, which reference a target resolves, and
// the update-state, decision, failure-class and release-status vocabulary results are stated in.
//
// It is a leaf so that deriving a workload's image state from cached rows (internal/imagestate)
// does not import the engine that produced them.
package checkmodel

// Update-state vocabulary — mirrors the UpdateBadge.vue state set in the frontend.
const (
	StateCurrent          = "current"
	StateUpdateAvailable  = "update-available"
	StatePinned           = "pinned"        // digest-only pin (repo/img@sha256:…) — force refresh not applicable
	StateSemverPinned     = "semver-pinned" // tag-addressable semver pin (img:1.2) — force refresh resolves the tag
	StateMonitor          = "monitor"
	StateAuthFailed       = "auth-failed"
	StateForbidden        = "forbidden"
	StateRegistryError    = "registry-error"
	StateManifestMismatch = "manifest-mismatch"
	// StateMajorAvailable means the running reference is current on its own tag and a newer major
	// release of the image exists. It is informational and nothing more: adopting a new major is
	// an IaC change, and Runhold never makes one. Minor and patch releases never change the update
	// state at all — they are reported beside it, in the release object.
	StateMajorAvailable = "major-available"
	// StateNoCredential means the registry rejected an anonymous request and no credential is
	// configured for that host — a configuration gap, distinct from StateAuthFailed (a matched
	// credential that the registry still rejected). See images.md §9.10.2.
	StateNoCredential = "no-credential" //nolint:gosec // state name, not a credential value
)

// ReasonUpdateDisabled is the reason string stored when update checks are
// disabled via the runhold.update=disabled label.
const ReasonUpdateDisabled = "update checks disabled by runhold.update=disabled label"

// DecisionClass classifies the policy decision for an image check per the §9.6 taxonomy.
type DecisionClass string

const (
	// DecisionApplied means a same-reference digest refresh was dispatched successfully.
	// Set at the action layer (refresh-digest endpoint), not by the check engine.
	DecisionApplied DecisionClass = "applied"
	// DecisionAllowed means auto-refresh is allowed; the update has not yet been executed.
	DecisionAllowed DecisionClass = "allowed"
	// DecisionBlocked means policy prevents the update (e.g. semver-pinned without override).
	DecisionBlocked DecisionClass = "blocked"
	// DecisionInformational means no update action is available (current or monitor-only).
	DecisionInformational DecisionClass = "informational"
	// DecisionUnknown means a registry error prevented a definitive decision.
	DecisionUnknown DecisionClass = "unknown"
	// DecisionSkipped means update checks are explicitly disabled.
	DecisionSkipped DecisionClass = "skipped"
	// DecisionUnsafe means the image is digest-only pinned; force refresh has no target.
	DecisionUnsafe DecisionClass = "unsafe"
)

// DecisionForState derives the DecisionClass from an update state and reason string.
// Callers outside this package (e.g., API handlers) use this to populate the decision
// field on list responses derived from cached check data.
// Note: DecisionApplied is never returned here — it is set by the action layer (refresh-digest)
// on history entries where the dispatch succeeded.
func DecisionForState(state, reason string) DecisionClass {
	switch state {
	case StateCurrent:
		return DecisionInformational
	case StateMajorAvailable:
		// Informational by construction: the workload is current on its own reference, and the
		// newer major is a different reference that only an IaC change can adopt.
		return DecisionInformational
	case StateUpdateAvailable:
		return DecisionAllowed
	case StatePinned:
		return DecisionUnsafe
	case StateSemverPinned:
		return DecisionBlocked
	case StateMonitor:
		if reason == ReasonUpdateDisabled {
			return DecisionSkipped
		}

		return DecisionInformational
	case StateAuthFailed,
		StateForbidden,
		StateRegistryError,
		StateManifestMismatch,
		StateNoCredential:
		return DecisionUnknown
	default:
		return DecisionUnknown
	}
}
