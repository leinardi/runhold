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

-- name: InsertDockerEvent :exec
INSERT INTO docker_events (
    agent_id, type, action, actor_id, actor_name, service_id, container_id,
    scope, attributes_json, occurred_at, received_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: ListDockerEventsByService :many
SELECT id, agent_id, type, action, actor_id, actor_name, service_id, container_id,
       scope, attributes_json, occurred_at, received_at
FROM docker_events
WHERE service_id = ?
ORDER BY occurred_at DESC, id DESC
LIMIT ?;

-- name: ListDockerEventsByContainer :many
SELECT id, agent_id, type, action, actor_id, actor_name, service_id, container_id,
       scope, attributes_json, occurred_at, received_at
FROM docker_events
WHERE container_id = ?
ORDER BY occurred_at DESC, id DESC
LIMIT ?;

-- name: DeleteStaleDockerEvents :exec
DELETE FROM docker_events WHERE occurred_at < ?;
