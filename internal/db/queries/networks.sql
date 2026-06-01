-- name: UpsertNetwork :exec
INSERT INTO networks (
    network_id, agent_id, name, driver, scope,
    ipam_json, labels, internal, attachable, ingress, collected_at
) VALUES (
    ?, ?, ?, ?, ?,
    ?, ?, ?, ?, ?, ?
)
ON CONFLICT(network_id) DO UPDATE SET
    agent_id     = excluded.agent_id,
    name         = excluded.name,
    driver       = excluded.driver,
    scope        = excluded.scope,
    ipam_json    = excluded.ipam_json,
    labels       = excluded.labels,
    internal     = excluded.internal,
    attachable   = excluded.attachable,
    ingress      = excluded.ingress,
    collected_at = excluded.collected_at;

-- name: GetNetworkByID :one
SELECT * FROM networks WHERE network_id = ? LIMIT 1;

-- name: ListNetworks :many
SELECT * FROM networks ORDER BY name ASC;

-- name: ListNetworksByAgent :many
SELECT * FROM networks WHERE agent_id = ? ORDER BY name ASC;

-- name: DeleteStaleNetworks :exec
DELETE FROM networks WHERE collected_at < ?;
