# Swarm Service View

[Feature index](../README.md) / [Observability](README.md) / Swarm Service View

## 7.3 Swarm Service View

Show:

- Service name.
- Service ID.
- Stack/project label if present.
- Image reference.
- Current digest.
- Remote same-reference digest.
- Update availability.
- Release availability.
- Replicas desired/running.
- Mode: replicated, global, job if detected.
- Networks.
- Mounts.
- Published ports.
- Environment variable names, with sensitive values redacted where possible.
- Configs attached.
- Secrets attached by name/ID metadata only.
- Placement constraints.
- Update configuration.
- Rollback configuration.
- Recent tasks.
- Failed tasks.
- Last update time.
- Update/rollback state.
- Runtime drift badges.
- Event timeline.

Actions:

- Restart service.
- Refresh same-reference digest.
- Remove service.
- Inspect raw JSON.
- View logs aggregated from tasks.
- Open terminal into a specific task container.

Do not support:

- Stop service.
- Scale service.
- Edit image tag.
- Edit any service spec field.

Heads-up:

- Restarting a Swarm service is usually implemented as a forced service update that recreates tasks.
- This does not change the service configuration, but Docker will still represent it as an update event.
- Removing a service is destructive but IaC can recreate it.
- Removing a service may remove the active runtime instance even if the IaC source still exists.

### 7.3.1 Update and Rollback Forensics

Each Swarm service should have a dedicated update state panel that turns Docker service inspection data into an operator-friendly forensic view.

Required fields:

| Field                           | Purpose                                                            |
|---------------------------------|--------------------------------------------------------------------|
| Current service image reference | Shows what IaC requested.                                          |
| Resolved image digest           | Shows what is actually running.                                    |
| Previous service spec image     | Helps explain failed updates and rollbacks.                        |
| Update status state/message     | Shows updating, paused, rollback started, rollback completed, etc. |
| Last update start/end           | Makes stuck or failed updates visible.                             |
| Task failure timeline           | Shows exactly which task and node failed.                          |
| Rollback detected badge         | Makes rollback state obvious instead of buried in raw JSON.        |

This panel is observability, not deployment authoring. It should not expose arbitrary service update controls beyond the runtime actions already
allowed by DriftLock.

### 7.3.2 Event Timeline

Each service should show a timeline that combines Docker events, task state changes, DriftLock operations, notifications, and audit entries.

Example timeline entries:

```text
service update started
task rejected on node pollux
task failed healthcheck
rollback started
rollback completed
notification sent
manual restart by Roberto
```

The timeline should answer what happened, when, where, and why.

### 7.3.3 Runtime Drift Badges

Services and containers should expose concise runtime drift badges.

Recommended badges:

| Badge                        | Meaning                                                          |
|------------------------------|------------------------------------------------------------------|
| `image-digest-drift`         | The declared tag now resolves to a newer digest.                 |
| `rollback-detected`          | Swarm rolled back from a newer service spec.                     |
| `unmanaged-resource`         | Resource exists without expected management labels.              |
| `orphaned-compose-container` | Compose metadata exists, but the project is no longer active.    |
| `manual-runtime-action`      | Restart/remove/update was performed through DriftLock.           |
| `agent-offline`              | Node-local state may be stale because the agent is disconnected. |

## Related

- [Runtime actions](../runtime-actions.md)
- [Image intelligence](../images.md)
- [Update and rollback edge cases](../edge-cases.md#153-failed-updates-and-rollbacks)
