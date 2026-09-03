--  This file is part of Runhold.
--
--  Copyright (c) 2026 Roberto Leinardi
--
--  Runhold is free software: you can redistribute it and/or modify
--  it under the terms of the GNU General Public License as published by
--  the Free Software Foundation, either version 3 of the License, or
--  (at your option) any later version.
--
--  Runhold is distributed in the hope that it will be useful,
--  but WITHOUT ANY WARRANTY; without even the implied warranty of
--  MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
--  GNU General Public License for more details.
--
--  You should have received a copy of the GNU General Public License
--  along with Runhold.  If not, see <http://www.gnu.org/licenses/>.

-- name: UpsertImageTagList :exec
-- A failed fetch records the failure without discarding the last list that did arrive: a stale
-- answer still supports release detection, while an empty one would silently report that every
-- repository suddenly has nothing newer. tags_json and last_success_at therefore only ever
-- advance, mirroring image_checks.
INSERT INTO image_tag_lists (
    repository, tags_json, fetched_at, last_success_at,
    failure_class, failure_detail, next_attempt_at
) VALUES (
    ?, ?, ?, ?,
    ?, ?, ?
)
ON CONFLICT(repository) DO UPDATE SET
    tags_json       = COALESCE(excluded.tags_json, image_tag_lists.tags_json),
    fetched_at      = excluded.fetched_at,
    last_success_at = COALESCE(excluded.last_success_at, image_tag_lists.last_success_at),
    failure_class   = excluded.failure_class,
    failure_detail  = excluded.failure_detail,
    next_attempt_at = excluded.next_attempt_at;

-- name: GetImageTagList :one
SELECT * FROM image_tag_lists WHERE repository = ? LIMIT 1;

-- name: ListImageTagLists :many
SELECT * FROM image_tag_lists ORDER BY repository ASC;
