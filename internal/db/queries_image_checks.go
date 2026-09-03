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
	// Anonymous is only applied when RemoteDigest is set (a successful check); see
	// image_checks.sql. Leave false on a failed check — the stored value stays untouched.
	Anonymous bool
	// SizeBytes is the download size the registry declares for this platform: the config blob plus
	// every layer. Invalid means this check did not establish one, and what the row then keeps
	// depends on whether the image changed: the stored size survives a failed check and a
	// successful one on an unchanged digest, and is cleared when a successful check reports a
	// different digest, whose weight the stored number no longer describes. See image_checks.sql.
	SizeBytes sql.NullInt64
}

// UpsertImageCheck inserts or updates an image_checks row keyed by (image_ref, platform).
func (qrs *Queries) UpsertImageCheck(ctx context.Context, params *UpsertImageCheckParams) error {
	anonymous := int64(0)
	if params.Anonymous {
		anonymous = 1
	}

	err := qrs.generated.UpsertImageCheck(ctx, sqlcgen.UpsertImageCheckParams{
		ImageRef:      params.ImageRef,
		Platform:      params.Platform,
		RemoteDigest:  params.RemoteDigest,
		IndexDigest:   params.IndexDigest,
		FailureClass:  params.FailureClass,
		FailureDetail: params.FailureDetail,
		LastCheckAt:   params.LastCheckAt,
		LastSuccessAt: params.LastSuccessAt,
		Anonymous:     anonymous,
		SizeBytes:     params.SizeBytes,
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

// ListImageChecksForRef returns every platform row persisted under the given resolved reference.
func (qrs *Queries) ListImageChecksForRef(
	ctx context.Context,
	imageRef string,
) ([]ImageCheck, error) {
	rows, err := qrs.generated.ListImageChecksForRef(ctx, imageRef)
	if err != nil {
		return nil, fmt.Errorf("list image checks for ref %q: %w", imageRef, err)
	}

	checks := make([]ImageCheck, 0, len(rows))

	for idx := range rows {
		checks = append(checks, imageCheckFromRow(&rows[idx]))
	}

	return checks, nil
}

// DeleteImageCheck removes a single image_checks row keyed by (image_ref, platform).
func (qrs *Queries) DeleteImageCheck(ctx context.Context, imageRef, platform string) error {
	err := qrs.generated.DeleteImageCheck(ctx, sqlcgen.DeleteImageCheckParams{
		ImageRef: imageRef,
		Platform: platform,
	})
	if err != nil {
		return fmt.Errorf("delete image check %q/%q: %w", imageRef, platform, err)
	}

	return nil
}

// DeleteImageCheckIfNotRefreshed removes a single image_checks row only when its last_check_at is
// still older than notRefreshedSince, so a row a concurrent check refreshed after the caller
// decided it was obsolete is left alone. Deleting nothing is a success, not an error: the row
// having been refreshed is the expected outcome of losing that race.
func (qrs *Queries) DeleteImageCheckIfNotRefreshed(
	ctx context.Context,
	imageRef, platform string,
	notRefreshedSince int64,
) error {
	err := qrs.generated.DeleteImageCheckIfNotRefreshed(
		ctx,
		sqlcgen.DeleteImageCheckIfNotRefreshedParams{
			ImageRef:    imageRef,
			Platform:    platform,
			LastCheckAt: notRefreshedSince,
		},
	)
	if err != nil {
		return fmt.Errorf("delete image check %q/%q if not refreshed: %w", imageRef, platform, err)
	}

	return nil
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
		Anonymous:     row.Anonymous != 0,
		SizeBytes:     row.SizeBytes,
	}
}
