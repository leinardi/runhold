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

-- +goose Up

CREATE TABLE IF NOT EXISTS agents (
    agent_id       TEXT    PRIMARY KEY,
    token_hash     TEXT    NOT NULL,
    hostname       TEXT    NOT NULL,
    os             TEXT    NOT NULL,
    arch           TEXT    NOT NULL,
    engine_version TEXT    NOT NULL,
    swarm_role     TEXT    NOT NULL DEFAULT 'none' CHECK (swarm_role IN ('manager', 'worker', 'none')),
    status         TEXT    NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'inactive')),
    enrolled_at    TEXT    NOT NULL,
    last_seen_at   TEXT,
    last_error     TEXT
);

CREATE INDEX IF NOT EXISTS idx_agents_status ON agents (status);

-- +goose Down

DROP INDEX IF EXISTS idx_agents_status;
DROP TABLE IF EXISTS agents;
