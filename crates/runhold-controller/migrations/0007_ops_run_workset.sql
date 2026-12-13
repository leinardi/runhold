-- This file is part of Runhold.
--
-- Copyright (c) 2026 Roberto Leinardi
--
-- Runhold is free software: you can redistribute it and/or modify
-- it under the terms of the GNU General Public License as published by
-- the Free Software Foundation, either version 3 of the License, or
-- (at your option) any later version.
--
-- Runhold is distributed in the hope that it will be useful,
-- but WITHOUT ANY WARRANTY; without even the implied warranty of
-- MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
-- GNU General Public License for more details.
--
-- You should have received a copy of the GNU General Public License
-- along with Runhold.  If not, see <http://www.gnu.org/licenses/>.

-- A digest refresh's workset and its recovery (maintenance.md §10.14): the Swarm services a run
-- resolved, in the order it refreshes them, with what it planned for each and how far it got, so
-- a run the controller's stop or crash cut short can be resumed over exactly what it left.
-- Rows are keyed by the root run: a resumed run's progress lands on its root's rows.
CREATE TABLE ops_run_targets (
    run_id             TEXT    NOT NULL REFERENCES ops_history(run_id) ON DELETE CASCADE,
    ordinal            INTEGER NOT NULL,
    target_type        TEXT    NOT NULL,
    target_id          TEXT    NOT NULL,
    target_name        TEXT    NOT NULL,
    planned_ref        TEXT    NOT NULL,
    planned_old_digest TEXT    NOT NULL,
    planned_new_digest TEXT,
    state              TEXT    NOT NULL DEFAULT 'pending'
                       CHECK (state IN ('pending', 'dispatched', 'done', 'skipped')),
    result             TEXT,
    operation_id       TEXT,
    gate_baseline      TEXT,
    gate_state         TEXT    NOT NULL DEFAULT 'none'
                       CHECK (gate_state IN ('none', 'waiting', 'passed', 'failed')),
    PRIMARY KEY (run_id, target_type, target_id)
);

CREATE INDEX idx_ops_run_targets_operation ON ops_run_targets(operation_id);

-- Whether a run may be resumed, and the resumed run's link to the run it continues. An existing
-- row was never eligible.
ALTER TABLE ops_history ADD COLUMN recovery TEXT NOT NULL DEFAULT 'none'
    CHECK (recovery IN ('none', 'eligible', 'claimed', 'done', 'expired', 'exhausted'));
ALTER TABLE ops_history ADD COLUMN resumed_from TEXT;
ALTER TABLE ops_history ADD COLUMN attempts INTEGER NOT NULL DEFAULT 0;
