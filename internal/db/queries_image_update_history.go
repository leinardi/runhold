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

	"github.com/leinardi/runhold/internal/db/sqlcgen"
)

// InsertImageUpdateRunParams holds the parameters for InsertImageUpdateRun.
type InsertImageUpdateRunParams struct {
	ID            string
	ServiceID     string
	ImageRef      string
	OldDigest     sql.NullString
	NewDigest     sql.NullString
	Outcome       string
	FailureClass  sql.NullString
	FailureDetail sql.NullString
	Actor         string
	StartedAt     int64
	FinishedAt    sql.NullInt64
}

// InsertImageUpdateRun records a single digest-refresh attempt.
func (qrs *Queries) InsertImageUpdateRun(
	ctx context.Context,
	params *InsertImageUpdateRunParams,
) error {
	err := qrs.generated.InsertImageUpdateRun(ctx, sqlcgen.InsertImageUpdateRunParams{
		ID:            params.ID,
		ServiceID:     params.ServiceID,
		ImageRef:      params.ImageRef,
		OldDigest:     params.OldDigest,
		NewDigest:     params.NewDigest,
		Outcome:       params.Outcome,
		FailureClass:  params.FailureClass,
		FailureDetail: params.FailureDetail,
		Actor:         params.Actor,
		StartedAt:     params.StartedAt,
		FinishedAt:    params.FinishedAt,
	})
	if err != nil {
		return fmt.Errorf("insert image update run %q: %w", params.ID, err)
	}

	return nil
}

// ListImageUpdateRunsByService returns the 100 most recent refresh runs for a service.
func (qrs *Queries) ListImageUpdateRunsByService(
	ctx context.Context,
	serviceID string,
) ([]ImageUpdateHistory, error) {
	rows, err := qrs.generated.ListImageUpdateRunsByService(ctx, serviceID)
	if err != nil {
		return nil, fmt.Errorf("list image update runs for service %q: %w", serviceID, err)
	}

	return imageUpdateHistoryFromRows(rows), nil
}

// ListImageUpdateRunsByImage returns the 100 most recent refresh runs for an image reference.
func (qrs *Queries) ListImageUpdateRunsByImage(
	ctx context.Context,
	imageRef string,
) ([]ImageUpdateHistory, error) {
	rows, err := qrs.generated.ListImageUpdateRunsByImage(ctx, imageRef)
	if err != nil {
		return nil, fmt.Errorf("list image update runs for image %q: %w", imageRef, err)
	}

	return imageUpdateHistoryFromRows(rows), nil
}

// ListRecentFailedImageUpdateRuns returns the most recent failed refresh runs across all services.
func (qrs *Queries) ListRecentFailedImageUpdateRuns(
	ctx context.Context,
	limit int64,
) ([]ImageUpdateHistory, error) {
	rows, err := qrs.generated.ListRecentFailedImageUpdateRuns(ctx, limit)
	if err != nil {
		return nil, fmt.Errorf("list recent failed image update runs: %w", err)
	}

	return imageUpdateHistoryFromRows(rows), nil
}

// GetImageUpdateRun returns a single refresh-run record by ID.
func (qrs *Queries) GetImageUpdateRun(
	ctx context.Context,
	runID string,
) (*ImageUpdateHistory, error) {
	row, err := qrs.generated.GetImageUpdateRun(ctx, runID)
	if err != nil {
		return nil, fmt.Errorf("get image update run %q: %w", runID, err)
	}

	result := imageUpdateHistoryFromRow(&row)

	return &result, nil
}

func imageUpdateHistoryFromRows(rows []sqlcgen.ImageUpdateHistory) []ImageUpdateHistory {
	result := make([]ImageUpdateHistory, 0, len(rows))

	for idx := range rows {
		result = append(result, imageUpdateHistoryFromRow(&rows[idx]))
	}

	return result
}

func imageUpdateHistoryFromRow(row *sqlcgen.ImageUpdateHistory) ImageUpdateHistory {
	return ImageUpdateHistory{
		ID:            row.ID,
		ServiceID:     row.ServiceID,
		ImageRef:      row.ImageRef,
		OldDigest:     row.OldDigest,
		NewDigest:     row.NewDigest,
		Outcome:       row.Outcome,
		FailureClass:  row.FailureClass,
		FailureDetail: row.FailureDetail,
		Actor:         row.Actor,
		StartedAt:     row.StartedAt,
		FinishedAt:    row.FinishedAt,
	}
}
