# Containers

[Feature index](../README.md) / [UI](README.md) / Containers

The Containers page exposes the raw runtime instances behind the workload abstraction. It is **secondary to Workloads** — most operators should
spend their time on the Workloads page and reach Containers only when an instance-level concern surfaces.

## When To Use Containers vs Workloads

Use Workloads when reasoning about an application (`traefik`, `prometheus`, `qbittorrent`). Use Containers when the question is genuinely about
a single runtime instance:

- Terminal into one specific replica of a Swarm service.
- Node-local debugging (a single container on `pollux` is misbehaving while its peers on `castor` are fine).
- Inspecting a task that failed before reaching the workload's healthy state.
- Looking up the local image ID actually loaded on the node.
- Restarting a single standalone container that is not part of any service or Compose stack.

If the question is "is this application healthy / what's its status / restart it", stay on Workloads. The Containers page does not try to be a
substitute for Workloads; it is the escape hatch when instance-level detail matters.

## Container List

Container rows are instance-scoped, not application-scoped. Example columns:

| Container                       | Workload   | Node     | Status  | Image       | Actions                       |
|---------------------------------|------------|----------|---------|-------------|-------------------------------|
| `traefik.1.x8d...`              | `traefik`  | `castor` | running | `traefik:3` | Logs Terminal Restart Inspect |
| `prometheus-node-exporter.1...` | `node-exp` | `pollux` | running | `...`       | Logs Terminal Restart Inspect |

Quick actions on each row follow the canonical action-bar pattern — see
[Actions and edge cases](actions-and-edge-cases.md#examples). Keyboard shortcuts for those actions are listed in
[Keyboard shortcuts](keyboard-shortcuts.md#row-and-detail-actions).

Below 1024 px the table renders as cards — see [Viewports](viewports.md#tables--cards).

## Container Detail

The detail view follows the Resource Detail Pattern from [philosophy.md](philosophy.md#resource-detail-pattern):

```text
┌───────────────────────────────────────────────────────────────┐
│ traefik.1.x8d...                                Swarm task     │
│ Running on castor · traefik:3 · started 2h ago                 │
│ [Logs] [Terminal] [Restart] [Stop] [Inspect] [Remove]          │
├───────────────────────────────────────────────────────────────┤
│ Summary cards                                                  │
│ - Runtime status (state, exit code, restart count)             │
│ - Image / digest                                               │
│ - Network / port bindings                                      │
│ - Mounts                                                       │
│ - Labels (Compose project, Swarm service)                      │
├───────────────────────────────────────────────────────────────┤
│ Logs / terminal panel (contextual — see Panels and overlays)   │
├───────────────────────────────────────────────────────────────┤
│ Events / timeline                                              │
├───────────────────────────────────────────────────────────────┤
│ Related                                                        │
│ parent workload, sibling containers, node                      │
└───────────────────────────────────────────────────────────────┘
```

## Ownership Behaviour

Container-level actions behave differently depending on what owns the container. The action bar shows the same buttons in every case, but the
confirmation copy and the post-action expectation differ. The canonical copy lives in
[Actions and edge cases](actions-and-edge-cases.md#ownership-aware-actions).

| Owner           | Restart                           | Stop        | Remove                                      | Notes                                      |
|-----------------|-----------------------------------|-------------|---------------------------------------------|--------------------------------------------|
| Swarm task      | Discouraged — use service restart | Discouraged | Allowed but Swarm will recreate immediately | Show ownership warning before confirmation |
| Compose service | Allowed                           | Allowed     | Allowed; Compose/IaC may recreate later     | Show "Compose may recreate" hint           |
| Standalone      | Allowed                           | Allowed     | Allowed                                     | No reconciliation; actions apply directly  |

## Mobile and Responsive

Below 1024 px the table reflows to cards keeping `Container`, `Workload`, `Status`, and the primary action visible. Terminal launches as a
full-screen sheet — see [Viewports](viewports.md#dense-surface-notes).

## Related

- [Workloads](workloads.md)
- [Actions and edge cases](actions-and-edge-cases.md)
- [Panels and overlays](panels-and-overlays.md)
- [Container observability](../observability/containers.md)
- [Swarm reconciliation](../edge-cases.md#1511-swarm-reconciliation)
- [Viewports](viewports.md)
