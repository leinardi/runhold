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

-- ops_history records scheduled/manual maintenance job runs (digest refresh, image scan; prune
-- joins in v0.4b). Separate from audit_events because a single run produces one multi-resource
-- summary report rather than a per-target audit row (roadmap §16.4a, maintenance.md §10.7).
CREATE TABLE IF NOT EXISTS ops_history (
    id           INTEGER PRIMARY KEY,
    run_id       TEXT    NOT NULL UNIQUE,  -- UUID v4
    job_name     TEXT    NOT NULL,
    job_type     TEXT    NOT NULL CHECK (job_type IN ('digest_refresh', 'prune', 'scan')),
    trigger      TEXT    NOT NULL CHECK (trigger IN ('manual', 'schedule', 'api_token')),
    actor        TEXT    NOT NULL,
    status       TEXT    NOT NULL CHECK (status IN ('running', 'completed', 'failed', 'partial', 'skipped')),
    dry_run      INTEGER NOT NULL DEFAULT 0,
    started_at   TEXT    NOT NULL,
    ended_at     TEXT,
    summary_json TEXT,  -- {"scanned":N,"updated":N,"skipped":N,"failed":N}
    detail_json  TEXT   -- [{service,serviceId,node,image,oldDigest,newDigest,result,detail,durationMs}]
);

CREATE INDEX IF NOT EXISTS idx_ops_history_started_at ON ops_history(started_at);
CREATE INDEX IF NOT EXISTS idx_ops_history_job_type   ON ops_history(job_type);
CREATE INDEX IF NOT EXISTS idx_ops_history_job_name    ON ops_history(job_name, started_at DESC);

-- +goose Down

DROP INDEX IF EXISTS idx_ops_history_job_name;
DROP INDEX IF EXISTS idx_ops_history_job_type;
DROP INDEX IF EXISTS idx_ops_history_started_at;
DROP TABLE IF EXISTS ops_history;
