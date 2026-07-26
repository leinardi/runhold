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

-- Every manager-role agent independently lists the whole cluster's services/tasks/nodes/
-- configs/secrets, so ordering writes purely by collected_at (a wall clock, RFC 3339 second
-- resolution) is unsafe: two managers' snapshots collected within the same second compare equal
-- and the guard lets either one win, and clock skew between managers can make a genuinely older
-- snapshot compare as newer indefinitely. version is Swarm's own raft log index
-- (swarm.Meta.Version.Index, via dockerclient's ServiceInfo/TaskInfo/NodeInfo/ConfigInfo/
-- SecretInfo.Version) -- a clock-independent, monotonically increasing sequence maintained by
-- the swarm cluster itself: every manager observing the same object at the same point in the
-- cluster's history reports the identical version, and it only advances when the object actually
-- changes. Upsert guards prefer version over collected_at, falling back to collected_at only to
-- break a genuine tie (equal version, i.e. nothing changed between the two writes).
ALTER TABLE services ADD COLUMN version INTEGER NOT NULL DEFAULT 0;
ALTER TABLE tasks ADD COLUMN version INTEGER NOT NULL DEFAULT 0;
ALTER TABLE nodes ADD COLUMN version INTEGER NOT NULL DEFAULT 0;
ALTER TABLE configs ADD COLUMN version INTEGER NOT NULL DEFAULT 0;
ALTER TABLE secrets ADD COLUMN version INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE secrets DROP COLUMN version;
ALTER TABLE configs DROP COLUMN version;
ALTER TABLE nodes DROP COLUMN version;
ALTER TABLE tasks DROP COLUMN version;
ALTER TABLE services DROP COLUMN version;
