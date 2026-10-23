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

-- name: UpsertTask :execrows
-- Every manager-role agent independently lists the whole cluster's tasks (collector.go
-- sendTaskUpdate/buildFullSnapshot), so a delayed write from one manager must never revert a
-- fresher write another manager already committed -- e.g. resurrecting a task's current_state
-- from "complete" back to "running", or clearing finished_at. The WHERE guard makes the UPDATE
-- branch a no-op (0 rows affected, checked by the caller in internal/transport/hub/hub.go)
-- instead of reverting to stale data. version (Swarm's own raft object version, see migration
-- 026) is the primary, clock-independent ordering; collected_at only breaks a tie on equal
-- version -- see UpsertService's comment for the full rationale, including the version = 0
-- ("unknown"/pre-upgrade agent) legacy fallback to collected_at alone.
INSERT INTO tasks (
    task_id, service_id, node_id, agent_id, slot, image_ref, image_digest,
    current_state, desired_state, error, exit_code, container_id, collected_at, version,
    created_at, started_at, finished_at
) VALUES (
    ?, ?, ?, ?, ?, ?, ?,
    ?, ?, ?, ?, ?, ?, ?,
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
    version       = excluded.version,
    created_at    = excluded.created_at,
    -- The first observed start stands. A Swarm task runs only once, so the earliest Running
    -- snapshot is the closest Runhold gets to when it started; a later one carries the time of a
    -- later status change (Status.Timestamp moves with every transition the task reports), and a
    -- terminal snapshot reports no start at all (see dockerclient/tasks.go). Either would rewrite
    -- forensic history.
    started_at    = COALESCE(tasks.started_at, excluded.started_at),
    finished_at   = excluded.finished_at
WHERE (
        (excluded.version = 0 OR tasks.version = 0)
        AND excluded.collected_at >= tasks.collected_at
      )
   OR (
        excluded.version > 0 AND tasks.version > 0
        AND (
              excluded.version > tasks.version
           OR (excluded.version = tasks.version AND excluded.collected_at >= tasks.collected_at)
        )
      );

-- name: GetTaskByID :one
SELECT * FROM tasks WHERE task_id = ? LIMIT 1;

-- name: ListTasks :many
SELECT * FROM tasks ORDER BY collected_at DESC;

-- Every task's current and desired state, without the rest of the row: a container list reads
-- its task's state from here to tell a replaced task from a failed one.
-- name: ListTaskStates :many
SELECT tasks.task_id, tasks.current_state, tasks.desired_state FROM tasks;

-- name: ListRecentTasksByService :many
-- Most recently transitioned tasks first. Ordering on collected_at would be useless here:
-- every task in a snapshot shares one collection timestamp, so it says nothing about which
-- task changed last. The COALESCE walks the task lifecycle backwards instead.
SELECT * FROM tasks
WHERE service_id = ?
ORDER BY COALESCE(finished_at, started_at, created_at) DESC, id DESC
LIMIT ?;

-- name: ListServiceTaskHistory :many
-- Every task Swarm still retains for a service, so a replaced or failed attempt stays visible for
-- forensics: the current tasks first (Swarm still wants them), then by slot, then the newest
-- attempt first by the latest moment its lifecycle reached.
SELECT * FROM tasks
WHERE service_id = ?
ORDER BY
    CASE WHEN desired_state != 'shutdown' THEN 0 ELSE 1 END ASC,
    slot ASC NULLS LAST,
    COALESCE(finished_at, started_at, created_at) DESC,
    task_id ASC;

-- name: ListTasksByNode :many
SELECT * FROM tasks WHERE node_id = ? ORDER BY collected_at DESC;

-- name: ListTasksByState :many
SELECT * FROM tasks WHERE current_state = ? ORDER BY collected_at DESC;

-- name: ListFailedTasks :many
SELECT * FROM tasks
WHERE current_state IN ('failed', 'rejected')
ORDER BY (finished_at IS NULL) ASC, finished_at DESC, created_at DESC, id DESC;

-- name: DeleteStaleTasks :exec
-- Only terminal tasks are eligible: a still-running/pending task must never be pruned
-- regardless of age. Retention is measured from when the task actually finished
-- (finished_at), falling back to created_at for tasks that never got a real finished_at
-- (e.g. rejected-before-start); collected_at is unsuitable because it is refreshed on every
-- snapshot even for long-completed tasks Docker keeps returning.
DELETE FROM tasks
WHERE current_state IN ('complete', 'failed', 'shutdown', 'rejected', 'orphaned', 'remove')
  AND COALESCE(finished_at, created_at, collected_at) < ?;

-- name: CountServicesByNode :many
-- Distinct services with a task Swarm currently wants running on each node. Retained shutdown and
-- replaced tasks are excluded, so a service rescheduled elsewhere stops counting here.
SELECT node_id, COUNT(DISTINCT service_id) AS service_count
FROM tasks
WHERE node_id IS NOT NULL AND node_id != ''
  AND service_id IS NOT NULL
  AND desired_state = 'running'
GROUP BY node_id;

-- name: ListServiceTaskNodeIDs :many
-- Nodes holding a service task Swarm still wants: desired running for a service that runs, and
-- desired complete for a job, whose tasks are meant to finish. Shut-down and replaced tasks are
-- left out, so a node a service was rescheduled away from is not listed.
SELECT DISTINCT node_id
FROM tasks
WHERE node_id IS NOT NULL AND node_id != ''
  AND service_id IS NOT NULL
  AND desired_state IN ('running', 'complete')
ORDER BY node_id;
