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

// Package serviceview holds the Swarm service projection both the services and the workloads
// endpoints report, so the two surfaces cannot disagree about what badges a service carries.
package serviceview

import (
	"database/sql"
	"slices"

	"github.com/leinardi/runhold/internal/imagecheck/checkmodel"
	"github.com/leinardi/runhold/internal/labels"
)

// Conditions are the per-service facts the condition badges are derived from. Each surface gathers
// them from its own lookups; what they mean as badges is decided once, in Flags.
type Conditions struct {
	// UpdateState is the image-policy update state; update-available is image-digest drift.
	UpdateState string
	// Rollback reports Docker's own rollout state rolling an update back.
	Rollback bool
	// Labels is the service's stored label blob; a service not opted in is an unmanaged resource.
	Labels sql.NullString
	// AgentOffline reports that an agent running one of the service's tasks is offline.
	AgentOffline bool
}

// Flags computes a Swarm service's runtime condition badges (see
// docs/design_system/components/badges.md, the fixed five-key vocabulary) and appends them to base,
// skipping any badge base already carries. orphaned-compose-container never applies: a Swarm service
// never carries Compose project labels.
func Flags(base []string, cond *Conditions) []string {
	flags := base

	add := func(flag string) {
		if !slices.Contains(flags, flag) {
			flags = append(flags, flag)
		}
	}

	if cond.UpdateState == checkmodel.StateUpdateAvailable {
		add("image-digest-drift")
	}

	if cond.Rollback {
		add("rollback-detected")
	}

	if !labels.Read(labels.DecodeNullJSON(cond.Labels), labels.Defaults{}).Managed {
		add("unmanaged-resource")
	}

	if cond.AgentOffline {
		add("agent-offline")
	}

	return flags
}
