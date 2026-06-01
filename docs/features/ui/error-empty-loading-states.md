# Error, Empty, and Loading States

[Feature index](../README.md) / [UI](README.md) / Error, Empty, and Loading States

Every list and detail surface must declare how it renders three states besides the happy path: loading, empty, and error. Leaving these undefined
forces frontend developers to invent inconsistent patterns and produces UIs that flicker, lie about content, or hide failures.

Visual contracts (skeleton anatomy, stale marker, toast/banner token usage):
[`docs/design_system/components/states.md`](../../design_system/components/states.md).

## Loading

### List views

Render a skeleton placeholder that matches the final layout. Skeletons appear only on initial load.
Subsequent refreshes keep existing rows and show a non-blocking activity indicator (a slim progress bar
near the top bar — never a full-page spinner).

For skeleton and shimmer visual contract, see
[`docs/design_system/components/states.md`](../../design_system/components/states.md#loading--skeleton).

### Action progress

When the user fires an action, surface progress in-context:

```text
[Restart]  pending →  [Restarting…]  running →  [Restarted ✓]  success → [Restart] (after 3s)
```

Do not block the page or open a modal for routine actions. Reserve modal/sheet progress for actions that take >5 seconds and require a result page
(e.g. prune preview, scan run).

### Stale-data indicator

When the controller has not received a fresh update from an agent within the agent's expected heartbeat window, mark the affected rows with a stale
badge and a tooltip explaining the lag. Never silently hide rows — operators must know data is stale.

Stale marker visual contract: [`docs/design_system/components/badges.md`](../../design_system/components/badges.md#stale-marker).

## Empty

Empty states are not errors. Use them to invite the next action.

| Surface                           | When empty                           | Recommended copy                                                                                          | CTA                                               |
|-----------------------------------|--------------------------------------|-----------------------------------------------------------------------------------------------------------|---------------------------------------------------|
| Workloads                         | No workloads detected on the cluster | `No workloads yet. Workloads appear when services, Compose stacks, or standalone containers are running.` | Link to `docs/features/observability/services.md` |
| Workloads (filtered)              | Filters match nothing                | `No workloads match these filters.`                                                                       | `Clear filters`                                   |
| Dashboard / Problems              | No actionable problems               | `Nothing needs your attention.`                                                                           | Link to Available Maintenance                     |
| Dashboard / Available Maintenance | No opportunities                     | `No maintenance opportunities right now.`                                                                 | Link to Maintenance                               |
| Activity                          | No events in the selected range      | `No activity in this time range.`                                                                         | `Reset time range`                                |
| Maintenance / Recent Runs         | No runs yet                          | `No runs have completed for this job.`                                                                    | `Run now`                                         |
| Notifications                     | No notifications                     | `You're caught up.`                                                                                       | —                                                 |

Empty CTAs must never imply DriftLock can author IaC. CTAs link to docs, filters, or runtime-only actions.

Empty state visual contract (icon + copy + ghost CTA):
[`docs/design_system/components/states.md`](../../design_system/components/states.md#empty-states).

## Error

Errors fall into four families. Each has a defined rendering.

### Connection lost (controller unreachable)

Full-page banner at the top of every surface:

```text
Lost connection to the controller. Reconnecting…
```

Cached data remains visible with a stale badge per row. The command palette and any mutating actions are disabled until reconnection.

### Agent offline

The affected node and its containers/workloads render with an `Agent offline` badge. Detail pages for those resources show:

```text
This node's agent is unreachable.
Last contact: <timestamp>
Logs, terminal, and runtime actions are unavailable.
Read-only inventory is shown below; data may be stale.
```

Container-instance terminal and logs disable their action-bar buttons with a tooltip explaining the cause.

### Action failed

When a mutating action fails, the inline progress indicator switches to a failure state and a toast surfaces the failure (see
[Notifications and toasts](notifications-and-toasts.md#toast-results)). The failure detail must include:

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

The action-bar button stays visible but disabled, so operators understand the action exists but is blocked for them rather than missing.

### Blocked by preflight

When the preflight panel (see
[Actions and edge cases](actions-and-edge-cases.md#dangerous-action-preflight)) determines the action is blocked, do not show a generic error.
Render the blocking reason in the preflight body:

```text
Blocked: 3 services still use this volume.
Detach or remove those services before removing the volume.
```

## Related

- [Notifications and toasts](notifications-and-toasts.md)
- [Actions and edge cases](actions-and-edge-cases.md)
- [Viewports](viewports.md)
- [Accessibility](accessibility.md)
- [States visual contracts](../../design_system/components/states.md)
- [Badges visual contracts](../../design_system/components/badges.md)
