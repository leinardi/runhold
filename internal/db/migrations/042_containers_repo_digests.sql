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

-- Every repo digest the agent's image inspect reported for the image this container runs, as a
-- JSON array of name@sha256 strings. image_digest keeps the one digest the update check compares;
-- this is the full list the container page shows. NULL means the agent reported none -- a locally
-- built image legitimately has no repo digest -- or its image inspect failed. It is overwritten on
-- every upsert rather than COALESCEd, like image_digest: both come from the same inspect and share
-- its lifetime, so a list that is gone now must not survive from an earlier reading.
ALTER TABLE containers ADD COLUMN repo_digests_json TEXT;

-- +goose Down
ALTER TABLE containers DROP COLUMN repo_digests_json;
