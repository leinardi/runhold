# Workloads

[Feature index](../README.md) / [UI](README.md) / Workloads

> **Visual contracts:** badges → [`visual/badges.md`](visual/badges.md),
> states → [`visual/states.md`](visual/states.md), layout →
> [`visual/layout.md`](visual/layout.md), workload card anatomy →
> [`visual/layout.md`](visual/layout.md#workload-card-wcard-anatomy).

---

The Workloads page should be the most-used screen.

A workload represents a user-recognizable runtime unit:

| Workload type | Example | Underlying observability object(s) |
| --- | --- | --- |
| Swarm service | `proxy_traefik` | [`Service`](../observability/services.md) + [`Task`](../observability/tasks.md) + [`Container`](../observability/containers.md) |
| Compose service | `prometheus/node-exporter` | [`Container`](../observability/containers.md) (grouped by Compose label) |
| Standalone container | `open-speed-test` | [`Container`](../observability/containers.md) |

"Workload" is a **UI-layer abstraction**: it groups the underlying Service/Task/Container
observability objects into a single user-recognisable unit so operators don't have to care upfront
whether something is Swarm, Compose, or standalone Docker. The `observability/` pages document the
raw Docker objects; this page documents the unified surface.

**Data fields:** see the linked observability pages above for each underlying object's field schema.

## Workload List

The list is a card grid, not a table. Cards are arranged in a
`repeat(auto-fill, minmax(min(340px, 100%), 1fr))` CSS grid; each `.wcard` is interactive and
keyboard-navigable. This grid is breakpoint-free — it gives 3–4 columns on a wide desktop, 2 on
tablet, and 1 on phone without any media query on the grid itself. See [Viewports — Tables →
Cards](viewports.md#tables--cards).

`.wcard` anatomy (top to bottom):

- **Header:** icon tile + workload name + replica sub-line + type chip (Swarm / Compose /
  Standalone). The name line is breadcrumbed with the workload's **project** when it has one —
  `edge / traefik` — recessive grey with a faint slash, so the workload name stays the primary
  identifier. Project is the unit operators reason in ("is `edge` healthy?") and a bare name does
  not carry it; it was already searchable and a facet, so the card was the one place it could not be
  seen. Capped and truncated so a long project can never squeeze the name, and absent — not blank —
  for standalone workloads. It is *not* folded into the type chip: that chip is shared vocabulary
  with container cards, where no project exists. `runhold.group` stays off the card (see the status
  row) — it is sparse, opaque to Runhold, and deliberately cross-cuts projects, so it cannot locate
  a workload the way a project does.
- **Status row:** status badge (with pulse animation on transitional states) + health pill (the
  worst health-check verdict over the live instances, absent without a check) + stale marker +
  condition badges (e.g. `rollback-detected`), and (v0.7) the [`runhold.group`](../labels.md) tag
  when the workload declares one. The tag is styled quieter than the badges beside it — it is a
  label an operator declared, not a condition needing attention — and is absent, not blank, when
  there is no group.
- **Field list:** a two-column label/value grid — Image (monospace), Update (badge), Node (s) (node
  chips).
- **Footer action bar:** icon buttons for Logs and Restart, plus an overflow `⋯` menu (Inspect /
  Terminal / Copy ID / Force refresh / Stop / Remove). A primary **"Refresh digest"** button appears
  conditionally in the footer when an update is available — for a Swarm service and, since v0.6
  Phase 6, for a Compose service too, which confirms through the command its node reported before
  anything is dispatched. On a Compose or standalone workload backed by one container, Logs and
  Restart hand off to the detail page (`?runtime=logs`, `?confirm=restart`), which acts on that
  container; with several, both stay disabled with "Open this from an instance in the Instances
  section". Restart reads the same gate on the card, the detail page and the command palette (see
  the Restart row of the detail action bar below).

Use badges instead of plain text for states such as Running, Update available, Rollback detected,
Registry auth failed, Agent offline, Monitor only, and Pinned. Major available is a v0.7 state
(release detection) — not present in v0.2.

When a workload's node agent is offline, Logs, Terminal, Restart, Refresh digest, and Remove are
disabled on that workload card. See [Nodes — Agent status](nodes.md#agent-status) for the canonical
Online/Degraded/Offline matrix. For loading, empty, and stale-data rendering, see [Error, empty, and
loading states](error-empty-loading-states.md).

### Progressive enrichment — placeholders

The card surfaces every pill and field that its data layer can populate. Until later milestones ship
the underlying signals, the following placeholders are used:

| Field / pill | v0.1 behaviour | Ships in |
| --- | --- | --- |
| Header CPU figure | **Removed from the card.** CPU/Mem is sampled on demand from the open detail page (v0.5), and a card grid cannot fan out a sample per workload on every render — so on real data the token was a permanent `—`, and a field that can only ever be a dash is chrome that says nothing. The sub-line now carries replicas alone, which come off the service spec and are always real. The figures live on Workload Detail, which has its own "populate once the metrics endpoint reports" note. | Not planned |
| Update pill | Defaults to `Current` when `updateState` is absent | v0.2 (image digest intelligence) |
| Update available, Pinned, Monitor, Registry auth pills | Rendered only when `updateState` carries the matching policy-outcome value | v0.2 |
| Major available pill | Rendered when `updateState === 'major-available'`, naming the version it found | v0.7 (shipped) |
| Force refresh against policy overflow action | Hidden unless the workload is **Semver-pinned or Monitor-only** — the two states where a same-reference digest exists but standing policy declines to move to it. Resolves the registry digest against the declared tag and dispatches, bypassing the policy gate for that one run; IaC and the standing policy are untouched. Not offered for **digest-only pinned** (the reference *is* a digest — there is no other digest to move to), **major** (adopting a newer major is an IaC change, not a digest refresh), or **registry-auth** (the check could not authenticate, so there is no digest to dispatch). Offering an override that provably no-ops is worse than hiding it: it invites an operator to bypass a policy for nothing. One predicate — `forceRefreshEligible()` — backs both the card overflow and the detail overflow, so the two cannot diverge. | v0.2 |
| Node(s) field chips | The nodes of the live tasks, from the workload payload. When a service that still wants to run has no live task placed on a node — a failing service whose replacement waits unscheduled — the nodes of its newest placed attempts instead, so the card names the node its detail page lists rather than `—`; a node an attempt has since replaced never appears, and a service scaled to zero names none | v0.1 (task join) |
| Condition badges: rollback-detected, image-digest-drift | Rendered only when `service.flags` contains the matching key | v0.5 (runtime truth milestone) |
| Agent offline drift badge | Derived from agent heartbeat; present at v0.1 when an agent is unreachable | v0.1 |
| Stop overflow action | Shown only for standalone workloads; reachable when Compose / standalone grouping joins this view | v0.6 |

**Filter chip definitions at v0.1 vs. target state:**

- **Needs attention** — `status === 'failed' || health === 'unhealthy' || a rollback is still in
  progress`. An unhealthy instance's check is failing now, and the Dashboard already lists it as a
  problem. At v0.1 the rollback signal is not emitted, so the count reflects only failed services;
  the full definition is reached in v0.5. A *finished* rollback (`rollback_completed`) does not
  count: the `rollback-detected` badge is raised for it too, so counting the badge would keep a
  service that recovered hours ago in this chip until Docker happened to overwrite the field. The
  chip counts `rollback_started` and `rollback_paused`.
- **Updates available** — `updateState in (update-available)`. Always 0 until v0.2 populates
  `updateState` with the policy-outcome vocabulary; the chip is present now so counts become live
  automatically.
- **New releases** (v0.7) — workloads whose repository publishes a newer version, from the projected
  `release` object rather than from `updateState`: a newer minor or patch never changes the update
  state, so counting only `major-available` would undercount the chip.

### Filter Bar

A shared filter bar sits above the grid. Every list view in the console uses the same bar, with four
control roles in a fixed order — see [Filter-bar controls](visual/badges.md#filter-bar-controls).
The bar's search, filters and sort live in the URL ([List state in the
URL](navigation.md#list-state-in-the-url)).

```text
[ 🔍 Search name, image, or node… ✕ ]  ( All 14 | Needs attention 2 | Updates available 2 | New releases 7 )  │  [All types ▾] [All projects ▾] [All groups ▾]     ⇅ Attention first ▾   ✕ Clear filters   7 of 14
```

- **Search** (role 1) — live substring match against name, project, image reference, and node
  name. The `✕` button clears the input.
- **Quick filters** (role 2) — the page's one exclusive axis: mutually exclusive status filters,
  segmented in a single track with live counts:
  - **All** — no filter applied.
  - **Needs attention** — `status === 'failed' || health === 'unhealthy' || a rollback is in
      progress` (exact formula above; not every non-running or degraded workload — e.g. a
      `paused`/`pending` service with no rollback does not count).
  - **Updates available** — workloads with a same-reference digest available (update-available
      state). Digest-only: a newer *version* is the New releases chip's, not this one's.
  - **New releases** (v0.7) — workloads whose repository publishes a newer version. Separate from
      Updates available because the two mean different things: one offers an action Runhold can
      perform, the other reports something only an IaC change can adopt.
- **Type** (role 3, v0.6) — single-select facet menu: `All types` / `Swarm` / `Compose` /
  `Standalone`, narrowing the list to one workload kind. Independent of the quick filter: the two
  combine.
- **Project** (role 3, v0.6) — facet menu over Compose projects, built from the server's full
  project list rather than the loaded page, so a project the current page excludes is still offered.
  Re-selecting the active project clears the filter.
- **Group** (role 3, v0.7) — facet menu over the distinct [`runhold.group`](../labels.md) values,
  built the same way and from the same whole-inventory list, and clearing the same way. The match is
  exact, because the label is opaque to Runhold. The menu is absent when nothing in the inventory
  declares a group: an empty picker filters nothing. Independent of every other filter — a group can
  span projects and workload kinds, which is the point of having it.

  Each option in these three menus carries a count, computed by the server (`facets` on
  `GET /api/workloads`) over the whole matching set with every other active filter applied but the
  menu's own — what the list would show if that value were chosen. The browser cannot count them: it
  holds only the loaded page. A value no workload would match is left out, except the chosen one, so
  the chip keeps naming the filter it applies. A selected value the menu no longer offers at all — a
  project that is gone, reached through a link — is shown as itself, and the chip stays selected.
- **Clear filters** — appears the moment any control leaves its default.
- **Tally** — "X of Y": loaded cards of total matches. Search, chips, type, project, group, counts,
  sorting and pagination are all evaluated server-side (`GET /api/workloads`) — the list is
  paginated, and a client cannot filter, count or order what pagination never sent it.
- **Load more** — appears while more matches remain, and fetches the next page at a fixed page size
  by offset. The window is deliberately not grown instead: the server clamps `limit`, so a growing
  window would stop growing at that clamp while the button kept offering more. A page that comes
  back empty ends the list whatever the total said. Changing any filter starts again from the first
  page.
- **Empty state** — when a filter narrows the grid to nothing, the `<Empty>` component replaces the
  grid entirely with a "Clear filters" link; with no filter set, it shows the unfiltered empty state
  instead. See [Error, empty, and loading states](error-empty-loading-states.md).

### Sort (v0.8)

The grid had no defined order — cards rendered in whatever order the projection returned, which
reads as random. A **sort chip** in the bar's tail now names the active order.

Sort is not a filter. It never changes *which* cards you see, so it sits outside the filter
contract: it lives in the tail rather than the facet run, takes no "active" highlight (there is no
unsorted state to contrast against), and **Clear filters does not reset it** — restoring the full
set must not also throw away the order the operator chose.

| Option | Order |
| --- | --- |
| **Attention first** (default) | Health tier, then name |
| Name A–Z | Name |
| Project | Project name, then name; no-project last |
| Last action | Most recently acted-on first |

Type and status are deliberately absent. Type is three values and already a facet; raw status
alphabetical orders nothing an operator wants — "Attention first" *is* the useful version of
sorting by status.

**CPU and memory are absent for a harder reason.** Neither is carried per workload on the list
payload — CPU/Mem is sampled on demand from the open detail page, and a card grid cannot fan out a
sample per workload on every render (see Progressive enrichment above, where the card's CPU figure
is listed as *not planned* and removed from the card). Ordering is server-side, and the server
cannot order by a figure it never sampled. The same rule keeps CPU and memory off the Containers
sort.

#### Attention tiers

The default order is **bucketed by health tier, not finely ranked**. A card only moves when it
crosses a tier, which is exactly when a jump is informative; a fine-grained ranking would reshuffle
the grid under the pointer on every poll. Name breaks ties inside a tier, so positions stay
predictable.

The binding rule: **a card's position must agree with the badges it shows.** Every entry in `flags`
renders as a warn-coloured condition badge, so a flagged workload can never sort into the steady
bucket — a `rollback-detected` card whose rollback phase was no longer live used to land below eight
cards badged only `Running`.

| Tier | Contents | Why it sits here |
| --- | --- | --- |
| 0 | `status = failed` | The most severe value in the status vocabulary |
| 1 | A rollback is in progress (`rollback_started` / `rollback_paused`) | In-flight failure recovery |
| 2 | `status = update-paused`, `updateState = registry-auth` | Runhold cannot clear these by itself — they wait on a human |
| 3 | Any `flags` entry — digest drift, finished rollback, orphaned — an offline agent, or `health = unhealthy` | Standing conditions: they persist until someone looks |
| 4 | `status = updating` | Transient and self-resolving |
| 5 | Everything else | Steady |

Tier 3 sits *above* tier 4 for that last reason: `updating` clears itself, a standing condition does
not.

Every input to the tier — status, `flags`, `updateState`, agent reachability — is a server-side
field, so the tier is computed server-side with the rest of the ordering
(`GET /api/workloads?sort=`), consistent with filtering, counting and pagination. A client cannot
order what pagination never sent it.

## Quick Actions

Each workload card exposes common safe actions in the footer action bar. The overflow menu (`⋯`) is
the canonical home for destructive actions:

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

The overflow menu (`⋯`) is the canonical home for destructive actions — Remove, Stop (standalone
only), and Force refresh against policy. Clicking any destructive action from the overflow menu
opens the dangerous-action preflight panel; see [Actions and edge cases — Dangerous-action
preflight](actions-and-edge-cases.md#dangerous-action-preflight).

This avoids forcing the user into a detail page for common actions while keeping Remove out of the
accidental-click path.

A Compose or standalone card follows the action bar's one-target rule ([Per-type section
rendering](#per-type-section-rendering-v06)). With one backing container, Logs, Terminal, Inspect,
Restart and Remove act on that container: the card hands each to Workload Detail as the deep link
the command palette uses (`?runtime=logs|terminal|inspect`, `?confirm=restart|remove`), and the
page opens that container's runtime panel or confirmation. With two or more containers each is
disabled with "Open this from an instance in the Instances section".

### Restart vs Refresh digest vs Force refresh against policy

Three actions that sound similar and are not. The distinction rests on one fact: **an image tag is a
label, not the image.** `qbittorrent:5.1.4` can point at different bits this month than last,
because a publisher may re-push the same tag.

| Action | What it does | Do the running bits change? |
| --- | --- | --- |
| **Restart** | Recreates the tasks/containers from the **same spec** — same tag, same resolved digest. A runtime bounce for a stuck process. Nothing is pulled. | No |
| **Refresh digest** | Re-resolves the declared tag to the digest the registry serves **now** and redeploys. Offered when policy already permits it, so it is a plain primary action. | Possibly |
| **Force refresh against policy** | The same re-resolve and redeploy, but run **against a standing policy that declines to do it** — a semver-pinned or monitor-only workload. A one-time override. | Possibly |

Its preflight compares **Running** with **Resolved**. Resolved is only ever the registry's answer:
with none cached it reads "at execution", beside the note that the target is resolved from the
registry when the run starts, never the running digest under the Resolved label (QA-158).

What "override" does and does not mean: it applies to **that run only**. The declared IaC is not
edited and the standing policy is not changed, so the next scheduled check behaves exactly as
before. That is why it is a runtime action rather than a configuration change — and why it still
goes through the dangerous-action preflight: it moves production bits in defiance of a rule someone
set deliberately.

It is a *same-reference* refresh in all three cases, which is what makes the exclusions in the table
above follow: a newer **version** lives behind a different tag, so no amount of forcing will adopt
it — that is an IaC change (see the New release axis).

## Workload Detail

Clicking a workload opens the service/application-level detail. The V0.1 implementation uses a
**single-scroll page** divided into three layers:

1. **Sticky identity + action band** (`.detail-band`) — always visible as the operator scrolls.
2. **Signal banner stack** (`.signal-stack`) — zero or more inline alert/status banners, ordered
   most-urgent first.
3. **Section grid** (`.wd-grid`) — a 12-column responsive grid of `.card` section tiles, collapsing
   to single-column on narrow viewports.

Workload Detail covers Swarm services at V0.1; Compose service grouping is deferred to v0.6.

### Layout

#### Sticky Band

Left side (`.detail-head`): back breadcrumb → `/workloads`, workload name (heading), type chip,
`StatusBadge`, replica count, `UpdateBadge`, stale marker, node chips populated from `listTasks`.
Below that line, when the workload declares one, the [`runhold.description`](../labels.md) label
verbatim (v0.7) — prose beside the name it describes, rather than a KV row. Read-only: the
declaration owns it, so no affordance here edits it.

Right side action bar (`role="toolbar"`), in render order:

| Action | State | Notes |
| --- | --- | --- |
| Logs | Agent-gated | Opens the runtime panel on Logs; disabled-with-reason when the agent is offline. |
| Terminal | Runtime-gated | Enabled when a task is running; disabled-with-reason when offline (`Agent offline`), or there is no running task (`No running task to attach to`, whenever the workload reports zero running — on the card, the detail page and the palette alike). A shell-less image does not disable it: the panel probes for a shell and, finding none, says "No shell could be attached" and offers a custom command. A terminal opened into a container that stopped meanwhile says the container is not running, never that the image has no shell. Not a milestone stub. |
| Restart | Agent-gated + update-gated | Dangerous-action confirmation; disabled while an update/rollback is in flight. A moving rollout reads "Update in progress — wait for completion"; a paused one never completes on its own, so it reads "Update paused — resume or roll back the service before restarting", or "Rollback paused — resolve it before restarting" for a paused rollback. Refresh digest names a paused rollout the same way, "before refreshing". |
| Refresh digest | Update-state-gated (Swarm) / server-gated (Compose) | Primary button. For a Swarm service, enabled only when `update === 'available'`; otherwise **visible-but-disabled** with a reason from the refresh matrix (already current / semver-pinned / digest-pinned / monitor-only / major needs IaC / registry auth failed / agent offline / update in progress). For a Compose service (v0.6 Phase 6) the operation is a different one — the pinned Compose plugin on the owning node — and its availability is the server's `refreshBlockedReason`, shown verbatim when set. A standalone container has no refresh operation, so the button stays visible and disabled with the server's type reason ("Unavailable — nothing declares a standalone container"), which the server gives before any pin. |
| Inspect | Enabled | Opens `RuntimePanel`. |
| ⋯ Copy service name | Enabled | Copies the service (or container) **name**, not the ID. |
| ⋯ Force refresh against policy | Conditional | Shown when updateState is `semver-pinned` or `monitor`; agent-gated. Digest-only pinned, `major`, and registry-failure states do not show this action — see `forceRefreshEligible()` and the eligibility rationale in the progressive-enrichment table. Like Restart, it waits for a moving rollout ("Update in progress — wait for completion") and asks a paused one to resume or roll back first ("Update paused — resume or roll back the service before refreshing", or "Rollback paused — resolve it before refreshing"). |
| ⋯ Stop | Conditional | Standalone / Compose workloads only; agent-gated. |
| ⋯ Remove | Agent + protect-label-gated | Dangerous-action confirmation. |

#### Signal Stack

Banners emitted in priority order, highest urgency first. Every signal pairs an icon + title + body
so the state is never conveyed by color alone:

| Signal | Variant | Trigger |
| --- | --- | --- |
| Agent offline | `warn` | A running task's node has agent `offline` (`w.stale`). Carries a "View node" action; all runtime mutating actions disabled. |
| Workload failed | `danger` | The server's `workload.status === 'failed'`, never re-derived from replica counts: a pending, complete or updating service has no running replica either. |
| Update in progress | `info` | A rollout is moving: `rolloutState` is `updating` or `rollback_started`. A paused rollout does not raise it, because it is going nowhere until an operator resumes or rolls it back; the actions stay held either way. |
| Rollback detected / paused / completed | `danger` (`warn` when completed) | `service.forensics.rollback`; title reflects the phase. |
| Registry auth failed | `danger` | `service.update === 'registry-auth'` — image check failed; state shown honestly rather than as a misleading "current". |
| Job completed | `info` | `mode === 'job' && status === 'complete'`. No auto restart/update. |
| Unsupported log driver | `warn` | `logsAvailable === false`: the LogDriver is `none`, or a built-in forwarding driver whose `cache-disabled` option is true (see [Unsupported logging driver](error-empty-loading-states.md#unsupported-logging-driver)). |

#### Section Grid

Eleven section cards arranged in `.wd-grid` (12-column, responsive):

| Section | Width | V0.1 data source | Deferred |
| --- | --- | --- | --- |
| Image & update | col-8 | `service.imageRef`, `service.imageDigest`, `UpdateBadge` | — (declared/running/remote digest comparison landed v0.2) |
| Identity & ownership | col-4 | Service ID, name, stack/compose label, `runhold.group` (v0.7, when set), created timestamp | — |
| Update & rollback forensics | col-12 | Rendered only when `service.forensics` is present: requested ref, resolved digest, previous spec, update state, window, rollback-phase badge, per-task failure timeline | — (live wiring to real Swarm `UpdateStatus` landed v0.5, see below) |
| Refresh history | col-12 | `GET /api/services/{id}/refresh-history` — one row per digest refresh run, newest first: started, outcome, actor, old and new digest, failure detail. Empty state when no run is recorded | — |
| Placement | col-4 | `service.mode`, `listTasks` replica count + node list, constraints from `inspectService` | — |
| Runtime resources | col-8 | `inspectService` → ports, networks, mounts | — (CPU% / Mem landed in v0.5) |
| Configuration | col-6 | Labels, env var **names** (values redacted), config names, secret names from `inspectService` | — |
| Logs support | col-6 | `inspectService` → `LogDriver.Name`, availability | — |
| Instances | col-12 | `listTasks({serviceId})` — slot, node, state, health/error, age, digest; row click → Container Detail. A row reads `<service>.<slot>`, or `<service>.<task ID prefix>` for a task with no slot (a global service's or a job's), as `docker service ps` tells such tasks apart | — |
| Recent activity | col-6 | `listAuditEvents({targetId: serviceId, limit: 5})` | — |
| Event timeline | col-6 | `GET /api/services/{id}/timeline` — merged audit/task/docker/swarm feed; a task row names its task as the Instances rows do | — (merged endpoint landed v0.5, see below) |

#### Available in v0.5

The **Update & rollback forensics** section is fully wired to real Swarm data: the agent collects
the service's `UpdateStatus`/`PreviousSpec` directly, so requested ref, resolved digest, previous
spec, update state, update/rollback window, rollback-phase badge, and the per-task failure timeline
all reflect the actual rollout rather than a supplied runtime record. Since v0.7 the panel also
shows the sequence behind that state: `GET /api/services/{id}` carries the ten most recent rows of
the `service_update_transitions` history table as `forensics.transitions`, newest first, and the
panel renders them as a compact list — so a pause the rollout has since resumed from is still
visible after the service's current-state columns have moved on. The list endpoint deliberately
omits them: one query per service for a panel only the detail page renders. The **Event timeline**
section below still carries the same transitions in its swarm lane, merged with the other four
lanes.

The **Runtime resources** section shows ports, networks, and mounts from `inspectService`, plus live
CPU% and memory from `GET /api/services/{id}/stats`. That endpoint samples the service's running
task containers through their owning agents while the page is open (polled every 5 s, paused when
the tab is backgrounded) — nothing is collected on a timer and nothing is stored, so there is no
history behind these tiles. When some replicas cannot be sampled the section says so rather than
silently reporting a low figure; a service with no running replica reads `—`. When some sampled
replicas run on an engine that cannot confirm per-container cgroup accounting (`unconfirmed` above
zero), the section says how many, and that their figures may include engine-wide usage (see
[Edge cases §15.17](../edge-cases.md#1517-engines-that-cannot-confirm-per-container-accounting)).
Each network row
shows the network's name, resolved from the network list because the service spec stores only the
network ID (the ID stands in for a network the list does not carry), and the service's virtual IP
on that network.

The **Event timeline** section no longer reads audit events directly: it consumes
`GET /api/services/{id}/timeline`, which merges five lanes time-ordered — audit (Runhold
operations), task state transitions (started/terminal only — the `tasks` table holds current
state, not a transition history, so intermediate assigned/preparing/ready/shutdown states never
appear here), persisted Docker daemon events, Swarm rollout milestones (updating/paused/rollback_*,
full sequence, backed by `service_update_transitions`), and dispatched-notification records (one
row per channel delivery attempt, sanitized summary only). The separate **Recent activity**
section still reads `listAuditEvents` directly and is unaffected.

#### Per-type section rendering (v0.6)

The section grid above describes a Swarm service. A Compose service or standalone container renders
its own grid, built from its backing containers rather than from a service:

| Section | Container-backed workload |
| --- | --- |
| Image & update | The workload's image, or every image in play when the instances disagree, plus the server's reason when a digest refresh is unavailable. That reason is said once, with no in-card Refresh digest, and a published digest then reads "Same reference, new digest published." rather than offering what nothing can apply (QA-192). A mixed workload's "N different images" counts its digests, so one reference at two digests mid-refresh is two (QA-190) |
| Identity & ownership | Compose project and service, or the container name; ownership; a copyable container ID |
| Placement | The nodes its instances run on |
| Runtime resources | Ports, networks and mounts from **one** instance, named in the section — inspecting every backing container would fan a request per instance out on each page load. CPU and memory are sampled per container by Container Detail, which the instance rows link to |
| Configuration metadata | Container labels and environment variable **names** |
| Logs support | The instance's log driver |
| Instances | One row per backing container; a row opens Container Detail |
| Recent activity | Runhold actions recorded against the workload itself (a digest refresh is) and against its backing containers, newest first; a refresh stays listed after it replaced the container |

**Update & rollback forensics, digest refresh history and placement constraints are absent, not
empty.** None of them exists for a Compose service or a standalone container, and an empty panel
would say Runhold looked and found nothing — a different claim from "this does not apply here".

A workload-level action needs **one unambiguous target**. A Swarm service has a service id. A
container-backed workload has one only when it has exactly one backing container; with more than
one, the action is instance-scoped — picking one of several silently would attach the operator to a
container they did not choose.

That rule decides the detail **action bar**, action by action:

- **Logs, Terminal and Inspect, as of v0.8**, resolve to the sole backing container and dispatch to
  `/api/containers/{id}/…`, so they are available on a single-instance Compose service or
  standalone container and open the runtime panel on that container. With two or more instances
  they are disabled and point at the Instances section — the rows carry Logs and Terminal, and
  Inspect lives on Container Detail, which a row click opens.
- **Restart, Stop and Remove** resolve to the sole backing container the same way, and are that
  container's [instance actions](#instance-actions-v06): the action bar hands them to its instance
  row, so the bar and the row share one confirmation, the Compose recreation warning and the
  protect-label override, and dispatch to `/api/containers/{id}/…`. Stop is an overflow item,
  offered on Compose and standalone workloads only and while the container runs. With two or more
  instances all three are disabled and point at the Instances section. A deep link
  (`?confirm=restart`, `?confirm=remove`) and the `R` and `X` shortcuts open the same confirmation.
- **Refresh digest is the exception as of v0.6 Phase 6**: a Compose service dispatches to
  `POST /api/workloads/{id}/refresh-digest`, which takes the workload id, and its confirmation
  shows the exact command the node will run.

An id that does not decode, or that no workload answers to, renders an explanation rather than an
empty page.

### Required Information

| Information group | Swarm service | Compose service | Standalone container workload |
| --- | --- | --- | --- |
| Identity | Service name, service ID, stack label if present | Compose project, Compose service, representative container IDs | Container name, container ID |
| Ownership/source | `Swarm service` | `Compose service`; project is context only | `Standalone container` |
| Current state | Service status and health (the worst verdict over its running task containers), desired/running replica count, update state, rollback state if present | Aggregate state and health derived from backing containers | Container state and health |
| Image | Declared image ref, resolved/running digest, remote same-reference digest, update/release decision | Image ref, image ID/digest where available, update/release decision when supported | Image ref, image ID/digest where available; usually monitor-only unless policy says otherwise |
| Placement | Every node a retained task ran on, past ones included (the card names only the live tasks' nodes, or the newest placed attempts' when none is placed), service mode, placement constraints when available | Node(s) where containers run | Node where the container runs |
| Runtime resources | CPU and memory usage when metrics exist; published ports, networks, mounts | CPU and memory when metrics exist; ports, networks, mounts from backing containers | CPU and memory when metrics exist; ports, networks, mounts |
| Configuration metadata | Service labels, environment variable names with values redacted, configs, secret metadata by name/ID only | Compose labels, container labels, environment variable names with values redacted | Container labels, environment variable names with values redacted |
| Recent activity | Docker service/task events, Runhold actions, notifications, audit entries | Container events, Runhold actions, audit entries | Container events, Runhold actions, audit entries |
| Last action | Most recent Runhold action and result: the outcome phrase Activity shows for it, else the error it reported, else its action name, then its result and when ("rolling restart · Succeeded · 14m ago"). Recent activity rows read the same way | Same | Same |

A Swarm service's status follows these rules:

- **A replicated service scaled to zero.** It desires no replicas and runs none, so it is
  `scaled-down` ("Scaled to 0"), in the neutral tone: no task exited and nothing failed, an
  operator chose zero. It sorts with the steady workloads and is never in Needs attention.
- **A service with nothing running.** It is `pending` while every live task is still on its way:
  new, pending, assigned, accepted, ready, preparing or starting. A task that failed or was rejected
  in the last 30 minutes makes it `failed`. That is the crash-loop window the problems feed uses for
  failing tasks (`inventory::task_failure`); the feed lists a service with nothing running as a
  replica deficit either way. A service with no live task at all is `failed`.
- **A global service.** Its desired count is the daemon's, one task per eligible node, so it reads
  like a replicated service: a node short is `pending`, and the problems feed lists the deficit. A
  global service no node is eligible for desires nothing and is `exited`.
- **A job.** Its status comes from the newest attempt in each slot, or on each node for a global
  job, whatever that attempt's desired state. A failed or rejected newest attempt makes the job
  `failed` for as long as Swarm keeps the task, with no window: a job's outcome is terminal and
  does not expire. A retry is a newer attempt, so a job that failed once and then succeeded is
  `complete`.
  Its card, its detail header and Placement's replicas row add its completions to its replica
  counts, as `docker service ls` does (`0/1 (1/1 completed)`): the completed count is the daemon's
  for the job's current run, never an earlier run's tasks; a replicated job's total is its
  `TotalCompletions`, a global job's the nodes still to run plus those already complete. Without
  them a finished job read `0/1`, or `0/0` for a global one. A job task that ran and ended between
  two collections was never seen running, so it has no start: a completed one's Age reads `—`,
  titled "start not observed", beside when it ended, and its finish is never read as its start.
- **A paused rollout.** A service whose rollout Docker paused (`rolloutState` `paused` or
  `rollback_paused`) is `update-paused`, whatever its tasks say. Docker pauses an update because its
  new tasks fail, so reading those tasks would call the service `failed` and hide the one action
  that unblocks it: resume or roll back. A paused forward update leaves Needs attention, and sorts
  with the workloads that wait on a human; a paused rollback stays in Needs attention, as a
  rollback still in progress.

A Compose or standalone workload's status reads each instance the way the containers list does
([Containers](containers.md), D-6), so the two pages never disagree about a container:

- **Any instance failed** — an OOM kill, an exit code that is not 0, 137 or 143, an exit no agent
  has reported, a failed start, or `dead` — makes the workload `failed`.
- **Every instance stopped deliberately** (exit 137 or 143 with no OOM kill and no engine error)
  makes it `stopped`, in the neutral tone. It is not a failure and is not in Needs attention.
- **Nothing running, and the instances ended in a mix of deliberate stops and clean exits** reads
  `exited`, as does a global Swarm service no node is eligible for. A replicated service scaled to
  zero is `scaled-down` instead (above).

Do not show secret values, registry credentials, terminal session contents, or environment variable
values. Secret/config references are metadata only. Any field that is unavailable from the Docker
API or not yet collected should be omitted or rendered as unknown rather than guessed.

### Required Actions

| Action | Swarm service | Compose service | Standalone container workload |
| --- | --- | --- | --- |
| Logs | Service/task aggregated logs when supported; can scope to an instance | Container logs for one or more backing containers | Container logs |
| Terminal | Opens into a selected running task container | Opens into a selected running container | Opens into the container when running |
| Restart | Service-level rolling task recreation; explain that service definition is not semantically changed | Container-level restart for backing containers | Container restart |
| Refresh digest | Allowed only for same-reference digest refresh when policy and implementation support it | Allowed only for a project with an explicit `compose_projects` entry on its node, whose agent reports the CLI, the readable paths and any credential the pull needs; otherwise disabled with the server's reason | Unavailable — nothing declares a standalone container, so a re-resolved digest has nowhere to land |
| Inspect | Service inspect plus related task/container inspect entry points | Container/Compose-label inspect entry points | Container inspect |
| Stop | Not a service-level action | Container-level action, with Compose/IaC recreation warning | Container-level action |
| Remove | Service remove with dangerous-action preflight | Container-level remove with Compose/IaC recreation warning | Container remove with dangerous-action preflight |

The table says what each action *means* for each workload kind, not where its button sits: a
workload-level action still needs one unambiguous target, so on a container-backed workload the
action bar can offer one at all only when exactly one container backs the workload. Today it
resolves Logs, Terminal, Inspect, Restart, Stop and Remove that way. Nothing here promises a
workload-level aggregate across several instances.

Action availability must follow [Actions and edge cases](actions-and-edge-cases.md). Runtime
actions, logs, and terminal must be disabled for resources on offline agents; read-only inventory
remains visible and marked stale.

### State Handling

| State / condition | What Workload Detail must make clear |
| --- | --- |
| Running | Current state, image, placement, instances, and common actions are available. |
| Failed / not running | The failed state, affected instances, errors, exit codes, and recent timeline events are prominent enough to diagnose without opening raw JSON. |
| Updating | Active update state is visible; avoid implying a second restart/refresh is safe while an update is in progress. |
| Rollback started / rollback completed / rollback paused | Rollback state is visible with the relevant update/rollback forensic data and failed task history. |
| Swarm job mode | Show job mode and task/run history. Avoid automatic restart/update behaviour unless explicitly enabled by policy. |
| Agent degraded | Connected to the controller but cannot reach its local Docker daemon; inventory from this node has stopped moving. Show last-known state and disable the same runtime actions as for offline on affected nodes. |
| Agent offline | Show last-known state, last contact time, and disable logs, terminal, restart, refresh, stop, remove, and prune-like runtime actions for affected nodes. |
| Registry auth/rate-limit/platform failure | Show the classified image-check failure and the policy outcome rather than a generic `unknown`. |
| Digest-pinned image | Explain that the image is immutable or monitor-only and that refresh is unavailable unless policy explicitly allows otherwise. |
| Unsupported logging driver | Logs action opens or explains the unsupported-driver state; it must not look like an empty log stream. |
| Distroless/no shell | Terminal stays enabled. Its probe finds no shell candidate and the panel says "No shell could be attached", as an image property and not a Runhold failure, and offers a custom command. |

### Instances

Workload Detail must include a concise instances view showing the runtime instances behind the
workload. It should contain enough information to debug common cases without forcing a jump to
Container Detail, but it should stay compact: use at most six data columns.

Recommended columns:

| Column | Swarm service | Compose service | Standalone container workload |
| --- | --- | --- | --- |
| Instance | Slot plus short task/container ID when available | Container name or short ID | Container name or short ID |
| Node | Node name | Node name | Node name |
| State | Desired/current task state summary | Container state | Container state |
| Health / error | Health, task error, or exit code summary | The most telling fact first: the engine error, an OOM kill, the live health verdict, the exit code once the container has ended (never while it runs), then restarts | The same as a Compose service's |
| Age | Uptime, started age, or finished age | Uptime or started age | Uptime or started age |
| Image | Short digest, image ID, or image ref summary | Short digest, image ID, or image ref summary | Short digest, image ID, or image ref summary |

Age is counted the same way in every column, in seconds under a minute ("45s", then "3m", "2h"),
and it moves while the page is open, as Last action's age does.

A Compose service's `docker compose run` one-offs (`com.docker.compose.oneoff=True`) are not its
instances: they are listed on Containers only, and the Instances section, its count and a
multi-instance run's before-and-after membership check all leave them out.

Instances interaction rules:

- Clicking or keyboard-opening an instance with a known container ID opens Container Detail for that
  container.
- Clicking a Swarm task that failed before a container ID existed opens task inspect/details rather
  than Container Detail.
- Instance-scoped Logs and Terminal actions, when present, open the runtime panel already scoped to
  that instance.
- Offline-agent instances stay visible, are marked stale, and have runtime actions disabled with an
  explanatory reason.
- Failed or recently replaced instances remain visible long enough to support update/rollback
  forensics, following the task retention policy.

### Instance Actions (v0.6)

Actions on a container-backed workload are **instance-scoped by default**. Each instance row carries
Logs, Terminal, Restart, Stop and Remove, each dispatching against that one container
(`/api/containers/{id}/…`), with the runtime panel opening on that instance rather than the
workload. Restart, Stop and Remove are **confirmed exactly as the same action on a container is** —
scope does not change the rule that state-changing actions are confirmed, and a single misclick must
not be able to destroy a running container. Restart, which loses nothing, is a primary confirm; Stop
and Remove go through the [dangerous-action
preflight](actions-and-edge-cases.md#dangerous-action-preflight). Stopping or removing a Compose
instance states that Compose or the IaC may recreate it on the next apply; a standalone one, that
nothing reconciles it back.

Every action's outcome is reported: the row does not change until inventory catches up, so a success
and a failure each surface as a toast, and a multi-instance run also keeps its per-instance table on
screen.

**"All instances" is a separate, confirmed action**, never the default — the two have different
blast radii, and an operator who meant one must not get the other. Its rules:

| Rule | Behaviour |
| --- | --- |
| Known-ineligible members | A viewer cannot start a run: the "all" buttons are disabled with "Admin role required". Any target already ineligible — offline agent, protect label, not running for Stop — blocks the run **up front**, naming each one. A run that starts knowing it will skip or fail partway leaves the operator working out which half of the workload was touched |
| Target set | Frozen when the run starts. Instances that appear or disappear while it is in flight are **reported afterwards**, never silently acted on or silently ignored |
| Ordering | Sequential, in the order the table displayed |
| Target-local failure | The run continues; that instance's outcome is recorded |
| Systemic failure | A 401 or 403 aborts immediately — it fails every remaining target for the same reason — and the untouched instances are reported as *not attempted*, not as failures |
| Disappeared target | A 404 is classified `vanished`: neither success (no action ran) nor failure (nothing went wrong) |
| Aggregate | `all-succeeded` / `partial` / `all-failed` / `aborted`, above a per-instance table |
| Rollback | None. A completed restart cannot be un-restarted, and an "undo" would be a second action wearing the wrong name |
| Lifetime | The run is a loop **in the browser**. Closing or reloading the tab stops it where it stands; the confirmation says so rather than implying Runhold will finish on its own |

Offline-agent instances stay visible, marked stale, with their actions disabled and the reason
shown. Eligibility reads the **agent's status**, not only the `agent-offline` badge: a degraded
agent is connected and cannot reach Docker, so every dispatch to it fails. The page's own
reachability verdict — which includes "reachability unknown" after a failed join — disables them
too.

### Relationship To Container Detail

Workload Detail is the parent application/service view; Container Detail is the instance view. The
two surfaces must link both ways:

| From | To | Rule |
| --- | --- | --- |
| Workload Detail instances view | Container Detail | Open when the selected instance has a container ID. |
| Workload Detail instances view | Task inspect/details | Open when a Swarm task has no container ID. |
| Container Detail | Parent Workload Detail | Always link back to the owning workload when ownership can be derived from Swarm or Compose metadata. |
| Container Detail | Sibling instances | Show or link to sibling containers/tasks when the parent workload has more than one instance. |
| Node Detail / Containers page | Workload Detail or Container Detail | Node/workload context should be preserved when navigating between these details. |

### Docker Metadata Limits

Runhold should classify a workload as Swarm, Compose, or standalone using Docker API data and
standard Docker/Compose labels. Do not invent a fourth ownership category unless Docker metadata or
an explicit Runhold policy can support that classification reliably. When ownership cannot be
derived, treat the object conservatively as standalone/unknown runtime state and avoid making claims
about IaC ownership.

## Image and Update Information

Workload Detail must include image intelligence for the running workload. The UI may choose the
layout and component structure, but the operator must be able to understand both the current image
state and why an update action is allowed, blocked, skipped, informational, or unknown.

For an available same-reference digest refresh:

```text
Image
Declared reference: dhi.io/traefik:3
Running digest:     sha256:aaa...
Remote digest:      sha256:bbb...

Status: Same-reference digest refresh available

Available action: Refresh digest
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
Available action: none
```

A stack service is not digest-pinned just because its spec carries the digest `docker stack deploy`
resolved: when its `com.docker.stack.image` label names the same image without a digest, that tag is
its declared reference ([Image intelligence §9.3](../images.md#93-digest-pinned-images)).

For a Swarm service, Running lists the digests its running tasks actually run, never the declared
digest, each with its task count when they differ: mid-rollout it reads the old digest while the
old task still runs, and both while old and new run side by side. A task not yet running is not
counted. With no running task's digest reported, the spec's digest is shown under Spec instead.
A rollout under way is its own line (Rolling out, or Rolling back), apart from the update state,
which keeps comparing the declared digest with the registry: a settled service whose tasks all run
the declared digest still reads update available when the registry serves a newer one.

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
- [Badge visual contracts](visual/badges.md)
