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

-- outcome holds the structured JSON an audit event renders its Detail column from: an internal/audit
-- Outcome, discriminated by "kind" (see internal/audit/outcome.go). It stores enums, counts, bytes,
-- digests and hostnames only — never prose, so there is nothing in it to redact.
--
-- NULL means the event carries no outcome: a row written before this column existed, or an action
-- whose own name is the whole phrase (inspect.*, inventory.refresh, debug_write).
--
-- Deliberately not prev_state: that column is the *before* state and is invisible to the API on
-- purpose, which is the opposite of what this one is for. Deliberately not a side table either: the
-- relationship is strictly 1:1 and the append happens inside the claim-append-delete transaction
-- SettleAction runs.
--
-- No CHECK on the value. The kind vocabulary will grow, and SQLite cannot add a CHECK to an existing
-- column — each new kind would force a create-copy-drop-rename of the whole table. The vocabulary is
-- enforced where it can be enforced totally, in audit.ParseOutcome, which every reader goes through.
ALTER TABLE audit_events ADD COLUMN outcome TEXT;

-- +goose Down
ALTER TABLE audit_events DROP COLUMN outcome;
