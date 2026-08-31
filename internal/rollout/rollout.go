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

// Package rollout reads Docker's own Swarm rollout state off a service row.
//
// This is a different signal from image freshness, which internal/imagestate owns: a service can be
// mid-rollback while its image is perfectly current, and up to date while a rollout is still
// running. Conflating them reports one as the other.
//
// It is its own package because two API surfaces ask the same question — the services endpoint's
// forensics panel and the workloads projection's condition badges — and a second copy of the prefix
// test would be a second definition of "is this rolling back".
package rollout

import (
	"strings"

	"github.com/leinardi/runhold/internal/db"
)

// statePrefix marks the swarm.UpdateState values that describe a rollback rather than a forward
// update: Docker reports "rollback_started", "rollback_paused", "rollback_completed".
const statePrefix = "rollback_"

// Phase reports the rollback phase Docker last recorded for a service, and whether it is rolling
// back at all. The phase is the state with the prefix removed — "started", "paused", "completed".
func Phase(svc *db.Service) (phase string, rollingBack bool) {
	if !svc.UpdateState.Valid {
		return "", false
	}

	state := svc.UpdateState.String
	if !strings.HasPrefix(state, statePrefix) {
		return "", false
	}

	return strings.TrimPrefix(state, statePrefix), true
}

// IsActive reports whether a swarm.UpdateState value describes a rollback still in progress.
//
// "rollback_completed" is deliberately not one: a rollback that finished is history, and treating it
// as ongoing would keep a service that recovered hours ago in the operator's needs-attention list
// forever. The web UI draws the same line (isActiveRollback in web/src/lib/serviceStatus.ts).
func IsActive(state string) bool {
	return state == statePrefix+"started" || state == statePrefix+"paused"
}

// IsRollback reports whether Docker last recorded a rollback for this service.
func IsRollback(svc *db.Service) bool {
	_, rollingBack := Phase(svc)

	return rollingBack
}
