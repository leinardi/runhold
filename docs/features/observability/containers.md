# Container View

[Feature index](../README.md) / [Observability](README.md) / Container View

## 7.5 Container View

Show:

- Container name.
- Container ID.
- Node.
- Image reference.
- Image ID.
- Repo digests.
- Status.
- Health status.
- Restart count.
- Created time.
- Started time.
- Compose project/service labels if present.
- Swarm service/task labels if present.
- Ports.
- Networks.
- Mounts.
- Environment variable names, with values redacted by default.
- Entrypoint and command.
- Resource limits.
- Raw inspect JSON.

Actions:

- Restart container.
- Stop container.
- Remove container.
- View logs.
- Follow logs.
- Open terminal.
- Inspect raw JSON.

Heads-up:

- For Swarm-managed containers, direct container stop/remove may conflict with Swarm reconciliation,
  because Swarm may recreate the task.
- The UI should warn when a container belongs to a Swarm service.
- For Swarm services, prefer service-level restart/remove actions.
- For Compose containers, direct container actions are usually acceptable runtime interventions.

## Related

- [Runtime actions](../runtime-actions.md)
- [Terminal](terminal.md)
- [Swarm reconciliation](../edge-cases.md#1511-swarm-reconciliation)
