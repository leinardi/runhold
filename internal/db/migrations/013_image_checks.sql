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
CREATE TABLE IF NOT EXISTS image_checks (
    image_ref       TEXT    NOT NULL,
    platform        TEXT    NOT NULL,   -- e.g. linux/amd64
    remote_digest   TEXT,               -- platform-specific manifest digest
    index_digest    TEXT,               -- top-level manifest list digest; NULL for single-arch
    failure_class   TEXT,               -- auth/forbidden/not_found/rate_limited/tls/manifest_mismatch/transport; NULL on success
    failure_detail  TEXT,
    last_check_at   INTEGER NOT NULL,   -- Unix seconds
    last_success_at INTEGER,            -- Unix seconds; NULL if never succeeded
    PRIMARY KEY (image_ref, platform)
);

-- +goose Down
DROP TABLE IF EXISTS image_checks;
