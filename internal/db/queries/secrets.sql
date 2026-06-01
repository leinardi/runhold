-- name: UpsertSecret :exec
INSERT INTO secrets (
    secret_id, agent_id, name, labels, created_at, updated_at, collected_at
) VALUES (
    ?, ?, ?, ?, ?, ?, ?
)
ON CONFLICT(secret_id) DO UPDATE SET
    agent_id     = excluded.agent_id,
    name         = excluded.name,
    labels       = excluded.labels,
    created_at   = excluded.created_at,
    updated_at   = excluded.updated_at,
    collected_at = excluded.collected_at;

-- name: GetSecretByID :one
SELECT * FROM secrets WHERE secret_id = ? LIMIT 1;

-- name: ListSecrets :many
SELECT * FROM secrets ORDER BY name ASC;

-- name: ListSecretsByAgent :many
SELECT * FROM secrets WHERE agent_id = ? ORDER BY name ASC;

-- name: DeleteStaleSecrets :exec
DELETE FROM secrets WHERE collected_at < ?;
