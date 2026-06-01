-- name: UpsertConfig :exec
INSERT INTO configs (
    config_id, agent_id, name, labels, created_at, updated_at, collected_at
) VALUES (
    ?, ?, ?, ?, ?, ?, ?
)
ON CONFLICT(config_id) DO UPDATE SET
    agent_id     = excluded.agent_id,
    name         = excluded.name,
    labels       = excluded.labels,
    created_at   = excluded.created_at,
    updated_at   = excluded.updated_at,
    collected_at = excluded.collected_at;

-- name: GetConfigByID :one
SELECT * FROM configs WHERE config_id = ? LIMIT 1;

-- name: ListConfigs :many
SELECT * FROM configs ORDER BY name ASC;

-- name: ListConfigsByAgent :many
SELECT * FROM configs WHERE agent_id = ? ORDER BY name ASC;

-- name: DeleteStaleConfigs :exec
DELETE FROM configs WHERE collected_at < ?;
