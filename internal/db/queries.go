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
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/leinardi/runhold/internal/db/sqlcgen"
)

// auditListFilteredSQL is a hand-written query using the double-pass (? IS NULL OR col = ?)
// pattern. sqlc cannot generate this correctly for SQLite when LIMIT/OFFSET are combined with
// sqlc.narg() filters — it assigns numbered params (?3…?9) that conflict with the positional
// LIMIT/OFFSET placeholders, causing "missing argument with index 10" at runtime.
const auditListFilteredSQL = `SELECT id, operation_id, trigger, actor,
       target_type, target_id, target_name, node_id, action, prev_state,
       result, error_details, started_at, ended_at, run_id
FROM audit_events
WHERE (? IS NULL OR actor = ?)
  AND (? IS NULL OR target_type = ?)
  AND (? IS NULL OR target_id = ?)
  AND (? IS NULL OR action = ?)
  AND (? IS NULL OR result = ?)
  AND (? IS NULL OR run_id = ?)
  AND (? IS NULL OR started_at >= ?)
  AND (? IS NULL OR started_at <= ?)
ORDER BY started_at DESC
LIMIT ? OFFSET ?`

// Queries provides type-safe access to the database via sqlc-generated code.
// All methods preserve the same signatures as the previous hand-written layer
// so callers require no changes.
type Queries struct {
	generated *sqlcgen.Queries
	sqlDB     *sql.DB
}

// New returns a Queries bound to database.
func New(database *sql.DB) *Queries {
	return &Queries{
		generated: sqlcgen.New(database),
		sqlDB:     database,
	}
}

// WithTx returns a Queries bound to tx instead of the shared *sql.DB, so callers that need
// multiple statements to commit (or roll back) as a unit can run them through it. The caller owns
// tx and remains responsible for Commit/Rollback.
func (qrs *Queries) WithTx(tx *sql.Tx) *Queries {
	return &Queries{
		generated: qrs.generated.WithTx(tx),
		sqlDB:     qrs.sqlDB,
	}
}

// BeginTx starts a transaction on the underlying database and returns both the *sql.Tx (for the
// caller to Commit or Rollback) and a Queries bound to it. Since SQLite is configured
// single-connection (db.Open: maxOpenConns=1), a transaction here also serializes against every
// other query on this Queries — including one issued by a different goroutine — for its duration.
func (qrs *Queries) BeginTx(ctx context.Context) (*sql.Tx, *Queries, error) {
	tx, err := qrs.sqlDB.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, fmt.Errorf("begin transaction: %w", err)
	}

	return tx, qrs.WithTx(tx), nil
}

// InsertAuditEventParams holds the parameters for InsertAuditEvent.
type InsertAuditEventParams struct {
	OperationID  string
	RunID        sql.NullString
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
		RunID:        params.RunID,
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

// AuditFilterParams holds optional filter parameters for filtered audit queries.
type AuditFilterParams struct {
	Actor      string
	TargetType string
	TargetID   string
	Action     string
	Result     string
	RunID      string
	Since      time.Time
	Until      time.Time
	Limit      int64
	Offset     int64
}

// ListAuditEventsFiltered returns audit events matching the given filters.
// Uses a hand-written query with the double-pass (? IS NULL OR col = ?) pattern
// instead of the sqlc-generated version which produces broken numbered params for SQLite.
func (qrs *Queries) ListAuditEventsFiltered(
	ctx context.Context,
	params *AuditFilterParams,
) ([]AuditEvent, error) {
	actor := toNullString(params.Actor)
	targetType := toNullString(params.TargetType)
	targetID := toNullString(params.TargetID)
	action := toNullString(params.Action)
	result := toNullString(params.Result)
	runID := toNullString(params.RunID)
	since := nullTimeString(params.Since)
	until := nullTimeString(params.Until)

	rows, err := qrs.sqlDB.QueryContext(ctx, auditListFilteredSQL,
		actor, actor,
		targetType, targetType,
		targetID, targetID,
		action, action,
		result, result,
		runID, runID,
		since, since,
		until, until,
		params.Limit,
		params.Offset,
	)
	if err != nil {
		return nil, fmt.Errorf("list audit events filtered: %w", err)
	}

	defer func() { _ = rows.Close() }()

	var events []AuditEvent

	for rows.Next() {
		var row sqlcgen.AuditEvent

		scanErr := rows.Scan(
			&row.ID, &row.OperationID, &row.Trigger, &row.Actor,
			&row.TargetType, &row.TargetID, &row.TargetName,
			&row.NodeID, &row.Action, &row.PrevState,
			&row.Result, &row.ErrorDetails, &row.StartedAt, &row.EndedAt,
			&row.RunID,
		)
		if scanErr != nil {
			return nil, fmt.Errorf("scan audit event: %w", scanErr)
		}

		var evt AuditEvent

		evt, err = auditEventFromRow(&row)
		if err != nil {
			return nil, err
		}

		events = append(events, evt)
	}

	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("iterate audit events: %w", err)
	}

	return events, nil
}

// CountAuditEventsFiltered returns the total number of audit events matching the given filters.
func (qrs *Queries) CountAuditEventsFiltered(
	ctx context.Context,
	params *AuditFilterParams,
) (int64, error) {
	count, err := qrs.generated.CountAuditEventsFiltered(
		ctx,
		sqlcgen.CountAuditEventsFilteredParams{
			Actor:      toNullString(params.Actor),
			TargetType: toNullString(params.TargetType),
			TargetID:   toNullString(params.TargetID),
			Action:     toNullString(params.Action),
			Result:     toNullString(params.Result),
			RunID:      toNullString(params.RunID),
			Since:      nullTimeString(params.Since),
			Until:      nullTimeString(params.Until),
		},
	)
	if err != nil {
		return 0, fmt.Errorf("count audit events filtered: %w", err)
	}

	return count, nil
}

// GetAuditEventByOperationID retrieves a single audit event by operation ID.
func (qrs *Queries) GetAuditEventByOperationID(
	ctx context.Context,
	operationID string,
) (AuditEvent, error) {
	row, err := qrs.generated.GetAuditEventByOperationID(ctx, operationID)
	if err != nil {
		return AuditEvent{}, fmt.Errorf("get audit event by operation id: %w", err)
	}

	return auditEventFromRow(&row)
}

func toNullString(val string) sql.NullString {
	return sql.NullString{String: val, Valid: val != ""}
}

func nullTimeString(val time.Time) sql.NullString {
	if val.IsZero() {
		return sql.NullString{}
	}

	return sql.NullString{String: val.UTC().Format(time.RFC3339), Valid: true}
}

func auditEventFromRow(row *sqlcgen.AuditEvent) (AuditEvent, error) {
	startedAt, err := time.Parse(time.RFC3339, row.StartedAt)
	if err != nil {
		return AuditEvent{}, fmt.Errorf("parse started_at %q: %w", row.StartedAt, err)
	}

	evt := AuditEvent{
		ID:           row.ID,
		OperationID:  row.OperationID,
		RunID:        row.RunID,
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

// pruneByAgentNotIn deletes rows from table where agent_id = agentID and idColumn
// is not in keep. If keep is empty, all rows for the agent are removed.
// table and idColumn are caller-controlled constants (never user input), so the
// fmt.Sprintf is safe; gosec G201 is suppressed accordingly.
func (qrs *Queries) pruneByAgentNotIn(
	ctx context.Context,
	table, idColumn, agentID string,
	keep []string,
) error {
	if len(keep) == 0 {
		//nolint:gosec // table is a code constant
		query := fmt.Sprintf("DELETE FROM %s WHERE agent_id = ?", table)

		_, err := qrs.sqlDB.ExecContext(ctx, query, agentID)
		if err != nil {
			return fmt.Errorf("prune %s for agent %q: %w", table, agentID, err)
		}

		return nil
	}

	placeholders := strings.Repeat("?,", len(keep)-1) + "?"
	//nolint:gosec // table/idColumn are code constants; placeholders are "?" tokens
	query := fmt.Sprintf(
		"DELETE FROM %s WHERE agent_id = ? AND %s NOT IN (%s)",
		table, idColumn, placeholders,
	)

	args := make([]any, 0, len(keep)+1)
	args = append(args, agentID)

	for _, id := range keep {
		args = append(args, id)
	}

	_, err := qrs.sqlDB.ExecContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("prune %s for agent %q: %w", table, agentID, err)
	}

	return nil
}

// pruneNotIn deletes rows from table (globally -- not scoped to any agent) whose idColumn is not
// in keep and whose own collected_at is <= cutoff. Used for resources that are collected
// identically and completely by every reporting agent (Swarm services/configs/secrets -- every
// manager lists the whole cluster's set), where pruneByAgentNotIn's agent_id scoping would leave a
// row behind forever once a different agent last wrote it and then stopped reporting. The cutoff
// guard is this prune's counterpart to the matching UpsertService/UpsertConfig/UpsertSecret
// collected_at guard: it stops a delayed, stale snapshot's prune step from deleting a row a
// fresher, still-authoritative snapshot already wrote after this one was collected. If keep is
// empty, every row not newer than cutoff is removed. table and idColumn are caller-controlled
// constants (never user input), so the fmt.Sprintf is safe; gosec G201 is suppressed accordingly.
func (qrs *Queries) pruneNotIn(
	ctx context.Context,
	table, idColumn, cutoff string,
	keep []string,
) error {
	if len(keep) == 0 {
		//nolint:gosec // table is a code constant
		query := fmt.Sprintf("DELETE FROM %s WHERE collected_at <= ?", table)

		_, err := qrs.sqlDB.ExecContext(ctx, query, cutoff)
		if err != nil {
			return fmt.Errorf("prune %s: %w", table, err)
		}

		return nil
	}

	placeholders := strings.Repeat("?,", len(keep)-1) + "?"
	//nolint:gosec // table/idColumn are code constants; placeholders are "?" tokens
	query := fmt.Sprintf(
		"DELETE FROM %s WHERE %s NOT IN (%s) AND collected_at <= ?",
		table, idColumn, placeholders,
	)

	args := make([]any, 0, len(keep)+1)

	for _, id := range keep {
		args = append(args, id)
	}

	args = append(args, cutoff)

	_, err := qrs.sqlDB.ExecContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("prune %s: %w", table, err)
	}

	return nil
}
