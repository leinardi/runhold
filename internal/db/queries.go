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
	"github.com/leinardi/runhold/internal/redact"
)

// auditListFilteredSQL is a hand-written query using the double-pass (? IS NULL OR col = ?)
// pattern. sqlc cannot generate this correctly for SQLite when LIMIT/OFFSET are combined with
// sqlc.narg() filters — it assigns numbered params (?3…?9) that conflict with the positional
// LIMIT/OFFSET placeholders, causing "missing argument with index 10" at runtime.
//
// The body stops before ORDER BY: the direction is chosen by appending one of the two constant
// suffixes below, never by interpolating a caller-supplied value. id breaks ties between events
// that started in the same second (started_at is second-resolution RFC3339), so paging by offset
// never repeats or skips a row across pages.
// The search clause is the one CountAuditEventsFiltered documents in audit_events.sql, and must stay
// the same text: the list and its total answer one question.
// New columns are appended last here and in the Scan below — never inserted mid-list — because the
// two are coupled by position with no compiler check between them.
const auditListFilteredSQL = `SELECT id, operation_id, trigger, actor,
       target_type, target_id, target_name, node_id, action, prev_state,
       result, error_details, started_at, ended_at, run_id, outcome
FROM audit_events
WHERE (? IS NULL OR actor = ?)
  AND (? IS NULL OR target_type = ?)
  AND (? IS NULL OR target_id = ?)
  AND (? IS NULL OR action = ?)
  AND (? IS NULL OR result = ?)
  AND (? IS NULL OR run_id = ?)
  AND (? IS NULL OR trigger = ?)
  AND (? IS NULL OR node_id = ?)
  AND (? IS NULL OR started_at >= ?)
  AND (? IS NULL OR started_at <= ?)
  AND (? IS NULL
    OR instr(lower(actor), lower(?)) > 0
    OR instr(lower(action), lower(?)) > 0
    OR instr(lower(target_type), lower(?)) > 0
    OR instr(lower(target_id), lower(?)) > 0
    OR instr(lower(target_name), lower(?)) > 0
    OR instr(lower(node_id), lower(?)) > 0
    OR instr(lower(operation_id), lower(?)) > 0
    OR instr(lower(run_id), lower(?)) > 0
    OR instr(lower(runhold_redact_credentials(error_details)), lower(?)) > 0)
`

const (
	auditOrderDescSQL = `ORDER BY started_at DESC, id DESC
LIMIT ? OFFSET ?`
	auditOrderAscSQL = `ORDER BY started_at ASC, id ASC
LIMIT ? OFFSET ?`
)

// rawQuerier is the subset of *sql.DB and *sql.Tx that this package's hand-written statements use.
// Everything sqlc generates goes through generated; the queries that cannot be expressed in sqlc
// (dynamic filters, variable-length IN lists) go through raw() instead.
type rawQuerier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// Queries provides type-safe access to the database via sqlc-generated code.
// All methods preserve the same signatures as the previous hand-written layer
// so callers require no changes.
type Queries struct {
	generated *sqlcgen.Queries
	sqlDB     *sql.DB
	// tx is non-nil only on a Queries returned by WithTx. It exists so the hand-written
	// statements honor the transaction too — see raw().
	tx *sql.Tx
}

// New returns a Queries bound to database.
func New(database *sql.DB) *Queries {
	return &Queries{
		generated: sqlcgen.New(database),
		sqlDB:     database,
	}
}

// PingContext checks that the database still answers, for health reporting.
//
// It goes to the pool rather than through raw(): a ping is a question about the connection itself,
// and asking it inside somebody's open transaction would tell them about their own transaction
// instead. A Queries built without a database reports that rather than panicking, since this is
// called by a diagnostic that must never be the thing that fails.
func (qrs *Queries) PingContext(ctx context.Context) error {
	if qrs.sqlDB == nil {
		return sql.ErrConnDone
	}

	err := qrs.sqlDB.PingContext(ctx)
	if err != nil {
		return fmt.Errorf("ping database: %w", err)
	}

	return nil
}

// WithTx returns a Queries bound to tx instead of the shared *sql.DB, so callers that need
// multiple statements to commit (or roll back) as a unit can run them through it. The caller owns
// tx and remains responsible for Commit/Rollback.
func (qrs *Queries) WithTx(tx *sql.Tx) *Queries {
	return &Queries{
		generated: qrs.generated.WithTx(tx),
		sqlDB:     qrs.sqlDB,
		tx:        tx,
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
	Outcome      sql.NullString
}

// InsertAuditEvent inserts a single audit event row.
//
// ErrorDetails is redacted here rather than at each caller: this is the single runtime insert site
// — SettleAction, the dispatcher's read-only path and audit.Record all funnel through it — and a
// Docker error embeds DOCKER_HOST verbatim, which can carry credentials. internal/redact's contract
// is that credentials are removed before text is stored (security.md §5.7).
func (qrs *Queries) InsertAuditEvent(ctx context.Context, params *InsertAuditEventParams) error {
	errorDetails := params.ErrorDetails
	if errorDetails.Valid {
		errorDetails.String = redact.Credentials(errorDetails.String)
	}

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
		ErrorDetails: errorDetails,
		StartedAt:    params.StartedAt.UTC().Format(time.RFC3339),
		EndedAt:      nullTimeToNullString(params.EndedAt),
		Outcome:      params.Outcome,
	})
	if err != nil {
		return fmt.Errorf("insert audit event: %w", err)
	}

	return nil
}

// LastAuditEvent is the most recent audit event recorded about one target, reduced to the two
// fields a "has anything changed" decision needs.
type LastAuditEvent struct {
	Action string
	// Outcome is the stored JSON, unvalidated: the caller reads it through audit.ParseOutcome like
	// every other reader.
	Outcome sql.NullString
}

// GetLastAuditEventForTarget returns the most recent audit event about a target, or sql.ErrNoRows
// when nothing has ever been recorded about it.
//
// Absence is reported the way GetAgentByID reports it rather than as a found boolean: one way of
// saying "no row" in this package is enough.
func (qrs *Queries) GetLastAuditEventForTarget(
	ctx context.Context,
	targetType, targetID string,
) (*LastAuditEvent, error) {
	row, err := qrs.generated.GetLastAuditEventForTarget(
		ctx,
		sqlcgen.GetLastAuditEventForTargetParams{TargetType: targetType, TargetID: targetID},
	)
	if err != nil {
		return nil, fmt.Errorf(
			"get last audit event for %s/%s: %w", targetType, targetID, err,
		)
	}

	return &LastAuditEvent{Action: row.Action, Outcome: row.Outcome}, nil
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
	Trigger    string
	NodeID     string
	Since      time.Time
	Until      time.Time
	// Query is the search: an ASCII case-insensitive substring of any stored field the list can be
	// read by — actor, action, target type, ID and name, node, operation, run and error text.
	Query  string
	Limit  int64
	Offset int64
	// Ascending lists oldest first. The zero value is newest first, the log's default reading
	// order. Only ListAuditEventsFiltered reads it; counts and facets are order-independent.
	Ascending bool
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
	trigger := toNullString(params.Trigger)
	nodeID := toNullString(params.NodeID)
	since := nullTimeString(params.Since)
	until := nullTimeString(params.Until)
	query := toNullString(params.Query)

	statement := auditListFilteredSQL + auditOrderDescSQL
	if params.Ascending {
		statement = auditListFilteredSQL + auditOrderAscSQL
	}

	rows, err := qrs.raw().QueryContext(ctx, statement,
		actor, actor,
		targetType, targetType,
		targetID, targetID,
		action, action,
		result, result,
		runID, runID,
		trigger, trigger,
		nodeID, nodeID,
		since, since,
		until, until,
		query, query, query, query, query, query, query, query, query, query,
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
			&row.RunID, &row.Outcome,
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
			Trigger:    toNullString(params.Trigger),
			NodeID:     toNullString(params.NodeID),
			Since:      nullTimeString(params.Since),
			Until:      nullTimeString(params.Until),
			Q:          toNullString(params.Query),
		},
	)
	if err != nil {
		return 0, fmt.Errorf("count audit events filtered: %w", err)
	}

	return count, nil
}

// AuditFacetCount is one value of an Activity filter-bar facet and how many events it matches.
type AuditFacetCount struct {
	// Facet is the column the value belongs to: target_type, node_id, action, result or trigger.
	Facet string
	Value string
	Count int64
}

// CountAuditEventFacets returns per-value counts for every Activity facet, each with all the
// given filters applied except the facet's own. Limit and Offset are ignored.
func (qrs *Queries) CountAuditEventFacets(
	ctx context.Context,
	params *AuditFilterParams,
) ([]AuditFacetCount, error) {
	rows, err := qrs.generated.CountAuditEventFacets(
		ctx,
		sqlcgen.CountAuditEventFacetsParams{
			Actor:      toNullString(params.Actor),
			TargetType: toNullString(params.TargetType),
			TargetID:   toNullString(params.TargetID),
			Action:     toNullString(params.Action),
			Result:     toNullString(params.Result),
			RunID:      toNullString(params.RunID),
			Trigger:    toNullString(params.Trigger),
			NodeID:     toNullString(params.NodeID),
			Since:      nullTimeString(params.Since),
			Until:      nullTimeString(params.Until),
			Q:          toNullString(params.Query),
		},
	)
	if err != nil {
		return nil, fmt.Errorf("count audit event facets: %w", err)
	}

	counts := make([]AuditFacetCount, 0, len(rows))
	for idx := range rows {
		counts = append(counts, AuditFacetCount{
			Facet: rows[idx].Facet,
			Value: rows[idx].Value,
			Count: rows[idx].Count,
		})
	}

	return counts, nil
}

// AuditLastAction is the most recent audit event against one target.
type AuditLastAction struct {
	TargetType string
	TargetID   string
	// LastActionAt is the newest started_at, RFC3339 UTC as stored, so two values compare
	// chronologically as strings.
	LastActionAt string
}

// ListAuditLastActionByTarget returns the newest audit event time per service, container and
// Compose service target — the targets a workload's actions are recorded against.
func (qrs *Queries) ListAuditLastActionByTarget(ctx context.Context) ([]AuditLastAction, error) {
	rows, err := qrs.generated.ListAuditLastActionByTarget(ctx)
	if err != nil {
		return nil, fmt.Errorf("list audit last action by target: %w", err)
	}

	result := make([]AuditLastAction, 0, len(rows))
	for idx := range rows {
		result = append(result, AuditLastAction{
			TargetType:   rows[idx].TargetType,
			TargetID:     rows[idx].TargetID,
			LastActionAt: rows[idx].LastActionAt,
		})
	}

	return result, nil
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
		Outcome:      row.Outcome,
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
	return qrs.pruneByAgentNotInWhere(ctx, table, idColumn, "", agentID, keep)
}

// pruneByAgentNotInWhere is pruneByAgentNotIn narrowed further by filter, an SQL condition that is
// a caller-controlled constant like table and idColumn. An empty filter narrows nothing.
func (qrs *Queries) pruneByAgentNotInWhere(
	ctx context.Context,
	table, idColumn, filter, agentID string,
	keep []string,
) error {
	where := "agent_id = ?"
	if filter != "" {
		where += " AND " + filter
	}

	if len(keep) == 0 {
		query := fmt.Sprintf("DELETE FROM %s WHERE %s", table, where)

		_, err := qrs.raw().ExecContext(ctx, query, agentID)
		if err != nil {
			return fmt.Errorf("prune %s for agent %q: %w", table, agentID, err)
		}

		return nil
	}

	placeholders := strings.Repeat("?,", len(keep)-1) + "?"

	query := fmt.Sprintf(
		"DELETE FROM %s WHERE %s AND %s NOT IN (%s)",
		table, where, idColumn, placeholders,
	)

	args := make([]any, 0, len(keep)+1)
	args = append(args, agentID)

	for _, id := range keep {
		args = append(args, id)
	}

	_, err := qrs.raw().ExecContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("prune %s for agent %q: %w", table, agentID, err)
	}

	return nil
}

// pruneCandidate is one row eligible for pruning — see pruneAndTombstone. version/collectedAt are
// the row's own last-known values, carried into the tombstone recorded for it (forensic value
// only now — see resource_tombstones and ResourceTombstoneBlocks for why they're no longer used
// to decide whether a write may clear the tombstone).
type pruneCandidate struct {
	id          string
	version     int64
	collectedAt string
}

// pruneAndTombstone is pruneNotIn's counterpart for cluster-wide Swarm resources that need
// resurrection protection (services/configs/secrets — see migration 027): every row not in keep
// is deleted unconditionally. This relies on the caller having already established that keep came
// from an authoritative source — internal/transport/hub.clusterWideKindsStep gates this to the
// confirmed, stable Swarm leader before this is ever called, since SwarmKit's list handlers answer
// from a local store.View() (not a linearizable read), so a non-leader's or a just-elected
// leader's list cannot be trusted as complete on its own. There is deliberately no per-row
// version/collected_at cutoff here (an earlier design tried to derive one from a snapshot-level
// "cluster version" or "max observed version," both of which cannot prove a kind's last surviving
// object was deleted — see docs/features/wire-protocol.md's superseded-approach note); authority
// is established once, upstream, not re-litigated per row.
//
// Every row this deletes is first recorded in resource_tombstones (kind, table's own PK column,
// the row's own last-known version/collected_at, kept for forensic value only) — a *permanent*
// block, since Swarm never reuses object IDs: any future write for that exact ID cannot legitimately
// be a revival, only a stale write from a since-superseded source. See migration 027 and
// ResourceTombstoneBlocks.
func (qrs *Queries) pruneAndTombstone(
	ctx context.Context,
	table, idColumn, kind string,
	keep []string,
) error {
	return qrs.pruneAndTombstoneSelected(ctx, table, idColumn, kind,
		func(pruneTx *sql.Tx) ([]pruneCandidate, error) {
			return selectPruneCandidates(ctx, pruneTx, table, idColumn, keep)
		})
}

// pruneAndTombstoneSelected is pruneAndTombstone with the candidate selection supplied by the
// caller, for a table the generic selectPruneCandidates cannot read as it stands (no version
// column, or not every row eligible). The selection runs inside the same transaction as the delete
// and the tombstones, for the reason given below.
func (qrs *Queries) pruneAndTombstoneSelected(
	ctx context.Context,
	table, idColumn, kind string,
	selectCandidates func(*sql.Tx) ([]pruneCandidate, error),
) error {
	// The whole select-delete-tombstone sequence below must be one transaction: without it, a
	// concurrent upsert for a candidate row (e.g. a differently-authoritative snapshot racing
	// this prune) could commit between this method's own SELECT and DELETE statements — each of
	// which would otherwise run as its own auto-committed statement — and get wiped by a DELETE
	// that was only ever justified against a row this method read moments earlier. See
	// UpsertService's tombstone-check comment for the same reasoning applied to the upsert side.
	pruneTx, err := qrs.sqlDB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin prune transaction %s: %w", table, err)
	}
	defer func() { _ = pruneTx.Rollback() }() // no-op once Commit has succeeded

	toDelete, err := selectCandidates(pruneTx)
	if err != nil {
		return err
	}

	if len(toDelete) > 0 {
		err = deleteAndTombstone(ctx, pruneTx, qrs.WithTx(pruneTx), table, idColumn, kind, toDelete)
		if err != nil {
			return err
		}
	}

	err = pruneTx.Commit()
	if err != nil {
		return fmt.Errorf("commit prune %s: %w", table, err)
	}

	return nil
}

// selectPruneCandidates returns every row in table (within pruneTx) whose idColumn is not in
// keep, for pruneAndTombstone to delete.
func selectPruneCandidates(
	ctx context.Context,
	pruneTx *sql.Tx,
	table, idColumn string,
	keep []string,
) ([]pruneCandidate, error) {
	var (
		rows *sql.Rows
		err  error
	)

	if len(keep) == 0 {
		//nolint:gosec // table/idColumn are code constants
		query := fmt.Sprintf("SELECT %s, version, collected_at FROM %s", idColumn, table)
		rows, err = pruneTx.QueryContext(ctx, query)
	} else {
		placeholders := strings.Repeat("?,", len(keep)-1) + "?"
		//nolint:gosec // table/idColumn are code constants; placeholders are "?" tokens
		query := fmt.Sprintf(
			"SELECT %s, version, collected_at FROM %s WHERE %s NOT IN (%s)",
			idColumn, table, idColumn, placeholders,
		)

		args := make([]any, 0, len(keep))
		for _, id := range keep {
			args = append(args, id)
		}

		rows, err = pruneTx.QueryContext(ctx, query, args...)
	}

	if err != nil {
		return nil, fmt.Errorf("select prune candidates %s: %w", table, err)
	}

	return scanPruneCandidates(rows, table)
}

// scanPruneCandidates reads (id, version, collected_at) rows into candidates and closes rows.
func scanPruneCandidates(rows *sql.Rows, table string) ([]pruneCandidate, error) {
	var candidates []pruneCandidate

	for rows.Next() {
		var cand pruneCandidate

		scanErr := rows.Scan(&cand.id, &cand.version, &cand.collectedAt)
		if scanErr != nil {
			_ = rows.Close()

			return nil, fmt.Errorf("scan prune candidate %s: %w", table, scanErr)
		}

		candidates = append(candidates, cand)
	}

	closeErr := rows.Close()
	if closeErr != nil {
		return nil, fmt.Errorf("close prune candidates %s: %w", table, closeErr)
	}

	err := rows.Err()
	if err != nil {
		return nil, fmt.Errorf("iterate prune candidates %s: %w", table, err)
	}

	return candidates, nil
}

// deleteAndTombstone deletes toDelete from table (within pruneTx) and records a tombstone for
// each — see pruneAndTombstone's doc comment for why both happen in the same transaction.
func deleteAndTombstone(
	ctx context.Context,
	pruneTx *sql.Tx,
	qtx *Queries,
	table, idColumn, kind string,
	toDelete []pruneCandidate,
) error {
	ids := make([]string, 0, len(toDelete))
	for _, cand := range toDelete {
		ids = append(ids, cand.id)
	}

	placeholders := strings.Repeat("?,", len(ids)-1) + "?"
	//nolint:gosec // table/idColumn are code constants; placeholders are "?" tokens
	deleteQuery := fmt.Sprintf("DELETE FROM %s WHERE %s IN (%s)", table, idColumn, placeholders)

	deleteArgs := make([]any, 0, len(ids))
	for _, id := range ids {
		deleteArgs = append(deleteArgs, id)
	}

	_, err := pruneTx.ExecContext(ctx, deleteQuery, deleteArgs...)
	if err != nil {
		return fmt.Errorf("prune %s: %w", table, err)
	}

	// The tombstone records each deleted row's own last-known version/collected_at — kept for
	// forensic value (when was this deleted, at what version) only. It is no longer read to
	// decide whether a future write may clear the tombstone: it never can (see
	// ResourceTombstoneBlocks).
	for _, cand := range toDelete {
		tombErr := qtx.UpsertResourceTombstone(ctx, &UpsertResourceTombstoneParams{
			Kind:        kind,
			ResourceID:  cand.id,
			Version:     cand.version,
			CollectedAt: cand.collectedAt,
		})
		if tombErr != nil {
			return fmt.Errorf("tombstone pruned %s %q: %w", kind, cand.id, tombErr)
		}
	}

	return nil
}

// forgetAndTombstone deletes one resource row and records a tombstone for it, in one transaction.
//
// Both halves must land together. The tombstone is what stops a snapshot collected *before* the
// removal — but delivered after it — from turning the next upsert into a plain INSERT and
// resurrecting the resource Runhold has just removed (migration 027). A delete that committed
// without its tombstone would leave exactly that window open.
func (qrs *Queries) forgetAndTombstone(
	ctx context.Context,
	kind, resourceID, collectedAt string,
	deleteRow func(*Queries) error,
) error {
	forgetTx, qtx, err := qrs.BeginTx(ctx)
	if err != nil {
		return err
	}

	defer func() { _ = forgetTx.Rollback() }()

	err = deleteRow(qtx)
	if err != nil {
		return err
	}

	err = qtx.UpsertResourceTombstone(ctx, &UpsertResourceTombstoneParams{
		Kind:       kind,
		ResourceID: resourceID,
		// Version 0: the tombstone is a permanent per-ID block (Swarm never reuses IDs, and
		// networks carry no Swarm version at all), not a version race — see
		// ResourceTombstoneBlocks.
		Version:     0,
		CollectedAt: collectedAt,
	})
	if err != nil {
		return err
	}

	err = forgetTx.Commit()
	if err != nil {
		return fmt.Errorf("commit forget %s %q: %w", kind, resourceID, err)
	}

	return nil
}

// raw returns whatever this Queries' hand-written statements must run against: the transaction when
// there is one, the pool otherwise.
//
// Routing them at the pool while a transaction is open is not merely inconsistent, it deadlocks:
// SQLite is configured single-connection (db.Open: maxOpenConns=1), so the pool call blocks waiting
// for the one connection the open transaction is holding, and the transaction never finishes
// because it is waiting on that call. Every hand-written statement therefore goes through here
// rather than touching sqlDB directly.
//
//nolint:ireturn // returning the interface is the point: it is *sql.Tx or *sql.DB
func (qrs *Queries) raw() rawQuerier {
	if qrs.tx != nil {
		return qrs.tx
	}

	return qrs.sqlDB
}
