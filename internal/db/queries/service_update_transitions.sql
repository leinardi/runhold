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

-- name: InsertServiceUpdateTransition :exec
INSERT INTO service_update_transitions (
    service_id, state, previous_state, message, occurred_at
) VALUES (?, ?, ?, ?, ?);

-- name: ListServiceUpdateTransitionsByService :many
SELECT id, service_id, state, previous_state, message, occurred_at
FROM service_update_transitions
WHERE service_id = ?
ORDER BY occurred_at DESC, id DESC
LIMIT ?;

-- name: DeleteStaleServiceUpdateTransitions :exec
DELETE FROM service_update_transitions WHERE occurred_at < ?;
