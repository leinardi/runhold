# Runhold States — Visual Contracts

Visual specification for loading, empty, error, toast, and banner states.
Behavioral content (which surfaces must declare which states, copy, retry
semantics) lives in the linked `docs/features/ui/` pages.

Prototype implementation:

- Skeletons: [`ui_kits/console/common.jsx`](../ui_kits/console/common.jsx) — `<Skeleton>`, `<Empty>`
- Overlays/toasts: [`ui_kits/console/Overlays.jsx`](../ui_kits/console/Overlays.jsx) — `<Toasts>`
- Preview: [`preview/loading-skeleton.html`](../preview/loading-skeleton.html),
  [`preview/empty-states.html`](../preview/empty-states.html),
  [`preview/error-states.html`](../preview/error-states.html),
  [`preview/toast.html`](../preview/toast.html)

---

## Loading — skeleton

Skeletons appear **only on initial load**. Subsequent refreshes keep existing
rows visible and show a slim non-blocking progress bar near the top bar — never
a full-page spinner.

Visual contract:

- Skeleton matches the final layout exactly: same column widths, same card
  proportions. A skeleton that doesn't match its resolved state produces layout
  shift and destroys operator trust.
- Shimmer: a left-to-right highlight sweep using a CSS `@keyframes` animation
  on a gradient overlay. Background: `--surface-3`, highlight: `--surface-4`.
- Honour `prefers-reduced-motion`: remove shimmer, keep the static skeleton
  shape.
- Border-radius: match the resolved element (`--radius-md` for cells,
  `--radius-lg` for cards).

```text
list page:    skeleton rows with shimmer (same column widths as the real table)
detail page:  skeleton header + skeleton action bar + skeleton cards
card grid:    skeleton cards (same card size as real cards)
```

Action progress (inline — not a skeleton):

```text
[Restart]  →  [Restarting…]  →  [Restarted ✓]  (resets after 3 s)
```

No modal or spinner for routine actions. Reserve full-screen progress for
actions taking >5 s that need a result page (e.g. prune preview, scan run).

## Stale data

When the controller hasn't received a fresh update from an agent within the
heartbeat window, affected rows carry a stale marker — never hidden silently.

Visual contract:

- A small amber pill (`--stale` / `--stale-bg` / `--stale-border`) with the
  text `stale` in condensed caps, placed at the end of the status area.
- Tooltip: last-contact timestamp in absolute format (`2026-05-31 14:02 UTC`).
- Stale rows remain fully visible; affected actions are disabled with
  explanatory tooltips.

See [badges.md — Stale marker](badges.md#stale-marker) for the pill anatomy.
See [error-empty-loading-states.md](../../features/ui/error-empty-loading-states.md) for
the per-surface stale triggering rules.

## Empty states

Empty states are not errors. Visual contract:

- Icon + heading + body copy + optional CTA (link or button).
- Icon: 46px tile (`--surface-3`, `1px --border-subtle`, `--radius-lg`) with a 20px Lucide glyph in `--fg-subtle`.
- Heading: `--text-lg 500 --fg`.
- Body: `--text-sm --fg-muted`.
- CTA: secondary small button (`--surface-3`, `--border-default`, `--text-caption 600`); never primary.
- Card shell: `--surface-2` background, `1px --border-subtle`, `--radius-lg`.
- Never use coloured status backgrounds for empty states.

Copy and CTA rules live in
[error-empty-loading-states.md](../../features/ui/error-empty-loading-states.md#empty).
CTAs must never imply Runhold can author IaC.

## Error families

### Connection lost (controller unreachable)

Full-width strip (`.conn-lost`, surfaces.css) at the top of every surface,
below the top bar:

- Token: `--danger` family (assertive — `role="alert"`) — the controller link
  is Runhold's own lifeline, a harder failure than a single stale agent
  (which stays amber).
- Cached data stays visible with stale badges per row.
- Mutating actions and the command palette disable.
- Controller health indicator in the top bar switches to disconnected state.
- `<RetryCountdown>` (common.jsx) states the backoff honestly —
  `retry in 4s · attempt 3`, mono/tabular; delay doubles per attempt, capped
  at 16s. Spec card: `preview/reconnect-countdown.html`.

### Agent offline

A `role="alert"` amber banner renders **below the top bar** while any agent is
offline, with a *View node →* link. Affected rows on Workloads, Containers, and
Node list carry the `agent-offline` drift badge and stale marker.

Node detail shows an explicit block:

```text
This node's agent is unreachable.
Last contact: <timestamp>
Logs, terminal, and runtime actions are unavailable.
Read-only inventory is shown below; data may be stale.
```

Action-bar buttons for affected resources disable with a tooltip explaining the
cause. See [badges.md — Agent status pill](badges.md#agent-status-pill) for
the pill rendered in the node card header.

### Action failed

Inline progress switches to failure state + toast appears:

- Token: `--danger` red family.
- Toast includes: what was attempted, the agent or registry error string, `Retry`
  (idempotent failures only), `Report` (pre-fills audit-attached payload).
- Toast: sticky until dismissed (no auto-dismiss on failure). See [Toasts](#toasts).

### Permission denied

Rendered **inline at the action site** — never as a generic page alert.
Action-bar button stays visible but disabled:

```text
You don't have permission to <action> on <resource>.
Required role: <role>
```

### Disabled with a reason (`<BlockedBtn>`)

Every disabled-with-reason control (permission denied, agent offline, in-use
resource, policy block) routes through one primitive — `<BlockedBtn>`
(common.jsx) + the `.has-tip` pattern (buttons.css):

- The control uses `aria-disabled="true"`, **never** `disabled`, so it stays
  in the tab order.
- The reason tooltip shows on hover **and** `:focus-within`, and is mirrored
  to assistive tech via `aria-describedby` + `role="tooltip"`.
- Hover states are neutralised instead of removing pointer events.
- `.tip-end` anchors the tip to the control's right edge (pinned Actions
  columns — tables add this override in tables.css).

Spec card: `preview/blocked-action.html`.

### Blocked by preflight

When the dangerous-action preflight determines the action cannot proceed,
render the blocking reason inside the preflight body:

```text
Blocked: 3 services still use this volume.
Detach or remove those services before removing the volume.
```

Preflight anatomy: see [layout.md — Dangerous-action preflight](layout.md#dangerous-action-preflight).

---

## Toasts

Appear in the bottom-right corner on desktop, bottom of screen on mobile.

Visual contract:

- Surface: `--surface-2` + `--border-default` + `--shadow-pop`.
- Left-border accent: 3px solid using the severity token (success → `--ok`,
  failure → `--danger`).
- Icon: Lucide glyph 16px matching severity.
- Body: `--text-sm --fg` title + `--text-sm --fg-muted` detail.
- Action links: `--primary` colour, `--text-sm 500`.
- Close button: `✕`, `--fg-muted`, top-right.
- `border-radius: --radius-lg`.

Timing:

- Success → auto-dismiss after 4 s.
- Failure → sticky until explicitly dismissed.

Live-region semantics: success uses polite (`role="status"`), failure uses
assertive (`role="alert"`). See
[notifications-and-toasts.md](../../features/ui/notifications-and-toasts.md) for
placement and behavioral rules.

## Banners

Full-width, rendered directly below the top bar. Non-dismissable until the
underlying condition resolves.

Visual contract:

- Background: `--warn-bg` (agent offline, connection-lost) or `--info-bg` (maintenance window, upgrade notice).
- Border-bottom: 1px `--warn-border` / `--info-border`.
- `role="alert"` (assertive live region).
- Left icon: Lucide `triangle-alert` (warn) or `info` (info), 16px.
- Body text: `--text-sm --fg`.
- Action link (e.g., *View node →*): `--primary`.

Severity colour/icon table for banners and toasts:

| Severity | Lucide icon | Token group | Live region |
| --- | --- | --- | --- |
| Info | `info` | `--info` | polite |
| Success | `circle-check` | `--ok` | polite |
| Warning | `triangle-alert` | `--warn` | polite |
| Error | `circle-x` | `--danger` | assertive |

Colour never carries severity alone — icon + text are always present.

---

## Related

- [Token reference](../tokens.md)
- [Prototype: `common.jsx`](../ui_kits/console/common.jsx)
- [Prototype: `Overlays.jsx`](../ui_kits/console/Overlays.jsx)
- [Error, empty, and loading states](../../features/ui/error-empty-loading-states.md)
- [Notifications and toasts](../../features/ui/notifications-and-toasts.md)
- [Accessibility — Live regions](../../features/ui/accessibility.md#live-regions)
