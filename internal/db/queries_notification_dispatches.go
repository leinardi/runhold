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

// InsertNotificationDispatchParams holds the parameters for InsertNotificationDispatch.
type InsertNotificationDispatchParams struct {
	Event        string
	Severity     string
	TargetType   string
	TargetID     string
	Channel      string
	Outcome      string
	ErrorClass   string
	Summary      string
	DispatchedAt time.Time
}

// InsertNotificationDispatch appends one external delivery attempt to the notification history.
// dispatched_at is stored in the same fixed-width RFC3339 format as docker_events.occurred_at
// (see dockerEventTimeFormat) so byte-wise TEXT ordering and the retention cutoff stay correct.
func (qrs *Queries) InsertNotificationDispatch(
	ctx context.Context,
	params *InsertNotificationDispatchParams,
) error {
	err := qrs.generated.InsertNotificationDispatch(ctx, sqlcgen.InsertNotificationDispatchParams{
		Event:        params.Event,
		Severity:     params.Severity,
		TargetType:   params.TargetType,
		TargetID:     params.TargetID,
		Channel:      params.Channel,
		Outcome:      params.Outcome,
		ErrorClass:   params.ErrorClass,
		Summary:      params.Summary,
		DispatchedAt: params.DispatchedAt.UTC().Format(dockerEventTimeFormat),
	})
	if err != nil {
		return fmt.Errorf(
			"insert notification dispatch %s/%s: %w",
			params.Event,
			params.Channel,
			err,
		)
	}

	return nil
}

// ListNotificationDispatchesByTarget returns the most recent delivery attempts recorded for a
// target (e.g. a service), newest first.
func (qrs *Queries) ListNotificationDispatchesByTarget(
	ctx context.Context,
	targetType string,
	targetID string,
	limit int64,
) ([]NotificationDispatch, error) {
	rows, err := qrs.generated.ListNotificationDispatchesByTarget(
		ctx,
		sqlcgen.ListNotificationDispatchesByTargetParams{
			TargetType: targetType,
			TargetID:   targetID,
			Limit:      limit,
		},
	)
	if err != nil {
		return nil, fmt.Errorf(
			"list notification dispatches for %s %q: %w", targetType, targetID, err,
		)
	}

	result := make([]NotificationDispatch, 0, len(rows))

	for idx := range rows {
		dispatch, convErr := notificationDispatchFromRow(&rows[idx])
		if convErr != nil {
			return nil, convErr
		}

		result = append(result, dispatch)
	}

	return result, nil
}

// DeleteStaleNotificationDispatches removes dispatch records older than cutoff.
func (qrs *Queries) DeleteStaleNotificationDispatches(ctx context.Context, cutoff time.Time) error {
	err := qrs.generated.DeleteStaleNotificationDispatches(
		ctx,
		cutoff.UTC().Format(dockerEventTimeFormat),
	)
	if err != nil {
		return fmt.Errorf("delete stale notification dispatches: %w", err)
	}

	return nil
}

func notificationDispatchFromRow(row *sqlcgen.NotificationDispatch) (NotificationDispatch, error) {
	dispatchedAt, err := time.Parse(dockerEventTimeFormat, row.DispatchedAt)
	if err != nil {
		return NotificationDispatch{}, fmt.Errorf(
			"parse dispatched_at %q: %w",
			row.DispatchedAt,
			err,
		)
	}

	return NotificationDispatch{
		ID:           row.ID,
		Event:        row.Event,
		Severity:     row.Severity,
		TargetType:   row.TargetType,
		TargetID:     row.TargetID,
		Channel:      row.Channel,
		Outcome:      row.Outcome,
		ErrorClass:   row.ErrorClass,
		Summary:      row.Summary,
		DispatchedAt: dispatchedAt,
	}, nil
}
