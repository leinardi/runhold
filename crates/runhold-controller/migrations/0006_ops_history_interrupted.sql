-- This file is part of Runhold.
--
-- Copyright (c) 2026 Roberto Leinardi
--
-- Runhold is free software: you can redistribute it and/or modify
-- it under the terms of the GNU General Public License as published by
-- the Free Software Foundation, either version 3 of the License, or
-- (at your option) any later version.
--
-- Runhold is distributed in the hope that it will be useful,
-- but WITHOUT ANY WARRANTY; without even the implied warranty of
-- MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
-- GNU General Public License for more details.
--
-- You should have received a copy of the GNU General Public License
-- along with Runhold.  If not, see <http://www.gnu.org/licenses/>.

-- A run the controller's shutdown cut short ends 'interrupted' (maintenance.md §10.14). SQLite
-- cannot alter a CHECK, so the table is rebuilt with the same columns, rows and indexes; nothing
-- references it.
CREATE TABLE ops_history_new (
    id           INTEGER PRIMARY KEY,
    run_id       TEXT    NOT NULL UNIQUE,
    job_name     TEXT    NOT NULL,
    job_type     TEXT    NOT NULL CHECK (job_type IN ('digest_refresh', 'prune', 'scan')),
    trigger      TEXT    NOT NULL CHECK (trigger IN ('manual', 'schedule', 'api_token')),
    actor        TEXT    NOT NULL,
    status       TEXT    NOT NULL CHECK (status IN ('running', 'completed', 'failed', 'partial', 'skipped', 'interrupted')),
    dry_run      INTEGER NOT NULL DEFAULT 0,
    started_at   TEXT    NOT NULL,
    ended_at     TEXT,
    summary_json TEXT,
    detail_json  TEXT
);

INSERT INTO ops_history_new (
    id, run_id, job_name, job_type, trigger, actor, status, dry_run, started_at, ended_at,
    summary_json, detail_json
)
SELECT id, run_id, job_name, job_type, trigger, actor, status, dry_run, started_at, ended_at,
       summary_json, detail_json
FROM ops_history;

DROP TABLE ops_history;
ALTER TABLE ops_history_new RENAME TO ops_history;

CREATE INDEX idx_ops_history_started_at ON ops_history(started_at);
CREATE INDEX idx_ops_history_job_type   ON ops_history(job_type);
CREATE INDEX idx_ops_history_job_name    ON ops_history(job_name, started_at DESC);
