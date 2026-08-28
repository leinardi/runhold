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

-- name: UpsertVolume :exec
INSERT INTO volumes (
    volume_name, agent_id, driver, scope, mountpoint, labels, options, collected_at,
    first_seen_at
) VALUES (
    ?, ?, ?, ?, ?, ?, ?, ?,
    ?
)
ON CONFLICT(volume_name, agent_id) DO UPDATE SET
    driver       = excluded.driver,
    scope        = excluded.scope,
    mountpoint   = excluded.mountpoint,
    labels       = excluded.labels,
    options      = excluded.options,
    collected_at = excluded.collected_at,
    -- Stamped once, on first observation, and never overwritten: reclaim-candidacy needs the age
    -- of Runhold's own observation of the volume, so that a long-lived named volume discovered
    -- only just now is not judged reclaimable because "never seen in use" really means "never
    -- seen at all". See migration 029.
    first_seen_at = COALESCE(volumes.first_seen_at, excluded.first_seen_at);

-- name: GetVolumeByNameAndAgent :one
SELECT * FROM volumes WHERE volume_name = ? AND agent_id = ? LIMIT 1;

-- name: ListVolumes :many
SELECT * FROM volumes ORDER BY volume_name ASC;

-- name: ListVolumesByAgent :many
SELECT * FROM volumes WHERE agent_id = ? ORDER BY volume_name ASC;

-- name: DeleteStaleVolumes :exec
DELETE FROM volumes WHERE collected_at < ?;

-- name: DeleteVolumeByNameAndAgent :exec
DELETE FROM volumes WHERE volume_name = ? AND agent_id = ?;
