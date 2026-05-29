-- +goose Up

CREATE TABLE IF NOT EXISTS audit_events (
    id            INTEGER PRIMARY KEY,
    operation_id  TEXT    NOT NULL UNIQUE,
    trigger       TEXT    NOT NULL CHECK (trigger IN ('manual', 'schedule', 'api_token')),
    actor         TEXT    NOT NULL,
    target_type   TEXT    NOT NULL CHECK (target_type IN ('service', 'container', 'node', 'agent', 'job', 'agent_token')),
    target_id     TEXT    NOT NULL,
    target_name   TEXT,
    node_id       TEXT,
    action        TEXT    NOT NULL,
    prev_state    TEXT,
    result        TEXT    NOT NULL CHECK (result IN ('success', 'failure', 'partial')),
    error_details TEXT,
    started_at    TEXT    NOT NULL,
    ended_at      TEXT
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_audit_events_operation_id ON audit_events (operation_id);
CREATE        INDEX IF NOT EXISTS idx_audit_events_started_at   ON audit_events (started_at);
CREATE        INDEX IF NOT EXISTS idx_audit_events_target       ON audit_events (target_type, target_id);
CREATE        INDEX IF NOT EXISTS idx_audit_events_actor        ON audit_events (actor);

-- +goose Down

DROP INDEX IF EXISTS idx_audit_events_actor;
DROP INDEX IF EXISTS idx_audit_events_target;
DROP INDEX IF EXISTS idx_audit_events_started_at;
DROP INDEX IF EXISTS idx_audit_events_operation_id;
DROP TABLE IF EXISTS audit_events;
