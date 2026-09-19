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

--  This file is part of Runhold.
--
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

-- name: InsertAuditEvent :exec
INSERT INTO audit_events (
    operation_id, run_id, trigger, actor, target_type, target_id, target_name,
    node_id, action, prev_state, result, error_details, started_at, ended_at, outcome
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: ListAuditEvents :many
SELECT id, operation_id, trigger, actor, target_type, target_id, target_name,
       node_id, action, prev_state, result, error_details, started_at, ended_at, run_id,
       outcome
FROM audit_events
ORDER BY started_at DESC
LIMIT ? OFFSET ?;

-- name: CountAuditEventsFiltered :one
SELECT COUNT(*) FROM audit_events
WHERE (sqlc.narg('actor') IS NULL OR actor = sqlc.narg('actor'))
  AND (sqlc.narg('target_type') IS NULL OR target_type = sqlc.narg('target_type'))
  AND (sqlc.narg('target_id') IS NULL OR target_id = sqlc.narg('target_id'))
  AND (sqlc.narg('action') IS NULL OR action = sqlc.narg('action'))
  AND (sqlc.narg('result') IS NULL OR result = sqlc.narg('result'))
  AND (sqlc.narg('run_id') IS NULL OR run_id = sqlc.narg('run_id'))
  AND (sqlc.narg('trigger') IS NULL OR trigger = sqlc.narg('trigger'))
  AND (sqlc.narg('node_id') IS NULL OR node_id = sqlc.narg('node_id'))
  AND (sqlc.narg('since') IS NULL OR started_at >= sqlc.narg('since'))
  AND (sqlc.narg('until') IS NULL OR started_at <= sqlc.narg('until'));

-- name: GetAuditEventByOperationID :one
SELECT id, operation_id, trigger, actor, target_type, target_id, target_name,
       node_id, action, prev_state, result, error_details, started_at, ended_at, run_id,
       outcome
FROM audit_events
WHERE operation_id = ?
LIMIT 1;

-- name: GetLastAuditEventForTarget :one
-- The most recent audit event recorded about one target. It says whether the record already tells
-- the same story about this target, which is what keeps a condition that persists across every scan
-- tick (a 401, a pinned tag) from writing one row per tick. Ordered by id as well as by time,
-- because started_at is second-resolution.
SELECT action, outcome FROM audit_events
WHERE target_type = ? AND target_id = ?
ORDER BY started_at DESC, id DESC
LIMIT 1;

-- name: CountAuditEventFacets :many
-- One grouped count per filter-bar facet, each with every filter applied except its own, so a
-- count is what the list would show if that value were chosen. One statement so the five scans
-- share a round trip.
SELECT 'target_type' AS facet, target_type AS value, COUNT(*) AS count FROM audit_events
WHERE (sqlc.narg('actor') IS NULL OR actor = sqlc.narg('actor'))
  AND (sqlc.narg('target_id') IS NULL OR target_id = sqlc.narg('target_id'))
  AND (sqlc.narg('action') IS NULL OR action = sqlc.narg('action'))
  AND (sqlc.narg('result') IS NULL OR result = sqlc.narg('result'))
  AND (sqlc.narg('run_id') IS NULL OR run_id = sqlc.narg('run_id'))
  AND (sqlc.narg('trigger') IS NULL OR trigger = sqlc.narg('trigger'))
  AND (sqlc.narg('node_id') IS NULL OR node_id = sqlc.narg('node_id'))
  AND (sqlc.narg('since') IS NULL OR started_at >= sqlc.narg('since'))
  AND (sqlc.narg('until') IS NULL OR started_at <= sqlc.narg('until'))
GROUP BY target_type
UNION ALL
SELECT 'node_id' AS facet, node_id AS value, COUNT(*) AS count FROM audit_events
WHERE node_id IS NOT NULL AND node_id != ''
  AND (sqlc.narg('actor') IS NULL OR actor = sqlc.narg('actor'))
  AND (sqlc.narg('target_type') IS NULL OR target_type = sqlc.narg('target_type'))
  AND (sqlc.narg('target_id') IS NULL OR target_id = sqlc.narg('target_id'))
  AND (sqlc.narg('action') IS NULL OR action = sqlc.narg('action'))
  AND (sqlc.narg('result') IS NULL OR result = sqlc.narg('result'))
  AND (sqlc.narg('run_id') IS NULL OR run_id = sqlc.narg('run_id'))
  AND (sqlc.narg('trigger') IS NULL OR trigger = sqlc.narg('trigger'))
  AND (sqlc.narg('since') IS NULL OR started_at >= sqlc.narg('since'))
  AND (sqlc.narg('until') IS NULL OR started_at <= sqlc.narg('until'))
GROUP BY node_id
UNION ALL
SELECT 'action' AS facet, action AS value, COUNT(*) AS count FROM audit_events
WHERE (sqlc.narg('actor') IS NULL OR actor = sqlc.narg('actor'))
  AND (sqlc.narg('target_type') IS NULL OR target_type = sqlc.narg('target_type'))
  AND (sqlc.narg('target_id') IS NULL OR target_id = sqlc.narg('target_id'))
  AND (sqlc.narg('result') IS NULL OR result = sqlc.narg('result'))
  AND (sqlc.narg('run_id') IS NULL OR run_id = sqlc.narg('run_id'))
  AND (sqlc.narg('trigger') IS NULL OR trigger = sqlc.narg('trigger'))
  AND (sqlc.narg('node_id') IS NULL OR node_id = sqlc.narg('node_id'))
  AND (sqlc.narg('since') IS NULL OR started_at >= sqlc.narg('since'))
  AND (sqlc.narg('until') IS NULL OR started_at <= sqlc.narg('until'))
GROUP BY action
UNION ALL
SELECT 'result' AS facet, result AS value, COUNT(*) AS count FROM audit_events
WHERE (sqlc.narg('actor') IS NULL OR actor = sqlc.narg('actor'))
  AND (sqlc.narg('target_type') IS NULL OR target_type = sqlc.narg('target_type'))
  AND (sqlc.narg('target_id') IS NULL OR target_id = sqlc.narg('target_id'))
  AND (sqlc.narg('action') IS NULL OR action = sqlc.narg('action'))
  AND (sqlc.narg('run_id') IS NULL OR run_id = sqlc.narg('run_id'))
  AND (sqlc.narg('trigger') IS NULL OR trigger = sqlc.narg('trigger'))
  AND (sqlc.narg('node_id') IS NULL OR node_id = sqlc.narg('node_id'))
  AND (sqlc.narg('since') IS NULL OR started_at >= sqlc.narg('since'))
  AND (sqlc.narg('until') IS NULL OR started_at <= sqlc.narg('until'))
GROUP BY result
UNION ALL
SELECT 'trigger' AS facet, trigger AS value, COUNT(*) AS count FROM audit_events
WHERE (sqlc.narg('actor') IS NULL OR actor = sqlc.narg('actor'))
  AND (sqlc.narg('target_type') IS NULL OR target_type = sqlc.narg('target_type'))
  AND (sqlc.narg('target_id') IS NULL OR target_id = sqlc.narg('target_id'))
  AND (sqlc.narg('action') IS NULL OR action = sqlc.narg('action'))
  AND (sqlc.narg('result') IS NULL OR result = sqlc.narg('result'))
  AND (sqlc.narg('run_id') IS NULL OR run_id = sqlc.narg('run_id'))
  AND (sqlc.narg('node_id') IS NULL OR node_id = sqlc.narg('node_id'))
  AND (sqlc.narg('since') IS NULL OR started_at >= sqlc.narg('since'))
  AND (sqlc.narg('until') IS NULL OR started_at <= sqlc.narg('until'))
GROUP BY trigger;

-- name: ListAuditLastActionByTarget :many
-- The most recent audit event per workload-relevant target, for the Workloads "Last action" sort.
-- started_at is RFC3339 UTC text, so MAX compares chronologically.
SELECT target_type, target_id, CAST(MAX(started_at) AS TEXT) AS last_action_at
FROM audit_events
WHERE target_type IN ('service', 'container', 'compose_service')
GROUP BY target_type, target_id;
