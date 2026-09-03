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

-- name: UpsertImageReleaseCheck :exec
-- Detection state only. notified_major and notified_minor_patch are deliberately absent from both
-- the column list and the SET clause: the notifier owns them, and it advances them only after a
-- notification was actually delivered. A detection pass that also moved the watermark would drop
-- the notification it was supposed to trigger.
--
-- latest_* follow the new answer, including back to NULL: a failed pass records check-failed and
-- knows nothing about the latest release, and claiming the previous answer still holds would state
-- as current something Runhold could not verify. The watermark is untouched either way, so no
-- duplicate notification follows a recovery.
INSERT INTO image_release_checks (
    image_ref, repository, running_tag, status,
    latest_patch, latest_minor, latest_major, candidates_json,
    checked_at, last_success_at, failure_class, failure_detail
) VALUES (
    ?, ?, ?, ?,
    ?, ?, ?, ?,
    ?, ?, ?, ?
)
ON CONFLICT(image_ref) DO UPDATE SET
    repository      = excluded.repository,
    running_tag     = excluded.running_tag,
    status          = excluded.status,
    latest_patch    = excluded.latest_patch,
    latest_minor    = excluded.latest_minor,
    latest_major    = excluded.latest_major,
    candidates_json = excluded.candidates_json,
    checked_at      = excluded.checked_at,
    last_success_at = COALESCE(excluded.last_success_at, image_release_checks.last_success_at),
    failure_class   = excluded.failure_class,
    failure_detail  = excluded.failure_detail;

-- name: GetImageReleaseCheck :one
SELECT * FROM image_release_checks WHERE image_ref = ? LIMIT 1;

-- name: ListImageReleaseChecks :many
SELECT * FROM image_release_checks ORDER BY image_ref ASC;

-- name: ListImageReleaseChecksByRepository :many
SELECT * FROM image_release_checks WHERE repository = ? ORDER BY image_ref ASC;

-- name: MarkImageReleaseNotified :exec
-- The notifier's half of the table, and the only statement that writes it. One kind is marked per
-- call: a major notification says nothing about whether the minor/patch one was delivered.
UPDATE image_release_checks
SET notified_major = CASE
                         WHEN sqlc.arg(kind) = 'major' THEN sqlc.arg(version)
                         ELSE notified_major
                     END,
    notified_minor_patch = CASE
                               WHEN sqlc.arg(kind) = 'minor_patch' THEN sqlc.arg(version)
                               ELSE notified_minor_patch
                           END
WHERE image_ref = sqlc.arg(image_ref);

-- name: ListImageReleaseCheckRefs :many
-- The reference set, without the rows: reconciliation only needs to know which references exist.
SELECT image_ref FROM image_release_checks ORDER BY image_ref ASC;

-- name: DeleteImageReleaseCheckIfNotCheckedSince :exec
-- Removes one row only if nothing has re-checked it since the caller's reconciliation began.
-- Reconciliation decides what is untracked from a list it read earlier, so an unconditional delete
-- would race a targeted release check that ran in between and discard the answer it just wrote.
-- Same shape, and the same reason, as DeleteImageCheckIfNotRefreshed.
DELETE FROM image_release_checks
WHERE image_ref = ? AND checked_at < ?;
