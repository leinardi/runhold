# Dashboard

[Feature index](../README.md) / [UI](README.md) / Dashboard

> **Canonical UI:** [`ui_kits/console/index.html`](../../design_system/ui_kits/console/index.html) →
> Dashboard (first screen). Implemented in
> [`ui_kits/console/Dashboard.jsx`](../../design_system/ui_kits/console/Dashboard.jsx).
>
> **Visual contracts:**
> badges → [`components/badges.md`](../../design_system/components/badges.md),
> states → [`components/states.md`](../../design_system/components/states.md),
> layout → [`components/layout.md`](../../design_system/components/layout.md).

---

The dashboard is **exception-first**: its primary purpose is surfacing problems and maintenance
opportunities, not summarising totals.

It should answer:

> What needs my attention right now?

The page has a header (H1 "Dashboard" + subtitle with last-check timestamp). Below the header, top
to bottom: the inventory strip, Problems, Available Maintenance, Recent Activity. There are no
filters or search on this page.

## Inventory strip

A single horizontal row (`.inv-strip`) shows four bare numbers for quick orientation:

| Nodes | Workloads | Healthy containers | Agents online |
| --- | --- | --- | --- |
| 4 | 47 | 71 / 83 | 3 / 4 |

- **Nodes** — total Swarm/standalone nodes.
- **Workloads** — total tracked workloads.
- **Healthy containers** — running count / total count.
- **Agents online** — online agent count / total enrolled agent count. Only `online` counts: a
  degraded agent is connected but cannot reach its Docker daemon, so one degraded agent out of one
  reads `0/1`.

Each tile is an **entry point** to the list view that owns that resource: Nodes → Nodes, Workloads →
Workloads, Healthy containers → Containers, and Agents online → Settings → Agents. Agents have no
page of their own, and Settings → Agents is the one list with a row for every agent the tile counts
— status and last error included — where Nodes cannot show an agent that never bound to a node.
Settings → Agents is admin-only ([Security](../security.md#53-authorization)), so a viewer's tile
opens Nodes instead ("View agents by node"), where each bound agent's state is shown. The
tile's accessible name carries the figure and the destination ("Nodes: 4 · View all nodes"), and a
chevron appears on hover and focus so the affordance is visible before the click.

The strip carries **no other actions**: it orients, it does not act. Beyond the strip, counts serve
exceptions, not totals.

## Problems

Show rows for actionable problems:

- Services with a current replica deficit (run-to-completion job modes are excluded).
- Services with failed tasks.
- Services that rolled back.
- Containers unhealthy or restarting.
- Agents offline.
- Agents whose Docker daemon is unreachable (degraded).
- Image refresh failures.
- Registry auth failures.
- Prune failures.
- Nodes with disk pressure.

### Where the rows come from

The controller projects this list; the console renders it. `GET /api/problems` returns one row per
problem — kind, severity, title, one line of detail, and what it is about — and the Dashboard, the
sidebar's attention badge and the node surfaces all read that one answer. Nothing about what counts
as a problem is decided in the browser, which is what stops the badge, the list and a node's own
page disagreeing with each other about the same host.

### Signal availability

Problem rows must be backed by current runtime data; the demo must not invent signals that the
production API cannot return. Every kind the list names is available — twelve problem kinds, the
last of them (`agent_degraded`) added after v0.7:

- Replica deficits, active rollback phases, failed tasks, offline agents, registry/image failures,
  and failed or partial prune runs.
- Degraded agents, as their own kind (`agent_degraded`) rather than a variant of `agent_offline`:
  the agent is connected but cannot reach its local Docker daemon, and the row's detail carries the
  daemon error (credentials in a `DOCKER_HOST` URL redacted). Its container rows and disk reading
  are not reported, for the same reason an offline agent's are not: its collector has stopped, so
  they are frozen. The row has no `since` — nothing records when the agent became degraded.
- Unhealthy and restarting containers, from the health verdict and restart counter the agent's
  inventory now reports. Only a container the engine is currently running is read: Docker keeps a
  stopped container's last verdict, and reporting that would raise a danger row from a health check
  that has not run since.
- Nodes with disk pressure, from the reading each agent takes of its own host against
  `telemetry.disk.warn_used_percent` / `critical_used_percent` (85 and 95 by default). A reading
  from an offline agent is not reported: like that agent's container rows, it froze when the
  heartbeat did, and the offline agent itself is the honest row to show. Reclaimable space is *not*
  pressure evidence — it is a maintenance opportunity, reported in the section below.
- A registry failure's `since` is when its current run of failed checks began: the earliest onset
  among the reference's failing platforms, a platform that succeeds no longer counting. It is
  absent when a failing platform's onset is unknown (it was already failing before onsets were
  recorded), never the latest check or the last success.
- A recorded image-refresh failure stays a problem only while it is unresolved: it drops off once a
  later refresh landed for that target, once the target's own check reads `current`, or once the
  target is gone.
- A prune failure remains actionable when its job is disabled because `enabled` controls scheduling;
  disabled jobs can still be run manually.
- Completed rollbacks remain visible in service forensics and condition badges, but are not active
  Dashboard problems.
- Failed-task reasons may be shown from service forensics when Docker reports one. `OOMKilled`
  is detail text, not a separately guaranteed condition.

The section has a header row — icon + "Problems" label + danger count badge. If there are problems,
they render inside a single `.card` as clickable `.prob-row` rows. Each row contains:

- A coloured icon tile (danger or warn severity).
- A name and detail line.
- A categorical tag pill (e.g., "Swarm service", "Node", "Image refresh").
- A right chevron (`›`).

Clicking a row navigates directly to the affected workload, container, node, or job. An image row
opens Resources → Images filtered to that image (`?q=<image ref>`). For offline-
and degraded-agent rows, the link targets the affected node detail, or Settings → Agents when the
agent is bound to no node (Docker unreachable since its first start). For a viewer such a nodeless
row has no destination, since Settings is admin-only: it renders as plain text, with no chevron and
no button. Node-local actions (logs,
terminal, prune) remain disabled until the agent reconnects (offline) or reaches its Docker daemon
again (degraded). See [Nodes — Agent status](nodes.md#agent-status) for the canonical
Online/Degraded/Offline matrix.

When the Problems section has no rows, the empty-state copy is defined in
[Error, empty, and loading states](error-empty-loading-states.md#empty).

## Available Maintenance

Show useful maintenance opportunities:

- Same-reference digest updates available.
- Enabled prune jobs available for preview.
- Newer major releases (v0.7): one row per service whose `release.status` is `major-available`.

The console renders one row per Swarm or Compose service with an available same-reference digest,
ordered by its label, then one per service on a newer major, then one per enabled prune job. A
Compose service is offered when Runhold may refresh it — the server reports no reason it would
refuse — and its Refresh digest goes through the workload-scoped endpoint and confirmation the
Workloads card uses, which show the exact command it will run. A row names its workload as
`project / name` — the Compose project or Swarm stack, without the stack prefix a stack deploy puts
on the service name — since two projects' `web` are two workloads; a workload with neither reads
as its name.

The prune row states what a prune would free, summed from the reading each node's own agent
reported and counting only nodes a prune could currently run on: `≈ 10.3 GB reclaimable across 2
nodes`. Nodes whose agent is offline are left out — prune is disabled there, so their space is not
space this row can offer. The node count is part of the claim — a total spanning only the nodes that
answered would otherwise read as a cluster-wide figure. It is an
estimate (hence `≈`): the last reading, not a live measurement. When no node has reported one, the
row describes the job instead rather than inventing a total.

The newer-major row is informational in a section of opportunities, and says so: it names both
versions (`api · New major available — 5.1.4 → 6.0.0`), states that Runhold will not upgrade, and
its ghost **"How to adopt"** button runs nothing — it opens the same violet release toast the
controller's own `ui-only` release notification shows. Adopting a major means changing a declared
image reference, which is the deployment's change to make. Only `major-available` earns a row: a
newer minor or patch is reported on the image and workload surfaces, not raised here.

The section uses the same card pattern as Problems, but rows are **not clickable**. Each is a
`.maint-opp` row containing:

- An icon tile.
- A name and explanation line.
- A contextual action: primary **"Refresh digest"**, ghost **"How to adopt"**, or **"Preview & run
  prune"**, a link styled as the ghost button that opens the prune job's dry run — it navigates
  rather than acts.

## Recent Activity

Show the last 5 activity entries rendered using the shared **ActivityRows** component inside a
`.card`. A **"View all"** link at the bottom of the card navigates to the full Activity page.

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
