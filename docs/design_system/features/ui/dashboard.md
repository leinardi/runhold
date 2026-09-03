# Dashboard

[Feature index](../README.md) / [UI](README.md) / Dashboard

> **Canonical UI:** [`ui_kits/console/index.html`](../../design_system/ui_kits/console/index.html) → Dashboard (first screen).
> Implemented in [`ui_kits/console/Dashboard.jsx`](../../design_system/ui_kits/console/Dashboard.jsx).
>
> **Visual contracts:**
> badges → [`components/badges.md`](../../design_system/components/badges.md),
> states → [`components/states.md`](../../design_system/components/states.md),
> layout → [`components/layout.md`](../../design_system/components/layout.md).

---

The dashboard is **exception-first**: its primary purpose is surfacing problems and maintenance opportunities, not summarising totals.

It should answer:

> What needs my attention right now?

The page has a header (H1 "Dashboard" + subtitle with last-check timestamp). Below the header, top to bottom: the inventory strip, Problems,
Available Maintenance, Recent Activity. There are no filters or search on this page.

## Inventory strip

A single horizontal row (`.inv-strip`) shows four bare numbers for quick orientation:

| Nodes | Workloads | Healthy containers | Agents online |
| --- | --- | --- | --- |
| 4 | 47 | 71 / 83 | 3 / 4 |

- **Nodes** — total Swarm/standalone nodes.
- **Workloads** — total tracked workloads.
- **Healthy containers** — running count / total count.
- **Agents online** — online agent count / total node count.

This strip is **orientation context only** — it is not interactive and carries no actions. Beyond the strip, counts serve exceptions, not totals.

## Problems

Show rows for actionable problems:

- Services with a current replica deficit (run-to-completion job modes are excluded).
- Services with failed tasks.
- Services that rolled back.
- Containers unhealthy or restarting.
- Agents offline.
- Image refresh failures.
- Registry auth failures.
- Prune failures.
- Nodes with disk pressure.

### Signal availability

Problem rows must be backed by current runtime data; the demo must not invent signals that
the production API cannot return. As of v0.5:

- Replica deficits, active rollback phases, offline agents, registry/image failures, and failed or
  partial prune runs are available.
- A prune failure remains actionable when its job is disabled because `enabled` controls scheduling;
  disabled jobs can still be run manually.
- Completed rollbacks remain visible in service forensics and condition badges, but are not active
  Dashboard problems.
- Failed-task reasons may be shown from service forensics when Docker reports one. `OOMKilled`
  is detail text, not a separately guaranteed condition.
- Container health/restart problems are deferred until inventory collection supplies reliable
  health and restart-count values.
- Disk-pressure problems are deferred until cached disk telemetry and threshold semantics exist.
  Reclaimable space from a prune plan is a maintenance opportunity, not disk-pressure evidence.
- Historical image-refresh failures must only remain problems while unresolved; resolution
  semantics require a controller-side current-problems projection and remain an implementation gap.

The section has a header row — icon + "Problems" label + danger count badge. If there are problems, they render inside a single `.card` as clickable
`.prob-row` rows. Each row contains:

- A coloured icon tile (danger or warn severity).
- A name and detail line.
- A categorical tag pill (e.g., "Swarm service", "Node", "Image refresh").
- A right chevron (`›`).

Clicking a row navigates directly to the affected workload, container, node, or job. For offline-agent rows, the link targets the affected node
detail; node-local actions (logs, terminal, prune) remain disabled until the agent heartbeat resumes. See
[Nodes — Agent status](nodes.md#agent-status) for the canonical Online/Degraded/Offline matrix.

When the Problems section has no rows, the empty-state copy is defined in
[Error, empty, and loading states](error-empty-loading-states.md#empty).

## Available Maintenance

Show useful maintenance opportunities:

- Same-reference digest updates available.
- Enabled prune jobs available for preview.
- Newer major releases (v0.7): one row per service whose `release.status` is `major-available`.

The console renders one row per service with an available same-reference digest, then one per
service on a newer major, then one per enabled prune job. It does not infer reclaimable space:
cluster-wide reclaimable bytes need cached telemetry that is not available yet.

The newer-major row is informational in a section of opportunities, and says so: it names both
versions (`api · New major available — 5.1.4 → 6.0.0`), states that Runhold will not upgrade, and
its ghost **"How to adopt"** button runs nothing — it opens the same violet release toast the
controller's own `ui-only` release notification shows. Adopting a major means changing a declared
image reference, which is the deployment's change to make. Only `major-available` earns a row: a
newer minor or patch is reported on the image and workload surfaces, not raised here.

The section uses the same card pattern as Problems, but rows are **not clickable**. Each is a `.maint-opp` row containing:

- An icon tile.
- A name and explanation line.
- A contextual action button: primary **"Refresh digest"**, or ghost **"How to adopt"** /
  **"Preview & run prune"** depending on opportunity type.

## Recent Activity

Show the last 5 activity entries rendered using the shared **ActivityRows** component inside a `.card`. A **"View all"** link at the bottom of the
card navigates to the full Activity page.

Examples:

- Service restarted.
- Image refreshed.
- Prune completed.
- Terminal session opened.
- Resource removed.

The dashboard variant of ActivityRows omits the jump icon that appears on the full Activity log. See
[Activity and settings — Activity](activity-settings.md#activity) for the full row spec.

## Related

- [Activity and settings](activity-settings.md)
- [Maintenance](maintenance.md)
- [Image intelligence](../images.md)
- [Error, empty, and loading states](error-empty-loading-states.md)
- [Notifications and toasts](notifications-and-toasts.md)
