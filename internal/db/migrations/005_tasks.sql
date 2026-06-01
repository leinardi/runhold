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
