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

-- agent_version is the Runhold build the agent reports in its hello (internal/buildinfo), so the
-- console can show which build each host runs and mark one that differs from the controller's.
--
-- It is not protocol_version. That column says which messages an agent can be expected to send;
-- this one names the binary. Two builds speaking the same protocol still differ in behaviour, and an
-- operator chasing a bug on one host needs to know which build is there.
--
-- Empty means the agent did not say: it predates the field, or was built without version stamping.
-- Every hello overwrites it, an empty one included, because an agent downgraded to a build that
-- does not report a version must not keep claiming the version it was upgraded away from.
ALTER TABLE agents ADD COLUMN agent_version TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE agents DROP COLUMN agent_version;
