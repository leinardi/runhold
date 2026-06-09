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

- Header: container ID (monospace, small) + owning workload name with uptime in the subtitle (`workload · Uptime 12h`); workload type chip
  (`Swarm` / `Compose` / `Standalone`) rendered on the right side of the header row.
- Status row: state badge + `DriftBadge type="agent-offline"` when the node's agent is unreachable (replaces the generic stale marker).
- Field list: Image (monospace), Update (via `UpdateBadge`; `—` for standalone containers), Node (monospace chip).
- Footer: icon buttons for Logs / Terminal / Restart / Inspect inside a `.qa` quick-action toolbar (`role="toolbar"`).

The whole card is keyboard-focusable and opens Container Detail on click, Enter, or Space. Action buttons stop propagation so Logs, Terminal,
Restart, and Inspect never trigger card navigation. Container Detail links back to the owning workload when Docker metadata can derive one.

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

Container Detail is the instance-level runtime/debug screen. This section defines the information and actions that must be available; it deliberately
does not prescribe layout, component hierarchy, or visual treatment. Designers can decide how to structure the page while preserving the product
rules below.

Container Detail can open from the Containers page, a node-scoped container view, or the Instances section of Workload Detail. It must preserve a link
back to the parent workload when ownership can be derived from Docker Swarm metadata or Compose labels.

### Required Information

| Information group | Swarm task container | Compose container | Standalone container |
| --- | --- | --- | --- |
| Identity | Container name, full and short container ID | Container name, full and short container ID | Container name, full and short container ID |
| Ownership/source | Parent Swarm service, task ID, slot when available | Compose project, Compose service, one or more sibling containers | `Standalone container` when no Swarm or Compose metadata is present |
| Node context | Node name/ID, agent status, Docker engine if available | Node name/ID, agent status, Docker engine if available | Node name/ID, agent status, Docker engine if available |
| Runtime status | Container state, health, restart count, task desired/current state, task error, exit code | Container state, health, restart count, exit code | Container state, health, restart count, exit code |
| Timing | Created, started, finished/exited times where available; current uptime or finished age | Created, started, finished/exited times where available; current uptime or finished age | Created, started, finished/exited times where available; current uptime or finished age |
| Image | Image ref, image ID, repo digests, platform where available | Image ref, image ID, repo digests, platform where available | Image ref, image ID, repo digests, platform where available |
| Network | Networks, IP addresses, exposed ports, published port bindings | Networks, IP addresses, exposed ports, published port bindings | Networks, IP addresses, exposed ports, published port bindings |
| Storage | Mounts, named volumes, bind mounts, read-only flags where available | Mounts, named volumes, bind mounts, read-only flags where available | Mounts, named volumes, bind mounts, read-only flags where available |
| Process | Entrypoint, command, working directory when available | Entrypoint, command, working directory when available | Entrypoint, command, working directory when available |
| Resource limits | CPU/memory limits and reservations when available | CPU/memory limits and reservations when available | CPU/memory limits and reservations when available |
| Metadata | Swarm labels, container labels, environment variable names with values redacted | Compose labels, container labels, environment variable names with values redacted | Container labels, environment variable names with values redacted |
| Logs support | Logging driver, whether Docker API log reads are supported | Logging driver, whether Docker API log reads are supported | Logging driver, whether Docker API log reads are supported |
| Recent activity | Container/task events, DriftLock actions, audit entries | Container events, DriftLock actions, audit entries | Container events, DriftLock actions, audit entries |

Do not show secret values, registry credentials, terminal session contents, or environment variable values. Environment variable names are allowed;
values are redacted by default. Any field that is unavailable from the Docker API or not yet collected should be omitted or rendered as unknown rather
than inferred.

### Required Actions

| Action | Swarm task container | Compose container | Standalone container |
| --- | --- | --- | --- |
| Logs | Open logs for this container when the logging driver supports Docker API reads | Open logs for this container | Open logs for this container |
| Terminal | Open only when the container is running and terminal feature is enabled | Open only when the container is running and terminal feature is enabled | Open only when the container is running and terminal feature is enabled |
| Restart | Allowed but discouraged; prefer parent service restart | Allowed with Compose/IaC recreation context | Allowed |
| Stop | Discouraged; Swarm may recreate or replace the task | Allowed with Compose/IaC recreation context | Allowed |
| Remove | Allowed with strong warning; Swarm may recreate immediately | Allowed with Compose/IaC recreation context | Allowed with dangerous-action preflight |
| Inspect | Container inspect and related task inspect when available | Container inspect | Container inspect |
| Open parent workload | Opens the parent Swarm service Workload Detail | Opens the Compose service Workload Detail | Opens the standalone workload detail for this container |
| Open node | Opens the node detail when node metadata exists | Opens the node detail when node metadata exists | Opens the node detail when node metadata exists |

Runtime actions must be disabled when the node agent is offline. Read-only inventory remains visible and is marked stale. Permission-denied and
preflight-blocked states follow [Error, empty, and loading states](error-empty-loading-states.md) and
[Actions and edge cases](actions-and-edge-cases.md).

### State Handling

| State / condition | What Container Detail must make clear |
| --- | --- |
| Running | Runtime state, health, image, node, logs, terminal, and restart availability are clear. |
| Exited / failed | Exit code, error, finished time, restart count, and parent workload context are visible without opening raw JSON. |
| Created / starting | Show that the container may not have logs, health, or terminal availability yet. |
| Unhealthy | Health state and healthcheck error/output summary are visible when Docker exposes them. |
| Swarm task desired state differs from current state | Show both desired and current task state so reconciliation is understandable. |
| Swarm task failed before a container existed | There may be no Container Detail; Workload Detail should open task inspect/details instead. |
| Agent degraded | Show that telemetry may be late or partial. Live actions may remain available if the agent can still reach Docker. |
| Agent offline | Show last-known state, last contact time, and disable logs, terminal, restart, stop, and remove. |
| Unsupported logging driver | Logs action explains that Docker API logs are unavailable; do not render an empty log stream as if no logs exist. |
| Distroless/no shell | Terminal action explains that no shell exists and is not treated as a DriftLock failure. |
| Missing Compose labels | Do not claim Compose ownership. Classify by the metadata Docker exposes. |

### Relationship To Workload Detail

Container Detail is the child/instance view of Workload Detail. The two surfaces must link both ways where Docker metadata supports it:

| From | To | Rule |
| --- | --- | --- |
| Workload Detail instances view | Container Detail | Open when the selected instance has a known container ID. |
| Workload Detail instances view | Task inspect/details | Open when a Swarm task has no container ID. |
| Container Detail | Parent Workload Detail | Link back to the owning Swarm service, Compose service, or standalone workload. |
| Container Detail | Sibling instances | Expose sibling containers/tasks for the same parent workload when available. |
| Container Detail | Node Detail | Link to the node when node metadata exists. |

The parent workload link must be based on Docker metadata:

- Swarm ownership comes from task/service metadata.
- Compose ownership comes from standard Compose labels such as `com.docker.compose.project` and `com.docker.compose.service`.
- Standalone means no Swarm or Compose ownership metadata is available from Docker.

Do not introduce a fourth ownership class unless Docker metadata or an explicit DriftLock policy can support that classification reliably. If
ownership cannot be derived, treat the container conservatively as standalone/unknown runtime state and avoid claims about IaC ownership.

## Ownership Behaviour

Container-level actions behave differently depending on what owns the container. Available actions, confirmation copy, and post-action expectations
must reflect ownership. The canonical copy lives in
[Actions and edge cases](actions-and-edge-cases.md#ownership-aware-actions).

| Owner | Restart | Stop | Remove | Notes |
| --- | --- | --- | --- | --- |
| Swarm task | Discouraged — use service restart | Discouraged | Allowed but Swarm will recreate immediately | Show ownership warning before confirmation |
| Compose service | Allowed | Allowed | Allowed; Compose/IaC may recreate later | Show "Compose may recreate" hint |
| Standalone | Allowed | Allowed | Allowed | No reconciliation; actions apply directly |

## Mobile and Responsive

Container list and detail surfaces must remain usable on tablet and phone. Terminal launches as a full-screen sheet — see
[Viewports](viewports.md#dense-surface-notes). Detailed layout decisions are intentionally left to the design pass.

## Related

- [Workloads](workloads.md)
- [Actions and edge cases](actions-and-edge-cases.md)
- [Panels and overlays](panels-and-overlays.md)
- [Container observability](../observability/containers.md)
- [Swarm reconciliation](../edge-cases.md#1511-swarm-reconciliation)
- [Viewports](viewports.md)
- [Badge visual contracts](../../design_system/components/badges.md)
