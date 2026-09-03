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

-- name: UpsertRegistryHostBackoff :exec
INSERT INTO registry_host_backoff (
    host, class, attempt, next_attempt_at, set_at, last_error, updated_at
) VALUES (
    ?, ?, ?, ?, ?, ?, ?
)
ON CONFLICT(host, class) DO UPDATE SET
    attempt         = excluded.attempt,
    next_attempt_at = excluded.next_attempt_at,
    set_at          = excluded.set_at,
    last_error      = excluded.last_error,
    updated_at      = excluded.updated_at;

-- name: GetRegistryHostBackoff :one
SELECT * FROM registry_host_backoff WHERE host = ? AND class = ? LIMIT 1;

-- name: ListRegistryHostBackoffs :many
SELECT * FROM registry_host_backoff ORDER BY host ASC, class ASC;

-- name: DeleteRegistryHostBackoffOlderThan :exec
-- The only delete this table has, and deliberately so. A success clears the backoff it outlived
-- and no other: a request that started before a concurrent 429 describes an earlier moment, and
-- letting it clear the newer backoff would resume hammering a registry that just asked Runhold to
-- stop. An unconditional per-key delete would make that race a one-word mistake, so it does not
-- exist to be picked by accident.
DELETE FROM registry_host_backoff
WHERE host = ? AND class = ? AND set_at < ?;
