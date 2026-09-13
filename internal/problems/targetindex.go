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

package problems

import (
	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/imagecheck/checkmodel"
	"github.com/leinardi/runhold/internal/imagestate"
	"github.com/leinardi/runhold/internal/labels"
	"github.com/leinardi/runhold/internal/workloadid"
)

// targetIndex resolves a refresh run's target back to the object it names and to that object's
// current image state.
type targetIndex struct {
	services   map[string]*db.Service
	containers []db.Container
	checks     map[string][]db.ImageCheck
	defaults   labels.Defaults
}

func newTargetIndex(snap *Snapshot, defaults labels.Defaults) *targetIndex {
	index := &targetIndex{
		services:   make(map[string]*db.Service, len(snap.Services)),
		containers: snap.Containers,
		checks:     make(map[string][]db.ImageCheck),
		defaults:   defaults,
	}

	for idx := range snap.Services {
		index.services[snap.Services[idx].ServiceID] = &snap.Services[idx]
	}

	for idx := range snap.ImageChecks {
		ref := snap.ImageChecks[idx].ImageRef
		index.checks[ref] = append(index.checks[ref], snap.ImageChecks[idx])
	}

	return index
}

// resolution is everything the index could say about a refresh run's target.
type resolution struct {
	// ResolvedRef is the reference the engine would have persisted this target's check under —
	// the key image_checks rows are stored by. Empty when the target could not be resolved.
	ResolvedRef string
	// State is the target's current digest-side update state, empty when unknown.
	State string
	// Exists is false only when the target is positively gone; an unresolvable target type is
	// reported as existing, because silence about a target is not evidence its problem is over.
	Exists bool
}

// resolve reports the target's resolved reference, its current update state, and whether it still
// exists.
//
// A target type this package does not know how to resolve is reported as existing with no state and
// no reference: the conservative answer keeps the failure on the dashboard where a person can judge
// it.
func (idx *targetIndex) resolve(targetType, targetID string) resolution {
	switch targetType {
	case string(audit.TargetService):
		svc, ok := idx.services[targetID]
		if !ok {
			return resolution{}
		}

		target := checkmodel.TargetFromService(svc)

		return idx.derive(&target)
	case string(audit.TargetComposeService):
		return idx.composeResolution(targetID)
	default:
		return resolution{Exists: true}
	}
}

// composeResolution resolves a Compose workload id back to one of its running containers.
//
// Any one of them answers for the whole workload: the replicas of one Compose service are created
// from one service definition and therefore share a declared image reference, so they resolve to
// the same check row and the same state.
func (idx *targetIndex) composeResolution(targetID string) resolution {
	parsed, err := workloadid.Parse(targetID)
	if err != nil || parsed.Kind != workloadid.KindCompose {
		return resolution{Exists: true}
	}

	for cidx := range idx.containers {
		cont := &idx.containers[cidx]
		if cont.AgentID.String != parsed.AgentID ||
			cont.ComposeProject.String != parsed.Project ||
			cont.ComposeService.String != parsed.Service {
			continue
		}

		target := checkmodel.TargetFromContainer(cont)

		return idx.derive(&target)
	}

	return resolution{}
}

// derive answers with the digest-side state only: the release row is deliberately not consulted, so
// a target that is current on its own reference reads as current even when a newer major exists.
// A newer major is informational and cannot resolve — or sustain — a refresh failure.
func (idx *targetIndex) derive(target *checkmodel.CheckTarget) resolution {
	resolved := imagestate.ResolvedRefForTarget(target, idx.defaults)
	check := imagestate.WorstCheck(idx.checks[resolved])
	state, _, _ := imagestate.DeriveForTarget(target, check, nil, idx.defaults)

	return resolution{ResolvedRef: resolved, State: state, Exists: true}
}
