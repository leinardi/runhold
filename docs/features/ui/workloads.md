# Workloads

[Feature index](../README.md) / [UI](README.md) / Workloads

The Workloads page should be the most-used screen.

A workload represents a user-recognizable runtime unit:

| Workload type        | Example                    | Underlying observability object(s)                                                                                              |
|----------------------|----------------------------|---------------------------------------------------------------------------------------------------------------------------------|
| Swarm service        | `proxy_traefik`            | [`Service`](../observability/services.md) + [`Task`](../observability/tasks.md) + [`Container`](../observability/containers.md) |
| Compose service      | `prometheus/node-exporter` | [`Container`](../observability/containers.md) (grouped by Compose label)                                                        |
| Standalone container | `open-speed-test`          | [`Container`](../observability/containers.md)                                                                                   |

"Workload" is a **UI-layer abstraction**: it groups the underlying Service/Task/Container observability objects into a single user-recognisable unit
so operators don't have to care upfront whether something is Swarm, Compose, or standalone Docker. The `observability/` pages document the raw Docker
objects; this page documents the unified surface.

**Data fields:** see the linked observability pages above for each underlying object's field schema.

## Workload List

A table/card hybrid should expose status and quick actions:

| Workload      | Type    | Status  | Image               | Update    | Node(s)  | Actions                              |
|---------------|---------|---------|---------------------|-----------|----------|--------------------------------------|
| `traefik`     | Swarm   | Running | `dhi.io/traefik:3`  | Available | `castor` | Logs Terminal Restart Refresh digest |
| `qbittorrent` | Swarm   | Running | `qbittorrent:5.1.4` | Pinned    | `castor` | Logs Terminal Restart                |
| `prometheus`  | Compose | Running | `prometheus:v3`     | Current   | `pollux` | Logs Terminal Restart                |

Key columns:

- Name.
- Type: Swarm, Compose, or Standalone.
- Status.
- Health.
- Replicas or containers.
- Image reference.
- Current digest.
- Update status.
- Release status.
- Node placement.
- Last action.
- Quick actions.

Use badges instead of plain text for states such as Running, Update available, Major available, Rollback detected, Registry auth failed, Agent
offline, Monitor only, Pinned, and Unmanaged.

When a workload's node agent is offline, Logs, Terminal, Restart, Refresh digest, and Remove are disabled on that workload row. See
[Nodes — Agent status](nodes.md#agent-status) for the canonical Online/Degraded/Offline matrix. For loading, empty, and stale-data rendering,
see [Error, empty, and loading states](error-empty-loading-states.md).

## Quick Actions

Each workload row should expose common safe actions immediately:

```text
Logs
Inspect
Restart
Refresh digest
Terminal
⋯ (overflow menu)
```

For terminal, if there is only one container or task, show `Terminal` directly.

If there are multiple replicas or tasks, show a selector:

```text
Terminal
  traefik.1 on castor
  traefik.2 on pollux
```

The overflow menu (`⋯`) is the canonical home for destructive actions — Remove, Stop (standalone only), and Force refresh against policy. Clicking
any destructive action from the overflow menu opens the dangerous-action preflight panel; see
[Actions and edge cases — Dangerous-action preflight](actions-and-edge-cases.md#dangerous-action-preflight).

This avoids forcing the user into a detail page for common actions while keeping Remove out of the accidental-click path.

## Workload Detail

Clicking a workload should open a detail view structured like this:

```text
┌───────────────────────────────────────────────────────────────┐
│ traefik                                      Swarm service     │
│ Running · 1/1 · dhi.io/traefik:3 · update available            │
│ [Logs] [Terminal] [Restart] [Refresh digest] [Inspect] [⋯]     │
├───────────────────────────────────────────────────────────────┤
│ Status cards                                                   │
│ - Runtime status                                                │
│ - Image / digest status                                         │
│ - Update / rollback state                                       │
│ - Placement / nodes                                             │
├───────────────────────────────────────────────────────────────┤
│ Instances                                                       │
│ task/container table                                            │
├───────────────────────────────────────────────────────────────┤
│ Events / timeline                                               │
├───────────────────────────────────────────────────────────────┤
│ Related resources                                               │
│ networks, volumes, configs, secrets                             │
└───────────────────────────────────────────────────────────────┘
```

The top area must always include status, image, update state, and actions. Do not hide common safe actions in a menu. Place destructive actions
(Remove, Force refresh against policy) behind the overflow menu (`⋯`) so they require an intentional extra click and open the
[dangerous-action preflight](actions-and-edge-cases.md#dangerous-action-preflight) before executing.

Action-bar conventions and dangerous-action preflight requirements are defined in
[Actions and edge cases](actions-and-edge-cases.md). Row keyboard shortcuts are listed in
[Keyboard shortcuts](keyboard-shortcuts.md#row-and-detail-actions). The workload list reflows to cards below 1024 px — see
[Viewports](viewports.md#tables--cards).

## Image and Update Panel

Each workload should have a visible image panel.

For an available same-reference digest refresh:

```text
Image
Declared reference: dhi.io/traefik:3
Running digest:     sha256:aaa...
Remote digest:      sha256:bbb...

Status: Same-reference digest refresh available

[Refresh digest]
```

For pinned images:

```text
Image
Declared reference: app:v1.2.3
Running digest:     sha256:aaa...

Status: Pinned / monitor-only
Reason: semver-pinned tag; automatic refresh disabled by policy.

Newer release visible:
v1.2.4 available
v2.0.0 available
```

For digest-pinned images:

```text
Status: Immutable digest-pinned image
Action: none
```

The explanation for why an image can or cannot update should be first-class.

## Related

- [Image intelligence](../images.md)
- [Runtime actions](../runtime-actions.md)
- [Swarm service observability](../observability/services.md)
- [Actions and edge cases](actions-and-edge-cases.md)
- [Panels and overlays](panels-and-overlays.md)
- [Error, empty, and loading states](error-empty-loading-states.md)
- [Nodes — Agent status](nodes.md#agent-status)
- [Keyboard shortcuts](keyboard-shortcuts.md)
- [Viewports](viewports.md)
