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

package db

import (
	"context"
	"fmt"
	"time"

	"github.com/leinardi/runhold/internal/db/sqlcgen"
)

// InsertServiceUpdateTransitionParams holds the parameters for InsertServiceUpdateTransition.
type InsertServiceUpdateTransitionParams struct {
	ServiceID     string
	State         string
	PreviousState string
	Message       string
	OccurredAt    time.Time
}

// InsertServiceUpdateTransition appends one swarm.UpdateStatus.State transition to the service's
// rollout history. occurred_at is stored in the same fixed-width RFC3339 format as
// docker_events.occurred_at (see dockerEventTimeFormat) so byte-wise TEXT ordering and the
// retention cutoff stay correct.
func (qrs *Queries) InsertServiceUpdateTransition(
	ctx context.Context,
	params *InsertServiceUpdateTransitionParams,
) error {
	err := qrs.generated.InsertServiceUpdateTransition(
		ctx,
		sqlcgen.InsertServiceUpdateTransitionParams{
			ServiceID:     params.ServiceID,
			State:         params.State,
			PreviousState: params.PreviousState,
			Message:       params.Message,
			OccurredAt:    params.OccurredAt.UTC().Format(dockerEventTimeFormat),
		},
	)
	if err != nil {
		return fmt.Errorf(
			"insert service update transition %s %s: %w", params.ServiceID, params.State, err,
		)
	}

	return nil
}

// ListServiceUpdateTransitionsByService returns the most recent rollout-state transitions
// recorded for a service, newest first.
func (qrs *Queries) ListServiceUpdateTransitionsByService(
	ctx context.Context,
	serviceID string,
	limit int64,
) ([]ServiceUpdateTransition, error) {
	rows, err := qrs.generated.ListServiceUpdateTransitionsByService(
		ctx,
		sqlcgen.ListServiceUpdateTransitionsByServiceParams{ServiceID: serviceID, Limit: limit},
	)
	if err != nil {
		return nil, fmt.Errorf("list service update transitions for %q: %w", serviceID, err)
	}

	result := make([]ServiceUpdateTransition, 0, len(rows))

	for idx := range rows {
		transition, convErr := serviceUpdateTransitionFromRow(&rows[idx])
		if convErr != nil {
			return nil, convErr
		}

		result = append(result, transition)
	}

	return result, nil
}

// DeleteStaleServiceUpdateTransitions removes transition records older than cutoff.
func (qrs *Queries) DeleteStaleServiceUpdateTransitions(
	ctx context.Context,
	cutoff time.Time,
) error {
	err := qrs.generated.DeleteStaleServiceUpdateTransitions(
		ctx,
		cutoff.UTC().Format(dockerEventTimeFormat),
	)
	if err != nil {
		return fmt.Errorf("delete stale service update transitions: %w", err)
	}

	return nil
}

func serviceUpdateTransitionFromRow(
	row *sqlcgen.ServiceUpdateTransition,
) (ServiceUpdateTransition, error) {
	occurredAt, err := time.Parse(dockerEventTimeFormat, row.OccurredAt)
	if err != nil {
		return ServiceUpdateTransition{}, fmt.Errorf(
			"parse occurred_at %q: %w", row.OccurredAt, err,
		)
	}

	return ServiceUpdateTransition{
		ID:            row.ID,
		ServiceID:     row.ServiceID,
		State:         row.State,
		PreviousState: row.PreviousState,
		Message:       row.Message,
		OccurredAt:    occurredAt,
	}, nil
}
