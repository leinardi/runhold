# Containers

[Feature index](../README.md) / [UI](README.md) / Containers

> **Canonical UI:** [`ui_kits/console/index.html`](../../design_system/ui_kits/console/index.html) → Containers.
> Implemented in [`ui_kits/console/NodeDetail.jsx`](../../design_system/ui_kits/console/NodeDetail.jsx) — `<Containers>`.
>
> **Visual contracts:**
> badges → [`components/badges.md`](../../design_system/components/badges.md),
> states → [`components/states.md`](../../design_system/components/states.md),
> layout → [`components/layout.md`](../../design_system/components/layout.md).

---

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

Container cards are instance-scoped, not application-scoped. The page subtitle is:

```text
Raw runtime instances behind the workloads · reach for this when an instance-level concern surfaces
```

The list uses the same `.cardgrid` auto-fill layout (`repeat(auto-fill, minmax(340px, 1fr))`) as Workloads, with `.ccard` cards.

`.ccard` anatomy (top to bottom):

- Header: container ID (monospace, small) + owning workload name + workload type chip (`Swarm` / `Compose` / `Standalone`).
- Status row: state badge + stale marker + node chip.
- Field list: Image, Uptime.
- Footer: icon buttons for Logs / Terminal / Restart / Inspect.

The whole card is keyboard-focusable and opens the owning workload on click, Enter, or Space. Action buttons stop propagation so Logs, Terminal,
Restart, and Inspect never trigger card navigation.

**Owner** classifies the runtime origin of the container: `Swarm`, `Compose`, or `Standalone`. This drives the ownership-aware confirmation copy and
the post-action expectation documented in [§ Ownership behaviour](#ownership-behaviour) below. It is also useful on this page because Containers is
the
cross-type flat list; without an Owner label the user cannot tell at a glance whether a restart will propagate back to a Swarm service or act directly
on the container.

**Uptime** shows how long the container has been in its current state (e.g., `14m`, `3h`, `9d`). Display `—` when the container is stopped,
failed, or its state is stale and the start time is unknown. Uptime is informational only; do not use it as a threshold for automated actions.

Quick actions on each card follow the canonical icon action-bar pattern — see
[Actions and edge cases](actions-and-edge-cases.md#examples). Keyboard shortcuts for those actions are listed in
[Keyboard shortcuts](keyboard-shortcuts.md#row-and-detail-actions).

Action behavior:

- **Logs** opens the container log drawer and starts a log stream.
- **Terminal** is rendered but disabled until v0.3; the tooltip reads `Available in v0.3`.
- **Restart** opens the dangerous-action confirmation dialog, then records the action in the audit log.
- **Inspect** opens the inspect drawer with Pretty and Raw JSON views.
- **Agent offline** disables runtime actions for containers on that node; the tooltip reads `Agent offline — action unavailable`, and the card shows
  the stale marker.

### Filter Bar

A shared filter bar sits above the grid:

```text
[ 🔍 Search container, image, or node…  ✕ ]  [All 83]  [Running 71]  [Not running 12]        71 of 83
```

- **Search** — live substring match against container ID/name, owning workload, image reference, and node name. The `✕` button clears the input.
- **Chips** — mutually exclusive status filters with live counts: All, Running, Not running.
- **Tally** — "X of Y" count updates as filters change.
- **Empty state** — when no cards match, show a `Clear filters` CTA button. See [Error, empty, and loading states](error-empty-loading-states.md).

### Log Drawer

The Logs action opens a contextual drawer from the selected container card. It keeps the operator on the Containers page while streaming lines in a
monospace region.

Current behavior:

- Create stream: `POST /api/containers/{id}/logs`.
- Consume stream: `logs.chunk` / `logs.end` events from `/api/stream/events` for the returned stream ID.
- Close drawer: `DELETE /api/streams/{streamId}` and unsubscribe from local stream handlers.
- No search, download, or live-tail toggle in the card drawer; those controls belong to the full logs surface.

## Container Detail

The detail view uses the same `.detail-grid` (`1fr 320px` two-column layout) as Workload Detail — see
[Viewports — Detail and Settings Grids](viewports.md#detail-and-settings-grids) and the canonical
[Resource Detail Pattern](philosophy.md#resource-detail-pattern).

**Page header:**

```text
← back   traefik.1.x8d...                                Swarm task
         Running on castor · traefik:3 · started 2h ago
         [Logs] [Terminal] [Restart] [Stop] [Inspect] [Remove]
```

**Left column (main):** summary cards (runtime status, image/digest, network/port bindings, mounts, labels) + logs/terminal panel (contextual —
see [Panels and overlays](panels-and-overlays.md)) + events/timeline.

**Right column (sidebar, 320px):** image/digest card + runtime & placement card.

Related resources (parent workload, sibling containers, node) link out from the detail view.

At ≤ 1024 px the grid collapses to single column.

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

The card grid reflows naturally (it is already breakpoint-free). The `.detail-grid` collapses to single column at ≤ 1024 px. Terminal launches as a
full-screen sheet — see [Viewports](viewports.md#dense-surface-notes).

## Related

- [Workloads](workloads.md)
- [Actions and edge cases](actions-and-edge-cases.md)
- [Panels and overlays](panels-and-overlays.md)
- [Container observability](../observability/containers.md)
- [Swarm reconciliation](../edge-cases.md#1511-swarm-reconciliation)
- [Viewports](viewports.md)
- [Badge visual contracts](../../design_system/components/badges.md)
