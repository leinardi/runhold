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
-- Stores the raw image spec from the service definition (e.g. nginx:1.27@sha256:…)
-- so the engine can distinguish an operator-declared digest pin from a runtime-resolved one.
ALTER TABLE services ADD COLUMN declared_image_ref TEXT;

-- +goose Down
-- SQLite does not support DROP COLUMN before 3.35; use table-rebuild pattern.
CREATE TABLE services_backup AS SELECT
    service_id, agent_id, name, mode, replicas_desired, replicas_running,
    image_ref, image_digest, stack, ports, labels, spec_json, collected_at
FROM services;
DROP TABLE services;
ALTER TABLE services_backup RENAME TO services;
