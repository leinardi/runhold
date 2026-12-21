# Runhold States — Visual Contracts

How loading, empty, error, toast and banner states look is the design snapshot's
[states.md](../../../design_system/docs/components/states.md) ([foundations.md](foundations.md)).
This page keeps what the spec owns — when each state shows, what it says, what it blocks and the
accessibility rules — and the few looks the snapshot states otherwise (each with a row in
[design-system-upstream.md](../../../internal/notes/design-system-upstream.md)). Which surfaces declare
which states, their copy and retry semantics live in the linked `docs/features/ui/` pages.

Implementation: `web/src/styles/surfaces.css`, the toast rules in `web/src/styles/main.css`, and
`SkeletonCard`, `EmptyState`, `ErrorBanner`, `RetryCountdown` and `BlockedBtn` in
`web/src/components/`.

---

## Loading — skeleton

Skeletons appear **only on initial load**. Subsequent refreshes keep existing rows visible and show
a slim non-blocking progress bar near the top bar — never a full-page spinner. A skeleton matches
its resolved layout: the snapshot's [Loading —
skeleton](../../../design_system/docs/components/states.md#loading--skeleton). Reduced motion
removes the shimmer and keeps the static skeleton shape.

Action progress (inline — not a skeleton):

```text
[Restart]  →  [Restarting…]  →  [Restarted ✓]  (resets after 3 s)
```

No modal or spinner for routine actions. Reserve full-screen progress for actions taking >5 s that
need a result page (e.g. prune preview, scan run).

## Stale data

When the controller hasn't received a fresh update from an agent within the heartbeat window,
affected rows carry a stale marker — never hidden silently. Its look is the snapshot's [Stale
data](../../../design_system/docs/components/states.md#stale-data); the console colours it with the
`--stale` aliases ([tokens.md](tokens.md#operational-tokens)).

- Tooltip: how long ago the last contact was, relative.
- Stale rows remain fully visible; affected actions are disabled with explanatory tooltips.

See [badges.md — Stale marker](badges.md#stale-marker). See
[error-empty-loading-states.md](../error-empty-loading-states.md) for the per-surface stale
triggering rules.

## Empty states

Empty states are not errors. Their look is the snapshot's [Empty
states](../../../design_system/docs/components/states.md#empty-states), except the body, which the
console sets in `--text-sm --fg-muted`.

Copy and CTA rules live in
[error-empty-loading-states.md](../error-empty-loading-states.md#empty). CTAs must never imply
Runhold can author IaC.

## Error families

### Connection lost (controller unreachable)

A full-width strip (`ErrorBanner`) below the top bar, in the danger family and assertive
(`role="alert"`): the controller link is Runhold's own lifeline, a harder failure than a single
stale agent (which stays amber). Its look is the snapshot's [Connection
lost](../../../design_system/docs/components/states.md#connection-lost-controller-unreachable).

- Cached data stays visible with stale badges per row.
- Mutating actions and the command palette disable.
- Controller health indicator in the top bar switches to disconnected state.
- `RetryCountdown` states the backoff honestly — `retry in 4s · attempt 3`; delay doubles per
  attempt, capped at 16s. The retry is stated, never hidden behind a spinner.

A paused event stream is a lesser fact: the page will not update itself, but every action still
dispatches. It is the same strip in the warn family, with `role="status"`.

### Agent offline

A `role="alert"` amber banner renders **below the top bar** while any agent is offline, with a *View
node →* link. Affected rows on Workloads, Containers, and Node list carry the `agent-offline`
condition badge (the agent pill on a node) and stale marker.

Node detail shows an explicit block:

```text
This node's agent is unreachable.
Last contact: <timestamp>
Logs, terminal, and runtime actions are unavailable.
Read-only inventory is shown below; data may be stale.
```

Action-bar buttons for affected resources disable with a tooltip explaining the cause. See
[badges.md — Agent status pill](badges.md#agent-status-pill) for the pill rendered in the node card
header.

### Action failed

Inline progress switches to failure state + toast appears:

- Token: `--danger` red family.
- Toast includes: what was attempted, the agent or registry error string, `Retry` (idempotent
  failures only), `Report` (pre-fills audit-attached payload).
- Toast: sticky until dismissed (no auto-dismiss on failure). See [Toasts](#toasts).

### Permission denied

Rendered **inline at the action site** — never as a generic page alert. Action-bar button stays
visible but disabled:

```text
You don't have permission to <action> on <resource>.
Required role: <role>
```

### Disabled with a reason (`BlockedBtn`)

Every disabled-with-reason control (permission denied, agent offline, in-use resource, policy block)
routes through one primitive — `BlockedBtn` + the `.has-tip` pattern. Its look is the snapshot's
[Disabled with a
reason](../../../design_system/docs/components/states.md#disabled-with-a-reason-blockedbtn).

- The control uses `aria-disabled="true"`, **never** `disabled`, so it stays in the tab order.
- The reason tooltip shows on hover **and** `:focus-within`, and is mirrored to assistive tech via
  `aria-describedby` + `role="tooltip"`.
- A tooltip does not wrap, except in a detail page's action bar, where a reason wraps at 320 px: in
  the longer languages one line would reach past the page. Free text of any length (an agent's
  error, a daemon's message) is a disclosure that can be read and copied, never a tooltip.

### Blocked by preflight

When the dangerous-action preflight determines the action cannot proceed, render the blocking reason
inside the preflight body:

```text
Blocked: 3 services still use this volume.
Detach or remove those services before removing the volume.
```

Preflight anatomy: see [layout.md — Alert dialogs](layout.md#alert-dialogs).

---

## Toasts

The snapshot's [Toasts](../../../design_system/docs/components/states.md#toasts), except two details
the console draws otherwise:

- A toast without a severity has a `--border-default` border.
- Action links are `--primary`, `--text-sm 500`.

Timing:

- Success → auto-dismiss after 4 s.
- Failure → sticky until explicitly dismissed.

Live-region semantics: success uses polite (`role="status"`), failure uses assertive
(`role="alert"`). See [notifications-and-toasts.md](../notifications-and-toasts.md) for placement
and behavioral rules.

## Banners

Full-width, rendered directly below the top bar. Non-dismissable until the underlying condition
resolves. Their look is the snapshot's
[Banners](../../../design_system/docs/components/states.md#banners).

Connection lost and agent offline are assertive (`role="alert"`); live updates paused is polite
(`role="status"`).

Live region of a toast, and of an inline severity:

| Severity | Live region |
| --- | --- |
| Info | polite |
| Success | polite |
| Warning | polite |
| Error | assertive |

Colour never carries severity alone — icon + text are always present.

---

## Related

- [Token reference](tokens.md)
- [Foundations](foundations.md)
- [Error, empty, and loading states](../error-empty-loading-states.md)
- [Notifications and toasts](../notifications-and-toasts.md)
- [Accessibility — Live regions](../accessibility.md#live-regions)
