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
CREATE TABLE IF NOT EXISTS volumes (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    volume_name  TEXT    NOT NULL,
    agent_id     TEXT    REFERENCES agents(agent_id) ON DELETE SET NULL,
    driver       TEXT    NOT NULL,
    scope        TEXT    NOT NULL,
    mountpoint   TEXT,
    labels       TEXT,                                   -- JSON object
    options      TEXT,                                   -- JSON object
    collected_at TEXT    NOT NULL,                       -- RFC 3339 UTC
    UNIQUE(volume_name, agent_id)
);

CREATE INDEX IF NOT EXISTS idx_volumes_agent_id     ON volumes(agent_id);
CREATE INDEX IF NOT EXISTS idx_volumes_collected_at ON volumes(collected_at);

-- +goose Down
DROP INDEX IF EXISTS idx_volumes_collected_at;
DROP INDEX IF EXISTS idx_volumes_agent_id;
DROP TABLE IF EXISTS volumes;
