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

// UpsertImageCheckParams holds the parameters for UpsertImageCheck.
type UpsertImageCheckParams struct {
	ImageRef      string
	Platform      string
	RemoteDigest  sql.NullString
	IndexDigest   sql.NullString
	FailureClass  sql.NullString
	FailureDetail sql.NullString
	LastCheckAt   int64 // Unix seconds
	LastSuccessAt sql.NullInt64
}

// UpsertImageCheck inserts or updates an image_checks row keyed by (image_ref, platform).
func (qrs *Queries) UpsertImageCheck(ctx context.Context, params *UpsertImageCheckParams) error {
	err := qrs.generated.UpsertImageCheck(ctx, sqlcgen.UpsertImageCheckParams{
		ImageRef:      params.ImageRef,
		Platform:      params.Platform,
		RemoteDigest:  params.RemoteDigest,
		IndexDigest:   params.IndexDigest,
		FailureClass:  params.FailureClass,
		FailureDetail: params.FailureDetail,
		LastCheckAt:   params.LastCheckAt,
		LastSuccessAt: params.LastSuccessAt,
	})
	if err != nil {
		return fmt.Errorf("upsert image check %q/%q: %w", params.ImageRef, params.Platform, err)
	}

	return nil
}

// GetImageCheck returns the image_checks row for the given (image_ref, platform), or
// sql.ErrNoRows if no check has been recorded yet.
func (qrs *Queries) GetImageCheck(
	ctx context.Context,
	imageRef, platform string,
) (*ImageCheck, error) {
	row, err := qrs.generated.GetImageCheck(ctx, sqlcgen.GetImageCheckParams{
		ImageRef: imageRef,
		Platform: platform,
	})
	if err != nil {
		return nil, fmt.Errorf("get image check %q/%q: %w", imageRef, platform, err)
	}

	result := imageCheckFromRow(&row)

	return &result, nil
}

// ListImageChecks returns all image_checks rows ordered by image_ref, platform.
func (qrs *Queries) ListImageChecks(ctx context.Context) ([]ImageCheck, error) {
	rows, err := qrs.generated.ListImageChecks(ctx)
	if err != nil {
		return nil, fmt.Errorf("list image checks: %w", err)
	}

	checks := make([]ImageCheck, 0, len(rows))

	for idx := range rows {
		checks = append(checks, imageCheckFromRow(&rows[idx]))
	}

	return checks, nil
}

// DeleteStaleImageChecks removes image_checks rows whose last_check_at is before the
// given Unix timestamp.
func (qrs *Queries) DeleteStaleImageChecks(ctx context.Context, olderThan int64) error {
	err := qrs.generated.DeleteStaleImageChecks(ctx, olderThan)
	if err != nil {
		return fmt.Errorf("delete stale image checks: %w", err)
	}

	return nil
}

func imageCheckFromRow(row *sqlcgen.ImageCheck) ImageCheck {
	return ImageCheck{
		ImageRef:      row.ImageRef,
		Platform:      row.Platform,
		RemoteDigest:  row.RemoteDigest,
		IndexDigest:   row.IndexDigest,
		FailureClass:  row.FailureClass,
		FailureDetail: row.FailureDetail,
		LastCheckAt:   row.LastCheckAt,
		LastSuccessAt: row.LastSuccessAt,
	}
}
