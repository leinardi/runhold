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

-- ASCII only in this file, like every other query file: sqlc slices statements by byte offset and
-- silently truncates the tail of each one past a multi-byte character, which produces SQL that
-- compiles and fails at runtime.
--
-- One row per agent, replaced wholesale by each sample: this is a current reading, not a series.
-- Retaining history here would be a metrics store, which Prometheus already is (configuration.md
-- section 13.7) and this deliberately is not.
-- name: UpsertAgentTelemetry :exec
INSERT INTO agent_telemetry (
    agent_id, disk_available, docker_root_dir, disk_total_bytes, disk_used_bytes,
    reclaimable_bytes, images_reclaimable_bytes, containers_reclaimable_bytes,
    volumes_reclaimable_bytes, build_cache_reclaimable_bytes, collected_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(agent_id) DO UPDATE SET
    disk_available                = excluded.disk_available,
    docker_root_dir               = excluded.docker_root_dir,
    disk_total_bytes              = excluded.disk_total_bytes,
    disk_used_bytes               = excluded.disk_used_bytes,
    reclaimable_bytes             = excluded.reclaimable_bytes,
    images_reclaimable_bytes      = excluded.images_reclaimable_bytes,
    containers_reclaimable_bytes  = excluded.containers_reclaimable_bytes,
    volumes_reclaimable_bytes     = excluded.volumes_reclaimable_bytes,
    build_cache_reclaimable_bytes = excluded.build_cache_reclaimable_bytes,
    collected_at                  = excluded.collected_at;

-- name: GetAgentTelemetry :one
-- One agent's reading, for a caller that wants exactly one host. Listing the whole table to keep a
-- single row is fine at three nodes and wasteful at three hundred.
SELECT agent_id, disk_available, docker_root_dir, disk_total_bytes, disk_used_bytes,
       reclaimable_bytes, images_reclaimable_bytes, containers_reclaimable_bytes,
       volumes_reclaimable_bytes, build_cache_reclaimable_bytes, collected_at
FROM agent_telemetry
WHERE agent_id = ?;

-- name: ListAgentTelemetry :many
SELECT agent_id, disk_available, docker_root_dir, disk_total_bytes, disk_used_bytes,
       reclaimable_bytes, images_reclaimable_bytes, containers_reclaimable_bytes,
       volumes_reclaimable_bytes, build_cache_reclaimable_bytes, collected_at
FROM agent_telemetry
ORDER BY agent_id ASC;
