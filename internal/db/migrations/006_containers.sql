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
