# Swarm Task View

[Feature index](../README.md) / [Observability](README.md) / Swarm Task View

## 7.4 Swarm Task View

Show:

- Task ID.
- Service.
- Slot.
- Node.
- Desired state.
- Current state.
- Error.
- Exit code if available.
- Image used.
- Container ID if available.
- Created/started/finished timestamps.

Actions:

- Inspect task.
- Open container logs if container exists.
- Open terminal if task container is running.

## Reached From The Instances Table

A Swarm task can fail *before* a container is ever created — a rejected, unschedulable, or otherwise
pre-container task has `containerId: null` and so has no Container Detail to open. The [Workload
Detail Instances
table](https://github.com/leinardi/runhold/blob/main/docs/features/ui/workloads.md#instances)
handles this by routing such a row to **task inspect** (this view) instead of Container Detail:

- Instance row **with** a container ID → opens [Container
  Detail](https://github.com/leinardi/runhold/blob/main/docs/features/ui/containers.md#container-detail).
- Instance row for a task that failed **before** a container existed (`containerId: null`) → opens
  task inspect here, surfacing the desired/current state, error, and exit code that explain why no
  container was produced.

This keeps the failure visible and diagnosable without implying an instance page exists where there
is none. See [Workloads —
Instances](https://github.com/leinardi/runhold/blob/main/docs/features/ui/workloads.md#instances)
and [Workloads — Relationship to Container
Detail](https://github.com/leinardi/runhold/blob/main/docs/features/ui/workloads.md#relationship-to-container-detail).

## Related

- [Services](services.md)
- [Containers](containers.md)
- [Logs](logs.md)
