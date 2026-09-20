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

// Package labels provides a central reader for runhold.* container/service labels.
// See docs/features/labels.md for the canonical label catalog.
package labels

import (
	"log/slog"
	"sync"

	"github.com/leinardi/runhold/internal/logger"
)

const (
	// KeyManaged is the label that opts a resource into Runhold tracking.
	KeyManaged = "runhold.managed"
	// KeyUpdate controls the update policy for a resource.
	KeyUpdate = "runhold.update"
	// KeyScope assigns a resource to a named maintenance scope.
	KeyScope = "runhold.scope"
	// KeyDeclaredImage overrides the image reference used for digest comparison.
	KeyDeclaredImage = "runhold.declared-image"
	// KeyReleaseCheck sets the release-detection strategy for the resource.
	KeyReleaseCheck = "runhold.release-check"
	// KeyGroup is a logical grouping label for UI display. Read-only: Runhold shows and filters
	// by it and never assigns it, because the grouping is part of the declaration.
	KeyGroup = "runhold.group"
	// KeyPruneProtect blocks prune and remove actions on the resource.
	KeyPruneProtect = "runhold.prune.protect"
	// KeyDescription is a human-readable description label, shown verbatim.
	KeyDescription = "runhold.description"
)

// labelTrue is the canonical "true" string used for boolean-valued labels.
const labelTrue = "true"

// UpdatePolicy enumerates the values for the runhold.update label.
type UpdatePolicy string

const (
	// UpdateDigestRefresh allows same-reference image digest refresh.
	UpdateDigestRefresh UpdatePolicy = "digest-refresh"
	// UpdateMonitorOnly shows status but never triggers updates.
	UpdateMonitorOnly UpdatePolicy = "monitor-only"
	// UpdateDisabled excludes the resource from update and image checks.
	UpdateDisabled UpdatePolicy = "disabled"
	// UpdateUnspecified means no update label was present; policy is inferred.
	UpdateUnspecified UpdatePolicy = ""
)

// ReleaseCheckPolicy enumerates the values for the runhold.release-check label.
//
// Release detection is informational whatever this says: it reports that a newer version exists
// and never changes a tag. The policy decides whether Runhold looks at all.
type ReleaseCheckPolicy string

const (
	// ReleaseCheckSemver discovers newer releases by reading the repository's tags and
	// comparing them as semantic versions.
	ReleaseCheckSemver ReleaseCheckPolicy = "semver"
	// ReleaseCheckOff skips release detection for the resource. Its digest checks are
	// unaffected: knowing whether the running tag moved is a separate question.
	ReleaseCheckOff ReleaseCheckPolicy = "off"
)

// PolicySource indicates how an update policy was determined.
type PolicySource string

const (
	// SourceLabel means the policy was set via a runhold.* label.
	SourceLabel PolicySource = "label"
	// SourceInferred means the policy was inferred from the image reference shape
	// (e.g., a semver tag was detected).  Confidence is lower than an explicit label.
	SourceInferred PolicySource = "inferred"
	// SourceConfig means the policy was set by a controller-wide config default.
	SourceConfig PolicySource = "config"
	// SourceDefault means the built-in default was used.
	SourceDefault PolicySource = "default"
)

// Defaults holds fallback values used when no label is present.  The zero value
// (empty strings / false) represents "no overrides — use built-in defaults".
type Defaults struct {
	// Update is the controller-wide default update policy (e.g. from config).
	Update UpdatePolicy
	// ReleaseCheck is the controller-wide default release-detection policy (e.g. from
	// config). Empty means the built-in default, which is ReleaseCheckSemver.
	ReleaseCheck ReleaseCheckPolicy
}

// DefaultsSource supplies the controller-wide label-policy defaults.
//
// One interface rather than one per consumer. Five packages needed the same single method, and
// four of them had written it out: the type is not the interesting part, but the fact that every
// reader resolves a target's policy against the *same* defaults is -- a check row written under
// one set of defaults and read back under another describes a decision nobody made. Declaring it
// beside the Defaults it returns is what makes that one fact rather than four agreeing copies.
//
// Satisfied by *imagecheck.Engine, which is the only production implementation. Nil is valid
// wherever a consumer documents it as such, and yields the zero defaults.
type DefaultsSource interface {
	Defaults() Defaults
}

// Policy is the resolved label policy for a single resource.
type Policy struct {
	// Managed is true when runhold.managed="true" was set explicitly.
	Managed bool
	// Update is the resolved update policy value.
	Update UpdatePolicy
	// UpdateSource indicates how Update was determined.
	UpdateSource PolicySource
	// ReleaseCheck is the resolved release-detection policy.
	ReleaseCheck ReleaseCheckPolicy
	// ReleaseCheckSource indicates how ReleaseCheck was determined. It is what a projection
	// reports as the release policy source, so it must describe this target and no other.
	ReleaseCheckSource PolicySource
	// Scope is the value of runhold.scope, or empty if not set.
	Scope string
	// DeclaredImage overrides the reference used for digest comparison, or empty.
	DeclaredImage string
	// PruneProtected is true when runhold.prune.protect="true".
	PruneProtected bool
	// Group is the value of runhold.group, or empty if not set. It is a label an operator wrote
	// into the declaration to say which set this belongs to; Runhold displays and filters by it
	// and attaches no behavior of its own, so any value is as valid as any other.
	Group string
	// Description is the value of runhold.description, or empty if not set. Free prose from the
	// declaration, shown verbatim — it is not parsed, matched, or acted on.
	Description string
}

// Read derives a Policy from raw label key/value pairs.
// The caller is responsible for converting the resource's label blob (typically
// stored as a JSON map in the database) into a map[string]string before calling
// this function.
//
// Precedence: explicit label > config default > built-in default.
func Read(lbls map[string]string, defaults Defaults) Policy {
	pol := Policy{
		Managed:        lbls[KeyManaged] == labelTrue,
		Scope:          lbls[KeyScope],
		DeclaredImage:  lbls[KeyDeclaredImage],
		PruneProtected: lbls[KeyPruneProtect] == labelTrue,
		Group:          lbls[KeyGroup],
		Description:    lbls[KeyDescription],
	}

	if raw, ok := lbls[KeyUpdate]; ok {
		pol.Update = UpdatePolicy(raw)
		pol.UpdateSource = SourceLabel
	} else if defaults.Update != "" {
		pol.Update = defaults.Update
		pol.UpdateSource = SourceConfig
	} else {
		pol.Update = UpdateUnspecified
		pol.UpdateSource = SourceDefault
	}

	pol.ReleaseCheck, pol.ReleaseCheckSource = readReleaseCheck(lbls, defaults)

	return pol
}

// readReleaseCheck resolves the release-detection policy and records where it came from.
//
// An unrecognized label value falls back to semver rather than to off: the label says the operator
// wants release detection configured, and answering a typo by silently reporting nothing would
// hide releases while looking like a repository that has none. It is still a misconfiguration, so
// it is logged — once per distinct value, since Read runs per target on every projection.
func readReleaseCheck(
	lbls map[string]string,
	defaults Defaults,
) (ReleaseCheckPolicy, PolicySource) {
	raw, ok := lbls[KeyReleaseCheck]
	if ok {
		switch ReleaseCheckPolicy(raw) {
		case ReleaseCheckSemver, ReleaseCheckOff:
			return ReleaseCheckPolicy(raw), SourceLabel
		default:
			warnUnknownReleaseCheck(raw)

			return ReleaseCheckSemver, SourceLabel
		}
	}

	if defaults.ReleaseCheck != "" {
		return defaults.ReleaseCheck, SourceConfig
	}

	return ReleaseCheckSemver, SourceDefault
}

// maxWarnedReleaseValues bounds what the warn-once set remembers. Label values come from the
// cluster, so an unbounded set of distinct typos would be an unbounded map; past the bound Runhold
// stops warning rather than stops working.
const maxWarnedReleaseValues = 64

var warnedReleaseValues = struct {
	mu     sync.Mutex
	values map[string]struct{}
}{values: make(map[string]struct{})}

func warnUnknownReleaseCheck(raw string) {
	warnedReleaseValues.mu.Lock()

	_, seen := warnedReleaseValues.values[raw]
	full := len(warnedReleaseValues.values) >= maxWarnedReleaseValues

	if !seen && !full {
		warnedReleaseValues.values[raw] = struct{}{}
	}

	warnedReleaseValues.mu.Unlock()

	// Already warned, or past the bound: either way, saying it again buys nothing.
	if seen || full {
		return
	}

	logger.L().Warn(
		"unknown runhold.release-check value; treating it as semver",
		slog.String("value", raw),
	)
}

// IsProtected reports whether the label set marks the resource as prune-protected.
// This is the canonical check for callers that already hold a decoded label set; callers holding
// a stored blob ask IsProtectedJSON or IsProtectedNullJSON instead of decoding it themselves.
func IsProtected(lbls map[string]string) bool {
	return lbls[KeyPruneProtect] == labelTrue
}
