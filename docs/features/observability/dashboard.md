# Dashboard Data Fields

[Feature index](../README.md) / [Observability](README.md) / Dashboard

This page documents the **data fields and data sources** for the dashboard view.
For layout and UX, see [UI / Dashboard](https://github.com/leinardi/runhold/blob/main/docs/features/ui/dashboard.md).

## Inventory strip fields

A small, always-visible inventory strip shows useful cluster-state counts:

- Nodes.
- Workloads.
- Containers, running over total.
- Agents, online over total.

## Problem and attention fields

Projected controller-side by the `problems` module and read from `GET /api/problems`; the console
renders that answer rather than inferring its own, which is what keeps the dashboard list, the
sidebar badge and the node surfaces from disagreeing. The kinds:

- Services short of replicas, with failed tasks, or rolling back.
- Containers unhealthy or restarting, read only while the engine is running them.
- Agents offline.
- Image refresh failures, dropped once resolved (a later refresh landed, the target's own check
  reads current, or the target is gone).
- Registry auth and registry check failures.
- Failed or partial prune runs.
- Nodes under disk pressure, against the `telemetry.disk` thresholds.

Services with a same-reference digest update available and services on a newer major are *not*
problems: they are opportunities, and they appear in Available maintenance instead.

## Activity fields

- Recent operations (type, actor, target, result, timestamp).
- Recent Docker events.
- Disk usage and reclaimable space per node, from the reading each node's own agent takes (v0.7,
  `agent_telemetry`). Absent until an agent reports one — absent is not zero — and the two figures
  are absent independently, since an agent without Docker's data root mounted in still reports what
  a prune would free. Cluster-wide reclaimable space is summed across the nodes that reported and
  could currently be pruned, and the row names that count.

## Related

- [Nodes](nodes.md)
- [Services](services.md)
- [Maintenance](../maintenance.md)
