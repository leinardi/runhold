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
ALTER TABLE tasks ADD COLUMN created_at  TEXT;
ALTER TABLE tasks ADD COLUMN started_at  TEXT;
ALTER TABLE tasks ADD COLUMN finished_at TEXT;

-- +goose Down
-- SQLite ≥3.35 (2021-03-12) supports DROP COLUMN; verify floor before running.
ALTER TABLE tasks DROP COLUMN finished_at;
ALTER TABLE tasks DROP COLUMN started_at;
ALTER TABLE tasks DROP COLUMN created_at;
