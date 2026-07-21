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

-- +goose NO TRANSACTION
-- Down needs to toggle PRAGMA foreign_keys around the table rebuild below, and that pragma
-- is a no-op inside a transaction — so this migration manages its own BEGIN/COMMIT instead
-- of goose's default per-migration transaction. See the Down section for why.

-- +goose Up
-- Swarm-native update/rollback forensics (§7.3.1 in observability/services.md). Populated
-- from swarm.Service.UpdateStatus and swarm.Service.PreviousSpec by the v0.5 forensics
-- pipeline. Distinct from the image-freshness `updateState` derived at request time from
-- image_checks: these columns carry Docker's own rollout state
-- (updating/paused/completed/rollback_started/rollback_paused/rollback_completed).
ALTER TABLE services ADD COLUMN update_state TEXT;
ALTER TABLE services ADD COLUMN update_msg TEXT;
ALTER TABLE services ADD COLUMN update_started_at TEXT;
ALTER TABLE services ADD COLUMN update_completed_at TEXT;
ALTER TABLE services ADD COLUMN previous_image TEXT;

-- +goose Down
-- SQLite does not support DROP COLUMN before 3.35; use table-rebuild pattern. Two hazards
-- addressed here, per SQLite's own "Making Other Kinds Of Table Schema Changes" recipe:
--   1. A bare "CREATE TABLE ... AS SELECT" would drop id, the PRIMARY KEY, the
--      UNIQUE(service_id) constraint, the agent_id FK, and all indexes — rebuild the exact
--      pre-020 schema instead so ON CONFLICT(service_id) in UpsertService and the
--      tasks.service_id FK keep working.
--   2. With PRAGMA foreign_keys=ON (internal/db/db.go), DROP TABLE on a table that is the
--      parent of a FK (tasks.service_id, containers.service_id, both ON DELETE SET NULL)
--      performs an implicit "DELETE FROM services" first, firing those SET NULL actions on
--      every referencing row. Disable foreign_keys for the rebuild — which requires being
--      outside a transaction, hence NO TRANSACTION above — then re-enable it, wrapping the
--      rebuild itself in an explicit transaction to keep it atomic.
PRAGMA foreign_keys=OFF;

BEGIN TRANSACTION;

CREATE TABLE services_new (
    id                 INTEGER PRIMARY KEY AUTOINCREMENT,
    service_id         TEXT    NOT NULL UNIQUE,
    agent_id           TEXT    REFERENCES agents(agent_id) ON DELETE SET NULL,
    name               TEXT    NOT NULL,
    mode               TEXT    NOT NULL,
    replicas_desired   INTEGER,
    replicas_running   INTEGER,
    image_ref          TEXT    NOT NULL,
    image_digest       TEXT,
    stack              TEXT,
    ports              TEXT,
    labels             TEXT,
    spec_json          TEXT,
    collected_at       TEXT    NOT NULL,
    declared_image_ref TEXT
);

INSERT INTO services_new (
    id, service_id, agent_id, name, mode, replicas_desired, replicas_running,
    image_ref, image_digest, stack, ports, labels, spec_json, collected_at, declared_image_ref
)
SELECT
    id, service_id, agent_id, name, mode, replicas_desired, replicas_running,
    image_ref, image_digest, stack, ports, labels, spec_json, collected_at, declared_image_ref
FROM services;

DROP TABLE services;
ALTER TABLE services_new RENAME TO services;

CREATE INDEX IF NOT EXISTS idx_services_agent_id     ON services(agent_id);
CREATE INDEX IF NOT EXISTS idx_services_collected_at ON services(collected_at);
CREATE INDEX IF NOT EXISTS idx_services_stack        ON services(stack);

COMMIT;

PRAGMA foreign_keys=ON;
