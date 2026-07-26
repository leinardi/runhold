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

-- +goose Up

-- resource_tombstones remembers the version/collected_at a cluster-wide resource (service,
-- config, secret) had at the moment its row was pruned (deleted because it was absent from an
-- authoritative snapshot). Without this, a delayed snapshot from a different manager -- one
-- collected before the deletion happened, but that arrives at the controller after the deletion
-- was already applied -- can still list the since-removed resource, and its upsert becomes a
-- plain INSERT (no existing row to guard against via ON CONFLICT), silently resurrecting
-- something that was legitimately deleted.
--
-- Every upsert (UpsertService/UpsertConfig/UpsertSecret) now checks this table first: an incoming
-- write for a tombstoned resource_id is only allowed through if it is strictly fresher than the
-- tombstone itself (same version-then-collected_at priority rule as the row-level upsert guards
-- -- see queries/services.sql), which can only happen if the earlier deletion decision was
-- itself wrong (e.g. a too-eager prune cutoff) -- in which case the write self-heals by deleting
-- the tombstone.
CREATE TABLE resource_tombstones (
    kind         TEXT    NOT NULL, -- 'service' | 'config' | 'secret'
    resource_id  TEXT    NOT NULL,
    version      INTEGER NOT NULL DEFAULT 0,
    collected_at TEXT    NOT NULL,
    PRIMARY KEY (kind, resource_id)
);

-- +goose Down
DROP TABLE resource_tombstones;
