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
	"time"

	"github.com/leinardi/runhold/internal/db/sqlcgen"
)

// opsHistoryListSQL is hand-written using the double-pass (? IS NULL OR col = ?) pattern —
// see auditListFilteredSQL above for why sqlc.narg() cannot be combined with LIMIT/OFFSET here.
const opsHistoryListSQL = `SELECT id, run_id, job_name, job_type, trigger, actor, status, dry_run,
       started_at, ended_at, summary_json, detail_json
FROM ops_history
WHERE (? IS NULL OR job_name = ?)
  AND (? IS NULL OR job_type = ?)
  AND (? IS NULL OR status = ?)
  AND (? IS NULL OR started_at >= ?)
ORDER BY started_at DESC
LIMIT ? OFFSET ?`

// InsertOpsRunParams holds the parameters for InsertOpsRun.
type InsertOpsRunParams struct {
	RunID     string
	JobName   string
	JobType   string
	Trigger   string
	Actor     string
	Status    string
	DryRun    bool
	StartedAt time.Time
}

// InsertOpsRun records the start of a maintenance job run.
func (qrs *Queries) InsertOpsRun(ctx context.Context, params *InsertOpsRunParams) error {
	err := qrs.generated.InsertOpsRun(ctx, sqlcgen.InsertOpsRunParams{
		RunID:     params.RunID,
		JobName:   params.JobName,
		JobType:   params.JobType,
		Trigger:   params.Trigger,
		Actor:     params.Actor,
		Status:    params.Status,
		DryRun:    boolToInt64(params.DryRun),
		StartedAt: params.StartedAt.UTC().Format(time.RFC3339),
	})
	if err != nil {
		return fmt.Errorf("insert ops run %q: %w", params.RunID, err)
	}

	return nil
}

// FinishOpsRunParams holds the parameters for FinishOpsRun.
type FinishOpsRunParams struct {
	RunID       string
	Status      string
	EndedAt     time.Time
	SummaryJSON string
	DetailJSON  string
}

// FinishOpsRun records the terminal status and summary/detail of a run.
func (qrs *Queries) FinishOpsRun(ctx context.Context, params *FinishOpsRunParams) error {
	err := qrs.generated.FinishOpsRun(ctx, sqlcgen.FinishOpsRunParams{
		RunID:       params.RunID,
		Status:      params.Status,
		EndedAt:     nullTimeString(params.EndedAt),
		SummaryJson: toNullString(params.SummaryJSON),
		DetailJson:  toNullString(params.DetailJSON),
	})
	if err != nil {
		return fmt.Errorf("finish ops run %q: %w", params.RunID, err)
	}

	return nil
}

// GetOpsRunByRunID returns a single run report by run ID.
func (qrs *Queries) GetOpsRunByRunID(ctx context.Context, runID string) (OpsHistory, error) {
	row, err := qrs.generated.GetOpsRunByRunID(ctx, runID)
	if err != nil {
		return OpsHistory{}, fmt.Errorf("get ops run %q: %w", runID, err)
	}

	return opsHistoryFromRow(&row)
}

// OpsHistoryFilterParams holds optional filter parameters for ListOpsRuns/CountOpsRuns.
type OpsHistoryFilterParams struct {
	JobName string
	JobType string
	Status  string
	Since   time.Time
	Limit   int64
	Offset  int64
}

// ListOpsRuns returns run reports matching the given filters, most recent first.
func (qrs *Queries) ListOpsRuns(
	ctx context.Context,
	params *OpsHistoryFilterParams,
) ([]OpsHistory, error) {
	jobName := toNullString(params.JobName)
	jobType := toNullString(params.JobType)
	status := toNullString(params.Status)
	since := nullTimeString(params.Since)

	rows, err := qrs.raw().QueryContext(ctx, opsHistoryListSQL,
		jobName, jobName,
		jobType, jobType,
		status, status,
		since, since,
		params.Limit, params.Offset,
	)
	if err != nil {
		return nil, fmt.Errorf("list ops runs: %w", err)
	}

	defer func() { _ = rows.Close() }()

	var runs []OpsHistory

	for rows.Next() {
		var row sqlcgen.OpsHistory

		scanErr := rows.Scan(
			&row.ID, &row.RunID, &row.JobName, &row.JobType, &row.Trigger,
			&row.Actor, &row.Status, &row.DryRun,
			&row.StartedAt, &row.EndedAt, &row.SummaryJson, &row.DetailJson,
		)
		if scanErr != nil {
			return nil, fmt.Errorf("scan ops run: %w", scanErr)
		}

		var run OpsHistory

		run, err = opsHistoryFromRow(&row)
		if err != nil {
			return nil, err
		}

		runs = append(runs, run)
	}

	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("iterate ops runs: %w", err)
	}

	return runs, nil
}

// CountOpsRuns returns the total number of run reports matching the given filters.
func (qrs *Queries) CountOpsRuns(
	ctx context.Context,
	params *OpsHistoryFilterParams,
) (int64, error) {
	count, err := qrs.generated.CountOpsRuns(ctx, sqlcgen.CountOpsRunsParams{
		JobName: toNullString(params.JobName),
		JobType: toNullString(params.JobType),
		Status:  toNullString(params.Status),
		Since:   nullTimeString(params.Since),
	})
	if err != nil {
		return 0, fmt.Errorf("count ops runs: %w", err)
	}

	return count, nil
}

// LatestOpsRunPerJob returns the most recent run report for every job that has run at least once.
func (qrs *Queries) LatestOpsRunPerJob(ctx context.Context) ([]OpsHistory, error) {
	rows, err := qrs.generated.LatestOpsRunPerJob(ctx)
	if err != nil {
		return nil, fmt.Errorf("latest ops run per job: %w", err)
	}

	runs := make([]OpsHistory, 0, len(rows))

	for idx := range rows {
		var run OpsHistory

		run, err = opsHistoryFromRow(&rows[idx])
		if err != nil {
			return nil, err
		}

		runs = append(runs, run)
	}

	return runs, nil
}

// DeleteStaleOpsRuns deletes terminal (non-running) run reports started before cutoff.
func (qrs *Queries) DeleteStaleOpsRuns(ctx context.Context, cutoff time.Time) error {
	err := qrs.generated.DeleteStaleOpsRuns(ctx, cutoff.UTC().Format(time.RFC3339))
	if err != nil {
		return fmt.Errorf("delete stale ops runs: %w", err)
	}

	return nil
}

// MarkOrphanedOpsRuns marks any run left in "running" status (e.g. after a controller crash) as
// failed. Call once at startup before the scheduler resumes dispatching.
func (qrs *Queries) MarkOrphanedOpsRuns(ctx context.Context, endedAt time.Time) error {
	err := qrs.generated.MarkOrphanedOpsRuns(ctx, nullTimeString(endedAt))
	if err != nil {
		return fmt.Errorf("mark orphaned ops runs: %w", err)
	}

	return nil
}

func opsHistoryFromRow(row *sqlcgen.OpsHistory) (OpsHistory, error) {
	startedAt, err := time.Parse(time.RFC3339, row.StartedAt)
	if err != nil {
		return OpsHistory{}, fmt.Errorf("parse started_at %q: %w", row.StartedAt, err)
	}

	run := OpsHistory{
		ID:          row.ID,
		RunID:       row.RunID,
		JobName:     row.JobName,
		JobType:     row.JobType,
		Trigger:     row.Trigger,
		Actor:       row.Actor,
		Status:      row.Status,
		DryRun:      row.DryRun != 0,
		StartedAt:   startedAt,
		SummaryJSON: row.SummaryJson,
		DetailJSON:  row.DetailJson,
	}

	if row.EndedAt.Valid {
		var endedAt time.Time

		endedAt, err = time.Parse(time.RFC3339, row.EndedAt.String)
		if err != nil {
			return OpsHistory{}, fmt.Errorf("parse ended_at %q: %w", row.EndedAt.String, err)
		}

		run.EndedAt = sql.NullTime{Time: endedAt, Valid: true}
	}

	return run, nil
}

// LatestOpsRunByJobType returns the most recent run of one job type, whatever its outcome, or
// sql.ErrNoRows when that job has never run. A failed scan is as much an answer as a successful
// one: the controller-status endpoint reports what happened last, not what went well last.
func (qrs *Queries) LatestOpsRunByJobType(ctx context.Context, jobType string) (OpsHistory, error) {
	row, err := qrs.generated.LatestOpsRunByJobType(ctx, jobType)
	if err != nil {
		return OpsHistory{}, fmt.Errorf("latest %q run: %w", jobType, err)
	}

	return opsHistoryFromRow(&row)
}
