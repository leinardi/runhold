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

-- Node membership is a state, not a deletion (docs/features/data-model.md "Inventory
-- completeness"): tasks.node_id is REFERENCES nodes(node_id) ON DELETE SET NULL (005_tasks.sql),
-- so deleting a departed node's row would silently null it out of every retained task row,
-- destroying the v0.5 forensics timeline. removed_at is set to the time a confirmed leader's
-- authoritative snapshot first omitted the node; rejoining clears it back to NULL rather than
-- gaining a new row. NULL on its own means only "not found absent" -- it does NOT mean "current
-- member", which additionally requires membership_confirmed_at (see the next column).
ALTER TABLE nodes ADD COLUMN removed_at TEXT;

-- membership_confirmed_at is what makes "only a confirmed leader defines membership" true of the
-- stored state, not merely of one code path. A nodes row is created by the ordinary per-node
-- upsert, which every manager-role agent performs -- leader or not -- because every manager
-- independently lists the whole cluster. If presence were "removed_at IS NULL" alone, that upsert
-- would silently mark a previously unseen node a current member on a non-leader's word, and it
-- would stay that way indefinitely if no leader agent ever reported. Only ApplyNodeMembership --
-- gated on a confirmed-leader, complete snapshot -- ever writes this column.
--
-- The membership state is therefore a triple, not a boolean:
--   membership_confirmed_at IS NULL                        -> unconfirmed: some agent reported the
--                                                             node's facts, no confirmed leader has
--                                                             ever vouched for its membership
--   membership_confirmed_at IS NOT NULL AND removed_at IS NULL -> current member
--   removed_at IS NOT NULL                                 -> departed, as of that time
ALTER TABLE nodes ADD COLUMN membership_confirmed_at TEXT;

-- offline_since is set the instant an agent's WebSocket session actually disconnects
-- (internal/transport/hub.becomeOfflineIfCurrent) and cleared the instant it reconnects
-- (becomeOnline). It exists specifically so the 30-minute conflict-quarantine check in
-- node_binding.go measures real continuous-offline duration -- last_seen_at alone is merely the
-- last successful heartbeat, and using it as a proxy for "how long has this agent been offline"
-- conflates "recently disconnected" with "actually offline for a while" once the WS connection has
-- dropped. NULL whenever status is not 'offline'.
ALTER TABLE agents ADD COLUMN offline_since TEXT;

-- agent_node_bindings maps each agent to the Swarm node it is actually running on, keyed by
-- agent_id (not node_id) so an agent whose node is unknown or which is not in a Swarm at all still
-- has a row to claim. state is the agent's own self-report, not an inference: 'unknown' means
-- Docker was unreachable when last reported (must never be conflated with 'non_swarm', a
-- confirmed non-Swarm host). The CHECK keeps node_id populated if and only if state is
-- 'swarm_node' -- a 'swarm_node' row with no node, or a 'non_swarm'/'unknown' row that still
-- carries one, can never be written. node_id is UNIQUE: only one agent may bind a given Swarm node
-- at a time, enforced atomically (one transaction covering lookup, eligibility, incumbent release,
-- and claimant write) by the conflict-refusal logic in internal/db.ApplyAgentNodeBinding (a
-- competing claim is refused and logged while the incumbent is online and fresh; below that, see
-- the 30-minute continuous-offline handoff there). session_id is the controller-assigned WebSocket
-- session identity (never an agent-generated epoch, which cannot be ordered against a reconnect)
-- that reported this binding, for fencing a stale claim from a superseded session. agent_id
-- references agents so removing an agent (the admin-revocation handoff path) releases its binding
-- automatically rather than leaving an orphaned claim on a node no agent can ever reclaim.
CREATE TABLE agent_node_bindings (
    agent_id    TEXT PRIMARY KEY REFERENCES agents (agent_id) ON DELETE CASCADE,
    state       TEXT NOT NULL CHECK (state IN ('unknown', 'non_swarm', 'swarm_node')),
    node_id     TEXT UNIQUE,
    session_id  TEXT NOT NULL,
    observed_at TEXT NOT NULL,
    CHECK ((state = 'swarm_node') = (node_id IS NOT NULL))
);

-- inventory_coverage records, per (agent_id, kind), the most recent inventory.snapshot this agent
-- reported: which controller-assigned session sent it, that session's own per-connection
-- generation counter (monotonic only within one session -- a reconnect starts a new session and
-- invalidates completeness until fresh snapshots arrive), whether the agent's own collection of
-- that kind completed this cycle, and when. This is what lets a coverage computation distinguish
-- "agent reported no volumes" (a row exists, complete = 1, and the volumes array was empty) from
-- "agent has not reported volumes at all" (no row) or "agent's last report of this kind is too old
-- to trust" (collected_at older than inventory.completeness_stale_after). agent_id references
-- agents for the same reason as agent_node_bindings.agent_id: a removed agent's coverage rows must
-- not linger and be misread as still current. kind is CHECKed against the fixed wire.InventoryKind
-- set (also enforced application-side, internal/transport/hub.handleInventorySnapshot, before a
-- row is ever attempted) so a buggy or compromised agent cannot grow this table without bound by
-- reporting a fresh, never-repeating kind string on every snapshot.
CREATE TABLE inventory_coverage (
    agent_id     TEXT NOT NULL REFERENCES agents (agent_id) ON DELETE CASCADE,
    kind         TEXT NOT NULL CHECK (
        kind IN ('node', 'service', 'task', 'container', 'network', 'volume', 'config', 'secret')
    ),
    session_id   TEXT NOT NULL,
    generation   INTEGER NOT NULL,
    complete     INTEGER NOT NULL,
    collected_at TEXT NOT NULL,
    PRIMARY KEY (agent_id, kind)
);

-- Consumer-inventory evidence (v0.6 Phase 2.1). Networks and mounts come straight from the
-- container list response the agent already makes (container.Summary.NetworkSettings.Networks and
-- .Mounts) -- no extra inspect call -- and are the live-attachment half of the consumer projection
-- that answers "what is using this network / this volume". Both are JSON arrays of identity-only
-- records: for mounts specifically, the host-side Source path is deliberately NOT carried, since
-- the projection only needs which named volume is mounted, and transporting host filesystem layout
-- would be a gratuitous disclosure. NULL means "this agent has not reported the field yet"
-- (pre-2.1 agent), which is not the same as the empty array "reported, nothing attached".
ALTER TABLE containers ADD COLUMN networks_json TEXT;
ALTER TABLE containers ADD COLUMN mounts_json TEXT;

-- Per-container platform. A node's own architecture is not a substitute: a node can run containers
-- of another platform under emulation, and a Compose service's instances can straddle nodes, so
-- per-platform image checks and the Compose refresh dispatch binding both need this per container.
-- The empty string means "reported, but unknown" -- older daemons, and image stores that do not
-- populate ImageManifestDescriptor, report no platform at all -- while NULL means "the reporting
-- agent does not report platform". The split matters because the update COALESCEs: an empty string
-- overwrites and clears a platform that has genuinely become unknown, where NULL preserves the
-- stored value. Unknown either way is a first-class state that later phases treat as "cannot
-- refresh", never as a default guess.
ALTER TABLE containers ADD COLUMN platform_os TEXT;
ALTER TABLE containers ADD COLUMN platform_arch TEXT;

-- Sanitized Swarm service references (v0.6 Phase 2.1). services.spec_json is never populated and
-- must not be: internal/api/services/actions.go already notes a service spec may reference
-- secrets, and transporting the whole spec across the wire to reach three reference lists would
-- move far more than the projection needs. These columns carry identity only -- network/config/
-- secret IDs and names, never values, never environment. They are the declared half of the
-- consumer projection, and the only source for configs and secrets, whose objects are Swarm-only.
ALTER TABLE services ADD COLUMN network_refs_json TEXT;
ALTER TABLE services ADD COLUMN config_refs_json TEXT;
ALTER TABLE services ADD COLUMN secret_refs_json TEXT;

-- Volume reclaim evidence (v0.6 Phase 2.1 columns; 2.2 computes the answer). first_seen_at is
-- stamped once, when Runhold first observes the volume, and never overwritten -- it is what stops
-- a long-lived, important named volume that Runhold has only just discovered from being marked
-- reclaimable on its first collection cycle, when "never seen in use" really means "never seen at
-- all". last_seen_used_at is the most recent time any container was observed mounting it.
ALTER TABLE volumes ADD COLUMN first_seen_at TEXT;
ALTER TABLE volumes ADD COLUMN last_seen_used_at TEXT;

-- +goose Down
ALTER TABLE volumes DROP COLUMN last_seen_used_at;
ALTER TABLE volumes DROP COLUMN first_seen_at;
ALTER TABLE services DROP COLUMN secret_refs_json;
ALTER TABLE services DROP COLUMN config_refs_json;
ALTER TABLE services DROP COLUMN network_refs_json;
ALTER TABLE containers DROP COLUMN platform_arch;
ALTER TABLE containers DROP COLUMN platform_os;
ALTER TABLE containers DROP COLUMN mounts_json;
ALTER TABLE containers DROP COLUMN networks_json;
DROP TABLE inventory_coverage;
DROP TABLE agent_node_bindings;
ALTER TABLE agents DROP COLUMN offline_since;
ALTER TABLE nodes DROP COLUMN membership_confirmed_at;
ALTER TABLE nodes DROP COLUMN removed_at;
