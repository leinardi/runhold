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

-- name: UpsertNetwork :exec
INSERT INTO networks (
    network_id, agent_id, name, driver, scope,
    ipam_json, labels, internal, attachable, ingress, collected_at
) VALUES (
    ?, ?, ?, ?, ?,
    ?, ?, ?, ?, ?, ?
)
ON CONFLICT(network_id) DO UPDATE SET
    agent_id     = excluded.agent_id,
    name         = excluded.name,
    driver       = excluded.driver,
    scope        = excluded.scope,
    ipam_json    = excluded.ipam_json,
    labels       = excluded.labels,
    internal     = excluded.internal,
    attachable   = excluded.attachable,
    ingress      = excluded.ingress,
    collected_at = excluded.collected_at;

-- name: GetNetworkByID :one
SELECT * FROM networks WHERE network_id = ? LIMIT 1;

-- name: ListNetworks :many
SELECT * FROM networks ORDER BY name ASC;

-- name: ListNetworksByAgent :many
SELECT * FROM networks WHERE agent_id = ? ORDER BY name ASC;

-- name: DeleteNetworkByID :exec
DELETE FROM networks WHERE network_id = ?;

-- name: DeleteLocalNetworkByAgent :exec
-- A removal an agent reports reaches only a network that agent owns and that is not swarm-scoped.
-- A swarm-scoped network is one cluster-wide object every node reports, and a node-local destroy
-- (its last task leaving that node) says nothing about whether it still exists; it leaves the
-- inventory only through the confirmed leader's prune (PruneSwarmNetworksNotIn).
DELETE FROM networks WHERE network_id = ? AND agent_id = ? AND scope <> 'swarm';
