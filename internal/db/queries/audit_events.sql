--  This file is part of DriftLock.
--
--  Copyright (c) 2026 Roberto Leinardi
--
--  DriftLock is free software: you can redistribute it and/or modify
--  it under the terms of the GNU General Public License as published by
--  the Free Software Foundation, either version 3 of the License, or
--  (at your option) any later version.
--
--  DriftLock is distributed in the hope that it will be useful,
--  but WITHOUT ANY WARRANTY; without even the implied warranty of
--  MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
--  GNU General Public License for more details.
--
--  You should have received a copy of the GNU General Public License
--  along with DriftLock.  If not, see <http://www.gnu.org/licenses/>.

-- name: InsertAuditEvent :exec
INSERT INTO audit_events (
    operation_id, trigger, actor, target_type, target_id, target_name,
    node_id, action, prev_state, result, error_details, started_at, ended_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: ListAuditEvents :many
SELECT id, operation_id, trigger, actor, target_type, target_id, target_name,
       node_id, action, prev_state, result, error_details, started_at, ended_at
FROM audit_events
ORDER BY started_at DESC
LIMIT ? OFFSET ?;
