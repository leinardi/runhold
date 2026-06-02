--  This file is part of DriftLock.
--
--  Copyright (c) 2026 Roberto Leinardi
--
--  DriftLock is free software: you can redistribute it and/or modify
--  it under the terms of the GNU General Public License as published by
--  the Free Software Foundation, either version 3 of the License, or
--  (at your option) any later version.
--
--  DriftLock is distributed in the hope that it will be useful,
--  but WITHOUT ANY WARRANTY; without even the implied warranty of
--  MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
--  GNU General Public License for more details.
--
--  You should have received a copy of the GNU General Public License
--  along with DriftLock.  If not, see <http://www.gnu.org/licenses/>.

-- name: InsertAgent :exec
INSERT INTO agents (agent_id, token_hash, hostname, os, arch, engine_version, swarm_role, status, enrolled_at)
VALUES (?, ?, ?, ?, ?, ?, ?, 'offline', ?);

-- name: GetAgentByID :one
SELECT agent_id, token_hash, hostname, os, arch, engine_version, swarm_role, status,
       enrolled_at, last_seen_at, last_error
FROM agents
WHERE agent_id = ?;

-- name: UpdateAgentLastSeen :exec
UPDATE agents SET last_seen_at = ? WHERE agent_id = ?;

-- name: ListAgents :many
SELECT agent_id, token_hash, hostname, os, arch, engine_version, swarm_role, status,
       enrolled_at, last_seen_at, last_error
FROM agents
ORDER BY enrolled_at DESC;
