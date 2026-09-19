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

--  This file is part of Runhold.
--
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

-- name: InsertAgent :exec
-- display_name starts as the hostname the agent enrolled with: an agent nobody has named is shown
-- by the name its host answers to, and an operator renaming it later replaces that rather than
-- filling a blank.
INSERT INTO agents (agent_id, token_hash, hostname, os, arch, engine_version, swarm_role, status, enrolled_at, display_name)
VALUES (?, ?, ?, ?, ?, ?, ?, 'offline', ?, ?);

-- name: GetAgentByID :one
-- display_name, agent_version and revoked_at are selected last so the projection matches the table's own
-- column order, which is what lets sqlc hand back the shared row type every reader already converts
-- from.
SELECT agent_id, token_hash, hostname, os, arch, engine_version, swarm_role, status,
       enrolled_at, last_seen_at, last_error, offline_since, protocol_version,
       compose_cli_version, compose_capability, compose_capability_session,
       compose_capability_at, display_name, agent_version, revoked_at
FROM agents
WHERE agent_id = ?;

-- name: UpdateAgentLastSeen :exec
UPDATE agents SET last_seen_at = ? WHERE agent_id = ?;

-- name: ReconcileAgentLiveness :execrows
-- Run once at controller startup, before the listener accepts any agent connection. agents.status
-- is written by the hub as sessions come and go, so a controller that crashes (or is killed before
-- its disconnect handlers run) leaves every then-connected agent persisted as "online" with a NULL
-- offline_since -- forever, if that agent never comes back. The 30-minute offline handoff in
-- internal/db/queries_agent_node_bindings.go reads exactly those two columns, so without this an
-- agent_node_bindings claim for a permanently dead host could never be handed off.
--
-- offline_since is COALESCEd rather than overwritten: an agent the previous process had already
-- observed going offline keeps its real, earlier timestamp (that offline time was genuinely
-- observed), while one that looked online at the crash -- or an "offline" row predating migration
-- 029, which has no offline_since at all -- is stamped with the restart time. Stamping "now"
-- rather than last_seen_at is deliberate: the controller was down, so it cannot claim to have
-- observed the agent as unreachable during that window, and a restored snapshot must not
-- immediately hand off a live agent's node.
UPDATE agents
SET status        = 'offline',
    offline_since = COALESCE(offline_since, ?)
WHERE status <> 'offline' OR offline_since IS NULL;

-- name: ListAgents :many
SELECT agent_id, token_hash, hostname, os, arch, engine_version, swarm_role, status,
       enrolled_at, last_seen_at, last_error, offline_since, protocol_version,
       compose_cli_version, compose_capability, compose_capability_session,
       compose_capability_at, display_name, agent_version, revoked_at
FROM agents
ORDER BY enrolled_at DESC;

-- name: SetAgentDisplayNameIfEmpty :exec
-- Names an agent that has never been named, from the hostname its hello carried. Guarded on empty
-- rather than written unconditionally: display_name is the operator's answer to what this host is
-- called, and a hello arriving after a rename must not overwrite it with the machine's own idea.
UPDATE agents SET display_name = ? WHERE agent_id = ? AND display_name = '';

-- name: SetAgentProtocolVersion :exec
-- The agent's own advertisement, from Hello. Persisted separately from the capability report
-- because it answers a different question: not "what can this agent do right now" but "will this
-- agent ever tell us". An agent that never sends a capability object is unsupported if its protocol
-- version says so, and merely not-yet-reported if it does not.
UPDATE agents SET protocol_version = ? WHERE agent_id = ?;

-- name: SetAgentVersion :exec
-- The Runhold build the agent reports in Hello. Written on every hello, an empty version included:
-- an agent that no longer says which build it is must not keep the version an earlier build
-- reported.
UPDATE agents SET agent_version = ? WHERE agent_id = ?;

-- name: ClearAgentComposeCapability :exec
-- Run on every new agent connection, before anything the new session says is accepted.
--
-- Heartbeats are periodic, so without this a reconnected agent would keep serving the previous
-- session's persisted capability until its next heartbeat arrived -- a window of up to a full
-- heartbeat interval in which the console would offer a refresh based on facts from a connection
-- that no longer exists, and on an agent that may have been restarted precisely because its Compose
-- tooling changed. Clearing makes that window read as capability-not-yet-reported, which is
-- transient and never offers anything.
UPDATE agents
SET compose_capability         = NULL,
    compose_capability_session = NULL,
    compose_capability_at      = NULL,
    compose_cli_version        = NULL
WHERE agent_id = ?;

-- name: UpdateAgentComposeCapability :exec
-- Accept one capability report, stamped with the session that sent it. The session is recorded so a
-- reader can prove the report belongs to the session it is acting on rather than trusting that the
-- clear above ran.
UPDATE agents
SET compose_capability         = ?,
    compose_capability_session = ?,
    compose_capability_at      = ?,
    compose_cli_version        = ?
WHERE agent_id = ?;

-- name: CountAgentsByStatus :many
-- One row per status the enrolled agents are currently in, for the controller-status summary.
-- Grouped in SQL rather than counted over ListAgents because the caller wants a few numbers, not
-- every agent's token hash and capability record.
--
-- Revoked rows are excluded: their status still reads 'offline' (a revoked agent's session is torn
-- down), but they are no longer part of the fleet an operator is watching, and counting them there
-- would show a permanent offline agent for every credential ever withdrawn. CountRevokedAgents
-- reports them separately.
SELECT status, COUNT(*) AS count
FROM agents
WHERE revoked_at IS NULL
GROUP BY status;

-- name: CountRevokedAgents :one
-- How many enrolled rows have had their credential withdrawn -- the separate fact the status
-- counts above deliberately exclude.
SELECT COUNT(*) AS count
FROM agents
WHERE revoked_at IS NOT NULL;

-- name: RevokeAgent :execrows
-- Revokes an agent's credential: revoked_at is stamped and token_hash overwritten with a sentinel
-- that is not a bcrypt hash, so no token can ever verify against it again even if a reader forgot
-- to check revoked_at. The row is kept (see migration 041). Guarded on not already revoked, so a
-- second revoke changes nothing and reports zero rows.
UPDATE agents
SET revoked_at = ?,
    token_hash = '!revoked'
WHERE agent_id = ? AND revoked_at IS NULL;

-- name: ReenrollRevokedAgent :one
-- Enrollment of a hostname whose agent was revoked: the same row, so the same agent_id and every
-- history and audit reference to it, gets a fresh token hash and is un-revoked. One statement,
-- conditional on the row still being revoked: an enrollment racing another for the same hostname
-- finds the row already reclaimed, updates nothing and gets no row back, which the caller reports
-- as a conflict rather than silently taking over the winner's identity.
UPDATE agents
SET token_hash     = ?,
    os             = ?,
    arch           = ?,
    engine_version = ?,
    swarm_role     = ?,
    enrolled_at    = ?,
    status         = 'offline',
    last_error     = NULL,
    revoked_at     = NULL
WHERE hostname = ? AND revoked_at IS NOT NULL
RETURNING agent_id;
