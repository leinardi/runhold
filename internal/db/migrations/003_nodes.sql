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
CREATE TABLE nodes (
    id               INTEGER PRIMARY KEY,
    node_id          TEXT    NOT NULL UNIQUE,
    agent_id         TEXT,
    hostname         TEXT    NOT NULL,
    role             TEXT    NOT NULL,
    availability     TEXT    NOT NULL,
    status           TEXT    NOT NULL,
    manager_status   TEXT,
    engine_version   TEXT    NOT NULL,
    os               TEXT    NOT NULL,
    arch             TEXT    NOT NULL,
    addr             TEXT,
    labels           TEXT,
    cpu_count        INTEGER,
    mem_bytes        INTEGER,
    last_seen_at     TEXT,
    last_prune_at    TEXT,
    last_prune_result TEXT
);

CREATE UNIQUE INDEX idx_nodes_node_id ON nodes(node_id);
CREATE INDEX idx_nodes_agent_id ON nodes(agent_id);

-- +goose Down
DROP INDEX IF EXISTS idx_nodes_agent_id;
DROP INDEX IF EXISTS idx_nodes_node_id;
DROP TABLE IF EXISTS nodes;
