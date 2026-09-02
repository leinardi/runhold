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

-- image_update_history is rebuilt onto a generic target identity.
--
-- `service_id TEXT NOT NULL` is the reason this is a rebuild rather than an ALTER: a Compose
-- workload has no service ID, so the column cannot be satisfied and no amount of adding columns
-- beside it would let a Compose refresh record its history at all. The table now names its target
-- the way the audit log already does -- a type, an ID and a name -- so one refresh chain can serve
-- both kinds of workload without either one wearing the other's identity.
--
-- target_name is nullable and carries no meaning for the rows migrated here: a pre-v0.6 row never
-- recorded one, and inventing one from today's services would attribute a name to a run that
-- happened when the service may have been called something else.
--
-- The service index becomes a target index. Every lookup this table serves is "the history of one
-- target", and (target_type, target_id) is what identifies one now -- an index on target_id alone
-- would let a Compose project and a Swarm service that happen to share an ID collide in the same
-- history view.
CREATE TABLE image_update_history_new (
    id             TEXT    NOT NULL PRIMARY KEY,  -- UUID v4
    target_type    TEXT    NOT NULL CHECK (target_type IN ('service', 'compose_service')),
    target_id      TEXT    NOT NULL,
    target_name    TEXT,                          -- NULL when the run predates generic targets
    image_ref      TEXT    NOT NULL,
    old_digest     TEXT,                          -- digest before the refresh; NULL if unknown
    new_digest     TEXT,                          -- digest after the refresh; NULL when none landed
    outcome        TEXT    NOT NULL CHECK (outcome IN (
        'applied', 'skipped', 'failed', 'partial', 'timeout'
    )),
    failure_class  TEXT,                          -- populated when the outcome is not applied
    failure_detail TEXT,
    actor          TEXT    NOT NULL,              -- user or "scheduler"
    started_at     INTEGER NOT NULL,              -- Unix seconds
    finished_at    INTEGER                        -- NULL while in-flight (not currently used)
);

INSERT INTO image_update_history_new (
    id, target_type, target_id, target_name, image_ref, old_digest, new_digest, outcome,
    failure_class, failure_detail, actor, started_at, finished_at
)
SELECT
    id, 'service', service_id, NULL, image_ref, old_digest, new_digest, outcome,
    failure_class, failure_detail, actor, started_at, finished_at
FROM image_update_history;

DROP INDEX IF EXISTS idx_image_update_history_image;
DROP INDEX IF EXISTS idx_image_update_history_service;
DROP TABLE image_update_history;
ALTER TABLE image_update_history_new RENAME TO image_update_history;

CREATE INDEX idx_image_update_history_target
    ON image_update_history (target_type, target_id, started_at DESC);
CREATE INDEX idx_image_update_history_image
    ON image_update_history (image_ref, started_at DESC);

-- +goose Down

-- Reverting narrows the table back to Swarm services, which cannot hold a Compose run at all:
-- service_id is NOT NULL and a Compose workload has no service ID, so copying one would put a
-- project identity in a column every reader treats as a Swarm service. Those rows are dropped
-- rather than disguised -- losing history is bad, and history that names the wrong object is
-- worse.
CREATE TABLE image_update_history_old (
    id             TEXT    NOT NULL PRIMARY KEY,
    service_id     TEXT    NOT NULL,
    image_ref      TEXT    NOT NULL,
    old_digest     TEXT,
    new_digest     TEXT,
    outcome        TEXT    NOT NULL CHECK (outcome IN (
        'applied', 'skipped', 'failed', 'partial', 'timeout'
    )),
    failure_class  TEXT,
    failure_detail TEXT,
    actor          TEXT    NOT NULL,
    started_at     INTEGER NOT NULL,
    finished_at    INTEGER
);

INSERT INTO image_update_history_old (
    id, service_id, image_ref, old_digest, new_digest, outcome,
    failure_class, failure_detail, actor, started_at, finished_at
)
SELECT
    id, target_id, image_ref, old_digest, new_digest, outcome,
    failure_class, failure_detail, actor, started_at, finished_at
FROM image_update_history
WHERE target_type = 'service';

DROP INDEX IF EXISTS idx_image_update_history_image;
DROP INDEX IF EXISTS idx_image_update_history_target;
DROP TABLE image_update_history;
ALTER TABLE image_update_history_old RENAME TO image_update_history;

CREATE INDEX idx_image_update_history_service ON image_update_history (service_id, started_at DESC);
CREATE INDEX idx_image_update_history_image   ON image_update_history (image_ref,  started_at DESC);
