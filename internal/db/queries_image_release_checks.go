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

// Release-notification kinds, as stored in the delivery watermark columns.
const (
	// ReleaseKindMajor marks the newest major that was actually delivered.
	ReleaseKindMajor = "major"
	// ReleaseKindMinorPatch marks the newest minor or patch that was delivered.
	// The two share one watermark because they share one notification event.
	ReleaseKindMinorPatch = "minor_patch"
)

// UpsertImageReleaseCheckParams holds the detection half of an image_release_checks row.
// The delivery watermark is deliberately absent: it belongs to the notifier, and
// only a delivered notification may advance it (D6).
type UpsertImageReleaseCheckParams struct {
	ImageRef       string
	Repository     string
	RunningTag     string
	Status         string
	LatestPatch    sql.NullString
	LatestMinor    sql.NullString
	LatestMajor    sql.NullString
	CandidatesJSON string
	CheckedAt      int64 // Unix seconds
	LastSuccessAt  sql.NullInt64
	FailureClass   sql.NullString
	FailureDetail  sql.NullString
}

// UpsertImageReleaseCheck records what release detection found for one reference.
func (qrs *Queries) UpsertImageReleaseCheck(
	ctx context.Context,
	params *UpsertImageReleaseCheckParams,
) error {
	err := qrs.generated.UpsertImageReleaseCheck(ctx, sqlcgen.UpsertImageReleaseCheckParams{
		ImageRef:       params.ImageRef,
		Repository:     params.Repository,
		RunningTag:     params.RunningTag,
		Status:         params.Status,
		LatestPatch:    params.LatestPatch,
		LatestMinor:    params.LatestMinor,
		LatestMajor:    params.LatestMajor,
		CandidatesJson: params.CandidatesJSON,
		CheckedAt:      params.CheckedAt,
		LastSuccessAt:  params.LastSuccessAt,
		FailureClass:   params.FailureClass,
		FailureDetail:  params.FailureDetail,
	})
	if err != nil {
		return fmt.Errorf("upsert image release check %q: %w", params.ImageRef, err)
	}

	return nil
}

// GetImageReleaseCheck returns the release row for one reference, or
// sql.ErrNoRows when release detection has not looked at it yet.
func (qrs *Queries) GetImageReleaseCheck(
	ctx context.Context,
	imageRef string,
) (*ImageReleaseCheck, error) {
	row, err := qrs.generated.GetImageReleaseCheck(ctx, imageRef)
	if err != nil {
		return nil, fmt.Errorf("get image release check %q: %w", imageRef, err)
	}

	result := imageReleaseCheckFromRow(&row)

	return &result, nil
}

// ListImageReleaseChecks returns every release row, ordered by reference.
func (qrs *Queries) ListImageReleaseChecks(ctx context.Context) ([]ImageReleaseCheck, error) {
	rows, err := qrs.generated.ListImageReleaseChecks(ctx)
	if err != nil {
		return nil, fmt.Errorf("list image release checks: %w", err)
	}

	return imageReleaseChecksFromRows(rows), nil
}

// ListImageReleaseChecksByRepository returns every release row that shares one repository.
func (qrs *Queries) ListImageReleaseChecksByRepository(
	ctx context.Context,
	repository string,
) ([]ImageReleaseCheck, error) {
	rows, err := qrs.generated.ListImageReleaseChecksByRepository(ctx, repository)
	if err != nil {
		return nil, fmt.Errorf("list image release checks for %q: %w", repository, err)
	}

	return imageReleaseChecksFromRows(rows), nil
}

// MarkImageReleaseNotified advances one delivery watermark to version.
//
// It is the notifier's statement, called only after a route matched and every
// resolved channel accepted the notification. kind selects which watermark
// moves: a delivered major says nothing about the minor/patch notification, and
// vice versa.
func (qrs *Queries) MarkImageReleaseNotified(
	ctx context.Context,
	imageRef, kind, version string,
) error {
	err := qrs.generated.MarkImageReleaseNotified(ctx, sqlcgen.MarkImageReleaseNotifiedParams{
		ImageRef: imageRef,
		Kind:     kind,
		Version:  sql.NullString{String: version, Valid: version != ""},
	})
	if err != nil {
		return fmt.Errorf("mark image release notified %q %s: %w", imageRef, kind, err)
	}

	return nil
}

// DeleteImageReleaseChecksNotIn removes the release rows of references that
// nothing runs any more.
//
// checkedBefore fences the delete against work that ran while the caller was
// deciding: only a row last checked before that instant is removed, so a
// targeted release check that wrote a row for a reference the caller's list
// predates keeps its answer. Pass the time reconciliation began.
func (qrs *Queries) DeleteImageReleaseChecksNotIn(
	ctx context.Context,
	trackedRefs []string,
	checkedBefore int64,
) error {
	stored, err := qrs.generated.ListImageReleaseCheckRefs(ctx)
	if err != nil {
		return fmt.Errorf("list image release check refs: %w", err)
	}

	tracked := make(map[string]struct{}, len(trackedRefs))
	for _, ref := range trackedRefs {
		tracked[ref] = struct{}{}
	}

	for _, ref := range stored {
		_, keep := tracked[ref]
		if keep {
			continue
		}

		err = qrs.generated.DeleteImageReleaseCheckIfNotCheckedSince(
			ctx,
			sqlcgen.DeleteImageReleaseCheckIfNotCheckedSinceParams{
				ImageRef:  ref,
				CheckedAt: checkedBefore,
			},
		)
		if err != nil {
			return fmt.Errorf("delete untracked image release check %q: %w", ref, err)
		}
	}

	return nil
}

func imageReleaseChecksFromRows(rows []sqlcgen.ImageReleaseCheck) []ImageReleaseCheck {
	checks := make([]ImageReleaseCheck, 0, len(rows))

	for idx := range rows {
		checks = append(checks, imageReleaseCheckFromRow(&rows[idx]))
	}

	return checks
}

func imageReleaseCheckFromRow(row *sqlcgen.ImageReleaseCheck) ImageReleaseCheck {
	return ImageReleaseCheck{
		ImageRef:           row.ImageRef,
		Repository:         row.Repository,
		RunningTag:         row.RunningTag,
		Status:             row.Status,
		LatestPatch:        row.LatestPatch,
		LatestMinor:        row.LatestMinor,
		LatestMajor:        row.LatestMajor,
		CandidatesJSON:     row.CandidatesJson,
		CheckedAt:          row.CheckedAt,
		LastSuccessAt:      row.LastSuccessAt,
		FailureClass:       row.FailureClass,
		FailureDetail:      row.FailureDetail,
		NotifiedMajor:      row.NotifiedMajor,
		NotifiedMinorPatch: row.NotifiedMinorPatch,
	}
}
