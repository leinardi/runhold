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

-- name: InsertNotificationDispatch :exec
INSERT INTO notification_dispatches (
    event, severity, target_type, target_id, channel, outcome, error_class, summary, dispatched_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: ListNotificationDispatchesByTarget :many
SELECT id, event, severity, target_type, target_id, channel, outcome, error_class, summary,
       dispatched_at
FROM notification_dispatches
WHERE target_type = ? AND target_id = ?
ORDER BY dispatched_at DESC, id DESC
LIMIT ?;

-- name: DeleteStaleNotificationDispatches :exec
DELETE FROM notification_dispatches WHERE dispatched_at < ?;
