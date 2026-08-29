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

-- name: InsertActionIntent :exec
-- Acquires the dispatch lease for a target and records what is about to happen. The UNIQUE index
-- on (target_type, target_id) makes this insert the acquisition: a second concurrent attempt for
-- the same target fails here, and since intent insertion gates dispatch, that caller never reaches
-- the agent. See migration 030.
INSERT INTO action_intents (
    operation_id, trigger, actor, target_type, target_id, target_name, node_id,
    action, prev_state, run_id, started_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: GetActionIntentByTarget :one
SELECT operation_id, trigger, actor, target_type, target_id, target_name, node_id,
       action, prev_state, run_id, started_at
FROM action_intents
WHERE target_type = ? AND target_id = ?;

-- name: ListExpiredActionIntents :many
-- Intents older than the expiry cutoff, for the sweep. An intent this old belongs to an operation
-- whose controller died before it could settle: no live caller can still be waiting on it, because
-- every action budget is well inside the cutoff.
SELECT operation_id, trigger, actor, target_type, target_id, target_name, node_id,
       action, prev_state, run_id, started_at
FROM action_intents
WHERE started_at < ?
ORDER BY started_at ASC;

-- name: DeleteActionIntent :execrows
-- The claim half of claim-append-delete. Returning zero rows means someone else already settled
-- this operation, so the caller must not append an audit event for it -- that is what keeps a
-- late-completing action and a concurrent sweep from both writing, which operation_id's NOT NULL
-- UNIQUE constraint would turn into a hard failure for one of them.
DELETE FROM action_intents WHERE operation_id = ?;

-- name: UpsertActionQuarantine :exec
-- Recorded in the same transaction that appends an indeterminate audit event, so a quarantine can
-- never be missing for an outcome that demanded one. DO NOTHING on conflict: the target is already
-- blocked, and the earliest unresolved operation is the one an operator needs to investigate.
INSERT INTO action_quarantines (target_type, target_id, operation_id, reason, created_at)
VALUES (?, ?, ?, ?, ?)
ON CONFLICT(target_type, target_id) DO NOTHING;

-- name: GetActionQuarantine :one
SELECT target_type, target_id, operation_id, reason, created_at
FROM action_quarantines
WHERE target_type = ? AND target_id = ?;

-- name: ListActionQuarantines :many
SELECT target_type, target_id, operation_id, reason, created_at
FROM action_quarantines
ORDER BY created_at ASC;

-- name: DeleteActionQuarantine :execrows
-- Cleared only by an audited admin acknowledgement. Returning zero rows means there was nothing to
-- acknowledge, which the handler reports as a 404 rather than a silent success.
DELETE FROM action_quarantines WHERE target_type = ? AND target_id = ?;
