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
CREATE TABLE IF NOT EXISTS configs (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    config_id    TEXT    NOT NULL UNIQUE,
    agent_id     TEXT    REFERENCES agents(agent_id) ON DELETE SET NULL,
    name         TEXT    NOT NULL,
    labels       TEXT,                                   -- JSON object (metadata only — values never stored)
    created_at   TEXT,                                   -- RFC 3339 UTC
    updated_at   TEXT,                                   -- RFC 3339 UTC
    collected_at TEXT    NOT NULL                        -- RFC 3339 UTC
);

CREATE INDEX IF NOT EXISTS idx_configs_agent_id     ON configs(agent_id);
CREATE INDEX IF NOT EXISTS idx_configs_collected_at ON configs(collected_at);

-- +goose Down
DROP INDEX IF EXISTS idx_configs_collected_at;
DROP INDEX IF EXISTS idx_configs_agent_id;
DROP TABLE IF EXISTS configs;
