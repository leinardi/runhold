/*
 * This file is part of DriftLock.
 *
 * Copyright (c) 2026 Roberto Leinardi
 *
 * DriftLock is free software: you can redistribute it and/or modify
 * it under the terms of the GNU General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * DriftLock is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
 * GNU General Public License for more details.
 *
 * You should have received a copy of the GNU General Public License
 * along with DriftLock.  If not, see <http://www.gnu.org/licenses/>.
 */

package db

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/leinardi/driftlock/internal/db/sqlcgen"
)

// Queries provides type-safe access to the database via sqlc-generated code.
// All methods preserve the same signatures as the previous hand-written layer
// so callers require no changes.
type Queries struct {
	generated *sqlcgen.Queries
}

// New returns a Queries bound to database.
func New(database *sql.DB) *Queries {
	return &Queries{generated: sqlcgen.New(database)}
}

// InsertAuditEventParams holds the parameters for InsertAuditEvent.
type InsertAuditEventParams struct {
	OperationID  string
	Trigger      string
	Actor        string
	TargetType   string
	TargetID     string
	TargetName   sql.NullString
	NodeID       sql.NullString
	Action       string
	PrevState    sql.NullString
	Result       string
	ErrorDetails sql.NullString
	StartedAt    time.Time
	EndedAt      sql.NullTime
}

// InsertAuditEvent inserts a single audit event row.
func (qrs *Queries) InsertAuditEvent(ctx context.Context, params *InsertAuditEventParams) error {
	err := qrs.generated.InsertAuditEvent(ctx, sqlcgen.InsertAuditEventParams{
		OperationID:  params.OperationID,
		Trigger:      params.Trigger,
		Actor:        params.Actor,
		TargetType:   params.TargetType,
		TargetID:     params.TargetID,
		TargetName:   params.TargetName,
		NodeID:       params.NodeID,
		Action:       params.Action,
		PrevState:    params.PrevState,
		Result:       params.Result,
		ErrorDetails: params.ErrorDetails,
		StartedAt:    params.StartedAt.UTC().Format(time.RFC3339),
		EndedAt:      nullTimeToNullString(params.EndedAt),
	})
	if err != nil {
		return fmt.Errorf("insert audit event: %w", err)
	}

	return nil
}

// ListAuditEventsParams holds pagination parameters for ListAuditEvents.
type ListAuditEventsParams struct {
	Limit  int64
	Offset int64
}

// ListAuditEvents returns audit events ordered by started_at DESC.
func (qrs *Queries) ListAuditEvents(
	ctx context.Context,
	params ListAuditEventsParams,
) ([]AuditEvent, error) {
	rows, err := qrs.generated.ListAuditEvents(ctx, sqlcgen.ListAuditEventsParams{
		Limit:  params.Limit,
		Offset: params.Offset,
	})
	if err != nil {
		return nil, fmt.Errorf("list audit events: %w", err)
	}

	events := make([]AuditEvent, 0, len(rows))

	for idx := range rows {
		var evt AuditEvent

		evt, err = auditEventFromRow(&rows[idx])
		if err != nil {
			return nil, err
		}

		events = append(events, evt)
	}

	return events, nil
}

func auditEventFromRow(row *sqlcgen.AuditEvent) (AuditEvent, error) {
	startedAt, err := time.Parse(time.RFC3339, row.StartedAt)
	if err != nil {
		return AuditEvent{}, fmt.Errorf("parse started_at %q: %w", row.StartedAt, err)
	}

	evt := AuditEvent{
		ID:           row.ID,
		OperationID:  row.OperationID,
		Trigger:      row.Trigger,
		Actor:        row.Actor,
		TargetType:   row.TargetType,
		TargetID:     row.TargetID,
		TargetName:   row.TargetName,
		NodeID:       row.NodeID,
		Action:       row.Action,
		PrevState:    row.PrevState,
		Result:       row.Result,
		ErrorDetails: row.ErrorDetails,
		StartedAt:    startedAt,
	}

	if row.EndedAt.Valid {
		var endedAt time.Time

		endedAt, err = time.Parse(time.RFC3339, row.EndedAt.String)
		if err != nil {
			return AuditEvent{}, fmt.Errorf("parse ended_at %q: %w", row.EndedAt.String, err)
		}

		evt.EndedAt = sql.NullTime{Time: endedAt, Valid: true}
	}

	return evt, nil
}

func nullTimeToNullString(nullTime sql.NullTime) sql.NullString {
	if !nullTime.Valid {
		return sql.NullString{}
	}

	return sql.NullString{String: nullTime.Time.UTC().Format(time.RFC3339), Valid: true}
}
