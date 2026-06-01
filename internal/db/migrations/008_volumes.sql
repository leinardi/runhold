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
