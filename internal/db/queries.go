/*
 * Copyright 2026 Roberto Leinardi.
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     https://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

package db

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

const (
	sqlInsertAuditEvent = `
INSERT INTO audit_events (
    operation_id, trigger, actor, target_type, target_id, target_name,
    node_id, action, prev_state, result, error_details, started_at, ended_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`

	sqlListAuditEvents = `
SELECT id, operation_id, trigger, actor, target_type, target_id, target_name,
       node_id, action, prev_state, result, error_details, started_at, ended_at
FROM audit_events
ORDER BY started_at DESC
LIMIT ? OFFSET ?`
)

// Queries provides type-safe access to the database.
type Queries struct {
	db *sql.DB
}

// New returns a Queries bound to database.
func New(database *sql.DB) *Queries {
	return &Queries{db: database}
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
	_, err := qrs.db.ExecContext(
		ctx,
		sqlInsertAuditEvent,
		params.OperationID,
		params.Trigger,
		params.Actor,
		params.TargetType,
		params.TargetID,
		params.TargetName,
		params.NodeID,
		params.Action,
		params.PrevState,
		params.Result,
		params.ErrorDetails,
		params.StartedAt.UTC().Format(time.RFC3339),
		nullTimeToString(params.EndedAt),
	)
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
	rows, err := qrs.db.QueryContext(ctx, sqlListAuditEvents, params.Limit, params.Offset)
	if err != nil {
		return nil, fmt.Errorf("list audit events: %w", err)
	}

	defer rows.Close()

	var events []AuditEvent

	for rows.Next() {
		var (
			evt          AuditEvent
			startedAtStr string
			endedAtStr   sql.NullString
		)

		err = rows.Scan(
			&evt.ID,
			&evt.OperationID,
			&evt.Trigger,
			&evt.Actor,
			&evt.TargetType,
			&evt.TargetID,
			&evt.TargetName,
			&evt.NodeID,
			&evt.Action,
			&evt.PrevState,
			&evt.Result,
			&evt.ErrorDetails,
			&startedAtStr,
			&endedAtStr,
		)
		if err != nil {
			return nil, fmt.Errorf("scan audit event row: %w", err)
		}

		evt.StartedAt, err = time.Parse(time.RFC3339, startedAtStr)
		if err != nil {
			return nil, fmt.Errorf("parse started_at %q: %w", startedAtStr, err)
		}

		if endedAtStr.Valid {
			endedAt, parseErr := time.Parse(time.RFC3339, endedAtStr.String)
			if parseErr != nil {
				return nil, fmt.Errorf("parse ended_at %q: %w", endedAtStr.String, parseErr)
			}

			evt.EndedAt = sql.NullTime{Time: endedAt, Valid: true}
		}

		events = append(events, evt)
	}

	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("iterate audit events: %w", err)
	}

	return events, nil
}

func nullTimeToString(nullTime sql.NullTime) sql.NullString {
	if !nullTime.Valid {
		return sql.NullString{}
	}

	return sql.NullString{String: nullTime.Time.UTC().Format(time.RFC3339), Valid: true}
}
