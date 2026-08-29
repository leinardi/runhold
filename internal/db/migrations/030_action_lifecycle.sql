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

-- audit_events is rebuilt to widen two CHECK constraints. SQLite cannot alter a CHECK in place,
-- so this is the create-copy-drop-rename dance -- and it must reproduce the table as migration 019
-- left it, run_id column and idx_audit_events_run_id index included. A naive rebuild from 001's
-- definition would silently drop the run_id linking that v0.4a's run reports depend on.
--
-- target_type gains the four resource kinds Phase 3 can remove, plus compose_service: the Compose
-- refresh endpoint's target is a cmp_ workload rather than any single container, so it needs a
-- legal audit target type of its own, and adding it here rather than in Phase 6 avoids a second
-- rebuild of this table.
--
-- result gains `indeterminate`: a terminal outcome meaning the mutation may or may not have taken
-- effect -- a forced kill, a lost transport, or an intent the sweep had to settle without ever
-- learning the answer. It is NOT "pending": an audit event is only ever appended once the outcome
-- is decided, and `indeterminate` is a decision about what is knowable, not a placeholder.
CREATE TABLE audit_events_new (
    id            INTEGER PRIMARY KEY,
    operation_id  TEXT    NOT NULL UNIQUE,
    trigger       TEXT    NOT NULL CHECK (trigger IN ('manual', 'schedule', 'api_token')),
    actor         TEXT    NOT NULL,
    target_type   TEXT    NOT NULL CHECK (target_type IN (
        'service', 'container', 'node', 'agent', 'job', 'agent_token',
        'network', 'volume', 'config', 'secret', 'compose_service'
    )),
    target_id     TEXT    NOT NULL,
    target_name   TEXT,
    node_id       TEXT,
    action        TEXT    NOT NULL,
    prev_state    TEXT,
    result        TEXT    NOT NULL CHECK (result IN (
        'success', 'failure', 'partial', 'indeterminate'
    )),
    error_details TEXT,
    started_at    TEXT    NOT NULL,
    ended_at      TEXT,
    run_id        TEXT
);

INSERT INTO audit_events_new (
    id, operation_id, trigger, actor, target_type, target_id, target_name, node_id,
    action, prev_state, result, error_details, started_at, ended_at, run_id
)
SELECT
    id, operation_id, trigger, actor, target_type, target_id, target_name, node_id,
    action, prev_state, result, error_details, started_at, ended_at, run_id
FROM audit_events;

DROP TABLE audit_events;
ALTER TABLE audit_events_new RENAME TO audit_events;

CREATE UNIQUE INDEX idx_audit_events_operation_id ON audit_events (operation_id);
CREATE        INDEX idx_audit_events_started_at   ON audit_events (started_at);
CREATE        INDEX idx_audit_events_target       ON audit_events (target_type, target_id);
CREATE        INDEX idx_audit_events_actor        ON audit_events (actor);
CREATE        INDEX idx_audit_events_run_id       ON audit_events (run_id);

-- action_intents records that a mutation is about to be dispatched, and is the reason
-- audit_events can stay append-only. data-model.md declares that table an immutable log that
-- external sinks read, so a "write a pending row then UPDATE it" design would break a stated
-- contract and leak non-events to sinks. Intent lives here instead, is never exported, and is
-- deleted the moment its outcome is appended.
--
-- The row is also the dispatch lease. Quarantine only exists once a result has settled, which
-- leaves the entire in-flight window unguarded: refresh A dispatches, refresh B checks, sees no
-- quarantine, and dispatches too. Blocking has to start at dispatch, and this row is written at
-- exactly that moment -- so the UNIQUE constraint below IS the lease, and a second concurrent
-- insert for the same target fails rather than reaching the agent.
--
-- The plan calls for a partial unique index "over active intents"; no partial predicate is needed
-- because settling deletes the row, so every row present is by definition active. If a future
-- change keeps settled intents around, this becomes a partial index on that condition.
--
-- run_id is captured before the lifecycle detaches from the request, because v0.4a's run-to-audit
-- linking depends on it and losing it would silently unlink scheduled work from its run report.
CREATE TABLE action_intents (
    operation_id TEXT NOT NULL PRIMARY KEY,
    trigger      TEXT NOT NULL CHECK (trigger IN ('manual', 'schedule', 'api_token')),
    actor        TEXT NOT NULL,
    target_type  TEXT NOT NULL,
    target_id    TEXT NOT NULL,
    target_name  TEXT,
    node_id      TEXT,
    action       TEXT NOT NULL,
    prev_state   TEXT,
    run_id       TEXT,
    started_at   TEXT NOT NULL
);

CREATE UNIQUE INDEX idx_action_intents_target ON action_intents (target_type, target_id);
CREATE        INDEX idx_action_intents_started_at ON action_intents (started_at);

-- action_quarantines blocks further dispatch against a target whose last outcome was
-- indeterminate -- the mutation may still be in flight, so repeating it could run a second one
-- concurrently with the first.
--
-- Durable, not a runtime flag, because it has to survive exactly the events that produce it: an
-- in-memory quarantine evaporates on controller restart or agent reconnect, and the scheduled
-- digest-refresh job dispatches from the controller, so agent-side state could never gate it --
-- the next cron tick would fire a second `compose up` into a daemon still running the first.
--
-- Cleared only by an audited admin acknowledgement. Never by an inventory cycle: inventory
-- reporting a plausible-looking state is not evidence that the in-flight mutation finished.
CREATE TABLE action_quarantines (
    target_type  TEXT NOT NULL,
    target_id    TEXT NOT NULL,
    operation_id TEXT NOT NULL,
    reason       TEXT NOT NULL,
    created_at   TEXT NOT NULL,
    PRIMARY KEY (target_type, target_id)
);

-- +goose Down
DROP TABLE action_quarantines;
DROP INDEX IF EXISTS idx_action_intents_started_at;
DROP INDEX IF EXISTS idx_action_intents_target;
DROP TABLE action_intents;

CREATE TABLE audit_events_old (
    id            INTEGER PRIMARY KEY,
    operation_id  TEXT    NOT NULL UNIQUE,
    trigger       TEXT    NOT NULL CHECK (trigger IN ('manual', 'schedule', 'api_token')),
    actor         TEXT    NOT NULL,
    target_type   TEXT    NOT NULL CHECK (target_type IN ('service', 'container', 'node', 'agent', 'job', 'agent_token')),
    target_id     TEXT    NOT NULL,
    target_name   TEXT,
    node_id       TEXT,
    action        TEXT    NOT NULL,
    prev_state    TEXT,
    result        TEXT    NOT NULL CHECK (result IN ('success', 'failure', 'partial')),
    error_details TEXT,
    started_at    TEXT    NOT NULL,
    ended_at      TEXT,
    run_id        TEXT
);

-- Rows the narrower CHECKs cannot represent are dropped rather than silently rewritten: an audit
-- event is a record of what happened, and coercing an indeterminate outcome into "failure" would
-- assert something this migration does not know.
INSERT INTO audit_events_old (
    id, operation_id, trigger, actor, target_type, target_id, target_name, node_id,
    action, prev_state, result, error_details, started_at, ended_at, run_id
)
SELECT
    id, operation_id, trigger, actor, target_type, target_id, target_name, node_id,
    action, prev_state, result, error_details, started_at, ended_at, run_id
FROM audit_events
WHERE result IN ('success', 'failure', 'partial')
  AND target_type IN ('service', 'container', 'node', 'agent', 'job', 'agent_token');

DROP TABLE audit_events;
ALTER TABLE audit_events_old RENAME TO audit_events;

CREATE UNIQUE INDEX idx_audit_events_operation_id ON audit_events (operation_id);
CREATE        INDEX idx_audit_events_started_at   ON audit_events (started_at);
CREATE        INDEX idx_audit_events_target       ON audit_events (target_type, target_id);
CREATE        INDEX idx_audit_events_actor        ON audit_events (actor);
CREATE        INDEX idx_audit_events_run_id       ON audit_events (run_id);
