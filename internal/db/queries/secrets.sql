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

-- name: UpsertSecret :exec
INSERT INTO secrets (
    secret_id, agent_id, name, labels, created_at, updated_at, collected_at
) VALUES (
    ?, ?, ?, ?, ?, ?, ?
)
ON CONFLICT(secret_id) DO UPDATE SET
    agent_id     = excluded.agent_id,
    name         = excluded.name,
    labels       = excluded.labels,
    created_at   = excluded.created_at,
    updated_at   = excluded.updated_at,
    collected_at = excluded.collected_at;

-- name: GetSecretByID :one
SELECT * FROM secrets WHERE secret_id = ? LIMIT 1;

-- name: ListSecrets :many
SELECT * FROM secrets ORDER BY name ASC;

-- name: ListSecretsByAgent :many
SELECT * FROM secrets WHERE agent_id = ? ORDER BY name ASC;

-- name: DeleteStaleSecrets :exec
DELETE FROM secrets WHERE collected_at < ?;
