# Notifications and Toasts

[Feature index](../README.md) / [UI](README.md) / Notifications and Toasts

Runhold has three surfaces for transient feedback: toasts (action results), banners (cluster-wide
conditions), and inline indicators (in-context action progress). They are distinct so urgent
conditions stay visible while routine confirmations stay out of the way.

Visual contracts (colours, tokens, anatomy):
[`docs/features/ui/visual/states.md`](visual/states.md#toasts).

## Toast Results

Toasts confirm individual actions. They appear in the bottom-right corner on desktop, and at the
bottom of the screen on mobile (see [Viewports](viewports.md#layout-reflow)).

```text
Success
┌──────────────────────────────────────────────┐
│ ✓ Restarted traefik                          │
│ View in activity                       Close │
└──────────────────────────────────────────────┘

Failure
┌──────────────────────────────────────────────┐
│ ✕ Failed to restart traefik                  │
│ Agent error: connect: timeout                │
│ Retry        View in activity         Close  │
└──────────────────────────────────────────────┘
```

Rules:

- Success toast auto-dismisses after 4 seconds; failure toast is sticky until dismissed.
- Every toast persists into the [Activity log](activity-settings.md#activity) — the
  `View in activity` link jumps to the matching row.
- Toasts are screen-reader announced (see [Accessibility](accessibility.md#live-regions)). Success
  uses polite live region; failure uses assertive.
- Toasts never carry a primary destructive action. `Retry` is allowed for idempotent failures only.

## Banners

Banners cover cluster-wide or session-wide conditions that affect more than one resource:

- Lost connection to the controller (see [Error, empty, and loading
  states](error-empty-loading-states.md#connection-lost-controller-unreachable)).
- Agent offline or degraded at the cluster level (one or more agents unreachable, or connected but
  unable to reach their local Docker daemon). Offline takes precedence when both are present; a
  single-agent degraded banner names the daemon error and carries no last-contact time, and its link
  goes to Settings → Agents when the agent has no node — for an admin. Settings → Agents is
  admin-only, so a viewer's banner for a nodeless agent carries no link.
- Controller upgrade available.
- Read-only mode (e.g. controller in degraded state).
- Maintenance window active.

Banner placement is directly under the top bar, full-width, dismissable only when the underlying
condition resolves:

```text
┌──────────────────────────────────────────────────────────────────┐
│ ⚠ Agent on `pollux` is offline. Some actions are unavailable.    │
│   Last contact: 12 minutes ago.                  View node →     │
└──────────────────────────────────────────────────────────────────┘
```

The connection-lost and agent-offline banners use the assertive live region. The strip that says
live updates are paused is a warning and uses the polite one.

## Inline Indicators

Action-bar buttons surface progress in-place — see [Error, empty, and loading
states](error-empty-loading-states.md#action-progress). Use inline indicators (not a toast) when the
action originates from a button the user is already looking at. Use a toast in addition when the
action's result needs to be visible after the user has moved on (e.g. a digest refresh launched from
the Image panel and the user navigates away mid-run).

## Severity, Colour, and Icons

The same severity vocabulary applies across toasts, inline indicators and status badges; a banner's
live region is the one [Banners](#banners) gives it. Visual contract and
token table:
[`docs/features/ui/visual/states.md`](visual/states.md#banners).

| Severity | Icon | Live region |
| --- | --- | --- |
| Info | `info` | polite |
| Success | `circle-check` | polite |
| Warning | `triangle-alert` | polite |
| Error | `octagon-x` on a toast, `circle-x` elsewhere | assertive |

Colour must never be the only carrier of severity — icon + text are always present (see
[Accessibility](accessibility.md#status-colours-and-badges)).

## Webhook and External Notifications

External notification delivery (Slack, email, webhook) is configured in [Activity and
settings](activity-settings.md#settings) under `Notifications`. This page covers the in-app surfaces
only; webhook content and routing live with the notifications backend documentation.

## Related

- [Activity and settings](activity-settings.md)
- [Error, empty, and loading states](error-empty-loading-states.md)
- [Accessibility](accessibility.md)
- [Theming and i18n](theming-and-i18n.md)
- [Notifications backend](../notifications.md)
- [States visual contracts](visual/states.md)
