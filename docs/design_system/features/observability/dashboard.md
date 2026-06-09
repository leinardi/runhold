# Dashboard Data Fields

[Feature index](../README.md) / [Observability](README.md) / Dashboard

This page documents the **data fields and data sources** for the dashboard view.
For layout and UX, see [UI / Dashboard](../ui/dashboard.md).

## Inventory strip fields

A small, always-visible inventory strip shows useful cluster-state counts:

- Total nodes (online / degraded / offline).
- Total services (Swarm + Compose).
- Running containers.
- Active environments.

## Problem and attention fields

- Services with failed tasks.
- Services in rollback state.
- Services with same-reference digest updates available.
- Services with newer major/minor releases available (release detection).
- Registry auth failures.
- Image refresh failures.
- Recent failed scheduled jobs.

## Activity fields

- Recent operations (type, actor, target, result, timestamp).
- Recent Docker events.
- Disk space / reclaimable space per node (if available).

## Related

- [Nodes](nodes.md)
- [Services](services.md)
- [Maintenance](../maintenance.md)
