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

-- image_update_history is rebuilt so its outcome vocabulary is enforced by the schema rather than
-- described in a comment, and so it can express the two states a Compose refresh can end in that
-- `applied | skipped | failed` cannot.
--
-- `partial`: Runhold looked and saw a mixed result -- some instances refreshed, some not. It is an
-- observation, and flattening it into `failed` would hide that part of the workload did move, while
-- flattening it into `applied` would claim the whole of it did.
--
-- `timeout`: Runhold could not establish what happened -- a force-killed command, a lost transport,
-- a postcondition it could not evaluate. The audit event for these already records
-- `indeterminate` (migration 030); until now the history row beside it had to say `failed`, which
-- asserts the mutation did not happen. That is a claim Runhold cannot make, and the two records
-- disagreeing about the same operation is worse than either being vague.
--
-- The old column carried no CHECK at all, so the copy below is written as a backfill rather than a
-- straight SELECT: any value outside the vocabulary lands as `failed`, since a row that cannot be
-- classified is not one to report as a successful refresh -- and a CHECK violation here would fail
-- the migration and take the controller down at startup.
CREATE TABLE image_update_history_new (
    id             TEXT    NOT NULL PRIMARY KEY,  -- UUID v4
    service_id     TEXT    NOT NULL,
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
    id, service_id, image_ref, old_digest, new_digest, outcome,
    failure_class, failure_detail, actor, started_at, finished_at
)
SELECT
    id, service_id, image_ref, old_digest, new_digest,
    CASE
        WHEN outcome IN ('applied', 'skipped', 'failed', 'partial', 'timeout') THEN outcome
        ELSE 'failed'
    END,
    failure_class, failure_detail, actor, started_at, finished_at
FROM image_update_history;

DROP INDEX IF EXISTS idx_image_update_history_image;
DROP INDEX IF EXISTS idx_image_update_history_service;
DROP TABLE image_update_history;
ALTER TABLE image_update_history_new RENAME TO image_update_history;

CREATE INDEX idx_image_update_history_service ON image_update_history (service_id, started_at DESC);
CREATE INDEX idx_image_update_history_image   ON image_update_history (image_ref,  started_at DESC);

-- +goose Down

-- Reverting narrows the vocabulary, so it is lossy by definition: `partial` and `timeout` have no
-- spelling in the three-value set, and both become `failed`. That is the direction that loses the
-- least -- a row that says failed understates a partial refresh and overstates a timeout, but
-- neither claims a refresh landed that may not have.
CREATE TABLE image_update_history_old (
    id             TEXT    NOT NULL PRIMARY KEY,
    service_id     TEXT    NOT NULL,
    image_ref      TEXT    NOT NULL,
    old_digest     TEXT,
    new_digest     TEXT,
    outcome        TEXT    NOT NULL,              -- applied / skipped / failed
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
    id, service_id, image_ref, old_digest, new_digest,
    CASE WHEN outcome IN ('partial', 'timeout') THEN 'failed' ELSE outcome END,
    failure_class, failure_detail, actor, started_at, finished_at
FROM image_update_history;

DROP INDEX IF EXISTS idx_image_update_history_image;
DROP INDEX IF EXISTS idx_image_update_history_service;
DROP TABLE image_update_history;
ALTER TABLE image_update_history_old RENAME TO image_update_history;

CREATE INDEX idx_image_update_history_service ON image_update_history (service_id, started_at DESC);
CREATE INDEX idx_image_update_history_image   ON image_update_history (image_ref,  started_at DESC);
