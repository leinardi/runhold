# Containers

[Feature index](../README.md) / [UI](README.md) / Containers

The Containers page should exist, but it should be secondary to Workloads.

Use it when the operator cares about a specific runtime instance:

- Terminal into an exact container.
- Node-local debugging.
- Inspecting task failures.
- Viewing local container image ID.
- Restarting a single container where appropriate.

## Container List

Example columns:

| Container                       | Workload   | Node     | Status  | Image       | Actions                       |
|---------------------------------|------------|----------|---------|-------------|-------------------------------|
| `traefik.1.x8d...`              | `traefik`  | `castor` | running | `traefik:3` | Logs Terminal Restart Inspect |
| `prometheus-node-exporter.1...` | `node-exp` | `pollux` | running | `...`       | Logs Terminal Restart Inspect |

## Ownership Warnings

For Swarm containers, actions need careful framing. Restarting or removing a task container manually may be immediately corrected by Swarm.

Example warning:

```text
This container belongs to a Swarm service.
Removing it will cause Swarm to create a replacement task.
For normal operation, restart the service instead.
```

For Compose containers, stop/restart/remove is usually acceptable as a runtime intervention, but Compose or IaC may recreate the container later.

For standalone containers, actions apply directly to the container.

## Related

- [Workloads](workloads.md)
- [Container observability](../observability/containers.md)
- [Swarm reconciliation](../edge-cases.md#1511-swarm-reconciliation)
