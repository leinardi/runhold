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
CREATE TABLE IF NOT EXISTS image_update_history (
    id             TEXT    NOT NULL PRIMARY KEY,  -- UUID v4
    service_id     TEXT    NOT NULL,
    image_ref      TEXT    NOT NULL,
    old_digest     TEXT,                          -- digest before the refresh; NULL if unknown
    new_digest     TEXT,                          -- digest after the refresh; NULL on failure
    outcome        TEXT    NOT NULL,              -- applied / skipped / failed
    failure_class  TEXT,                          -- populated when outcome=failed
    failure_detail TEXT,
    actor          TEXT    NOT NULL,              -- user or "scheduler"
    started_at     INTEGER NOT NULL,              -- Unix seconds
    finished_at    INTEGER                        -- NULL while in-flight (not currently used)
);

CREATE INDEX IF NOT EXISTS idx_image_update_history_service ON image_update_history(service_id, started_at DESC);
CREATE INDEX IF NOT EXISTS idx_image_update_history_image  ON image_update_history(image_ref,   started_at DESC);

-- +goose Down
DROP INDEX IF EXISTS idx_image_update_history_image;
DROP INDEX IF EXISTS idx_image_update_history_service;
DROP TABLE IF EXISTS image_update_history;
