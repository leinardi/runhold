# Dashboard

[Feature index](../README.md) / [UI](README.md) / Dashboard

The dashboard should be exception-first, not a vanity metrics page.

It should answer:

> What needs my attention?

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

Every row should be clickable and take the user directly to the relevant workload, container, node, or job.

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
