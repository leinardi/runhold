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

-- name: UpsertInventoryCoverage :exec
INSERT INTO inventory_coverage (agent_id, kind, session_id, generation, complete, collected_at)
VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT(agent_id, kind) DO UPDATE SET
    session_id   = excluded.session_id,
    generation   = excluded.generation,
    complete     = excluded.complete,
    collected_at = excluded.collected_at;

-- name: ListInventoryCoverage :many
SELECT agent_id, kind, session_id, generation, complete, collected_at
FROM inventory_coverage
ORDER BY agent_id ASC, kind ASC;

-- name: GetInventoryCoverage :one
SELECT agent_id, kind, session_id, generation, complete, collected_at
FROM inventory_coverage
WHERE agent_id = ? AND kind = ?;
