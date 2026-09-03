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

-- size_bytes is what the registry says this platform's image weighs: the config blob plus every
-- layer, as the manifest declares them. It is the download size, not the size on disk — layers are
-- compressed in the registry and shared between images on a node, so a node's disk usage is a
-- different number that only the node can answer.
--
-- NULL means unknown rather than zero: a reference whose last check failed, one checked by a
-- controller older than this migration, or an index whose per-platform manifest could not be
-- fetched. Sizing is informational, so a size that could not be established never fails a check.
ALTER TABLE image_checks ADD COLUMN size_bytes INTEGER;

-- +goose Down
ALTER TABLE image_checks DROP COLUMN size_bytes;
