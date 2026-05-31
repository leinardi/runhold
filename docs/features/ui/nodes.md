# Nodes

[Feature index](../README.md) / [UI](README.md) / Nodes

Nodes should be operational, not just informational.

Each node row should show Docker-relevant operational state:

| Node     | Role    | Agent  | Services | Containers | Disk reclaimable | Actions       |
|----------|---------|--------|----------|------------|------------------|---------------|
| `castor` | Manager | Online | 24       | 31         | 8.2 GB           | Inspect Prune |
| `pollux` | Worker  | Online | 8        | 12         | 2.1 GB           | Inspect Prune |

## Node Detail

Show:

- Agent status.
- Docker engine info.
- Node labels.
- Swarm role/status.
- Running workloads.
- Local containers.
- Local images.
- Docker disk usage.
- Prune preview.
- Recent node events.

Actions:

- Prune preview.
- Run prune.
- View containers on this node.
- View agent logs.

Avoid making node pages too much like generic server monitoring. Driftlock is not Grafana. It should show node information relevant to Docker
operations.

## Related

- [Node observability](../observability/nodes.md)
- [Maintenance prune job](../maintenance.md#105-prune-job)
- [Agent architecture](../architecture.md#43-agent)
