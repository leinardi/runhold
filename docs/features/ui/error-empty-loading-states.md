# Error, Empty, and Loading States

[Feature index](../README.md) / [UI](README.md) / Error, Empty, and Loading States

Every list and detail surface must declare how it renders three states besides the happy path:
loading, empty, and error. Leaving these undefined forces frontend developers to invent inconsistent
patterns and produces UIs that flicker, lie about content, or hide failures.

Visual contracts (skeleton anatomy, stale marker, toast/banner token usage):
[`docs/features/ui/visual/states.md`](visual/states.md).

## Loading

### List views

Render a skeleton placeholder that matches the final layout. Skeletons appear only on initial load.
Subsequent refreshes keep existing rows and show a non-blocking activity indicator (a slim progress
bar near the top bar — never a full-page spinner).

For skeleton and shimmer visual contract, see
[`docs/features/ui/visual/states.md`](visual/states.md#loading--skeleton).

### Action progress

When the user fires an action, surface progress in-context:

```text
[Restart]  pending →  [Restarting…]  running →  [Restarted ✓]  success → [Restart] (after 3s)
```

Do not block the page or open a modal for routine actions. Reserve modal/sheet progress for actions
that take >5 seconds and require a result page (e.g. prune preview, scan run).

### Stale-data indicator

When the controller has not received a fresh update from an agent within the agent's expected
heartbeat window, mark the affected rows with a stale badge and a tooltip explaining the lag. Never
silently hide rows — operators must know data is stale.

Stale marker visual contract:
[`docs/features/ui/visual/badges.md`](visual/badges.md#stale-marker).

## Empty

Empty states are not errors. Use them to invite the next action.

| Surface | When empty | Recommended copy | CTA |
| --- | --- | --- | --- |
| Workloads | No workloads detected on the cluster | `No workloads yet. Workloads appear when services, Compose stacks, or standalone containers are running.` | Link to `docs/features/observability/services.md` (deferred until a public docs site exists; none until then) |
| Workloads (filtered) | Filters match nothing | `No workloads match these filters.` | `Clear filters` |
| Containers | No containers reported by any agent | `No containers yet. Containers appear here once an agent reports them from its node.` | — |
| Containers (filtered) | Filters match nothing | `No containers match these filters.` | `Clear filters` |
| Nodes | No node has enrolled | `No nodes yet. Nodes appear here once an agent enrolls and connects to the controller.` | — |
| Nodes (filtered) | Filters match nothing | `No nodes match these filters.` | `Clear filters` |
| Resources (networks, volumes, configs, secrets) | The tab has no objects | `No networks reported.` (per tab) | — |
| Resources (filtered) | Filters match nothing on the tab | `No networks match this filter.` (per tab) | `Clear filters` |
| Dashboard / Problems | No actionable problems | `Nothing needs your attention.` | Link to Available Maintenance |
| Dashboard / Available Maintenance | No opportunities | `No maintenance opportunities right now.` | Link to Maintenance |
| Activity | No events recorded | `No activity yet. Actions, maintenance runs and runtime events are recorded here as they happen.` | — |
| Activity (filtered) | Filters (time range included) match nothing | `No activity matches these filters.` | `Clear filters` |
| Maintenance / Recent Runs | No runs yet | `No runs have completed for this job.` | `Run now` |
| Notifications | No notifications | `You're caught up.` | — |

A list's "filtered" state applies only while a filter is actually set. With nothing filtered, the
list shows its unfiltered empty state and no `Clear filters` CTA: a button that clears nothing is
worse than none at all (the same rule the filter bar follows for its own Clear filters).

### A detail page with nothing to show

Every detail page (workload, container, node and maintenance job) renders one empty state, never
a back link over a blank page, when what its link names cannot be shown. The copy tells the two
cases apart, because only one of them is known:

| Case | When | Recommended copy | CTA |
| --- | --- | --- | --- |
| Not found | The API answers 404, or the job list holds no job of that name | `Container not found` — `This container no longer exists. It may have been removed, or replaced by a new one.` | `Back to Containers` |
| Could not load | Any other failure, with nothing already loaded | `Couldn't load this container` — `The controller did not return this container just now. It may still exist; try again shortly.` | `Back to Containers` |

A 404 also replaces a page that was already showing the object: it is gone. Any other failure
leaves a loaded page in place, and never says "not found", since it says nothing about whether
the object still exists. The workload page adds a third case, a link that names no workload at
all.

Empty CTAs must never imply Runhold can author IaC. CTAs link to docs, filters, or runtime-only
actions.

Empty state visual contract (icon + copy + ghost CTA):
[`docs/features/ui/visual/states.md`](visual/states.md#empty-states).

## Error

Errors fall into these families. Each has a defined rendering.

### Connection lost (controller unreachable)

Full-page banner at the top of every surface:

```text
Lost connection to the controller. Reconnecting…
```

Cached data remains visible with a stale badge per row. The command palette and any mutating actions
are disabled until reconnection.

### Sign-in required

A 401, or a reverse proxy redirecting to its sign-in page, replaces the page area — not the top bar
or the sidebar — with a sign-in state whose copy and action follow the scheme that challenged:

```text
Sign-in required
Sign in through your proxy; this page reconnects by itself.
```

The health indicator reads `Sign-in required`, the runtime panel, command palette and live updates
close until the console has signed back in, and the console recovers without a reload once
`/api/me` answers. See [Navigation](navigation.md#top-bar).

### Agent offline

The affected node and its containers/workloads render with an `Agent offline` badge. Detail pages
for those resources show:

```text
This node's agent is unreachable.
Last contact: <timestamp>
Logs, terminal, and runtime actions are unavailable.
Read-only inventory is shown below; data may be stale.
```

Container-instance terminal and logs disable their action-bar buttons with a tooltip explaining the
cause.

### Action failed

When a mutating action fails, the inline progress indicator switches to a failure state and a toast
surfaces the failure (see [Notifications and toasts](notifications-and-toasts.md#toast-results)).
The failure detail must include:

- What was attempted.
- The agent or registry error string.
- A `Retry` action when the failure is idempotent.
- A `Report` action that pre-fills an audit-attached support payload.

### Permission denied

Render inline at the action site, never as a generic alert:

```text
You don't have permission to <action> on <resource>.
Required role: <role>
```

The action-bar button stays visible but disabled, so operators understand the action exists but is
blocked for them rather than missing.

### Blocked by preflight

When the preflight panel (see [Actions and edge
cases](actions-and-edge-cases.md#dangerous-action-preflight)) determines the action is blocked, do
not show a generic error. Render the blocking reason in the preflight body:

```text
Blocked: 3 services still use this volume.
Detach or remove those services before removing the volume.
```

## Logs-Support and Shell Availability

Some runtime conditions are neither errors nor empty states — Docker simply does not expose the
capability the action implies. These must be shown honestly so they don't read as a Runhold failure
or as missing data. An unsupported logging driver surfaces as a disabled action with a reason (see
[Actions and edge cases — Disabled-with-reason
tooltip](actions-and-edge-cases.md#disabled-with-reason-tooltip)) and an inline explanatory block. A
missing shell is only known once the terminal has looked, so it surfaces in the terminal panel.

### Unsupported logging driver

When a container's logging driver is not one Docker can read back over the API, the Logs surface
must explain the limitation instead of rendering an empty stream as if there were simply no log
lines. `json-file`, `journald` and `local` read back from their own files, and every other driver
from the Engine's dual-logging cache. `none` and a built-in forwarding driver whose
`cache-disabled` option is true are known to be unsupported before any read. A plugin with its
cache disabled may read its own logs back, so its support is unknown until the read. The daemon can
still refuse a read for another driver, when the cache is disabled daemon-wide or the Engine
predates dual logging, and the Logs stream then ends as unsupported in the daemon's words:

```text
Logs unavailable for this driver
This container uses the "<driver>" logging driver, which does not expose logs to the Docker API.
This is a configuration of the container, not a Runhold failure.
```

The Logs action stays visible-but-disabled with the tooltip
`This driver doesn't expose logs to the Docker API`. Workload and Container Detail both carry a
`warn` signal banner for this condition, and Container Detail renders a Logs-support section stating
driver name and availability.

### No shell in the image

Runhold cannot know an image has no shell until it looks, so the Terminal action stays enabled on a
running container. Opening it probes the terminal policy's shell candidates in order. When none
exists in the image (a distroless or scratch image), the panel explains the expected condition
rather than reporting a failed exec:

```text
No shell could be attached
Runhold probed this container for the shell candidates in the terminal policy, in order. None of
them exist in this image. This is an image property, not a Runhold or agent failure.
```

It lists the candidates it tried and offers a custom command, so an image that ships a static shell
at a non-standard path, or a debug entrypoint, can still be reached; the attempt is audited. Never a
`danger` state, and no detail-page signal: nothing is known before the probe runs.

## Related

- [Notifications and toasts](notifications-and-toasts.md)
- [Actions and edge cases](actions-and-edge-cases.md)
- [Viewports](viewports.md)
- [Accessibility](accessibility.md)
- [States visual contracts](visual/states.md)
- [Badges visual contracts](visual/badges.md)
