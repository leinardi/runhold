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

-- name: GetAgentNodeBinding :one
SELECT agent_id, state, node_id, session_id, observed_at
FROM agent_node_bindings
WHERE agent_id = ?;

-- name: ListAgentNodeBindings :many
-- Every binding, for the consumer projection's coverage evaluation: it needs to map each current
-- Swarm member node to the agent expected to report its containers, and to spot member nodes that
-- no agent claims at all (an uncovered hole, not an empty one).
SELECT agent_id, state, node_id, session_id, observed_at
FROM agent_node_bindings
ORDER BY agent_id ASC;

-- name: GetNodeBindingOwner :one
-- The current holder (if any) of node_id's swarm_node binding, for the conflict-refusal check in
-- internal/transport/hub/node_binding.go: a competing claim for the same node_id is refused while
-- this owner's agent is online and fresh.
SELECT agent_id, state, node_id, session_id, observed_at
FROM agent_node_bindings
WHERE node_id = ?;

-- name: UpsertAgentNodeBinding :exec
INSERT INTO agent_node_bindings (agent_id, state, node_id, session_id, observed_at)
VALUES (?, ?, ?, ?, ?)
ON CONFLICT(agent_id) DO UPDATE SET
    state       = excluded.state,
    node_id     = excluded.node_id,
    session_id  = excluded.session_id,
    observed_at = excluded.observed_at;
