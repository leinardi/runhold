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

const (
	// KeyManaged is the label that opts a resource into Runhold tracking.
	KeyManaged = "runhold.managed"
	// KeyUpdate controls the update policy for a resource.
	KeyUpdate = "runhold.update"
	// KeyScope assigns a resource to a named maintenance scope.
	KeyScope = "runhold.scope"
	// KeyDeclaredImage overrides the image reference used for digest comparison.
	KeyDeclaredImage = "runhold.declared-image"
	// KeyReleaseCheck sets the release-detection strategy (v0.7 stub).
	KeyReleaseCheck = "runhold.release-check"
	// KeyGroup is a logical grouping label for UI display.
	KeyGroup = "runhold.group"
	// KeyPruneProtect blocks prune and remove actions on the resource.
	KeyPruneProtect = "runhold.prune.protect"
	// KeyNotifications enables per-resource notification opt-in.
	KeyNotifications = "runhold.notifications"
	// KeyDescription is a human-readable description label.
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
}

// Policy is the resolved label policy for a single resource.
type Policy struct {
	// Managed is true when runhold.managed="true" was set explicitly.
	Managed bool
	// Update is the resolved update policy value.
	Update UpdatePolicy
	// UpdateSource indicates how Update was determined.
	UpdateSource PolicySource
	// Scope is the value of runhold.scope, or empty if not set.
	Scope string
	// DeclaredImage overrides the reference used for digest comparison, or empty.
	DeclaredImage string
	// PruneProtected is true when runhold.prune.protect="true".
	PruneProtected bool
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

	return pol
}

// IsProtected reports whether the label set marks the resource as prune-protected.
// This is the canonical check replacing the duplicated ad-hoc reads previously
// in internal/api/services/actions.go and internal/api/containers/actions.go.
func IsProtected(lbls map[string]string) bool {
	return lbls[KeyPruneProtect] == labelTrue
}
