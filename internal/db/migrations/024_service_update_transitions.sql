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

-- service_update_transitions records every Swarm swarm.UpdateStatus.State transition a service
-- passes through (updating -> paused -> rollback_started -> rollback_paused ->
-- rollback_completed, etc). The services table itself only ever holds the *current* state
-- (updated in place on every snapshot), so a rollout that pauses and rolls back leaves no trace
-- of the intermediate states once it settles — the forensics panel and service timeline's swarm
-- lane need the full sequence, not just start+current (observability/services.md §7.3.1/§7.3.2).
--
-- Like docker_events and notification_dispatches, this is append-only history and is pruned
-- after a configurable retention window (config.ServiceUpdateHistoryConfig).
CREATE TABLE IF NOT EXISTS service_update_transitions (
    id             INTEGER PRIMARY KEY,
    service_id     TEXT NOT NULL, -- no FK: history must outlive a removed/re-created service
    state          TEXT NOT NULL, -- swarm.UpdateStatus.State, e.g. updating, rollback_started
    previous_state TEXT NOT NULL DEFAULT '',
    message        TEXT NOT NULL DEFAULT '',
    -- Fixed-width RFC3339 UTC with a full 9-digit fraction, for the same byte-wise ordering and
    -- retention-cutoff reasons documented on docker_events.occurred_at.
    occurred_at    TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_service_update_transitions_service
    ON service_update_transitions(service_id, occurred_at DESC);
CREATE INDEX IF NOT EXISTS idx_service_update_transitions_occurred_at
    ON service_update_transitions(occurred_at);

-- +goose Down

DROP INDEX IF EXISTS idx_service_update_transitions_occurred_at;
DROP INDEX IF EXISTS idx_service_update_transitions_service;
DROP TABLE IF EXISTS service_update_transitions;
