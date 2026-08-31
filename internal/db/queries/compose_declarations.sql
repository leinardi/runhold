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

-- name: UpsertComposeProjectDeclarations :exec
INSERT INTO compose_project_declarations (
    agent_id, project, services, network_keys, volume_keys, collected_at, session_id, generation
)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(agent_id, project) DO UPDATE SET
    services     = excluded.services,
    network_keys = excluded.network_keys,
    volume_keys  = excluded.volume_keys,
    collected_at = excluded.collected_at,
    session_id   = excluded.session_id,
    generation   = excluded.generation;

-- DeleteComposeProjectDeclarationsFromOtherGenerations is how a *complete* snapshot retracts a
-- project that vanished from an agent's configuration: everything this agent declared under any
-- other envelope. Keyed by (session_id, generation) rather than by collected_at, because that
-- timestamp is the agent's own clock -- two snapshots sharing one would retract nothing, and the
-- removed project would keep claiming its resources forever. Never run for an incomplete snapshot:
-- an acquisition that failed halfway would then delete the projects it simply could not enumerate.
-- name: DeleteComposeProjectDeclarationsFromOtherGenerations :exec
DELETE FROM compose_project_declarations
WHERE agent_id = ? AND (session_id <> ? OR generation <> ?);

-- name: ListComposeProjectDeclarations :many
SELECT agent_id, project, services, network_keys, volume_keys, collected_at
FROM compose_project_declarations
ORDER BY agent_id ASC, project ASC;

-- name: UpsertComposeDeclarationCoverage :exec
INSERT INTO compose_declaration_coverage (
    agent_id, session_id, generation, complete, incomplete_reason, collected_at, updated_at
)
VALUES (?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(agent_id) DO UPDATE SET
    session_id        = excluded.session_id,
    generation        = excluded.generation,
    complete          = excluded.complete,
    incomplete_reason = excluded.incomplete_reason,
    collected_at      = excluded.collected_at,
    updated_at        = excluded.updated_at;

-- name: GetComposeDeclarationCoverage :one
SELECT agent_id, session_id, generation, complete, incomplete_reason, collected_at, updated_at
FROM compose_declaration_coverage
WHERE agent_id = ?;

-- name: ListComposeDeclarationCoverage :many
SELECT agent_id, session_id, generation, complete, incomplete_reason, collected_at, updated_at
FROM compose_declaration_coverage
ORDER BY agent_id ASC;
