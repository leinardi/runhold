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
INSERT INTO image_checks (
    image_ref, platform, remote_digest, index_digest,
    failure_class, failure_detail, last_check_at, last_success_at
) VALUES (
    ?, ?, ?, ?,
    ?, ?, ?, ?
)
ON CONFLICT(image_ref, platform) DO UPDATE SET
    remote_digest   = COALESCE(excluded.remote_digest, image_checks.remote_digest),
    index_digest    = COALESCE(excluded.index_digest, image_checks.index_digest),
    failure_class   = excluded.failure_class,
    failure_detail  = excluded.failure_detail,
    last_check_at   = excluded.last_check_at,
    last_success_at = COALESCE(excluded.last_success_at, image_checks.last_success_at);

-- name: GetImageCheck :one
SELECT * FROM image_checks WHERE image_ref = ? AND platform = ? LIMIT 1;

-- name: ListImageChecks :many
SELECT * FROM image_checks ORDER BY last_check_at DESC, image_ref ASC, platform ASC;

-- name: DeleteStaleImageChecks :exec
DELETE FROM image_checks WHERE last_check_at < ?;
