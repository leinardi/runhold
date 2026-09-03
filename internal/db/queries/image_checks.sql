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

-- name: UpsertImageCheck :exec
-- anonymous is only meaningful on a successful check (remote_digest set): a failed check leaves
-- the previously recorded anonymous state untouched rather than overwriting it, mirroring how
-- last_success_at only ever advances on success.
INSERT INTO image_checks (
    image_ref, platform, remote_digest, index_digest,
    failure_class, failure_detail, last_check_at, last_success_at, anonymous, size_bytes
) VALUES (
    ?, ?, ?, ?,
    ?, ?, ?, ?, ?, ?
)
ON CONFLICT(image_ref, platform) DO UPDATE SET
    remote_digest   = COALESCE(excluded.remote_digest, image_checks.remote_digest),
    index_digest    = COALESCE(excluded.index_digest, image_checks.index_digest),
    -- The size stored here has to belong to the digest stored beside it, and a check that could
    -- not establish one says nothing about how big the image is. So the rule is about whether the
    -- image changed, not about whether this pass happened to measure it:
    --
    --   * A failed check keeps the stored size. Blanking the column on every transient registry
    --     error would leave it empty most of the time.
    --   * A check that measured a size stores it.
    --   * A successful check with no size keeps the stored one while the digest is unchanged: it
    --     is the same image, and only the measurement was missed. The extra per-platform manifest
    --     fetch an index costs is refused often enough (a deadline, a 429) that discarding a good
    --     answer here would make the size flap on exactly the slow hosts an operator is looking at.
    --   * A successful check with no size and a *different* digest clears it. This is a new image,
    --     and reporting a new digest beside the old one's weight is the time-shifted version of
    --     the mismatch this row exists to avoid.
    size_bytes      = CASE
                           WHEN excluded.remote_digest IS NULL THEN image_checks.size_bytes
                           WHEN excluded.size_bytes IS NOT NULL THEN excluded.size_bytes
                           WHEN excluded.remote_digest IS image_checks.remote_digest
                               THEN image_checks.size_bytes
                           ELSE NULL
                       END,
    failure_class   = excluded.failure_class,
    failure_detail  = excluded.failure_detail,
    last_check_at   = excluded.last_check_at,
    last_success_at = COALESCE(excluded.last_success_at, image_checks.last_success_at),
    anonymous       = CASE
                           WHEN excluded.remote_digest IS NOT NULL THEN excluded.anonymous
                           ELSE image_checks.anonymous
                       END;

-- name: GetImageCheck :one
SELECT * FROM image_checks WHERE image_ref = ? AND platform = ? LIMIT 1;

-- name: ListImageChecks :many
SELECT * FROM image_checks ORDER BY last_check_at DESC, image_ref ASC, platform ASC;

-- name: ListImageChecksForRef :many
SELECT * FROM image_checks WHERE image_ref = ?;

-- name: DeleteImageCheck :exec
DELETE FROM image_checks WHERE image_ref = ? AND platform = ?;

-- name: DeleteImageCheckIfNotRefreshed :exec
-- Deletes a platform row only if nothing has refreshed it since the caller's reconciliation
-- began. Platform reconciliation decides what is obsolete from a list it read earlier, so an
-- unconditional delete would race a check that refreshed the row in between and discard live
-- state; the last_check_at predicate makes that decision atomic with the delete itself.
DELETE FROM image_checks
WHERE image_ref = ? AND platform = ? AND last_check_at < ?;

-- name: DeleteStaleImageChecks :exec
DELETE FROM image_checks WHERE last_check_at < ?;
