# Dashboard

[Feature index](../README.md) / [UI](README.md) / Dashboard

The dashboard is **exception-first**: its primary purpose is surfacing problems and maintenance opportunities, not summarising totals.

It should answer:

> What needs my attention?

A small **Inventory** strip at the top is acceptable for quick orientation (total nodes, services, running containers, environments). Beyond that
strip, counts should serve exceptions, not fill space.

## Problems

Show rows for actionable problems:

- Services with failed tasks.
- Services that rolled back.
- Containers unhealthy or restarting.
- Agents offline.
- Image refresh failures.
- Registry auth failures.
- Prune failures.
- Nodes with disk pressure.

Every row should be clickable and take the user directly to the relevant workload, container, node, or job. For offline-agent rows, the link
targets the affected node detail; node-local actions (logs, terminal, prune) remain disabled until the agent heartbeat resumes. See
[Nodes — Agent status](nodes.md#agent-status) for the canonical Online/Degraded/Offline matrix.

When the Problems section has no rows, the empty-state copy is defined in
[Error, empty, and loading states](error-empty-loading-states.md#empty).

## Available Maintenance

Show useful maintenance opportunities:

- Same-reference digest updates available.
- Visual-only newer major releases.
- Prune reclaimable space.

## Recent Activity

Show a compact stream of recent operations:

- Service restarted.
- Image refreshed.
- Prune completed.
- Terminal session opened.
- Resource removed.

## Related

- [Activity and settings](activity-settings.md)
- [Maintenance](maintenance.md)
- [Image intelligence](../images.md)
- [Error, empty, and loading states](error-empty-loading-states.md)
- [Notifications and toasts](notifications-and-toasts.md)
