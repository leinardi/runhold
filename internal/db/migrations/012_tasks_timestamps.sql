-- +goose Up
ALTER TABLE tasks ADD COLUMN created_at  TEXT;
ALTER TABLE tasks ADD COLUMN started_at  TEXT;
ALTER TABLE tasks ADD COLUMN finished_at TEXT;

-- +goose Down
-- SQLite ≥3.35 (2021-03-12) supports DROP COLUMN; verify floor before running.
ALTER TABLE tasks DROP COLUMN finished_at;
ALTER TABLE tasks DROP COLUMN started_at;
ALTER TABLE tasks DROP COLUMN created_at;
