# Runtime Actions

[Feature index](README.md) / Runtime Actions

## 8. Runtime Action Features

### 8.1 Swarm Service Restart

Purpose:

- Recreate service tasks without changing service configuration.

Expected behavior:

- Trigger a rolling restart.
- Respect service update configuration where possible.
- Show progress.
- Show failed tasks if restart fails.
- Record audit operation.

Heads-up:

- Docker may expose this as a service update operation.
- The UI should make clear that the service definition is not being semantically changed.

### 8.2 Swarm Service Remove

Purpose:

- Remove an existing Swarm service from runtime.

Expected behavior:

- Require confirmation.
- Show service name and image.
- Show dependent resources if known.
- Record audit operation.

Heads-up:

- This is destructive runtime state removal.
- IaC may recreate the service on the next deployment run.
- Removing a service does not remove external volumes/data unless Docker or the app does so separately.

### 8.3 Container Restart

Purpose:

- Restart a standalone/Compose container or a specific container runtime instance.

Heads-up:

- For Swarm-managed containers, prefer service restart.
- Restarting a Swarm task container directly may cause confusing task state.

### 8.4 Container Stop

Purpose:

- Stop a container runtime instance.

Allowed for:

- Standalone containers.
- Compose containers.

Warn for:

- Swarm-managed containers.

Do not provide as a service-level action.

### 8.5 Container Remove

Purpose:

- Remove a container runtime instance.

Heads-up:

- Removing a Swarm-managed container may result in Swarm recreating it.
- Removing a Compose container may require Compose/IaC to recreate it later.

### 8.6 Network Remove

Purpose:

- Remove unused Docker networks.

Rules:

- Allow only if unused.
- Show attached containers/services before allowing removal.
- Require confirmation.

Heads-up:

- Overlay networks may be cluster-scoped.
- Local networks are node-scoped.
- Removing networks created by IaC may be undone by the next deployment.

### 8.7 Volume Remove

Purpose:

- Remove unused Docker volumes.

Rules:

- Allow only if unused.
- Require strong confirmation.
- Show mount history if known.
- Prefer manual removal, not automated, for named volumes.

Heads-up:

- Volumes may contain important persistent data.
- Volume deletion is often irreversible.
- Scheduled volume pruning should be disabled by default.

### 8.8 Config and Secret Remove

Purpose:

- Remove unused Swarm configs/secrets.

Rules:

- Allow only if unused.
- Do not display secret values.
- Show which services reference the config/secret.
- Require confirmation.

Do not support:

- Creating secrets/configs.
- Editing secrets/configs.
- Reading secret values.

## Related

- [Security auditability](security.md#56-auditability)
- [Maintenance jobs](maintenance.md)
- [Volume safety](edge-cases.md#1510-volume-safety)
