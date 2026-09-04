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

-- display_name is the operator-facing name for this agent's host, kept apart from hostname because
-- the two answer different questions: hostname is what the machine calls itself and is overwritten
-- from every hello, while this is what an operator decided to call it and must survive a rename of
-- the host. data-model.md has listed it as planned since v0.1.
--
-- Empty means "nobody has named this one", which is why the column is NOT NULL with an empty
-- default rather than nullable: there is one absent value, not two, and every reader falls back to
-- hostname for it.
ALTER TABLE agents ADD COLUMN display_name TEXT NOT NULL DEFAULT '';

-- Backfilled from hostname so an existing installation shows the names it already showed. An agent
-- enrolled before this migration has no operator-chosen name, and the host's own name is the one
-- the console has been using for it all along.
UPDATE agents SET display_name = hostname WHERE display_name = '';

-- +goose Down
ALTER TABLE agents DROP COLUMN display_name;
