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

-- name: UpsertService :execrows
-- Every manager-role agent independently collects and reports the whole cluster's services, so a
-- delayed message from one manager must never overwrite a fresher write another manager already
-- committed. The WHERE guard makes the UPDATE branch a no-op (0 rows affected, checked by the
-- caller in internal/transport/hub/hub.go) instead of reverting to stale data. version (Swarm's
-- own raft object version, see migration 026) is the primary ordering: it is clock-independent,
-- so it is correct even when two managers' snapshots land within the same collected_at second or
-- their wall clocks are skewed. collected_at only breaks a tie on equal version -- i.e. the
-- object genuinely did not change between the two writes, so neither can be considered staler.
-- version = 0 means "unknown" (a pre-upgrade agent that predates this column, decoding as the
-- Go zero value, not a real Swarm version) rather than "definitely oldest" -- if either side is
-- 0 the guard falls back to collected_at alone, exactly as it behaved before version existed.
-- Without this, the first agent upgraded to report a real version permanently locks out every
-- other still-old agent's writes for that row (0 can never beat a positive version), freezing
-- that row's state for the rest of the rolling upgrade.
-- created_at keeps the stored value when the incoming one is NULL: a service's creation time never
-- changes, and during a rolling upgrade a not-yet-upgraded manager reports NULL with a newer
-- collected_at, which would otherwise erase the known value.
-- NOTE: keep this comment block plain-ASCII -- sqlc v1.29.0 mis-parses a later query in this file
-- when a non-ASCII byte (e.g. an em dash) appears in a comment directly above an
-- "ON CONFLICT ... WHERE" query.
INSERT INTO services (
    service_id, agent_id, name, mode, replicas_desired, replicas_running,
    image_ref, image_digest, declared_image_ref, stack, ports, labels, spec_json, collected_at,
    version, update_state, update_msg, update_started_at, update_completed_at, previous_image,
    network_refs_json, config_refs_json, secret_refs_json, created_at
) VALUES (
    ?, ?, ?, ?, ?, ?,
    ?, ?, ?, ?, ?, ?, ?, ?,
    ?, ?, ?, ?, ?, ?,
    ?, ?, ?, ?
)
ON CONFLICT(service_id) DO UPDATE SET
    agent_id          = excluded.agent_id,
    name              = excluded.name,
    mode              = excluded.mode,
    replicas_desired  = excluded.replicas_desired,
    replicas_running  = excluded.replicas_running,
    image_ref         = excluded.image_ref,
    image_digest      = excluded.image_digest,
    declared_image_ref = excluded.declared_image_ref,
    stack             = excluded.stack,
    ports             = excluded.ports,
    labels            = excluded.labels,
    spec_json         = excluded.spec_json,
    collected_at      = excluded.collected_at,
    version              = excluded.version,
    update_state        = excluded.update_state,
    update_msg          = excluded.update_msg,
    update_started_at   = excluded.update_started_at,
    update_completed_at = excluded.update_completed_at,
    previous_image       = excluded.previous_image,
    network_refs_json    = COALESCE(excluded.network_refs_json, services.network_refs_json),
    config_refs_json     = COALESCE(excluded.config_refs_json, services.config_refs_json),
    secret_refs_json     = COALESCE(excluded.secret_refs_json, services.secret_refs_json),
    created_at           = COALESCE(excluded.created_at, services.created_at)
WHERE (
        (excluded.version = 0 OR services.version = 0)
        AND excluded.collected_at >= services.collected_at
      )
   OR (
        excluded.version > 0 AND services.version > 0
        AND (
              excluded.version > services.version
           OR (excluded.version = services.version AND excluded.collected_at >= services.collected_at)
        )
      );

-- Every read below replaces the stored replicas_running column with a live count from tasks
-- rather than trusting services.replicas_running as written. Docker's own ServiceStatus.
-- RunningTasks (what dockerclient/services.go stores into that column) is a computed aggregate
-- that is NOT reflected in the service's own Swarm object version (Meta.Version.Index) -- a task
-- starting or stopping does not bump the service's version, only its own. So a delayed,
-- equal-version service snapshot can still carry a stale replicas_running that the version guard
-- above has no way to reject (it never even looks at task state), producing a wrong replica
-- count or a false status transition. tasks.current_state is version/collected_at-guarded per
-- row (see UpsertTask), so counting from tasks directly gives a count that's never staler than
-- each individual task's own freshest known state.
-- name: GetServiceByID :one
SELECT
    services.id, services.service_id, services.agent_id, services.name, services.mode,
    services.replicas_desired,
    (SELECT COUNT(*) FROM tasks
       WHERE tasks.service_id = services.service_id AND tasks.current_state = 'running'
    ) AS replicas_running,
    services.image_ref, services.image_digest, services.stack, services.ports, services.labels,
    services.spec_json, services.collected_at, services.declared_image_ref,
    services.update_state, services.update_msg, services.update_started_at,
    services.update_completed_at, services.previous_image, services.version,
    services.network_refs_json, services.config_refs_json, services.secret_refs_json,
    services.created_at
FROM services WHERE services.service_id = ? LIMIT 1;

-- name: ListServices :many
SELECT
    services.id, services.service_id, services.agent_id, services.name, services.mode,
    services.replicas_desired,
    (SELECT COUNT(*) FROM tasks
       WHERE tasks.service_id = services.service_id AND tasks.current_state = 'running'
    ) AS replicas_running,
    services.image_ref, services.image_digest, services.stack, services.ports, services.labels,
    services.spec_json, services.collected_at, services.declared_image_ref,
    services.update_state, services.update_msg, services.update_started_at,
    services.update_completed_at, services.previous_image, services.version,
    services.network_refs_json, services.config_refs_json, services.secret_refs_json,
    services.created_at
FROM services ORDER BY services.name ASC;

-- name: ListServicesByStack :many
SELECT
    services.id, services.service_id, services.agent_id, services.name, services.mode,
    services.replicas_desired,
    (SELECT COUNT(*) FROM tasks
       WHERE tasks.service_id = services.service_id AND tasks.current_state = 'running'
    ) AS replicas_running,
    services.image_ref, services.image_digest, services.stack, services.ports, services.labels,
    services.spec_json, services.collected_at, services.declared_image_ref,
    services.update_state, services.update_msg, services.update_started_at,
    services.update_completed_at, services.previous_image, services.version,
    services.network_refs_json, services.config_refs_json, services.secret_refs_json,
    services.created_at
FROM services WHERE services.stack = ? ORDER BY services.name ASC;

-- The labels of every service, without the spec: a container list reads its owning service's
-- runhold.managed from here, and loading spec_json for every service to do it would be waste.
-- name: ListServiceLabels :many
SELECT services.service_id, services.labels FROM services;

-- name: DeleteServiceByID :exec
DELETE FROM services WHERE service_id = ?;
