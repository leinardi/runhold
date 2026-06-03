# Workloads

[Feature index](../README.md) / [UI](README.md) / Workloads

> **Canonical UI:** [`ui_kits/console/index.html`](../../design_system/ui_kits/console/index.html) → Workloads.
> Implemented in [`ui_kits/console/Workloads.jsx`](../../design_system/ui_kits/console/Workloads.jsx) (list)
> and [`ui_kits/console/WorkloadDetail.jsx`](../../design_system/ui_kits/console/WorkloadDetail.jsx) (detail).
>
> **Visual contracts:**
> badges → [`components/badges.md`](../../design_system/components/badges.md),
> states → [`components/states.md`](../../design_system/components/states.md),
> layout → [`components/layout.md`](../../design_system/components/layout.md),
> workload card anatomy → [`preview/workload-card.html`](../../design_system/preview/workload-card.html).

---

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

The list is a card grid, not a table. Cards are arranged in a `repeat(auto-fill, minmax(340px, 1fr))` CSS grid; each `.wcard` is interactive and
keyboard-navigable. This grid is breakpoint-free — it gives 3–4 columns on a wide desktop, 2 on tablet, and 1 on phone without any media query on
the grid itself. See [Viewports — Tables → Cards](viewports.md#tables--cards).

`.wcard` anatomy (top to bottom):

- **Header:** icon tile + workload name + replica/CPU sub-line + type chip (Swarm / Compose / Standalone).
- **Status row:** status badge (with pulse animation on transitional states) + stale marker + drift badges (e.g. `rollback-detected`).
- **Field list:** a two-column label/value grid — Image (monospace), Update (badge), Node(s) (node chips).
- **Footer action bar:** icon buttons for Logs and Restart, plus an overflow `⋯` menu (Inspect / Terminal / Copy ID / Force refresh / Stop /
  Remove). A primary **"Refresh digest"** button appears conditionally in the footer when an update is available.

Use badges instead of plain text for states such as Running, Update available, Major available, Rollback detected, Registry auth failed, Agent
offline, Monitor only, Pinned, and Unmanaged.

When a workload's node agent is offline, Logs, Terminal, Restart, Refresh digest, and Remove are disabled on that workload card. See
[Nodes — Agent status](nodes.md#agent-status) for the canonical Online/Degraded/Offline matrix. For loading, empty, and stale-data rendering,
see [Error, empty, and loading states](error-empty-loading-states.md).

### Progressive enrichment — placeholders

The card surfaces every pill and field that its data layer can populate. Until later milestones ship the
underlying signals, the following placeholders are used:

| Field / pill                                                                                        | v0.1 behaviour                                                                                                        | Ships in                         |
|-----------------------------------------------------------------------------------------------------|-----------------------------------------------------------------------------------------------------------------------|----------------------------------|
| Header CPU figure (`r/d · X% cpu`)                                                                  | Renders `r/d · —`                                                                                                     | v0.5 (metrics endpoint)          |
| Update pill                                                                                         | Defaults to `Current` when `updateState` is absent                                                                    | v0.2 (image digest intelligence) |
| Update available, Major, Pinned, Monitor, Registry auth pills                                       | Rendered only when `updateState` carries the matching policy-outcome value                                            | v0.2                             |
| Force refresh against policy overflow action                                                        | Hidden until a Pinned / Monitor / Major / Auth-failed state is present                                                | v0.2                             |
| Node(s) field chips                                                                                 | Populated client-side from `listTasks` at v0.1; future versions will expose node info directly on the service payload | v0.1 (task join)                 |
| Drift badges: rollback-detected, image-digest-drift, unmanaged-resource, orphaned-compose-container | Rendered only when `service.flags` contains the matching key                                                          | v0.5 (runtime truth milestone)   |
| Agent offline drift badge                                                                           | Derived from agent heartbeat; present at v0.1 when an agent is unreachable                                            | v0.1                             |
| Stop overflow action                                                                                | Shown only for standalone workloads; reachable when Compose / standalone grouping joins this view                     | v0.6                             |

**Filter chip definitions at v0.1 vs. target state:**

- **Needs attention** — `status === 'failed' || flags includes 'rollback-detected'`. At v0.1 the rollback flag is
  not emitted, so the count reflects only failed services; the full definition is reached in v0.5.
- **Updates available** — `updateState in (available, update-available, major)`. Always 0 until v0.2 populates
  `updateState` with the policy-outcome vocabulary; the chip is present now so counts become live automatically.

### Filter Bar

A shared filter bar sits above the grid:

```text
[ 🔍 Search name, image, or node…  ✕ ]  [All 47]  [Needs attention 3]  [Updates available 12]        12 of 47
```

- **Search** — live substring match against name, image reference, and node name. The `✕` button clears the input.
- **Chips** — mutually exclusive status filters with live counts:
    - **All** — no filter applied.
    - **Needs attention** — workloads in a non-running or degraded state.
    - **Updates available** — workloads with a same-reference digest refresh or a newer release available.
- **Tally** — "X of Y" count updates as filters change.
- **Empty state** — when no cards match, the `<Empty>` component replaces the grid entirely with a "Clear filters" link. See
  [Error, empty, and loading states](error-empty-loading-states.md).

## Quick Actions

Each workload card exposes common safe actions in the footer action bar. The overflow menu (`⋯`) is the canonical home for destructive actions:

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

Clicking a workload opens a detail view built on the `.detail-grid` (`1fr 320px` two-column layout — see
[Viewports — Detail and Settings Grids](viewports.md#detail-and-settings-grids)).

**Page header** (spans full width):

```text
← back   traefik                                          [Swarm]
         Running · 1/1 · dhi.io/traefik:3 · update available
         [Logs] [Terminal] [Restart] [Refresh digest] [Inspect] [⋯]
```

- Back button, H1 with workload name + type chip.
- Substatus line: status badge + replica ratio + image ref + update badge + stale marker.
- Canonical action bar: Logs / Terminal / Restart / Refresh digest / Inspect / ⋯ overflow.

**Left column (main):** a tabbed card with three tabs:

- **"Update & rollback"** — forensics. Shown **only when applicable** (a rollback or update event has occurred).
- **"Instances"** — a `.tbl.flip` table of task slots with columns: Node, State, Uptime, Digest.
- **"Timeline"** — a vertical timeline of events.

**Right column (sidebar, 320px):** two stacked cards:

- **"Image & update"** — declared ref / running digest / remote digest comparison with coloured hash chips, a status note block, and a conditional
  Refresh digest button.
- **"Runtime & placement"** — key/value pairs: replicas, nodes, CPU, memory, Compose project, last action.

At ≤ 1024 px the grid collapses to single column. Action-bar conventions and dangerous-action preflight requirements are defined in
[Actions and edge cases](actions-and-edge-cases.md). Row keyboard shortcuts are listed in
[Keyboard shortcuts](keyboard-shortcuts.md#row-and-detail-actions).

## Image and Update Panel

The "Image & update" sidebar card in the Workload Detail shows the image intelligence for the running workload.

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
- [Badge visual contracts](../../design_system/components/badges.md)
