-- +goose Up
CREATE TABLE IF NOT EXISTS secrets (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    secret_id    TEXT    NOT NULL UNIQUE,
    agent_id     TEXT    REFERENCES agents(agent_id) ON DELETE SET NULL,
    name         TEXT    NOT NULL,
    labels       TEXT,                                   -- JSON object (metadata only — values NEVER stored)
    created_at   TEXT,                                   -- RFC 3339 UTC
    updated_at   TEXT,                                   -- RFC 3339 UTC
    collected_at TEXT    NOT NULL                        -- RFC 3339 UTC
);

CREATE INDEX IF NOT EXISTS idx_secrets_agent_id     ON secrets(agent_id);
CREATE INDEX IF NOT EXISTS idx_secrets_collected_at ON secrets(collected_at);

-- +goose Down
DROP INDEX IF EXISTS idx_secrets_collected_at;
DROP INDEX IF EXISTS idx_secrets_agent_id;
DROP TABLE IF EXISTS secrets;
