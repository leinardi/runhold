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

-- agent_telemetry holds the host facts only the agent's own machine can answer, one row per agent.
--
-- Keyed by agent rather than by node, and carried on the agent's heartbeat rather than in a node
-- record, because a node record comes from a Swarm manager listing the whole cluster: the manager
-- can say a node exists and what Docker thinks of it, but it cannot see that node's filesystem. An
-- agent reporting its own disk is the only source for this, and a host running no Swarm at all has
-- no node record to hang it on.
--
-- ON DELETE CASCADE for the same reason as agent_node_bindings: a revoked agent's last reading is
-- not a current fact about anything, and leaving it would let a removed host keep contributing to
-- whatever reads this.
--
-- disk_available is the honest "could this be measured at all" flag. The agent typically runs in a
-- container, and Docker's data root is frequently not mounted into it; a reading that cannot be
-- taken is reported as unavailable rather than as zero bytes free, which would read as a full disk.
-- When it is 0 the byte columns are meaningless and readers must not use them.
--
-- The reclaimable columns are what `docker system df` would call reclaimable, split by category so a
-- reader can say what would actually be freed by which prune. reclaimable_bytes is their sum,
-- stored rather than recomputed because it is what a summary reads.
--
-- All five are NULL together, and only together: the agent reports the engine half as one object,
-- which is present or absent as a whole. Absent is not zero -- zero says a prune would free nothing,
-- NULL says the engine was not able to answer -- and the two must not be collapsed, because the
-- first invites an operator to stop looking and the second does not.
CREATE TABLE agent_telemetry (
    agent_id                        TEXT PRIMARY KEY REFERENCES agents (agent_id) ON DELETE CASCADE,
    disk_available                  INTEGER NOT NULL CHECK (disk_available IN (0, 1)),
    docker_root_dir                 TEXT    NOT NULL DEFAULT '',
    disk_total_bytes                INTEGER,
    disk_used_bytes                 INTEGER,
    reclaimable_bytes               INTEGER,
    images_reclaimable_bytes        INTEGER,
    containers_reclaimable_bytes    INTEGER,
    volumes_reclaimable_bytes       INTEGER,
    build_cache_reclaimable_bytes   INTEGER,
    collected_at                    TEXT    NOT NULL
);

-- restart_count_changed_at is when this container's restart counter was last observed to increase.
--
-- containers.restart_count is a running total, so it answers "has this ever restarted", never "is
-- it restarting now" -- a container that crash-looped last month and a container crash-looping this
-- minute report the same number forever. The timestamp is what separates them, and it can only be
-- recorded where the increase is seen: the upsert compares the incoming count with the stored one.
--
-- NULL means no increase has been observed yet, which includes every row written before this
-- migration. It is deliberately not backfilled with collected_at: that would date every existing
-- container's last restart to the moment of the upgrade and report a quiet cluster as one that just
-- restarted everything.
ALTER TABLE containers ADD COLUMN restart_count_changed_at TEXT;

-- +goose Down
ALTER TABLE containers DROP COLUMN restart_count_changed_at;
DROP TABLE agent_telemetry;
