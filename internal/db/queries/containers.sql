-- name: UpsertContainer :exec
INSERT INTO containers (
    container_id, agent_id, node_id, name, image_ref, image_id,
    status, health_status, restart_count, ports, labels,
    compose_project, compose_service, swarm_task_id, swarm_service_id,
    created_at, started_at, finished_at, collected_at
) VALUES (
    ?, ?, ?, ?, ?, ?,
    ?, ?, ?, ?, ?,
    ?, ?, ?, ?,
    ?, ?, ?, ?
)
ON CONFLICT(container_id) DO UPDATE SET
    agent_id         = excluded.agent_id,
    node_id          = excluded.node_id,
    name             = excluded.name,
    image_ref        = excluded.image_ref,
    image_id         = excluded.image_id,
    status           = excluded.status,
    health_status    = excluded.health_status,
    restart_count    = excluded.restart_count,
    ports            = excluded.ports,
    labels           = excluded.labels,
    compose_project  = excluded.compose_project,
    compose_service  = excluded.compose_service,
    swarm_task_id    = excluded.swarm_task_id,
    swarm_service_id = excluded.swarm_service_id,
    created_at       = excluded.created_at,
    started_at       = excluded.started_at,
    finished_at      = excluded.finished_at,
    collected_at     = excluded.collected_at;

-- name: GetContainerByID :one
SELECT * FROM containers WHERE container_id = ? LIMIT 1;

-- name: ListContainers :many
SELECT * FROM containers ORDER BY name ASC;

-- name: ListContainersByAgent :many
SELECT * FROM containers WHERE agent_id = ? ORDER BY name ASC;

-- name: ListContainersByNode :many
SELECT * FROM containers WHERE node_id = ? ORDER BY name ASC;

-- name: ListContainersByStatus :many
SELECT * FROM containers WHERE status = ? ORDER BY name ASC;

-- name: ListContainersBySwarmService :many
SELECT * FROM containers WHERE swarm_service_id = ? ORDER BY name ASC;

-- name: DeleteStaleContainers :exec
DELETE FROM containers WHERE collected_at < ?;

-- name: DeleteContainerByID :exec
DELETE FROM containers WHERE container_id = ?;
