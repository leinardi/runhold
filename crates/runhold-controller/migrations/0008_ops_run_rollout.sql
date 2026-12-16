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
-- A digest refresh's rollout tracking (maintenance.md §10.3): a refreshed service holds its run's
-- concurrency slot until its rollout is terminal or times out, also across a restart that resumes
-- the run. Rows are armed with the lease, waiting from the settlement, done once the runner
-- recorded the rollout's verdict; a lease released unsent clears them.
ALTER TABLE ops_run_targets ADD COLUMN rollout_state TEXT NOT NULL DEFAULT 'none'
    CHECK (rollout_state IN ('none', 'armed', 'waiting', 'done'));
-- The service version the agent wrote at; only a later version shows the rollout. NULL when the
-- agent did not report it (an old agent, a lost answer).
ALTER TABLE ops_run_targets ADD COLUMN rollout_floor INTEGER;
ALTER TABLE ops_run_targets ADD COLUMN rollout_old_image TEXT;
ALTER TABLE ops_run_targets ADD COLUMN rollout_new_image TEXT;
-- Another update was seen during the rollout: its terminal state is no longer this refresh's.
ALTER TABLE ops_run_targets ADD COLUMN rollout_foreign INTEGER NOT NULL DEFAULT 0;
-- The dispatch's own report line when its answer was ambiguous; NULL when it applied.
ALTER TABLE ops_run_targets ADD COLUMN rollout_dispatch_result TEXT;
ALTER TABLE ops_run_targets ADD COLUMN rollout_dispatch_detail TEXT;
-- The line the rollout's verdict gave, and the run that recorded it.
ALTER TABLE ops_run_targets ADD COLUMN rollout_result TEXT;
ALTER TABLE ops_run_targets ADD COLUMN rollout_detail TEXT;
ALTER TABLE ops_run_targets ADD COLUMN rollout_run_id TEXT;
