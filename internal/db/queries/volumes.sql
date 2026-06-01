-- name: UpsertVolume :exec
INSERT INTO volumes (
    volume_name, agent_id, driver, scope, mountpoint, labels, options, collected_at
) VALUES (
    ?, ?, ?, ?, ?, ?, ?, ?
)
ON CONFLICT(volume_name, agent_id) DO UPDATE SET
    driver       = excluded.driver,
    scope        = excluded.scope,
    mountpoint   = excluded.mountpoint,
    labels       = excluded.labels,
    options      = excluded.options,
    collected_at = excluded.collected_at;

-- name: GetVolumeByNameAndAgent :one
SELECT * FROM volumes WHERE volume_name = ? AND agent_id = ? LIMIT 1;

-- name: ListVolumes :many
SELECT * FROM volumes ORDER BY volume_name ASC;

-- name: ListVolumesByAgent :many
SELECT * FROM volumes WHERE agent_id = ? ORDER BY volume_name ASC;

-- name: DeleteStaleVolumes :exec
DELETE FROM volumes WHERE collected_at < ?;
