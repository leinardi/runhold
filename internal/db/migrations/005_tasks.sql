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
CREATE TABLE IF NOT EXISTS tasks (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    task_id         TEXT    NOT NULL UNIQUE,
    service_id      TEXT    REFERENCES services(service_id) ON DELETE SET NULL,
    node_id         TEXT    REFERENCES nodes(node_id) ON DELETE SET NULL,
    agent_id        TEXT    REFERENCES agents(agent_id) ON DELETE SET NULL,
    slot            INTEGER,
    image_ref       TEXT    NOT NULL,
    image_digest    TEXT,
    current_state   TEXT    NOT NULL,
    desired_state   TEXT    NOT NULL,
    error           TEXT,
    exit_code       INTEGER,
    container_id    TEXT,
    collected_at    TEXT    NOT NULL                      -- RFC 3339 UTC
);

CREATE INDEX IF NOT EXISTS idx_tasks_service_id    ON tasks(service_id);
CREATE INDEX IF NOT EXISTS idx_tasks_node_id       ON tasks(node_id);
CREATE INDEX IF NOT EXISTS idx_tasks_current_state ON tasks(current_state);
CREATE INDEX IF NOT EXISTS idx_tasks_collected_at  ON tasks(collected_at);

-- +goose Down
DROP INDEX IF EXISTS idx_tasks_collected_at;
DROP INDEX IF EXISTS idx_tasks_current_state;
DROP INDEX IF EXISTS idx_tasks_node_id;
DROP INDEX IF EXISTS idx_tasks_service_id;
DROP TABLE IF EXISTS tasks;
