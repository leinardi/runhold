# Node View

[Feature index](../README.md) / [Observability](README.md) / Node View

## 7.2 Node View

Show:

- Node name.
- Node ID.
- Swarm role.
- Availability.
- Status.
- Engine version.
- Labels.
- Resources.
- Containers on node.
- Images on node.
- Networks visible on node.
- Volumes visible on node.
- Last agent heartbeat. For the Online/Degraded/Offline matrix and the actions each state disables,
  see [Nodes — Agent status](https://github.com/leinardi/runhold/blob/main/docs/features/ui/nodes.md#agent-status).
- Last prune result.

Actions:

- Run prune on node.
- Inspect node.
- View node events.

Avoid initially:

- Changing node availability.
- Promoting/demoting managers.
- Editing node labels.

Those actions modify cluster scheduling behavior and are better left to IaC or explicit Docker
administration.

## Related

- [Node prune](../maintenance.md#105-prune-job)
- [Agent architecture](../architecture.md#43-agent)
- [Runtime actions](../runtime-actions.md)
