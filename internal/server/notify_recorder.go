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

package server

import (
	"context"
	"fmt"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/notify"
)

// notifyDispatchRecorder adapts db.Queries to notify.DispatchRecorder, keeping the notification
// engine DB-free: notify owns the record shape, the controller owns the persistence.
type notifyDispatchRecorder struct {
	queries *db.Queries
}

// RecordDispatch persists one notification delivery attempt.
func (r notifyDispatchRecorder) RecordDispatch(
	ctx context.Context,
	rec *notify.DispatchRecord,
) error {
	err := r.queries.InsertNotificationDispatch(ctx, &db.InsertNotificationDispatchParams{
		Event:        string(rec.Event),
		Severity:     string(rec.Severity),
		TargetType:   rec.TargetType,
		TargetID:     rec.TargetID,
		Channel:      rec.Channel,
		Outcome:      rec.Outcome,
		ErrorClass:   rec.ErrorClass,
		Summary:      rec.Summary,
		DispatchedAt: rec.At,
	})
	if err != nil {
		return fmt.Errorf("record notification dispatch: %w", err)
	}

	return nil
}
