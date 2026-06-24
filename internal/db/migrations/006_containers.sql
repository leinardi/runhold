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
CREATE TABLE IF NOT EXISTS containers (
    id               INTEGER PRIMARY KEY AUTOINCREMENT,
    container_id     TEXT    NOT NULL UNIQUE,
    agent_id         TEXT    REFERENCES agents(agent_id) ON DELETE SET NULL,
    node_id          TEXT    REFERENCES nodes(node_id) ON DELETE SET NULL,
    name             TEXT    NOT NULL,
    image_ref        TEXT    NOT NULL,
    image_id         TEXT,
    status           TEXT    NOT NULL,
    health_status    TEXT,
    restart_count    INTEGER NOT NULL DEFAULT 0,
    ports            TEXT,                                -- JSON array
    labels           TEXT,                               -- JSON object
    compose_project  TEXT,                               -- from com.docker.compose.project label
    compose_service  TEXT,                               -- from com.docker.compose.service label
    swarm_task_id    TEXT,                               -- from com.docker.swarm.task.id label
    swarm_service_id TEXT,                               -- from com.docker.swarm.service.id label
    created_at       TEXT,                               -- RFC 3339 UTC
    started_at       TEXT,                               -- RFC 3339 UTC
    finished_at      TEXT,                               -- RFC 3339 UTC
    collected_at     TEXT    NOT NULL                    -- RFC 3339 UTC
);

CREATE INDEX IF NOT EXISTS idx_containers_agent_id       ON containers(agent_id);
CREATE INDEX IF NOT EXISTS idx_containers_node_id        ON containers(node_id);
CREATE INDEX IF NOT EXISTS idx_containers_status         ON containers(status);
CREATE INDEX IF NOT EXISTS idx_containers_swarm_service  ON containers(swarm_service_id);
CREATE INDEX IF NOT EXISTS idx_containers_collected_at   ON containers(collected_at);

-- +goose Down
DROP INDEX IF EXISTS idx_containers_collected_at;
DROP INDEX IF EXISTS idx_containers_swarm_service;
DROP INDEX IF EXISTS idx_containers_status;
DROP INDEX IF EXISTS idx_containers_node_id;
DROP INDEX IF EXISTS idx_containers_agent_id;
DROP TABLE IF EXISTS containers;
