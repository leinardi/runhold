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

-- name: InsertImageUpdateRun :exec
INSERT INTO image_update_history (
    id, target_type, target_id, target_name, image_ref, old_digest, new_digest,
    outcome, failure_class, failure_detail, actor, started_at, finished_at
) VALUES (
    ?, ?, ?, ?, ?, ?, ?,
    ?, ?, ?, ?, ?, ?
);

-- name: ListImageUpdateRunsByTarget :many
-- Both halves of the identity, never the ID alone: a Compose project and a Swarm service that
-- happen to share an ID are different targets, and a history view mixing them would attribute one
-- workload's refreshes to another.
SELECT * FROM image_update_history
WHERE target_type = ? AND target_id = ?
ORDER BY started_at DESC
LIMIT 100;

-- name: ListImageUpdateRunCandidates :many
-- The runs that may belong to one image: every reference containing the given needle, the last
-- segment of the image's repository. One image is every spelling of its base reference, which SQL
-- cannot compute (a short name, a digest suffix that changed with each refresh), so the caller keeps
-- the rows whose base reference is the image's. instr rather than LIKE: an image name's underscore
-- is a LIKE wildcard. Read one page at a time, so a lookup holds a page in memory however long the
-- table grows.
SELECT * FROM image_update_history
WHERE instr(image_ref, sqlc.arg(needle)) > 0
ORDER BY started_at DESC, id DESC
LIMIT sqlc.arg(page_size) OFFSET sqlc.arg(page_offset);

-- name: ListRecentFailedImageUpdateRuns :many
-- `partial` and `timeout` belong here with `failed`: this is what the dashboard and the problems
-- feed read as "refreshes that need looking at", and a run that half-landed or that Runhold could
-- not account for needs looking at more than one that cleanly failed, not less.
SELECT * FROM image_update_history
WHERE outcome IN ('failed', 'partial', 'timeout')
ORDER BY started_at DESC
LIMIT ?;

-- name: LatestAppliedImageUpdateRunPerTarget :many
-- When each target last had a refresh actually land. This is what resolves a recorded failure: a
-- later applied run for the same target means the problem the failure describes is over, and a
-- feed that could not see that would keep every historical failure on the dashboard forever.
--
-- Keyed on both halves of the identity for the same reason ListImageUpdateRunsByTarget is: a
-- Compose project and a Swarm service sharing an ID are different targets, and one target's
-- successful refresh must not resolve the other's failure.
-- The CAST is what gives last_applied_at a Go type: sqlc cannot infer one through MAX(), and an
-- untyped column is generated as interface{}, which every caller would then have to type-assert.
SELECT target_type, target_id, CAST(MAX(started_at) AS INTEGER) AS last_applied_at
FROM image_update_history
WHERE outcome = 'applied'
GROUP BY target_type, target_id;
