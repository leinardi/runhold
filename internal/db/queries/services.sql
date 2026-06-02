-- name: UpsertService :exec
INSERT INTO services (
    service_id, agent_id, name, mode, replicas_desired, replicas_running,
    image_ref, image_digest, stack, ports, labels, spec_json, collected_at
) VALUES (
    ?, ?, ?, ?, ?, ?,
    ?, ?, ?, ?, ?, ?, ?
)
ON CONFLICT(service_id) DO UPDATE SET
    agent_id         = excluded.agent_id,
    name             = excluded.name,
    mode             = excluded.mode,
    replicas_desired = excluded.replicas_desired,
    replicas_running = excluded.replicas_running,
    image_ref        = excluded.image_ref,
    image_digest     = excluded.image_digest,
    stack            = excluded.stack,
    ports            = excluded.ports,
    labels           = excluded.labels,
    spec_json        = excluded.spec_json,
    collected_at     = excluded.collected_at;

-- name: GetServiceByID :one
SELECT * FROM services WHERE service_id = ? LIMIT 1;

-- name: ListServices :many
SELECT * FROM services ORDER BY name ASC;

-- name: ListServicesByStack :many
SELECT * FROM services WHERE stack = ? ORDER BY name ASC;

-- name: DeleteStaleServices :exec
DELETE FROM services WHERE collected_at < ?;

-- name: DeleteServiceByID :exec
DELETE FROM services WHERE service_id = ?;
