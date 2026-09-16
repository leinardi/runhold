# Nodes

[Feature index](../README.md) / [UI](README.md) / Nodes

> **Canonical UI:** [`ui_kits/console/index.html`](../../design_system/ui_kits/console/index.html) → Nodes.
> Implemented in [`ui_kits/console/MiscViews.jsx`](../../design_system/ui_kits/console/MiscViews.jsx) — `<Nodes>`
> and [`ui_kits/console/NodeDetail.jsx`](../../design_system/ui_kits/console/NodeDetail.jsx) — `<NodeDetail>`.
>
> **Visual contracts:**
> agent status pill → [`components/badges.md`](../../design_system/components/badges.md#agent-status-pill),
> states → [`components/states.md`](../../design_system/components/states.md),
> layout → [`components/layout.md`](../../design_system/components/layout.md).
> Preview: [`preview/agent-status.html`](../../design_system/preview/agent-status.html).

---

Nodes should be operational, not just informational. Runhold is not Grafana — the node page surfaces Docker-relevant state and the actions an
operator can take on it, not generic host metrics.

## Node List

The list is a `.cardgrid.narrow` auto-fill grid (`repeat(auto-fill, minmax(300px, 1fr))`) of `.ncard` cards.

`.ncard` anatomy (top to bottom):

- **Header:** server icon tile + node ID + optional "leader" tag + address/role sub-line + agent status pill (pulsing when online).
- **Disk section:** a gauge bar showing the share of the Docker data root's filesystem in use, with labels for used percentage and reclaimable
  amount. A "pressure" / "critical" tag appears on the label when the controller's problems projection reports `node_disk_pressure` for this node —
  the same verdict the Dashboard row carries, read from the same source rather than recomputed here, so a retuned threshold cannot leave the two
  disagreeing. Reclaimable space is never pressure evidence: it is a maintenance opportunity, and a node can have gigabytes of it on a half-empty
  disk. A node whose agent has never reported a reading shows no figures at all — absent is not zero — and an offline agent's last reading is marked
  stale rather than shown as current: the projection stops reporting pressure for a host whose session is gone, because the reading froze when the
  heartbeat did, and the offline agent is reported instead.
- **Stats row:** services count, containers count, CPU %.
- **Footer:** Inspect + Prune icon buttons in a `.qa` quick-action toolbar. No "Open" CTA — the whole card is the click target (`role="button"`),
  matching the workload and container cards.

This grid is breakpoint-free — it gives 3–4 columns on a wide desktop, 2 on tablet, and 1 on phone without any media query on the grid itself.
See [Viewports — Tables → Cards](viewports.md#tables--cards).

### Filter Bar

A shared filter bar sits above the grid — the same bar every list view uses, with the four control
roles in their fixed order (see the **Filter bar** spec card):

```text
[ 🔍 Search node… ✕ ]  ( All 4 | Online 3 | Offline / Degraded 1 )  │  [All roles ▾]     ✕ Clear filters   3 of 4
```

- **Search** — live substring match against node name. The `✕` button clears the input.
- **Quick filters** (role 2) — the page's one exclusive axis, segmented in a single track with live
  counts, so "pick exactly one of these" reads differently from a facet menu:
    - **All** — no filter applied.
    - **Online** — nodes with a healthy agent heartbeat.
    - **Offline / Degraded** — nodes whose agent is disconnected or cannot reach its Docker daemon (maps to Degraded + Offline from the [Agent Status](#agent-status) matrix).
- **Role** (role 3) — single-select facet menu over the Swarm role (manager / worker), AND-ed with
  the quick filter. Counts are computed against the other active filters, and a value with no rows
  is omitted — a menu never offers a filter that returns nothing.
- **Clear filters** — appears the moment any control leaves its default.
- **Tally** — "X of Y" count updates as filters change.
- **Empty state** — when no cards match, show a "Clear filters" link. See [Error, empty, and loading states](error-empty-loading-states.md).

Row keyboard shortcuts follow the canonical set — see
[Keyboard shortcuts](keyboard-shortcuts.md#row-and-detail-actions).

## Node Detail

The node detail view uses the `.detail-grid` with a `1fr 320px` two-column layout — see
[Viewports — Detail and Settings Grids](viewports.md#detail-and-settings-grids) and the canonical
[Resource Detail Pattern](philosophy.md#resource-detail-pattern).

**Page header** (spans full width):

```text
← back   castor  [agent online]  [leader]  [disk pressure]
         [Inspect] [Prune preview] [Run prune] [View containers] [View agent logs]
```

- Back button, H1 with node name + agent pill + optional leader pill + optional disk pressure badge.
- Action bar: Inspect / Prune preview / Run prune / View containers / View agent logs. Actions are disabled with explanatory tooltips when the
  agent is unreachable, and the admin-only ones — Prune preview and Run prune — when the viewer is not an admin (see
  [Operational Actions](#operational-actions)).

**Top of body:** a four-column `.nd-grid` summary tile row — Agent / Docker engine / Swarm role / Disk reclaimable. The reclaimable tile carries
the byte figure, with the share of the filesystem in use as its sub-line; it reads "no reading reported yet" until this node's agent reports one.
Collapses to 2 columns at ≤ 1024 px.

**Left column (main):**

- "Workloads on this node" — a `.tbl.flip` table.
- "Prune preview" — a collapsible card with five category tiles in a 5-column grid (containers, images, networks, volumes, build cache) showing item
  counts and sizes. Volumes are opt-in (unchecked by default).

**Right column (sidebar, 320px):**

- "Recent node events" — a vertical timeline card.

At ≤ 1024 px the grid collapses to single column.

## Operational Actions

- **Inspect** — read-only engine info, labels, and Docker version data.
- **Prune preview** — dry-run of `docker system prune`, broken out by category (containers, images, networks, volumes, build cache).
- **Run prune** (v0.7) — prunes this node now, applying the prune job's configured policy to this one target. Admin-only, and disabled while the
  agent is unreachable. It opens a dangerous-action preflight (see
  [Actions and edge cases](actions-and-edge-cases.md#dangerous-action-preflight)) whose blast radius is this node's *own* dry-run plan rather than a
  generic category list — what a prune deletes here is knowable before it runs — followed by the policy that produced it, the statement that nothing
  declared is touched, and the note that the run is recorded. `runhold.prune.protect` is honoured unless an admin turns on the explicit override
  switch, which is audited as `prune.protect_override`. The run is recorded in the same history as a scheduled prune — job `prune`, trigger
  `manual` — so prune history reads as one story whatever triggered a given run, and it takes the prune job-type lock: asking for one while a prune
  job is running is refused and recorded as skipped, never queued. See [Maintenance](maintenance.md).
- **View containers on this node** — filtered jump into the Containers page scoped to the selected node.
- **View agent logs** — opens the agent log stream in a contextual panel (see
  [Panels and overlays](panels-and-overlays.md#progressive-panel-states)).
- **Cordon / drain** — unscheduled. See [Roadmap §16.9](../roadmap.md#169-beyond-v08--unscheduled).

## Agent Status

The agent status pill in the card header and the node detail page surface one of three states. Visual contract:
[`docs/design_system/components/badges.md`](../../design_system/components/badges.md#agent-status-pill).

| Status | Meaning | Blocks |
| --- | --- | --- |
| Online | Heartbeat received within the expected window. | Nothing. |
| Degraded | Connected to the controller but cannot reach its local Docker daemon; inventory from this node has stopped moving. | Logs, terminal, restart, prune, and remove disabled on this node. |
| Offline | No heartbeat within the offline threshold. | Logs, terminal, restart, prune, and remove disabled on this node. |

Degraded agents also raise the cluster banner, naming the Docker daemon error (offline takes precedence when both are present).

Offline nodes are also surfaced cluster-wide via a banner (see
[Notifications and toasts](notifications-and-toasts.md#banners)) and inline on Workloads and Containers as a stale-data indicator (see
[Error, empty, and loading states](error-empty-loading-states.md#stale-data-indicator)).

**Offline is amber, not red.** Offline is distinguished from Degraded solely by a hollow ring dot and its label. See the visual contract in
[`components/badges.md`](../../design_system/components/badges.md#agent-status-pill).

## Mobile and Responsive

The card grid reflows naturally (it is already breakpoint-free). The `.detail-grid` collapses to single column at ≤ 1024 px. The action bar,
`Run prune` included, remains accessible behind a bottom-sheet action menu. Prune preview opens as a full-screen sheet.
See [Viewports](viewports.md#dense-surface-notes).

## Related

- [Node observability](../observability/nodes.md)
- [Maintenance prune job](../maintenance.md#105-prune-job)
- [Agent architecture](../architecture.md#43-agent)
- [Actions and edge cases](actions-and-edge-cases.md)
- [Panels and overlays](panels-and-overlays.md)
- [Viewports](viewports.md)
- [Agent status pill visual contract](../../design_system/components/badges.md#agent-status-pill)
