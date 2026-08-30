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

-- name: UpsertNode :execrows
-- Every manager-role agent independently lists the whole cluster's nodes, so a delayed write
-- from one manager must never overwrite a fresher write another manager already committed. The
-- WHERE guard makes the UPDATE branch a no-op (0 rows affected, checked by the caller in
-- internal/transport/hub/hub.go) instead of reverting to stale data. version (Swarm's own raft
-- object version, see migration 026) is the primary, clock-independent ordering; collected_at
-- only breaks a tie on equal version -- see UpsertService's comment for the full rationale,
-- including the version = 0 ("unknown"/pre-upgrade agent) legacy fallback to collected_at alone.
--
-- agent_id is NOT a caller parameter: it is derived here, inside this one statement, from
-- agent_node_bindings. Reading the binding separately and passing the result in would leave a
-- window in which a concurrent ApplyAgentNodeBinding transaction commits a handoff between the
-- read and this write, after which this write would overwrite nodes.agent_id with the previous
-- owner -- exactly the disagreement between the binding and the denormalized column that
-- ApplyAgentNodeBinding's single-transaction design exists to prevent. NULL (no binding for this
-- node) is a normal outcome, not a fault: the leader lists every cluster node, including ones no
-- Runhold agent runs on.
INSERT INTO nodes (
    node_id, agent_id, hostname, role, availability, status, manager_status,
    engine_version, os, arch, addr, labels, cpu_count, mem_bytes, last_seen_at, collected_at,
    version
) VALUES (
    ?,
    (SELECT b.agent_id FROM agent_node_bindings b
      WHERE b.node_id = ? AND b.state = 'swarm_node'),
    ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?
)
ON CONFLICT(node_id) DO UPDATE SET
    agent_id       = (SELECT b.agent_id FROM agent_node_bindings b
                       WHERE b.node_id = excluded.node_id AND b.state = 'swarm_node'),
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
    last_seen_at   = excluded.last_seen_at,
    collected_at   = excluded.collected_at,
    version        = excluded.version
WHERE (
        (excluded.version = 0 OR nodes.version = 0)
        AND excluded.collected_at >= nodes.collected_at
      )
   OR (
        excluded.version > 0 AND nodes.version > 0
        AND (
              excluded.version > nodes.version
           OR (excluded.version = nodes.version AND excluded.collected_at >= nodes.collected_at)
        )
      );

-- name: ListNodes :many
SELECT id, node_id, agent_id, hostname, role, availability, status, manager_status,
       engine_version, os, arch, addr, labels, cpu_count, mem_bytes, last_seen_at,
       last_prune_at, last_prune_result, collected_at, version, removed_at,
       membership_confirmed_at
FROM nodes
ORDER BY hostname ASC;

-- name: GetNodeByID :one
SELECT id, node_id, agent_id, hostname, role, availability, status, manager_status,
       engine_version, os, arch, addr, labels, cpu_count, mem_bytes, last_seen_at,
       last_prune_at, last_prune_result, collected_at, version, removed_at,
       membership_confirmed_at
FROM nodes
WHERE node_id = ?;

-- name: GetNodeByAgentID :one
SELECT * FROM nodes WHERE agent_id = ? LIMIT 1;
