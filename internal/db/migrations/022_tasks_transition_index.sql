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

-- Backs ListRecentTasksByService (the service event timeline's task lane), which orders by
-- "most recently transitioned" — the last non-NULL of finished_at / started_at / created_at.
-- Without an index on that expression, idx_tasks_service_id narrows to the service but SQLite
-- still materializes and sorts every one of its retained tasks before applying LIMIT, so a
-- ?limit=1 request on a service with a long task history costs the same as a full read.
--
-- The expression must be written exactly as the query writes it: SQLite matches expression
-- indexes textually (after normalization), so a reordered COALESCE would silently not be used.
CREATE INDEX IF NOT EXISTS idx_tasks_service_transition
    ON tasks(service_id, COALESCE(finished_at, started_at, created_at) DESC, id DESC);

-- +goose Down

DROP INDEX IF EXISTS idx_tasks_service_transition;
