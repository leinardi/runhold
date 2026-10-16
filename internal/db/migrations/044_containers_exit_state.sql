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
-- How a container last stopped, or why it never started, from the agent's per-container inspect:
-- the exit code, whether the kernel OOM-killed it (0/1), and the daemon's error string. All three
-- are NULL when no agent has reported them -- a pre-existing row, or an agent that predates
-- reporting them -- which is "unknown", never exit 0, not OOM-killed or no error.
ALTER TABLE containers ADD COLUMN exit_code INTEGER;
ALTER TABLE containers ADD COLUMN oom_killed INTEGER;
ALTER TABLE containers ADD COLUMN error TEXT;

-- +goose Down
ALTER TABLE containers DROP COLUMN error;
ALTER TABLE containers DROP COLUMN oom_killed;
ALTER TABLE containers DROP COLUMN exit_code;
