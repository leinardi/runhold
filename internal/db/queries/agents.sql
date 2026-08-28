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

-- name: InsertAgent :exec
INSERT INTO agents (agent_id, token_hash, hostname, os, arch, engine_version, swarm_role, status, enrolled_at)
VALUES (?, ?, ?, ?, ?, ?, ?, 'offline', ?);

-- name: GetAgentByID :one
SELECT agent_id, token_hash, hostname, os, arch, engine_version, swarm_role, status,
       enrolled_at, last_seen_at, last_error, offline_since
FROM agents
WHERE agent_id = ?;

-- name: UpdateAgentLastSeen :exec
UPDATE agents SET last_seen_at = ? WHERE agent_id = ?;

-- name: ReconcileAgentLiveness :execrows
-- Run once at controller startup, before the listener accepts any agent connection. agents.status
-- is written by the hub as sessions come and go, so a controller that crashes (or is killed before
-- its disconnect handlers run) leaves every then-connected agent persisted as "online" with a NULL
-- offline_since -- forever, if that agent never comes back. The 30-minute offline handoff in
-- internal/db/queries_agent_node_bindings.go reads exactly those two columns, so without this an
-- agent_node_bindings claim for a permanently dead host could never be handed off.
--
-- offline_since is COALESCEd rather than overwritten: an agent the previous process had already
-- observed going offline keeps its real, earlier timestamp (that offline time was genuinely
-- observed), while one that looked online at the crash -- or an "offline" row predating migration
-- 029, which has no offline_since at all -- is stamped with the restart time. Stamping "now"
-- rather than last_seen_at is deliberate: the controller was down, so it cannot claim to have
-- observed the agent as unreachable during that window, and a restored snapshot must not
-- immediately hand off a live agent's node.
UPDATE agents
SET status        = 'offline',
    offline_since = COALESCE(offline_since, ?)
WHERE status <> 'offline' OR offline_since IS NULL;

-- name: ListAgents :many
SELECT agent_id, token_hash, hostname, os, arch, engine_version, swarm_role, status,
       enrolled_at, last_seen_at, last_error, offline_since
FROM agents
ORDER BY enrolled_at DESC;
