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

-- Every manager-role agent independently lists the whole cluster's nodes (like
-- services/configs/secrets), so a delayed write from one manager must never overwrite a
-- fresher write another manager already committed. nodes previously had no per-row collection
-- timestamp at all -- only last_seen_at, which every write stamps with the *receiving*
-- controller's own wall clock, not the reporting agent's collection time, so it cannot be used
-- as a staleness guard. collected_at mirrors the services/configs/secrets column so
-- UpsertNode can gain the same "WHERE excluded.collected_at >= nodes.collected_at" guard.
ALTER TABLE nodes ADD COLUMN collected_at TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE nodes DROP COLUMN collected_at;
