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

// UpsertImageTagListParams holds the parameters for UpsertImageTagList.
type UpsertImageTagListParams struct {
	Repository string
	// TagsJson is the complete tag list as a JSON array. Leave it invalid on a
	// failed fetch: the previously stored list is kept rather than replaced with
	// nothing, since a stale list still supports detection while an empty one
	// would report that every repository suddenly has nothing newer.
	TagsJson      sql.NullString
	FetchedAt     int64 // Unix seconds
	LastSuccessAt sql.NullInt64
	FailureClass  sql.NullString
	FailureDetail sql.NullString
	NextAttemptAt sql.NullInt64
}

// UpsertImageTagList inserts or updates the cached tag list for one repository.
func (qrs *Queries) UpsertImageTagList(
	ctx context.Context,
	params *UpsertImageTagListParams,
) error {
	err := qrs.generated.UpsertImageTagList(ctx, sqlcgen.UpsertImageTagListParams{
		Repository:    params.Repository,
		TagsJson:      params.TagsJson,
		FetchedAt:     params.FetchedAt,
		LastSuccessAt: params.LastSuccessAt,
		FailureClass:  params.FailureClass,
		FailureDetail: params.FailureDetail,
		NextAttemptAt: params.NextAttemptAt,
	})
	if err != nil {
		return fmt.Errorf("upsert image tag list %q: %w", params.Repository, err)
	}

	return nil
}

// GetImageTagList returns the cached tag list for a repository, or sql.ErrNoRows
// when none has been fetched yet.
func (qrs *Queries) GetImageTagList(ctx context.Context, repository string) (*ImageTagList, error) {
	row, err := qrs.generated.GetImageTagList(ctx, repository)
	if err != nil {
		return nil, fmt.Errorf("get image tag list %q: %w", repository, err)
	}

	result := imageTagListFromRow(&row)

	return &result, nil
}

// ListImageTagLists returns every cached tag list, ordered by repository.
func (qrs *Queries) ListImageTagLists(ctx context.Context) ([]ImageTagList, error) {
	rows, err := qrs.generated.ListImageTagLists(ctx)
	if err != nil {
		return nil, fmt.Errorf("list image tag lists: %w", err)
	}

	lists := make([]ImageTagList, 0, len(rows))

	for idx := range rows {
		lists = append(lists, imageTagListFromRow(&rows[idx]))
	}

	return lists, nil
}

func imageTagListFromRow(row *sqlcgen.ImageTagList) ImageTagList {
	return ImageTagList{
		Repository:    row.Repository,
		TagsJson:      row.TagsJson,
		FetchedAt:     row.FetchedAt,
		LastSuccessAt: row.LastSuccessAt,
		FailureClass:  row.FailureClass,
		FailureDetail: row.FailureDetail,
		NextAttemptAt: row.NextAttemptAt,
	}
}
