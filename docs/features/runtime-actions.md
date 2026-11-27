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
- A service whose spec still attaches networks through the deprecated top-level `Spec.Networks`
  field is refused with `service_update_unsupported` (409) before anything is sent: an update would
  drop those networks. See [edge cases
  §15.15](edge-cases.md#1515-services-with-legacy-top-level-networks).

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
- Removing a service does not remove external volumes/data unless Docker or the app does so
  separately.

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
- Local networks are node-scoped, so a local network's removal is audited under its node. A
  Swarm-scoped network's names no node: it exists on the whole cluster.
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

### 8.9 Removal dispatch authority (v0.6)

A removal has to run where the object actually lives, and the agent recorded on an inventory row is
not that answer: inventory upserts overwrite `agent_id` with whichever agent reported the object
last, and every node in a Swarm sees the same overlay network — so an overlay network's recorded
agent is routinely a worker, which cannot remove it.

Routing is therefore by Docker **scope**, resolved at dispatch time from live session state (the
controller's `dispatcher::Router`):

| Object | Runs on |
| --- | --- |
| `scope = local` networks; volumes (node-qualified by nature) | The owning agent — the only node that can see the object |
| `scope = swarm` networks, configs, secrets | An agent confirmed to be a Swarm manager |

Scope, not driver: scope is one of `local`/`swarm`/`global`, while drivers are arbitrary strings a
plugin can supply, so "bridge versus overlay" does not partition the space. Anything outside
`local`/`swarm` is refused here as well as by the removal allowlist.

"Confirmed manager" means the session currently holding cluster-wide authority — the one that
reported itself Raft leader on consecutive snapshots, cross-checked and fenced against competing
claims by the hub. The `agents.swarm_role` column is not used for this: it is self-reported once at
`hello`, so a demoted manager still claims to be one, and a cluster-wide destructive action must not
be aimed at an unverified self-claim. With no confirmed authority holder, the removal is refused
rather than guessed at. An offline owning agent is likewise a refusal, never a reason to substitute
a reachable agent — a volume name means a different volume on a different node.

### 8.10 Protect-label override (v0.6)

A resource labelled `runhold.prune.protect=true` is refused for removal with `409 protected`. An
admin may override that for a **manual** action by sending `X-Runhold-Override: true` (or
`?override=true`), which records a `prune.protect_override` audit event naming the resource —
`labels.md` requires the event, and it is what makes an override a decision on the record rather
than a silent bypass. Scheduled work never overrides the label.

The override applies to the label and nothing else. An overridden removal still has to pass the
consumer-safety check (`unknown` still blocks), the removal allowlist, and dispatch routing. It is
also not an IaC change: the label is still declared, and removing it permanently belongs in the
deployment definition.

## Related

- [Security auditability](security.md#56-auditability)
- [Maintenance jobs](maintenance.md)
- [Volume safety](edge-cases.md#1510-volume-safety)
