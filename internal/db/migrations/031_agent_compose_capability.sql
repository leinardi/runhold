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

-- protocol_version is what the agent itself advertises in Hello (wire.HelloPayload.ProtocolVersion),
-- persisted so the controller can tell two states apart that otherwise look identical: an agent that
-- predates Compose capability reporting and will never send one, and an agent that supports it and
-- has not sent one yet. The first is permanent and actionable (upgrade the agent); the second is
-- transient and resolves within a heartbeat. Deriving that distinction from the *absence* of a
-- capability object cannot work, which is why it is a positive claim the agent makes.
--
-- 0 is what a pre-v0.6 agent's Hello decodes to, and is also the default for every row that existed
-- before this migration -- correct in both cases, since neither has advertised anything.
ALTER TABLE agents ADD COLUMN protocol_version INTEGER NOT NULL DEFAULT 0;

-- compose_cli_version is the Compose plugin version the agent reported being able to invoke. NULL
-- when no capability has been reported this session; empty when the agent reported that it cannot
-- invoke one at all.
ALTER TABLE agents ADD COLUMN compose_cli_version TEXT;

-- compose_capability is the sanitized capability report as JSON (internal/composecap.Capability):
-- per-project refresh eligibility with reasons, the normalized registry hosts the agent holds
-- credentials for, and the completeness flag for each of those two sets. Host names only -- no
-- secret material and no usernames ever cross the wire, so this column can never hold a credential.
--
-- NULL means "not reported for the current session", which is the state the whole session fence
-- rests on: the hub clears this column on every connect, so a report from a connection that no
-- longer exists can never answer whether refresh may be offered now. A NULL here never reads as
-- eligible and never reads as ineligible -- it is capability-not-yet-reported.
ALTER TABLE agents ADD COLUMN compose_capability TEXT;

-- compose_capability_session is the hub session ID (session.sessionID) that reported the row above.
-- Clearing on connect is what invalidates a stale report; recording the session is what lets a
-- reader prove the report belongs to the session it is about to act on, rather than trusting that
-- the clear happened. Both together, because one is a write that could be missed and the other is a
-- check that cannot be.
ALTER TABLE agents ADD COLUMN compose_capability_session TEXT;

-- compose_capability_at is when the report was accepted, for display and for diagnosing an agent
-- whose capability stopped refreshing while its session stayed up.
ALTER TABLE agents ADD COLUMN compose_capability_at TEXT;

-- +goose Down

ALTER TABLE agents DROP COLUMN compose_capability_at;
ALTER TABLE agents DROP COLUMN compose_capability_session;
ALTER TABLE agents DROP COLUMN compose_capability;
ALTER TABLE agents DROP COLUMN compose_cli_version;
ALTER TABLE agents DROP COLUMN protocol_version;
