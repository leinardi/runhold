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

-- compose_project_declarations records what each of an agent's configured Compose projects
-- declares: its services, and the logical network and volume keys its files name.
--
-- Separate from the capability columns migration 031 added to `agents`, because the two answer
-- different questions on different cadences. Capability is "may this agent refresh this project",
-- one row's worth of state per agent. Declarations are inventory: they feed the consumer model that
-- decides whether a network or volume is safe to remove, they are per project, and they arrive as
-- one whole-set envelope rather than incrementally.
--
-- Rows are declarations, never resources. A network key here is Compose's *model key*, which
-- Compose maps to a real Docker name by prefixing the project -- except for a `name:` or `external:`
-- resource, where it does not. Nothing may match one of these to a real resource by name; matching
-- goes through the Compose labels on the actual object, and a key whose real identity cannot be
-- proven stays unknown.
CREATE TABLE compose_project_declarations (
    -- agent_id references agents so a removed agent's declarations go with it, rather than
    -- lingering to claim resources on behalf of something that no longer exists.
    agent_id       TEXT NOT NULL REFERENCES agents (agent_id) ON DELETE CASCADE,
    project        TEXT NOT NULL,
    -- services, network_keys and volume_keys are JSON arrays of names, sanitized and bounded before
    -- they get here (internal/composedecl). Stored as arrays rather than as child rows because they
    -- are only ever read and replaced as a whole set: a project's declarations are one statement,
    -- and taking half of it apart would invite a reader to see a project mid-replacement.
    services       TEXT NOT NULL DEFAULT '[]',
    network_keys   TEXT NOT NULL DEFAULT '[]',
    volume_keys    TEXT NOT NULL DEFAULT '[]',
    -- collected_at is when the agent gathered this set (RFC 3339 UTC), used for the same freshness
    -- rules as the rest of inventory rather than a second staleness model.
    collected_at   TEXT NOT NULL,
    -- session_id and generation identify the envelope that wrote this row, and they are what a
    -- complete snapshot retracts against: everything this agent declared under a different
    -- (session, generation) is gone. Deliberately not collected_at -- that is a clock the agent
    -- controls, and two snapshots that happened to share a timestamp would retract nothing, leaving
    -- a removed project pinning its resources as in use forever.
    session_id     TEXT NOT NULL DEFAULT '',
    generation     INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (agent_id, project)
) STRICT;

-- The consumer projection asks "which projects declare anything", per agent, so the primary key
-- already serves lookups. This index serves the other direction: a sweep over every agent's
-- declarations when the resource tables are projected.
CREATE INDEX idx_compose_declarations_project ON compose_project_declarations (project);

-- compose_declaration_coverage records the envelope those rows came from: whether the agent could
-- enumerate everything, which session and generation said so, and when.
--
-- One row per agent, and it is what makes an absent project mean something. A *complete* envelope
-- replaces the agent's whole set, so a project that vanished from the agent's configuration
-- disappears by absence. An *incomplete* one deletes nothing and marks coverage unknown, because an
-- acquisition that failed halfway must never be read as "those projects are gone" -- that reading
-- would call a network safe to remove on the strength of a failure.
--
-- Fencing is by session, not by time. generation is monotonic within one connection and meaningless
-- across connections, so a snapshot is compared only against a generation from the same session; a
-- reconnect resets the comparison. That is also why no tombstones are needed anywhere here, and why
-- a project name may legitimately reappear later -- which a tombstone table would have blocked.
CREATE TABLE compose_declaration_coverage (
    agent_id          TEXT PRIMARY KEY REFERENCES agents (agent_id) ON DELETE CASCADE,
    session_id        TEXT NOT NULL,
    generation        INTEGER NOT NULL,
    complete          INTEGER NOT NULL DEFAULT 0,
    incomplete_reason TEXT,
    collected_at      TEXT NOT NULL,
    updated_at        TEXT NOT NULL
) STRICT;

-- +goose Down

DROP TABLE compose_declaration_coverage;
DROP INDEX IF EXISTS idx_compose_declarations_project;
DROP TABLE compose_project_declarations;
