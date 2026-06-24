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
CREATE TABLE IF NOT EXISTS services (
    id             INTEGER PRIMARY KEY AUTOINCREMENT,
    service_id     TEXT    NOT NULL UNIQUE,
    agent_id       TEXT    REFERENCES agents(agent_id) ON DELETE SET NULL,
    name           TEXT    NOT NULL,
    mode           TEXT    NOT NULL,                     -- replicated | global | replicated-job | global-job
    replicas_desired INTEGER,
    replicas_running INTEGER,
    image_ref      TEXT    NOT NULL,
    image_digest   TEXT,
    stack          TEXT,
    ports          TEXT,                                 -- JSON array
    labels         TEXT,                                 -- JSON object
    spec_json      TEXT,                                 -- raw inspect JSON (non-secret fields only)
    collected_at   TEXT    NOT NULL                      -- RFC 3339 UTC
);

CREATE INDEX IF NOT EXISTS idx_services_agent_id    ON services(agent_id);
CREATE INDEX IF NOT EXISTS idx_services_collected_at ON services(collected_at);
CREATE INDEX IF NOT EXISTS idx_services_stack        ON services(stack);

-- +goose Down
DROP INDEX IF EXISTS idx_services_stack;
DROP INDEX IF EXISTS idx_services_collected_at;
DROP INDEX IF EXISTS idx_services_agent_id;
DROP TABLE IF EXISTS services;
