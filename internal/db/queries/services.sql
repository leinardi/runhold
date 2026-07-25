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

-- name: UpsertService :execrows
-- Every manager-role agent independently collects and reports the whole cluster's services, so a
-- delayed message from one manager must never overwrite a fresher write another manager already
-- committed. The WHERE guard makes the UPDATE branch a no-op (0 rows affected, checked by the
-- caller in internal/transport/hub/hub.go) instead of reverting to stale data. Ties (equal
-- collected_at) are allowed through, since neither writer can be considered staler than the other.
-- NOTE: keep this comment block plain-ASCII -- sqlc v1.29.0 mis-parses a later query in this file
-- when a non-ASCII byte (e.g. an em dash) appears in a comment directly above an
-- "ON CONFLICT ... WHERE" query.
INSERT INTO services (
    service_id, agent_id, name, mode, replicas_desired, replicas_running,
    image_ref, image_digest, declared_image_ref, stack, ports, labels, spec_json, collected_at,
    update_state, update_msg, update_started_at, update_completed_at, previous_image
) VALUES (
    ?, ?, ?, ?, ?, ?,
    ?, ?, ?, ?, ?, ?, ?, ?,
    ?, ?, ?, ?, ?
)
ON CONFLICT(service_id) DO UPDATE SET
    agent_id          = excluded.agent_id,
    name              = excluded.name,
    mode              = excluded.mode,
    replicas_desired  = excluded.replicas_desired,
    replicas_running  = excluded.replicas_running,
    image_ref         = excluded.image_ref,
    image_digest      = excluded.image_digest,
    declared_image_ref = excluded.declared_image_ref,
    stack             = excluded.stack,
    ports             = excluded.ports,
    labels            = excluded.labels,
    spec_json         = excluded.spec_json,
    collected_at      = excluded.collected_at,
    update_state        = excluded.update_state,
    update_msg          = excluded.update_msg,
    update_started_at   = excluded.update_started_at,
    update_completed_at = excluded.update_completed_at,
    previous_image       = excluded.previous_image
WHERE excluded.collected_at >= services.collected_at;

-- name: GetServiceByID :one
SELECT * FROM services WHERE service_id = ? LIMIT 1;

-- name: ListServices :many
SELECT * FROM services ORDER BY name ASC;

-- name: ListServicesByStack :many
SELECT * FROM services WHERE stack = ? ORDER BY name ASC;

-- name: DeleteStaleServices :exec
DELETE FROM services WHERE collected_at < ?;

-- name: DeleteServiceByID :exec
DELETE FROM services WHERE service_id = ?;
