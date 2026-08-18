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

-- anonymous records that the last successful check for (image_ref, platform) resolved with no
-- matched registry credential (images.md §9.10.2) -- distinguishing a deliberately anonymous
-- public-registry resolution from one backed by a configured credential. Set on a successful
-- check with no matched credential; cleared on a later successful check that does match one.
-- Left untouched by a failed check, so a registry error never overwrites the last known state.
ALTER TABLE image_checks ADD COLUMN anonymous INTEGER NOT NULL DEFAULT 0;

-- This release also changes what image_ref is keyed by: internal/imagecheck.Engine.persistCheck
-- now writes the *resolved* reference (a runhold.declared-image label or DeclaredImageRef spec
-- override can point a service's declared image at a different registry entirely), not the
-- service's declared ImageRef. Every row already in this table was written under the old,
-- declared-ref keying. Left in place, a pre-upgrade row can be silently misread post-upgrade: an
-- overridden service's own row would go missing (nothing exists yet under its resolved key, so it
-- reports no data until its next check), while an unrelated, unoverridden service whose declared
-- ImageRef happens to match the stale key would inherit that row's leftover state -- including a
-- no-credential/anonymous flag that was never actually about it. image_checks is a cache, not
-- authoritative state (the next scan cycle repopulates it), so clearing it here is safe and cheap
-- compared to leaving corrupted-by-construction rows in place indefinitely on a controller where
-- scans run infrequently or are disabled.
DELETE FROM image_checks;

-- +goose Down
ALTER TABLE image_checks DROP COLUMN anonymous;
