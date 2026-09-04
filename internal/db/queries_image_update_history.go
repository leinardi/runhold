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
	ID string
	// TargetType, TargetID and TargetName are the run's target identity, the same triple the audit
	// log names its subject with. A Swarm service and a Compose workload are both refresh targets
	// and only one of them has a service ID, so the identity is generic rather than Swarm-shaped.
	TargetType    string
	TargetID      string
	TargetName    sql.NullString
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
		TargetType:    params.TargetType,
		TargetID:      params.TargetID,
		TargetName:    params.TargetName,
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

// ListImageUpdateRunsByTarget returns the 100 most recent refresh runs for one target.
//
// Both halves of the identity are required: a Compose project and a Swarm service that happen to
// share an ID are different targets, and one history view holding both would attribute one
// workload's refreshes to the other.
func (qrs *Queries) ListImageUpdateRunsByTarget(
	ctx context.Context,
	targetType, targetID string,
) ([]ImageUpdateHistory, error) {
	rows, err := qrs.generated.ListImageUpdateRunsByTarget(
		ctx,
		sqlcgen.ListImageUpdateRunsByTargetParams{TargetType: targetType, TargetID: targetID},
	)
	if err != nil {
		return nil, fmt.Errorf("list image update runs for %s %q: %w", targetType, targetID, err)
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

// LastAppliedRefresh is when one refresh target last had a refresh actually land.
type LastAppliedRefresh struct {
	TargetType string
	TargetID   string
	// LastAppliedAt is the started_at of the most recent applied run, in Unix seconds — the same
	// clock ImageUpdateHistory.StartedAt uses, so the two are directly comparable.
	LastAppliedAt int64
}

// LatestAppliedImageUpdateRunPerTarget returns the most recent applied refresh for every target
// that has ever had one. It is what lets a reader tell a failure that is still the current state of
// a target from one a later successful refresh has already resolved.
func (qrs *Queries) LatestAppliedImageUpdateRunPerTarget(
	ctx context.Context,
) ([]LastAppliedRefresh, error) {
	rows, err := qrs.generated.LatestAppliedImageUpdateRunPerTarget(ctx)
	if err != nil {
		return nil, fmt.Errorf("list latest applied image update runs: %w", err)
	}

	result := make([]LastAppliedRefresh, 0, len(rows))

	for idx := range rows {
		result = append(result, LastAppliedRefresh{
			TargetType:    rows[idx].TargetType,
			TargetID:      rows[idx].TargetID,
			LastAppliedAt: rows[idx].LastAppliedAt,
		})
	}

	return result, nil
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
		TargetType:    row.TargetType,
		TargetID:      row.TargetID,
		TargetName:    row.TargetName,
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
