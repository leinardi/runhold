-- +goose Up
CREATE TABLE IF NOT EXISTS networks (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    network_id   TEXT    NOT NULL UNIQUE,
    agent_id     TEXT    REFERENCES agents(agent_id) ON DELETE SET NULL,
    name         TEXT    NOT NULL,
    driver       TEXT    NOT NULL,
    scope        TEXT    NOT NULL,
    ipam_json    TEXT,                                   -- JSON object
    labels       TEXT,                                   -- JSON object
    internal     INTEGER NOT NULL DEFAULT 0,             -- boolean
    attachable   INTEGER NOT NULL DEFAULT 0,             -- boolean
    ingress      INTEGER NOT NULL DEFAULT 0,             -- boolean
    collected_at TEXT    NOT NULL                        -- RFC 3339 UTC
);

CREATE INDEX IF NOT EXISTS idx_networks_agent_id     ON networks(agent_id);
CREATE INDEX IF NOT EXISTS idx_networks_collected_at ON networks(collected_at);

-- +goose Down
DROP INDEX IF EXISTS idx_networks_collected_at;
DROP INDEX IF EXISTS idx_networks_agent_id;
DROP TABLE IF EXISTS networks;
