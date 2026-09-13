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

package releaseview

import (
	"time"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/maintenance"
)

// RefreshRunJSON is the JSON shape for a single digest-refresh history entry.
type RefreshRunJSON struct {
	ID string `json:"id"`
	// TargetType, TargetID and TargetName are the run's target identity, the same triple the audit
	// log uses. ServiceID is kept beside them for the targets that have one -- every existing
	// client reads it -- and is absent for a Compose workload, which has no service ID rather than
	// one worth guessing at.
	TargetType string  `json:"targetType"`
	TargetID   string  `json:"targetId"`
	TargetName *string `json:"targetName,omitempty"`
	ServiceID  *string `json:"serviceId,omitempty"`
	ImageRef   string  `json:"imageRef"`
	OldDigest  *string `json:"oldDigest,omitempty"`
	NewDigest  *string `json:"newDigest,omitempty"`
	Outcome    string  `json:"outcome"`
	// Decision is the policy-decision class the outcome maps to. Required by the contract, and
	// derived through the one mapping both history endpoints share rather than restated here.
	Decision      string  `json:"decision"`
	FailureClass  *string `json:"failureClass,omitempty"`
	FailureDetail *string `json:"failureDetail,omitempty"`
	Actor         string  `json:"actor"`
	StartedAt     string  `json:"startedAt"`
	FinishedAt    *string `json:"finishedAt,omitempty"`
}

// RefreshRuns maps digest-refresh history rows to their JSON shape, in order. The images and
// services history endpoints both answer with it.
func RefreshRuns(runs []db.ImageUpdateHistory) []RefreshRunJSON {
	items := make([]RefreshRunJSON, 0, len(runs))
	for idx := range runs {
		items = append(items, refreshRunToJSON(&runs[idx]))
	}

	return items
}

func refreshRunToJSON(run *db.ImageUpdateHistory) RefreshRunJSON {
	rec := RefreshRunJSON{
		ID:         run.ID,
		TargetType: run.TargetType,
		TargetID:   run.TargetID,
		ImageRef:   run.ImageRef,
		Outcome:    run.Outcome,
		Decision:   maintenance.DecisionOfOutcome(run.Outcome),
		Actor:      run.Actor,
		StartedAt:  time.Unix(run.StartedAt, 0).UTC().Format(time.RFC3339),
	}

	if run.TargetName.Valid {
		rec.TargetName = &run.TargetName.String
	}

	// Only for a target that actually has a service ID: answering with a Compose workload's ID
	// here would hand a client something it would then look up as a Swarm service.
	if run.TargetType == string(audit.TargetService) {
		rec.ServiceID = &run.TargetID
	}

	if run.OldDigest.Valid {
		rec.OldDigest = &run.OldDigest.String
	}

	if run.NewDigest.Valid {
		rec.NewDigest = &run.NewDigest.String
	}

	if run.FailureClass.Valid {
		rec.FailureClass = &run.FailureClass.String
	}

	if run.FailureDetail.Valid {
		rec.FailureDetail = &run.FailureDetail.String
	}

	if run.FinishedAt.Valid {
		ts := time.Unix(run.FinishedAt.Int64, 0).UTC().Format(time.RFC3339)
		rec.FinishedAt = &ts
	}

	return rec
}
