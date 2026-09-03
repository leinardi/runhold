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

-- name: InsertOpsRun :exec
INSERT INTO ops_history (
    run_id, job_name, job_type, trigger, actor, status, dry_run, started_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?);

-- name: FinishOpsRun :exec
UPDATE ops_history
SET status = ?, ended_at = ?, summary_json = ?, detail_json = ?
WHERE run_id = ?;

-- name: GetOpsRunByRunID :one
SELECT id, run_id, job_name, job_type, trigger, actor, status, dry_run,
       started_at, ended_at, summary_json, detail_json
FROM ops_history
WHERE run_id = ?
LIMIT 1;

-- ListOpsRuns is hand-written in queries_ops_history.go using the double-pass
-- (? IS NULL OR col = ?) pattern: sqlc cannot generate this correctly for SQLite when
-- LIMIT/OFFSET are combined with sqlc.narg() filters (see auditListFilteredSQL in queries.go
-- for the same issue and fix).

-- name: CountOpsRuns :one
SELECT COUNT(*) FROM ops_history
WHERE (sqlc.narg('job_name') IS NULL OR job_name = sqlc.narg('job_name'))
  AND (sqlc.narg('job_type') IS NULL OR job_type = sqlc.narg('job_type'))
  AND (sqlc.narg('status') IS NULL OR status = sqlc.narg('status'))
  AND (sqlc.narg('since') IS NULL OR started_at >= sqlc.narg('since'));

-- name: LatestOpsRunPerJob :many
SELECT id, run_id, job_name, job_type, trigger, actor, status, dry_run,
       started_at, ended_at, summary_json, detail_json
FROM ops_history o
WHERE o.id = (SELECT MAX(id) FROM ops_history WHERE job_name = o.job_name);

-- name: DeleteStaleOpsRuns :exec
DELETE FROM ops_history WHERE started_at < ? AND status != 'running';

-- name: MarkOrphanedOpsRuns :exec
UPDATE ops_history SET status = 'failed', ended_at = ? WHERE status = 'running';

-- name: LatestOpsRunByJobType :one
-- The most recent run of one job type, whatever its outcome. The controller-status endpoint reports
-- the last scan, and a failed scan is as much an answer as a successful one.
SELECT id, run_id, job_name, job_type, trigger, actor, status, dry_run,
       started_at, ended_at, summary_json, detail_json
FROM ops_history
WHERE job_type = ?
ORDER BY id DESC
LIMIT 1;
