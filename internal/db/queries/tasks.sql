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

-- name: UpsertTask :exec
INSERT INTO tasks (
    task_id, service_id, node_id, agent_id, slot, image_ref, image_digest,
    current_state, desired_state, error, exit_code, container_id, collected_at,
    created_at, started_at, finished_at
) VALUES (
    ?, ?, ?, ?, ?, ?, ?,
    ?, ?, ?, ?, ?, ?,
    ?, ?, ?
)
ON CONFLICT(task_id) DO UPDATE SET
    service_id    = excluded.service_id,
    node_id       = excluded.node_id,
    agent_id      = excluded.agent_id,
    slot          = excluded.slot,
    image_ref     = excluded.image_ref,
    image_digest  = excluded.image_digest,
    current_state = excluded.current_state,
    desired_state = excluded.desired_state,
    error         = excluded.error,
    exit_code     = excluded.exit_code,
    container_id  = excluded.container_id,
    collected_at  = excluded.collected_at,
    created_at    = excluded.created_at,
    started_at    = excluded.started_at,
    finished_at   = excluded.finished_at;

-- name: GetTaskByID :one
SELECT * FROM tasks WHERE task_id = ? LIMIT 1;

-- name: ListTasks :many
SELECT * FROM tasks ORDER BY collected_at DESC;

-- name: ListTasksByService :many
SELECT * FROM tasks WHERE service_id = ? ORDER BY collected_at DESC;

-- name: ListRecentTasksByService :many
-- Most recently transitioned tasks first. Ordering on collected_at would be useless here:
-- every task in a snapshot shares one collection timestamp, so it says nothing about which
-- task changed last. The COALESCE walks the task lifecycle backwards instead.
SELECT * FROM tasks
WHERE service_id = ?
ORDER BY COALESCE(finished_at, started_at, created_at) DESC, id DESC
LIMIT ?;

-- name: ListTasksByNode :many
SELECT * FROM tasks WHERE node_id = ? ORDER BY collected_at DESC;

-- name: ListTasksByState :many
SELECT * FROM tasks WHERE current_state = ? ORDER BY collected_at DESC;

-- name: ListFailedTasks :many
SELECT * FROM tasks WHERE current_state IN ('failed', 'rejected') ORDER BY collected_at DESC;

-- name: DeleteStaleTasks :exec
DELETE FROM tasks WHERE collected_at < ?;
