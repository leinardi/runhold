# Containers

[Feature index](../README.md) / [UI](README.md) / Containers

> **Canonical UI:** [`ui_kits/console/index.html`](../../design_system/ui_kits/console/index.html) →
> Containers. List implemented in
> [`ui_kits/console/NodeDetail.jsx`](../../design_system/ui_kits/console/NodeDetail.jsx) —
> `<Containers>` / `<ContainerCard>`. Detail implemented in
> [`ui_kits/console/ContainerDetail.jsx`](../../design_system/ui_kits/console/ContainerDetail.jsx).
>
> **Visual contracts:**
> badges → [`components/badges.md`](../../design_system/components/badges.md),
> states → [`components/states.md`](../../design_system/components/states.md),
> layout → [`components/layout.md`](../../design_system/components/layout.md).

---

The Containers page exposes the raw runtime instances behind the workload abstraction. It is
**secondary to Workloads** — most operators should spend their time on the Workloads page and reach
Containers only when an instance-level concern surfaces.

## When To Use Containers vs Workloads

Use Workloads when reasoning about an application (`traefik`, `prometheus`, `qbittorrent`). Use
Containers when the question is genuinely about a single runtime instance:

- Terminal into one specific replica of a Swarm service.
- Node-local debugging (a single container on `pollux` is misbehaving while its peers on `castor`
  are fine).
- Inspecting a task that failed before reaching the workload's healthy state.
- Looking up the local image ID actually loaded on the node.
- Restarting a single standalone container that is not part of any service or Compose stack.

If the question is "is this application healthy / what's its status / restart it", stay on
Workloads. The Containers page does not try to be a substitute for Workloads; it is the escape hatch
when instance-level detail matters.

## Container List

Container cards are instance-scoped, not application-scoped. The page subtitle is:

```text
Raw runtime instances behind the workloads · reach for this when an instance-level concern surfaces
```

The list uses the same `.cardgrid` auto-fill layout (`repeat(auto-fill, minmax(340px, 1fr))`) as
Workloads, with `.ccard` cards.

`.ccard` anatomy (top to bottom):

- Header: container name (monospace, small) + owning workload name with uptime in the subtitle
  (`workload · Uptime 12h`); workload type chip (`Swarm` / `Compose` / `Standalone`) rendered on the
  right side of the header row. A Swarm task's name reads as Docker writes it,
  `<service>.<slot>.<taskId>`, with the task ID cut to 6 characters; a task with no slot (a global
  service's) carries its node there instead, shown as the host's name rather than the node ID.
- Status row: state badge + `ConditionBadge type="agent-offline"` when the node's agent is
  unreachable (replaces the generic stale marker).
- Field list: Image (monospace), Update (the owning workload's `UpdateBadge`, whatever its kind — a
  standalone container is its own workload and carries an update state too; `—` only when no update
  state is known), Node (monospace chip).
- Footer: icon buttons for Logs / Terminal / Restart / Inspect inside a `.qa` quick-action toolbar
  (`role="toolbar"`).

The whole card is keyboard-focusable and opens Container Detail on click, Enter, or Space. Action
buttons stop propagation so Logs, Terminal, Restart, and Inspect never trigger card navigation.
Container Detail links back to the owning workload when Docker metadata can derive one.

**Owner** classifies the runtime origin of the container: `Swarm`, `Compose`, or `Standalone`. This
drives the ownership-aware confirmation copy and the post-action expectation documented in [§
Ownership behaviour](#ownership-behaviour) below. It is also useful on this page because Containers
is the cross-type flat list; without an Owner label the user cannot tell at a glance whether a
restart will propagate back to a Swarm service or act directly on the container.

**Uptime** shows how long the container has been in its current state (e.g., `14m`, `3h`, `9d`).
Only a live container has one: running, restarting or paused. Every other state displays `—`
(stopped, failed, complete, replaced, and created but not started), as does a container whose
start time is unknown; a stopped container keeps its last start time, which is not an uptime.
Uptime is informational only; do not use it as a threshold for automated actions.

Quick actions on each card follow the canonical icon action-bar pattern — see [Actions and edge
cases](actions-and-edge-cases.md#examples). Keyboard shortcuts for those actions are listed in
[Keyboard shortcuts](keyboard-shortcuts.md#row-and-detail-actions).

Action behavior:

- **Logs** opens the runtime panel on the Logs tab and starts a log stream.
- **Terminal** is functional and agent-gated: enabled normally, disabled-with-reason
  `Agent offline — action unavailable` when the node agent is unreachable, or
  `Docker daemon unreachable — action unavailable` when the agent is degraded.
- **Restart** opens the dangerous-action confirmation dialog, then records the action in the audit
  log.
- **Inspect** opens the runtime panel on the Inspect tab with Pretty and Raw JSON views.
- **Agent offline** disables runtime actions for containers on that node; the tooltip reads
  `Agent offline — action unavailable`, and the card shows the stale marker.
- **Agent degraded** (connected but cannot reach its local Docker daemon) disables the same runtime
  actions; the tooltip reads `Docker daemon unreachable — action unavailable`.

### Filter Bar

A shared filter bar sits above the grid — the same bar every list view uses, with the four control
roles in their fixed order (see the **Filter bar** spec card). The bar's search, filters and sort
live in the URL ([List state in the URL](navigation.md#list-state-in-the-url)).

```text
[ 🔍 Search container, image, or node… ✕ ]  ( All 83 | Running 71 | Not running 12 )  │  [All nodes ▾]     ⇅ Attention first ▾   ✕ Clear filters   71 of 83
```

- **Search** — live, case-insensitive match against the container name, the container ID by prefix
  (as Docker accepts one), the owning workload's name (Swarm service, Compose service and project,
  or standalone), the image reference, and the node's name as the card shows it. The `✕` button
  clears the input.
- **Quick filters** (role 2) — the page's one exclusive axis, segmented with live counts: All,
  Running, Not running.
- **Node** (role 3) — single-select facet menu over the owning node, AND-ed with the quick filter;
  this is also what the **View containers on this node** jump from Node Detail selects. Counts are
  computed against the other active filters, and a node with no rows is omitted. A selected value
  the menu no longer offers — a node with no rows, reached through a link — is shown as itself, and
  the chip stays selected.
- **Sort** (tail, v0.8) — `Attention first` (default) / Name A–Z / Workload / Node / Restarts
  high–low / Newest first. Presentation order, not narrowing: it renders in the tail, takes no
  active highlight, and **Clear filters does not reset it** (see the **Filter bar** spec card).
  Attention tiers, coarse buckets with name as the tiebreak: `failed` → a restart count above
  zero, an unhealthy probe, or a stale reading → `pending` or `restarting` → everything else. The
  tier follows the card's badge, which reads the container (D-6) in a fixed order where a failure
  outranks every neutral reading:

  1. `dead`, or a `created` container carrying an engine error or a non-zero exit code (a start
     that failed), is `failed`; a `created` container with neither is `pending`.
  2. An OOM kill (`oomKilled`) is `failed`, whatever the exit code.
  3. A Swarm task whose current state is `failed` or `rejected` is `failed`, whatever its desired
     state.
  4. Exit code 0 is `complete`: a normal end state, not a fault, so it stays steady.
  5. A task whose desired and current states are both `shutdown` is `replaced`: Swarm shut it
     down to run a newer one. Neutral, and steady.
  6. Exit 137 or 143 with no OOM kill and no engine error is `stopped`: the way `docker stop`,
     Runhold's Stop and `compose stop` end a container. Neutral, and steady.
  7. Any other exit code, or one no agent has reported, is `failed`, because unknown is not
     success.

  The list payload carries the container's own exit code, OOM flag and engine error, and a task
  container's `taskState` and `taskDesiredState`. There is no CPU or memory option — those are
  sampled on the open detail page, not carried per instance on the list payload, and a card grid
  cannot fan out a sample per container.
- **Clear filters** — appears the moment any control leaves its default.
- **Tally** — "X of Y" count updates as filters change.
- **Empty state** — when a filter narrows the grid to nothing, show a `Clear filters` CTA button;
  with no filter set, show the unfiltered empty state with no CTA. See [Error, empty, and loading
  states](error-empty-loading-states.md).

### Log Panel

The Logs action opens the shared runtime panel at the bottom of the workspace. It keeps the operator
on the Containers page — the card grid stays above it, full width and still clickable — while
streaming lines in a monospace region.

Current behavior:

- Create stream: `POST /api/containers/{id}/logs`.
- Consume stream: `logs.chunk` / `logs.end` events from `/api/stream/events` for the returned stream
  ID.
- Close panel: `DELETE /api/streams/{streamId}` and unsubscribe from local stream handlers.
- Opened from a card, it is the full logs panel, the same one Container Detail opens: search,
  download, the range and line cap, timestamps, wrap, and the live-tail toggle are all there.

## Container Detail

Container Detail is the instance-level runtime/debug screen. It opens from the Containers page, a
node container view, or the Instances section of Workload Detail. The V0.1 implementation uses the
same three-layer layout as Workload Detail:

1. **Sticky identity + action band** (`.detail-band`) — always visible.
2. **Signal banner stack** (`.signal-stack`) — ownership banner always first, followed by
   state-driven signals.
3. **Section grid** (`.wd-grid`) — 14 section cards in a responsive 12-column grid.

### Layout

#### Sticky Band

Left side: back breadcrumb → `/containers`, parent workload button (visible when the container has a
parent workload: its Swarm service, its Compose service — prefixed with the project, as the
workloads list breadcrumbs it — or, for a standalone container, its own workload; never for a
`docker compose run` one-off), container name (heading), short ID, `StatusBadge`, node chip, agent
pill.

Right side action bar (`role="toolbar"`), in render order:

| Action | State | Notes |
| --- | --- | --- |
| Logs | Agent-gated | Disabled-with-reason when the agent is offline or degraded. (Unsupported-driver handling lives in the Logs-support section + signal, not on this button.) |
| Terminal | Runtime-gated | Enabled when the container is running; disabled-with-reason when offline (`Agent offline`) or degraded (`Docker daemon unreachable`), or not running (`Container is not running`, or `Container is paused` for a paused one, which is live but takes no shell until it is unpaused). A shell-less image is not a reason to disable it: the panel probes the terminal policy's shell candidates and, when none exists, says "No shell could be attached" and offers a custom command (see [Error, empty, and loading states](error-empty-loading-states.md#no-shell-in-the-image)). Not a milestone stub. |
| Restart | Agent-gated | Dangerous-action confirmation. Disabled when offline or degraded. |
| Stop | Agent-gated + live-gated | Disabled when offline, degraded, or not live. A container that ran and ended (failed, complete, stopped or replaced) says `Already stopped`; one that never started (created, or a task still starting) says `Container is not running`. A paused or restarting container is not stopped: `docker stop` stops it, so Stop stays enabled, and its confirmation reads it as paused now rather than when it started. |
| Inspect | Enabled | Opens `RuntimePanel` scoped to this container. |
| ⋯ Copy container ID | Enabled | Copies full container ID. |
| ⋯ Open parent workload | Visible when a parent workload can be derived | Routes to the owning Workload Detail. |
| ⋯ Open node | Enabled | Routes to the node detail. |
| ⋯ Remove container | Agent + protect-label-gated | Dangerous-action confirmation; lives in the overflow menu. |

#### Signal Stack

The **ownership signal** always renders first. Variant is conveyed with an icon + title, never color
alone:

| Owner type | Variant | Icon | Copy |
| --- | --- | --- | --- |
| Swarm | `warn` | `git-branch` | "Swarm-managed container — restart/stop/remove on a single task is usually not the right action. A restart happens in place and the service is not reconciled; Swarm recreates a stopped or removed task. Prefer the service-level action on the parent workload." Carries an "Open <workload>" action. |
| Compose | `info` | `layers` | "Compose-managed container — direct restart/stop/remove is acceptable, but Compose/IaC may recreate it on the next apply." |
| Standalone | `info` | `box` | "Standalone container — no Swarm/Compose metadata; actions apply directly and nothing reconciles it back." |

State-driven signals follow in priority order:

| Signal | Variant | Trigger |
| --- | --- | --- |
| Agent offline | `warn` | Node's agent status is `offline`; runtime actions disabled, "Open node" action offered. |
| Agent degraded | `warn` | Node's agent status is `degraded` (connected to the controller but cannot reach its local Docker daemon); runtime actions disabled, as for offline. |
| Killed: out of memory | `danger` | `container.oomKilled` — the kernel stopped the last run for exceeding its memory limit. |
| Container could not start | `danger` | `container.state === 'created'` with a non-empty `container.error`; the body is the engine's error. |
| Container failed | `danger` | The container reads `failed` (the list's order above), with the exit code — the container's own, else its Swarm task's — and when it finished, in local time: "Exit code 3 · finished <time>." The finish time is the container's own, else its Swarm task's, and is left out when neither is known. |
| Container stopped / Task replaced | `info` | The container reads `stopped` or `replaced`: an end state, not a failure. A stop carries its exit code and finish time as a failure does. A clean exit (`complete`) raises no banner. |
| Container unhealthy | `warn` | A live container (running or restarting) whose health check reports `unhealthy`. The body names the state and points at the Health checks section, which reads the last probes' output on demand, and at Logs. |
| Container starting | `info` | The container reads `pending` and is on its way up: it has started before, or its Swarm task is desired `running`. |
| Container created — not started yet | `info` | The container reads `pending`, has never started and nothing is bringing it up. The body says logs, health and a terminal arrive once it is started. |
| Desired state mismatch | `info` | The task's current state differs from its desired state and it has not reached the terminal state that matches it (Swarm only). Both sides are the task's own states; a task desired `shutdown` has got there once it is in any terminal state. |
| Unsupported log driver | `warn` | `logsAvailable === false` (driver not in `json-file`, `journald`, `local`). |

#### Section Grid

Fifteen section cards in `.wd-grid` (12-column, responsive), one of them only for a container with a
healthcheck:

| Section | Width | V0.1 data source | Deferred |
| --- | --- | --- | --- |
| Identity | col-4 | Container name, short ID (copyable), full ID (copyable) | — |
| Ownership | col-4 | `ownerType(container)` → Swarm/Compose/Standalone; parent workload link for every owner (the standalone container's own workload; none for a one-off); task ID, slot (Swarm); compose project/service (Compose) | — |
| Node context | col-4 | Node name + link, agent pill, last contact, Docker engine version | — |
| Runtime status | col-6 | State badge (the list's reading), health badge, restart count, exit code, desired vs current state (Swarm task). No exit code while the container runs or is paused: the engine reports a placeholder 0 then; a restarting container's is the exit that set it restarting | — (live CPU% / Mem landed in v0.5) |
| Timing | col-6 | Created, started, finished times, local and to the second; uptime / finished age. A live container (running, restarting or paused) shows its uptime, as its card does; any other shows when it finished | — |
| Health checks | col-6 | Only for a container with a healthcheck: a disclosure that, once opened, reads the last five probes from the node (`GET /api/containers/{id}/health`), newest first, each with its exit code, end time and output. Docker keeps the first 4 KiB of an output; the output has its credentials redacted, and a note says when its end was dropped | — |
| Image | col-6 | Image ref, image ID, platform, repo digests (from the container inventory row: `platform`, `repoDigests`) | — |
| Network | col-6 | Ports table + Networks table (from `inspectContainer`) | — |
| Storage | col-6 | Mounts table with type / src / dest / RO flag (from `inspectContainer`) | — |
| Process | col-6 | Entrypoint, command, working dir (from `inspectContainer`) | — |
| Resource limits | col-4 | CPU/Mem limits + reservations (from `inspectContainer.HostConfig`) | — |
| Logs support | col-4 | Log driver name, availability, open-logs action | — |
| Sibling instances | col-4 | Every container/task of the same parent workload, this one included, each with its state and node (`listContainers` + `listTasks`); chip click → Container Detail | Compose sibling grouping → **v0.6** |
| Metadata | col-6 | Labels chip list; env var **names** only (`redacted=true` — values never shown) | — |
| Recent activity | col-6 | `listAuditEvents({targetId: containerId, limit: 5})` | — |

#### Available in v0.2

Registry-update markers and condition badges for containers are deferred to v0.2 alongside the image
intelligence milestone.

#### Available in v0.5

The **Runtime status** section renders live CPU% and memory rows from
`GET /api/containers/{id}/stats`, sampled through the owning agent while the page is open (polled
every 5 s, paused when the tab is backgrounded). Nothing is collected on a timer and nothing is
stored. A container that is not running is never polled and reads `—`; a running container the agent
could not sample reads `—` with a note saying so. When the engine cannot confirm per-container
cgroup accounting, the figures stay and a note says that they may cover the whole engine rather than
this container, naming the cause the API reports in `accountingWarning` (see
[Edge cases §15.17](../edge-cases.md#1517-engines-that-cannot-confirm-per-container-accounting)).
The **Resource limits** section keeps showing the
declared CPU/memory limits from `inspectContainer.HostConfig` — those are configuration, not usage.

#### Sibling instances

**Sibling instances** covers Swarm tasks (from `listContainers({serviceId})`) and, since v0.6,
Compose siblings scoped to the project — a container-backed workload links back to its Compose
parent by the same encoded identity. Each row carries the instance's state badge, name and node;
this instance is marked "this instance" and is not clickable, and a container-less task opens its
task JSON. A standalone container is the only instance of its own workload and lists itself. There
is no Compose *project* detail page: it was dropped from v0.7 during planning and is unscheduled
(see [Roadmap §16.9](../roadmap.md#169-beyond-v08--unscheduled)). A project is reached through its
services.

### Required Information

| Information group | Swarm task container | Compose container | Standalone container |
| --- | --- | --- | --- |
| Identity | Container name, full and short container ID | Container name, full and short container ID | Container name, full and short container ID |
| Ownership/source | Parent Swarm service, task ID, slot when available | Compose project, Compose service, one or more sibling containers | `Standalone container` when no Swarm or Compose metadata is present |
| Node context | Node name/ID, agent status, Docker engine if available | Node name/ID, agent status, Docker engine if available | Node name/ID, agent status, Docker engine if available |
| Runtime status | Container reading (replaced, stopped, complete or failed once it ends), health, restart count, task desired/current state, task error, exit code | Container reading, health, restart count, exit code | Container reading, health, restart count, exit code |
| Timing | Created, started, finished/exited times where available; current uptime or finished age | Created, started, finished/exited times where available; current uptime or finished age | Created, started, finished/exited times where available; current uptime or finished age |
| Image | Image ref, image ID, repo digests, platform where available | Image ref, image ID, repo digests, platform where available | Image ref, image ID, repo digests, platform where available |
| Network | Networks, IP addresses, exposed ports, published port bindings | Networks, IP addresses, exposed ports, published port bindings | Networks, IP addresses, exposed ports, published port bindings |
| Storage | Mounts, named volumes, bind mounts, read-only flags where available | Mounts, named volumes, bind mounts, read-only flags where available | Mounts, named volumes, bind mounts, read-only flags where available |
| Process | Entrypoint, command, working directory when available | Entrypoint, command, working directory when available | Entrypoint, command, working directory when available |
| Resource limits | CPU/memory limits and reservations when available | CPU/memory limits and reservations when available | CPU/memory limits and reservations when available |
| Metadata | Swarm labels, container labels, environment variable names with values redacted | Compose labels, container labels, environment variable names with values redacted | Container labels, environment variable names with values redacted |
| Logs support | Logging driver, whether Docker API log reads are supported | Logging driver, whether Docker API log reads are supported | Logging driver, whether Docker API log reads are supported |
| Recent activity | Container/task events, Runhold actions, audit entries | Container events, Runhold actions, audit entries | Container events, Runhold actions, audit entries |

Do not show secret values, registry credentials, terminal session contents, or environment variable
values. Environment variable names are allowed; values are redacted by default. Any field that is
unavailable from the Docker API or not yet collected should be omitted or rendered as unknown rather
than inferred.

### Required Actions

| Action | Swarm task container | Compose container | Standalone container |
| --- | --- | --- | --- |
| Logs | Open logs for this container when the logging driver supports Docker API reads | Open logs for this container | Open logs for this container |
| Terminal | Open only when the container is running and terminal feature is enabled | Open only when the container is running and terminal feature is enabled | Open only when the container is running and terminal feature is enabled |
| Restart | Allowed but discouraged; prefer parent service restart. It restarts the container in place: Swarm keeps the task and does not reconcile the service | Allowed with Compose/IaC recreation context | Allowed |
| Stop | Discouraged; Swarm may recreate or replace the task | Allowed with Compose/IaC recreation context | Allowed |
| Remove | Allowed with strong warning; Swarm may recreate immediately | Allowed with Compose/IaC recreation context | Allowed with dangerous-action preflight |
| Inspect | Container inspect and related task inspect when available | Container inspect | Container inspect |
| Open parent workload | Opens the parent Swarm service Workload Detail | Opens the Compose service Workload Detail | Opens the standalone workload detail for this container |
| Open node | Opens the node detail when node metadata exists | Opens the node detail when node metadata exists | Opens the node detail when node metadata exists |

Runtime actions must be disabled when the node agent is offline. Read-only inventory remains visible
and is marked stale. Permission-denied and preflight-blocked states follow [Error, empty, and
loading states](error-empty-loading-states.md) and [Actions and edge
cases](actions-and-edge-cases.md).

### State Handling

| State / condition | What Container Detail must make clear |
| --- | --- |
| Running | Runtime state, health, image, node, logs, terminal, and restart availability are clear. |
| Ended: failed, stopped, replaced or complete | Which of the four it is, with the exit code, OOM kill, error, finished time, restart count, and parent workload context visible without opening raw JSON. Only failed is a danger. |
| Created / starting | Show that the container may not have logs, health, or terminal availability yet. |
| Unhealthy | Health state is visible, and the Health checks section reads the last probes' exit code and output from the node when opened, credentials redacted, each output its start as Docker kept it. |
| Swarm task desired state differs from current state | Show both desired and current task state so reconciliation is understandable. |
| Swarm task failed before a container existed | There may be no Container Detail; Workload Detail should open task inspect/details instead. |
| Agent degraded | Connected to the controller but cannot reach its local Docker daemon; inventory from this node has stopped moving. Show last-known state and disable logs, terminal, restart, stop, and remove, as for offline. |
| Agent offline | Show last-known state, last contact time, and disable logs, terminal, restart, stop, and remove. |
| Unsupported logging driver | Logs action explains that Docker API logs are unavailable; do not render an empty log stream as if no logs exist. |
| Distroless/no shell | Terminal stays enabled. Its probe finds no shell candidate and the panel says "No shell could be attached", as an image property and not a Runhold failure, and offers a custom command. |
| Missing Compose labels | Do not claim Compose ownership. Classify by the metadata Docker exposes. |

### Relationship To Workload Detail

Container Detail is the child/instance view of Workload Detail. The two surfaces must link both ways
where Docker metadata supports it:

| From | To | Rule |
| --- | --- | --- |
| Workload Detail instances view | Container Detail | Open when the selected instance has a known container ID. |
| Workload Detail instances view | Task inspect/details | Open when a Swarm task has no container ID. |
| Container Detail | Parent Workload Detail | Link back to the owning Swarm service, Compose service, or standalone workload. |
| Container Detail | Sibling instances | Expose sibling containers/tasks for the same parent workload when available. |
| Container Detail | Node Detail | Link to the node when node metadata exists. |

The parent workload link must be based on Docker metadata:

- Swarm ownership comes from task/service metadata.
- Compose ownership comes from standard Compose labels such as `com.docker.compose.project` and
  `com.docker.compose.service`.
- Standalone means no Swarm or Compose ownership metadata is available from Docker.

Do not introduce a fourth ownership class unless Docker metadata or an explicit Runhold policy can
support that classification reliably. If ownership cannot be derived, treat the container
conservatively as standalone/unknown runtime state and avoid claims about IaC ownership.

## Ownership Behaviour

Container-level actions behave differently depending on what owns the container. Available actions,
confirmation copy, and post-action expectations must reflect ownership. The canonical copy lives in
[Actions and edge cases](actions-and-edge-cases.md#ownership-aware-actions).

| Owner | Restart | Stop | Remove | Notes |
| --- | --- | --- | --- | --- |
| Swarm task | Discouraged — use service restart | Discouraged | Allowed but Swarm will recreate immediately | Show ownership warning before confirmation |
| Compose service | Allowed | Allowed | Allowed; Compose/IaC may recreate later | Show "Compose may recreate" hint |
| Standalone | Allowed | Allowed | Allowed | No reconciliation; actions apply directly |

## Mobile and Responsive

Container list and detail surfaces must remain usable on tablet and phone. Terminal launches as a
full-screen sheet — see [Viewports](viewports.md#dense-surface-notes). Detailed layout decisions are
intentionally left to the design pass.

## Related

- [Workloads](workloads.md)
- [Actions and edge cases](actions-and-edge-cases.md)
- [Panels and overlays](panels-and-overlays.md)
- [Container observability](../observability/containers.md)
- [Swarm reconciliation](../edge-cases.md#1511-swarm-reconciliation)
- [Viewports](viewports.md)
- [Badge visual contracts](../../design_system/components/badges.md)
