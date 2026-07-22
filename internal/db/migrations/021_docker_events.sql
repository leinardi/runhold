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

-- docker_events stores raw Docker daemon events forwarded by agents (roadmap §16.5, "live
-- Docker event stream"). Unlike the inventory tables, which hold current state only, this is
-- an append-only history feeding the combined service event timeline. Rows are pruned after a
-- configurable retention window (events.retention, default 7 days) — this table grows
-- unboundedly otherwise, since a busy daemon emits events continuously.
--
-- attributes_json holds only the allow-listed actor attributes the agent forwards
-- (identity/outcome keys); arbitrary operator labels and environment values are never stored.
CREATE TABLE IF NOT EXISTS docker_events (
    id              INTEGER PRIMARY KEY,
    agent_id        TEXT    NOT NULL,
    type            TEXT    NOT NULL,  -- container | service | network | volume
    action          TEXT    NOT NULL,  -- start, die, update, ...
    actor_id        TEXT    NOT NULL,
    actor_name      TEXT    NOT NULL DEFAULT '',
    service_id      TEXT,              -- correlation only; no FK (events outlive inventory rows)
    container_id    TEXT,              -- correlation only; no FK
    scope           TEXT    NOT NULL DEFAULT '',
    attributes_json TEXT,
    -- Timestamps are fixed-width RFC3339 UTC with a full 9-digit fraction
    -- (2006-01-02T15:04:05.000000000Z). SQLite compares TEXT byte-wise, so a variable-width
    -- format (Go's RFC3339Nano, which trims trailing zeros) would sort "…:05.1Z" before
    -- "…:05Z" and let the retention cutoff delete events newer than it.
    occurred_at     TEXT    NOT NULL,  -- daemon-reported event time
    received_at     TEXT    NOT NULL   -- controller ingest time
);

CREATE INDEX IF NOT EXISTS idx_docker_events_occurred_at ON docker_events(occurred_at);
CREATE INDEX IF NOT EXISTS idx_docker_events_service     ON docker_events(service_id, occurred_at DESC);
CREATE INDEX IF NOT EXISTS idx_docker_events_container   ON docker_events(container_id, occurred_at DESC);

-- +goose Down

DROP INDEX IF EXISTS idx_docker_events_container;
DROP INDEX IF EXISTS idx_docker_events_service;
DROP INDEX IF EXISTS idx_docker_events_occurred_at;
DROP TABLE IF EXISTS docker_events;
