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

-- name: UpsertContainer :exec
INSERT INTO containers (
    container_id, agent_id, node_id, name, image_ref, image_id, image_digest,
    status, health_status, restart_count, ports, labels,
    compose_project, compose_service, swarm_task_id, swarm_service_id,
    created_at, started_at, finished_at, collected_at,
    networks_json, mounts_json, platform_os, platform_arch, repo_digests_json,
    exit_code, oom_killed, error
) VALUES (
    ?, ?, ?, ?, ?, ?, ?,
    ?, ?, ?, ?, ?,
    ?, ?, ?, ?,
    ?, ?, ?, ?,
    ?, ?, ?, ?, ?,
    ?, ?, ?
)
-- restart_count_changed_at is not in the column list: it is never supplied by a caller, only
-- derived below from the two counts the upsert can compare. A first insert leaves it NULL, which is
-- the truth -- no increase has been observed for a container this controller has only just seen.
ON CONFLICT(container_id) DO UPDATE SET
    agent_id         = excluded.agent_id,
    node_id          = excluded.node_id,
    name             = excluded.name,
    image_ref        = excluded.image_ref,
    image_id         = excluded.image_id,
    image_digest     = excluded.image_digest,
    status           = excluded.status,
    health_status    = excluded.health_status,
    restart_count    = excluded.restart_count,
    ports            = excluded.ports,
    labels           = excluded.labels,
    compose_project  = excluded.compose_project,
    compose_service  = excluded.compose_service,
    swarm_task_id    = excluded.swarm_task_id,
    swarm_service_id = excluded.swarm_service_id,
    created_at       = excluded.created_at,
    started_at       = excluded.started_at,
    finished_at      = excluded.finished_at,
    collected_at     = excluded.collected_at,
    -- COALESCE, not a plain overwrite: a pre-2.1 agent does not populate these at all, and its
    -- snapshot must not erase evidence a 2.1 agent already reported for the same container during
    -- a rolling upgrade. An agent that DOES report them always sends a non-NULL value (an empty
    -- JSON array when nothing is attached), so a real "now attached to nothing" still lands.
    networks_json    = COALESCE(excluded.networks_json, containers.networks_json),
    mounts_json      = COALESCE(excluded.mounts_json, containers.mounts_json),
    platform_os      = COALESCE(excluded.platform_os, containers.platform_os),
    platform_arch    = COALESCE(excluded.platform_arch, containers.platform_arch),
    -- A plain overwrite, like image_digest: the same image inspect produces both, so an agent
    -- whose reading now has no repo digests clears the list instead of keeping a stale one.
    repo_digests_json = excluded.repo_digests_json,
    -- Plain overwrites, like started_at and finished_at: the caller has already put the stored
    -- values back into a snapshot that could not read them (inventorystore.ContainerRunState), so
    -- what arrives here is always the answer to keep.
    exit_code        = excluded.exit_code,
    oom_killed       = excluded.oom_killed,
    error            = excluded.error,
    -- Stamped only when the counter actually went up, and left alone otherwise. restart_count is a
    -- running total, so on its own it says a container restarted at some point and never when; this
    -- is the only place the increase is visible, because it is the only place the previous count
    -- still exists. Strictly greater, never "different": a recreated container starts its count at
    -- 0 again, and reading that as a restart would report a fresh container as crash-looping.
    restart_count_changed_at = CASE
        WHEN excluded.restart_count > containers.restart_count THEN excluded.collected_at
        ELSE containers.restart_count_changed_at
    END;

-- name: GetContainerByID :one
SELECT * FROM containers WHERE container_id = ? LIMIT 1;

-- name: ListContainers :many
SELECT * FROM containers ORDER BY name ASC;

-- name: ListContainersByAgent :many
SELECT * FROM containers WHERE agent_id = ? ORDER BY name ASC;

-- name: ListContainersByNode :many
SELECT * FROM containers WHERE node_id = ? ORDER BY name ASC;

-- name: ListContainersByStatus :many
SELECT * FROM containers WHERE status = ? ORDER BY name ASC;

-- name: ListContainersBySwarmService :many
SELECT * FROM containers WHERE swarm_service_id = ? ORDER BY name ASC;

-- name: DeleteContainerByID :exec
DELETE FROM containers WHERE container_id = ?;

-- name: CountContainersByNode :many
-- Containers the inventory holds per Swarm node, for the node cards. Rows with no node are skipped:
-- a count keyed by nothing describes no card.
SELECT node_id, COUNT(*) AS container_count
FROM containers
WHERE node_id IS NOT NULL AND node_id != ''
GROUP BY node_id;
