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

-- name: UpsertResourceTombstone :exec
-- Records a tombstone at prune time. A tombstone is permanent (Swarm never reuses object IDs, so
-- a resource_id that was once deleted can never legitimately reappear) -- DO NOTHING on conflict
-- rather than comparing versions, since there is nothing a second prune decision for the same
-- resource_id could prove that the first one didn't already.
INSERT INTO resource_tombstones (kind, resource_id, version, collected_at)
VALUES (?, ?, ?, ?)
ON CONFLICT(kind, resource_id) DO NOTHING;

-- name: GetResourceTombstone :one
SELECT kind, resource_id, version, collected_at FROM resource_tombstones
WHERE kind = ? AND resource_id = ?;

-- name: ListResourceTombstonesByKind :many
-- Every tombstoned resource ID of one kind, for the consumer projection: a consumer whose own row
-- the controller has authoritatively concluded no longer exists must not sustain an "in use"
-- answer for the resources it referenced. Read as a set once per projection rather than one
-- existence check per candidate consumer.
SELECT resource_id FROM resource_tombstones WHERE kind = ?;
