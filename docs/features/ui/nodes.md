# Nodes

[Feature index](../README.md) / [UI](README.md) / Nodes

> **Canonical UI:** [`ui_kits/console/index.html`](../../design_system/ui_kits/console/index.html) →
> Nodes. Implemented in
> [`ui_kits/console/MiscViews.jsx`](../../design_system/ui_kits/console/MiscViews.jsx) — `<Nodes>`
> and [`ui_kits/console/NodeDetail.jsx`](../../design_system/ui_kits/console/NodeDetail.jsx) —
> `<NodeDetail>`.
>
> **Visual contracts:** agent status pill →
> [`components/badges.md`](../../design_system/components/badges.md#agent-status-pill), states →
> [`components/states.md`](../../design_system/components/states.md), layout →
> [`components/layout.md`](../../design_system/components/layout.md). Preview:
> [`preview/agent-status.html`](../../design_system/preview/agent-status.html).

---

Nodes should be operational, not just informational. Runhold is not Grafana — the node page surfaces
Docker-relevant state and the actions an operator can take on it, not generic host metrics.

## Node List

The list is a `.cardgrid.narrow` auto-fill grid (`repeat(auto-fill, minmax(300px, 1fr))`) of
`.ncard` cards.

`.ncard` anatomy (top to bottom):

- **Header:** server icon tile + node ID + optional "leader" tag + address/role sub-line + agent
  status pill (pulsing when online).
- **Disk section:** a gauge bar showing the share of the Docker data root's filesystem in use, with
  labels for used percentage and reclaimable amount. A "pressure" / "critical" tag appears on the
  label when the controller's problems projection reports `node_disk_pressure` for this node — the
  same verdict the Dashboard row carries, read from the same source rather than recomputed here, so
  a retuned threshold cannot leave the two disagreeing. Reclaimable space is never pressure
  evidence: it is a maintenance opportunity, and a node can have gigabytes of it on a half-empty
  disk. A node whose agent has never reported a reading shows no figures at all — absent is not zero
  — and an offline agent's last reading is marked stale rather than shown as current: the projection
  stops reporting pressure for a host whose session is gone, because the reading froze when the
  heartbeat did, and the offline agent is reported instead.
- **Stats row:** a 2×2 grid — top row services count + containers count (*what is running here*),
  bottom row CPU count (`8 vCPU`) + total memory (`32 GiB RAM`) (*what the host has*). Fixed
  two-column tracks, not a wrapping row: four stats never fit on one line at this grid's 300px
  track, so a flex row always orphaned the last item. The split follows the semantic grouping rather
  than cosmetic balance, and the arrangement is deterministic at every width.

  **Capacity, not utilisation.** A usage percentage on a card is a point-in-time sample an operator
  can neither act on nor see the trend of, and it would need a live metrics fan-out per card in the
  grid. Both capacity figures are *inventory*: they arrive with the node payload from `docker info`
  (`NCPU` / `MemTotal`), cost nothing extra, and stay true while the agent is offline — so unlike
  the old percentage these tiles do not degrade to `—` on an unreachable node. Utilisation belongs
  to a metrics surface, not to an inventory card. The pair is also what an operator actually needs
  to judge whether a node can take another replica, since Swarm reservations are expressed in both.
- **Footer:** Inspect + Prune icon buttons in a `.qa` quick-action toolbar. No "Open" CTA — the
  whole card is the click target (`role="button"`), matching the workload and container cards.

This grid is breakpoint-free — it gives 3–4 columns on a wide desktop, 2 on tablet, and 1 on phone
without any media query on the grid itself. See [Viewports — Tables →
Cards](viewports.md#tables--cards).

### Filter Bar

A shared filter bar sits above the grid — the same bar every list view uses, with the four control
roles in their fixed order (see the **Filter bar** spec card). The bar's search, filters and sort
live in the URL ([List state in the URL](navigation.md#list-state-in-the-url)).

```text
[ 🔍 Search node… ✕ ]  ( All 4 | Online 3 | Offline / Degraded 1 )  │  [All roles ▾]     ⇅ Attention first ▾   ✕ Clear filters   3 of 4
```

- **Search** — live substring match against node name. The `✕` button clears the input.
- **Quick filters** (role 2) — the page's one exclusive axis, segmented in a single track with live
  counts, so "pick exactly one of these" reads differently from a facet menu:
  - **All** — no filter applied.
  - **Online** — nodes with a healthy agent heartbeat.
  - **Offline / Degraded** — nodes whose agent is disconnected or cannot reach its Docker daemon
    (maps to Degraded + Offline from the [Agent Status](#agent-status) matrix).
- **Role** (role 3) — single-select facet menu over the Swarm role (manager / worker), AND-ed with
  the quick filter. Counts are computed against the other active filters, and a value with no rows
  is omitted — a menu never offers a filter that returns nothing. A selected value the menu no
  longer offers is shown as itself, and the chip stays selected.
- **Sort** (tail, v0.8) — `Attention first` (default) / Name A–Z / Disk used high–low / Reclaimable
  high–low / Containers high–low. Presentation order, not narrowing: it renders in the tail, takes
  no active highlight, and **Clear filters does not reset it** (see the **Filter bar** spec card).
  Attention tiers, coarse buckets with name as the tiebreak: offline agent → degraded agent →
  disk pressure → healthy. The pressure tier reads the **same verdict the card's pressure tag
  renders** (see the Disk section above) — position must agree with the badge, and a sort must not
  introduce a second, disagreeing threshold. Nodes are few, so ordering matters less
  here than consistency with the other grids — but an unreachable agent must never sit below a
  healthy node. Disk used sorts an offline node **last**: its reading is unknown, and unknown is not
  zero.
- **Clear filters** — appears the moment any control leaves its default.
- **Tally** — "X of Y" count updates as filters change.
- **Empty state** — when a filter narrows the grid to nothing, show a "Clear filters" link; with no
  filter set, show the unfiltered empty state with no CTA. See [Error, empty, and loading
  states](error-empty-loading-states.md).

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
  The meta line's heartbeat age, like the Agent tile's "last seen", reads the agent's last
  heartbeat, which lands every 30 s; the node's own last sighting moves only on the 5-minute resync
  and stands in only until the agent answers (QA-163).
- Action bar: Inspect / Prune preview / Run prune / View containers / View agent logs. Actions are
  disabled with explanatory tooltips when the agent is unreachable, and the admin-only ones — Prune
  preview and Run prune — when the viewer is not an admin (see [Operational
  Actions](#operational-actions)). Both gates use the canonical visible-but-disabled treatment: the
  control stays in place, `aria-disabled`, with a focus-visible reason — an action an operator
  cannot perform is never silently removed from the bar, because a missing button reads as "this
  node has no such action" rather than "you may not do this".

  > **Kit caveat:** the console UI kit has **no role model** — it renders every screen as an admin,
  > and only the agent-reachability gate is exercised in it (see `helios`). The admin-only gates
  > above are the contract; the kit's always-enabled buttons are not evidence they are ungated.

**Top of body:** a five-column `.nd-grid` summary tile row — Agent / Docker engine / Swarm role /
Capacity / Disk reclaimable · engine-wide. The Capacity tile carries the core count with total
memory as its sub-line (`8 vCPU` / `32 GiB RAM`) — one tile rather than two columns, because they
are one fact about the host and they arrive together. The reclaimable tile carries the byte figure,
with used-of-total as its sub-line; it reads "no reading reported yet" until this node's agent
reports one. Its figure is engine-wide, as `docker system df` counts it, and is not the prune
preview's, which counts only what this node's prune policy would remove: its label says engine-wide,
and its title says why. Collapses to 2 columns at ≤ 1024 px.

> **Card → detail parity.** Every figure a node card shows must be reachable on this page — a card
> is a summary of the detail, so anything visible there and absent here is a dead end for an
> operator who clicked in to learn more. That rule is what added the CPU tile and used-of-total: the
> card showed both and the detail showed neither.

**Left column (main):**

- "Workloads on this node" — a `.tbl.flip` table. Rows are **clickable** and open that workload's
  detail page, using the canonical opt-in `.rowlink` affordance (pointer + hover) so the visual cue
  always matches the behaviour, plus `role="button"`, `tabIndex`, and Enter/Space — the same pattern
  as the Maintenance recent-runs rows. A row naming a resource that has a detail page must be able
  to reach it; the alternative is a dead end on the one screen an operator lands on while diagnosing
  that node. A Compose service's name carries its project, `media / web`, as on the Workloads card
  and in the row's accessible name, since a service name is only unique within its project. Rows
  sort by that qualified name, so a project's services sit together (QA-185).
- "Prune preview" — the **result surface** for the action-bar dry run: five category tiles in a
  5-column grid (containers, images, networks, volumes, build cache) showing item counts and sizes,
  with the time the dry run was taken. Volumes are opt-in (unchecked by default) and excluded from
  the reclaimable total.

  The card is **not collapsible**. A prune preview is a query against the engine, not a disclosure,
  so its states are run / not-run, not shown / hidden:

  - **Not run** (default) — a short statement of what the dry run does plus a "Run prune preview"
    button. The card never shows figures nobody asked the engine for: a reclaimable total that
    appeared on page load would be indistinguishable from a real result. That button is a **second
    surface for an admin-gated verb**, so it carries the same gating as the action-bar button: for a
    non-admin it renders visible-but-disabled with the role reason, never a live control that fails
    on click. An offline agent shows the unavailable state instead, so the two conditions never
    stack into a doubly-disabled button.
  - **Result** — the tiles, stamped with the run time, under an intro that says running
    containers, named volumes (unless enabled) and tagged images are never touched. A reclaimable
    figure with no timestamp cannot be judged stale. The footer reads "Reclaimable: at least 2.0 GB
    · volumes excluded by default · dry-run estimate", the total leaving the volume category out; when
    the node's policy prunes volumes it counts them and reads "volumes included" instead. The figure
    is a floor: an image counts only the bytes no other image shares (`Size - SharedSize`), and a
    build-cache record only when it is neither shared nor in use, since no Engine endpoint answers
    which image owns a layer with its size. A layer shared only by images the prune removes is freed
    but not counted. Shared build-cache records are still counted among the records evicted. The
    images and build-cache tiles mark their bytes with ≥ for the same reason. It is
    not `docker system df`'s figure, which is engine-wide and ignores the prune policy. Re-running is
    the action-bar button; the card carries no second control for the same verb (the not-run CTA is
    the standard empty-state affordance, not a duplicate disclosure).
  - **Agent offline** — the unavailable message, since the dry run cannot reach the Docker engine.

**Right column (sidebar, 320px):**

- "Recent node events" — a vertical timeline card of the audit events recorded on this node
  (the `node_id` filter, so a container restart, a terminal session or a network removal here
  counts as much as a prune), newest first, each as its action and what it acted on, then the
  phrase Activity shows for it: a stop reads "container.stop media-web-1 · stopped running
  container". The node itself goes unnamed on its own page, so a prune preview reads "node.prune ·
  would reclaim 1.8 GB · would remove 12" rather than as a prune. With none it says "No events
  recorded for this node."; with the agent offline it says no events have arrived since the agent
  went offline.

At ≤ 1024 px the grid collapses to single column.

## Operational Actions

- **Inspect** — read-only engine info, labels, and Docker version data. Opens the shared runtime
  **panel** on its Inspect tab, the same panel "View agent logs" opens on its logs tab — one surface
  per node, two tabs, not two unrelated panels. The payload is `docker info` shaped, not a service
  or container inspect: a node is not a runtime object, and reusing the service document would print
  a plausible-looking record of something that does not exist. Runhold's own view of the host (agent
  state, last seen, leader) sits in a namespaced `Runhold` block so it is never mistaken for
  something the Docker API returned. A node panel offers **Agent logs + Inspect only** — there is no
  container to attach to, so a Terminal tab would be a dead affordance. The node card's Inspect icon
  button opens the same panel; it is the same label, so it does the same thing (Prune on the card
  stays a navigation, because a prune needs the detail page's preflight).
- **Prune preview** — dry-run of `docker system prune`, broken out by category (containers, images,
  networks, volumes, build cache). **Admin-only**, and disabled while the agent is unreachable. Runs
  on demand and renders into the Prune preview card below; it is a query, so nothing is shown there
  until it has been run.
- **Run prune** (v0.7) — prunes this node now, applying the prune job's configured policy to this
  one target. Admin-only, and disabled while the agent is unreachable. It opens a dangerous-action
  preflight (see [Actions and edge cases](actions-and-edge-cases.md#dangerous-action-preflight))
  whose blast radius is this node's *own* dry-run plan rather than a generic category list — what a
  prune deletes here is knowable before it runs — followed by the policy that produced it, the
  statement that nothing declared is touched, and the note that the run is recorded.
  `runhold.prune.protect` is honoured unless an admin turns on the explicit override switch, which
  is audited as `prune.protect_override`. The run is recorded in the same history as a scheduled
  prune — job `prune`, trigger `manual` — so prune history reads as one story whatever triggered a
  given run, and it takes the prune job-type lock: asking for one while a prune job is running is
  refused and recorded as skipped, never queued. See [Maintenance](maintenance.md).
- **View containers on this node** — filtered jump into the Containers page scoped to the selected
  node.
- **View agent logs** — opens the agent log stream in a contextual panel (see
  [Panels and overlays](panels-and-overlays.md#progressive-panel-states)).
- **Cordon / drain** — unscheduled. See [Roadmap §16.9](../roadmap.md#169-beyond-v08--unscheduled).

## Agent Status

The agent status pill in the card header and the node detail page surface one of three states.
Visual contract:
[`docs/design_system/components/badges.md`](../../design_system/components/badges.md#agent-status-pill).

| Status | Meaning | Blocks |
| --- | --- | --- |
| Online | Heartbeat received within the expected window. | Nothing. |
| Degraded | Connected to the controller but cannot reach its local Docker daemon; inventory from this node has stopped moving. | Logs, terminal, restart, prune, and remove disabled on this node. |
| Offline | No heartbeat within the offline threshold. | Logs, terminal, restart, prune, and remove disabled on this node. |

Degraded agents also raise the cluster banner, naming the Docker daemon error (offline takes
precedence when both are present).

Offline nodes are also surfaced cluster-wide via a banner (see [Notifications and
toasts](notifications-and-toasts.md#banners)) and inline on Workloads and Containers as a stale-data
indicator (see [Error, empty, and loading
states](error-empty-loading-states.md#stale-data-indicator)).

**Offline is amber, not red.** Offline is distinguished from Degraded solely by a hollow ring dot
and its label. See the visual contract in
[`components/badges.md`](../../design_system/components/badges.md#agent-status-pill).

## Mobile and Responsive

The card grid reflows naturally (it is already breakpoint-free). The `.detail-grid` collapses to
single column at ≤ 1024 px. The action bar, `Run prune` included, remains accessible behind a
bottom-sheet action menu, the detail action bar every detail page uses, with Inspect kept beside its
More actions because it changes nothing (QA-184). Prune preview opens as a full-screen sheet. See
[Viewports](viewports.md#dense-surface-notes).

## Related

- [Node observability](../observability/nodes.md)
- [Maintenance prune job](../maintenance.md#105-prune-job)
- [Agent architecture](../architecture.md#43-agent)
- [Actions and edge cases](actions-and-edge-cases.md)
- [Panels and overlays](panels-and-overlays.md)
- [Viewports](viewports.md)
- [Agent status pill visual contract](../../design_system/components/badges.md#agent-status-pill)
