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

-- revoked_at records that an admin revoked this agent's credential. Revocation is a separate fact
-- from status, which keeps its connection meaning (online / degraded / offline): a revoked agent is
-- also offline, but an offline agent is not revoked. NULL means not revoked.
--
-- The row itself is kept. Inventory tables reference agents(agent_id) with ON DELETE SET NULL or
-- CASCADE, so deleting a revoked agent would orphan or destroy its history; and token_hash is NOT
-- NULL, so a revoked row keeps an unusable sentinel in it rather than an empty value. Re-enrolling
-- the same hostname later reuses this agent_id, so history and audit references stay attached.
ALTER TABLE agents ADD COLUMN revoked_at TEXT;

-- Hostnames become unique below, so existing duplicates are resolved first rather than making the
-- index fail. Per hostname the most recently seen row is kept as it is (never-seen rows rank last,
-- then the most recent enrollment, then agent_id as a deterministic tie-break). Every other row is
-- revoked -- sentinel hash, so its token can never authenticate again -- and renamed with a suffix
-- derived from its own agent_id, which is unique and so cannot collide. Nothing is deleted: rows
-- that inventory, bindings and audit refer to keep existing.
UPDATE agents
SET revoked_at = strftime('%Y-%m-%dT%H:%M:%SZ', 'now'),
    token_hash = '!revoked',
    hostname   = hostname || '~revoked-' || agent_id
WHERE agent_id IN (
    SELECT agent_id
    FROM (
        SELECT agent_id,
               ROW_NUMBER() OVER (
                   PARTITION BY hostname
                   ORDER BY last_seen_at IS NULL, last_seen_at DESC, enrolled_at DESC, agent_id DESC
               ) AS rank_in_hostname
        FROM agents
    )
    WHERE rank_in_hostname > 1
);

-- One row per hostname, so two concurrent first enrollments of the same host cannot both insert:
-- the loser hits this constraint instead of creating a second identity for the same machine.
CREATE UNIQUE INDEX idx_agents_hostname ON agents (hostname);

-- +goose Down

-- The duplicate rows revoked and renamed on the way up stay revoked and renamed: which of them an
-- operator meant to keep is not recoverable, and restoring their tokens would re-open credentials
-- that were deliberately closed.
DROP INDEX IF EXISTS idx_agents_hostname;
ALTER TABLE agents DROP COLUMN revoked_at;
