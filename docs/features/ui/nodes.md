# Nodes

[Feature index](../README.md) / [UI](README.md) / Nodes

Nodes should be operational, not just informational. DriftLock is not Grafana — the node page surfaces Docker-relevant state and the actions an
operator can take on it, not generic host metrics.

## Node List

Each row exposes the operational state that matters for Docker operations:

| Node     | Role    | Agent  | Services | Containers | Disk reclaimable | Actions       |
|----------|---------|--------|----------|------------|------------------|---------------|
| `castor` | Manager | Online | 24       | 31         | 8.2 GB           | Inspect Prune |
| `pollux` | Worker  | Online | 8        | 12         | 2.1 GB           | Inspect Prune |

Below 1024 px the table reflows to cards. The columns that survive the reflow are `Node`, `Role`, `Agent`, and the primary action — see
[Viewports](viewports.md#tables--cards).

Row keyboard shortcuts follow the canonical set — see
[Keyboard shortcuts](keyboard-shortcuts.md#row-and-detail-actions).

## Node Detail

The node detail view follows the Resource Detail Pattern from [philosophy.md](philosophy.md#resource-detail-pattern):

```text
┌───────────────────────────────────────────────────────────────┐
│ castor                                          Swarm manager  │
│ Agent online · Docker 27.3 · 8.2 GB reclaimable                │
│ [Inspect] [Prune preview] [Run prune] [View containers] [View agent logs] │
├───────────────────────────────────────────────────────────────┤
│ Summary cards                                                  │
│ - Agent status                                                 │
│ - Docker engine info                                           │
│ - Swarm role / status                                          │
│ - Disk usage (with reclaimable breakdown)                      │
├───────────────────────────────────────────────────────────────┤
│ Workloads on this node                                         │
│ Local containers                                               │
│ Local images                                                   │
│ Node labels                                                    │
├───────────────────────────────────────────────────────────────┤
│ Recent node events                                             │
├───────────────────────────────────────────────────────────────┤
│ Prune preview (inline section, expandable to full screen)      │
└───────────────────────────────────────────────────────────────┘
```

## Operational Actions

- **Inspect** — read-only engine info, labels, and Docker version data.
- **Prune preview** — dry-run of `docker system prune`, broken out by category (containers, images, networks, volumes, build cache). Always runs
  before `Run prune`.
- **Run prune** — executes a prune on the node. Requires the dangerous-action preflight (see
  [Actions and edge cases](actions-and-edge-cases.md#dangerous-action-preflight)) and is also runnable on a schedule via
  [Maintenance](maintenance.md).
- **View containers on this node** — filtered jump into the Containers page scoped to the selected node.
- **View agent logs** — opens the agent log stream in a contextual panel (see
  [Panels and overlays](panels-and-overlays.md#progressive-panel-states)).
- **Cordon / drain** — out of scope for v1. Document here so v2 can pick it up without rearranging the page.

## Agent Status

The `Agent` column and the node detail header surface one of three states:

| Status   | Meaning                                            | Blocks                                                            |
|----------|----------------------------------------------------|-------------------------------------------------------------------|
| Online   | Heartbeat received within the expected window.     | Nothing.                                                          |
| Degraded | Heartbeat is late or partial telemetry is failing. | Live actions still allowed; data may be stale.                    |
| Offline  | No heartbeat within the offline threshold.         | Logs, terminal, restart, prune, and remove disabled on this node. |

Offline nodes are also surfaced cluster-wide via a banner (see
[Notifications and toasts](notifications-and-toasts.md#banners)) and inline on Workloads and Containers as a stale-data indicator (see
[Error, empty, and loading states](error-empty-loading-states.md#stale-data-indicator)).

## Mobile and Responsive

The node card layout keeps the `Run prune` action accessible behind a bottom-sheet action menu so an operator can clear disk space from a phone.
Prune preview opens as a full-screen sheet. See [Viewports](viewports.md#dense-surface-notes).

## Related

- [Node observability](../observability/nodes.md)
- [Maintenance prune job](../maintenance.md#105-prune-job)
- [Agent architecture](../architecture.md#43-agent)
- [Actions and edge cases](actions-and-edge-cases.md)
- [Panels and overlays](panels-and-overlays.md)
- [Viewports](viewports.md)
