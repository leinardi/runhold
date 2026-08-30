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

-- name: UpsertConfig :exec
-- Every manager-role agent independently collects and reports the whole cluster's configs, so a
-- delayed write from one manager must never overwrite a fresher write another manager already
-- committed (mirrors UpsertService's guard; see the comment there for the full failure mode,
-- including why version -- Swarm's own raft object version, migration 026 -- takes priority over
-- collected_at).
-- NOTE: keep this comment block plain-ASCII -- sqlc v1.29.0 mis-parses a later query in this file
-- when a non-ASCII byte (e.g. an em dash) appears in a comment directly above an
-- "ON CONFLICT ... WHERE" query.
INSERT INTO configs (
    config_id, agent_id, name, labels, created_at, updated_at, collected_at, version
) VALUES (
    ?, ?, ?, ?, ?, ?, ?, ?
)
ON CONFLICT(config_id) DO UPDATE SET
    agent_id     = excluded.agent_id,
    name         = excluded.name,
    labels       = excluded.labels,
    created_at   = excluded.created_at,
    updated_at   = excluded.updated_at,
    collected_at = excluded.collected_at,
    version      = excluded.version
WHERE (
        (excluded.version = 0 OR configs.version = 0)
        AND excluded.collected_at >= configs.collected_at
      )
   OR (
        excluded.version > 0 AND configs.version > 0
        AND (
              excluded.version > configs.version
           OR (excluded.version = configs.version AND excluded.collected_at >= configs.collected_at)
        )
      );

-- name: GetConfigByID :one
SELECT * FROM configs WHERE config_id = ? LIMIT 1;

-- name: ListConfigs :many
SELECT * FROM configs ORDER BY name ASC;

-- name: ListConfigsByAgent :many
SELECT * FROM configs WHERE agent_id = ? ORDER BY name ASC;

-- name: DeleteStaleConfigs :exec
DELETE FROM configs WHERE collected_at < ?;

-- name: DeleteConfigByID :exec
DELETE FROM configs WHERE config_id = ?;
