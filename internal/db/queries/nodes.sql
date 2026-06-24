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

-- name: UpsertNode :exec
INSERT INTO nodes (
    node_id, agent_id, hostname, role, availability, status, manager_status,
    engine_version, os, arch, addr, labels, cpu_count, mem_bytes, last_seen_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(node_id) DO UPDATE SET
    agent_id       = excluded.agent_id,
    hostname       = excluded.hostname,
    role           = excluded.role,
    availability   = excluded.availability,
    status         = excluded.status,
    manager_status = excluded.manager_status,
    engine_version = excluded.engine_version,
    os             = excluded.os,
    arch           = excluded.arch,
    addr           = excluded.addr,
    labels         = excluded.labels,
    cpu_count      = excluded.cpu_count,
    mem_bytes      = excluded.mem_bytes,
    last_seen_at   = excluded.last_seen_at;

-- name: ListNodes :many
SELECT id, node_id, agent_id, hostname, role, availability, status, manager_status,
       engine_version, os, arch, addr, labels, cpu_count, mem_bytes, last_seen_at,
       last_prune_at, last_prune_result
FROM nodes
ORDER BY hostname ASC;

-- name: GetNodeByID :one
SELECT id, node_id, agent_id, hostname, role, availability, status, manager_status,
       engine_version, os, arch, addr, labels, cpu_count, mem_bytes, last_seen_at,
       last_prune_at, last_prune_result
FROM nodes
WHERE node_id = ?;
