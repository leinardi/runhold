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
