# Runhold States — Visual Contracts

Visual specification for loading, empty, error, toast, and banner states.
Behavioral content (which surfaces must declare which states, copy, retry
semantics) lives in the linked `docs/features/ui/` pages.

Implementation: `web/src/styles/surfaces.css`, the toast rules in `web/src/styles/main.css`, and
`SkeletonCard`, `EmptyState`, `ErrorBanner`, `RetryCountdown` and `BlockedBtn` in
`web/src/components/`.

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
  on a gradient. Rows (`.skel`): `--surface-2` with a `--surface-3` highlight. Cards
  (`SkeletonCard`, on a `--surface-2` card): `--surface-3` with a `--surface-4` highlight.
- Honour `prefers-reduced-motion`: remove shimmer, keep the static skeleton
  shape.
- Border-radius: `--radius-sm` for row cells; `--radius-md` for the lines of a skeleton card,
  whose shell is `--radius-lg` as a card's is.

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
- Tooltip: how long ago the last contact was, relative.
- Stale rows remain fully visible; affected actions are disabled with
  explanatory tooltips.

See [badges.md — Stale marker](badges.md#stale-marker) for the pill anatomy.
See [error-empty-loading-states.md](../error-empty-loading-states.md) for
the per-surface stale triggering rules.

## Empty states

Empty states are not errors. Visual contract:

- Icon + heading + body copy + optional CTA (link or button).
- Icon: 46px tile (`--surface-3`, `1px --border-subtle`, `--radius-lg`) with a 20px Lucide glyph in
  `--fg-subtle`.
- Heading: `--text-base 600 --fg`.
- Body: `--text-sm --fg-muted`.
- CTA: secondary small button (`--surface-3`, `--border-default`, `--text-caption 600`); never
  primary.
- Card shell: `--surface-2` background, `1px --border-subtle`, `--radius-lg`.
- Never use coloured status backgrounds for empty states.

Copy and CTA rules live in
[error-empty-loading-states.md](../error-empty-loading-states.md#empty).
CTAs must never imply Runhold can author IaC.

## Error families

### Connection lost (controller unreachable)

Full-width strip (`ErrorBanner`) at the top of every surface, below the top bar:

- Token: `--danger` family (assertive — `role="alert"`) — the controller link
  is Runhold's own lifeline, a harder failure than a single stale agent
  (which stays amber).
- Cached data stays visible with stale badges per row.
- Mutating actions and the command palette disable.
- Controller health indicator in the top bar switches to disconnected state.
- `RetryCountdown` states the backoff honestly —
  `retry in 4s · attempt 3`, mono/tabular; delay doubles per attempt, capped
  at 16s. The retry is stated, never hidden behind a spinner.

A paused event stream is a lesser fact: the page will not update itself, but every action still
dispatches. It is the same strip in the `--warn` family, with `role="status"`.

### Agent offline

A `role="alert"` amber banner renders **below the top bar** while any agent is
offline, with a *View node →* link. Affected rows on Workloads, Containers, and
Node list carry the `agent-offline` condition badge (the agent pill on a node) and stale marker.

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

### Disabled with a reason (`BlockedBtn`)

Every disabled-with-reason control (permission denied, agent offline, in-use
resource, policy block) routes through one primitive — `BlockedBtn` + the `.has-tip` pattern:

- The control uses `aria-disabled="true"`, **never** `disabled`, so it stays
  in the tab order.
- The reason tooltip shows on hover **and** `:focus-within`, and is mirrored
  to assistive tech via `aria-describedby` + `role="tooltip"`.
- Hover states are neutralised instead of removing pointer events.
- `.tip-end` anchors the tip to the control's right edge (pinned Actions
  columns).
- A tooltip does not wrap. Free text of any length (an agent's error, a daemon's message) is a
  disclosure that can be read and copied, never a tooltip.

### Blocked by preflight

When the dangerous-action preflight determines the action cannot proceed,
render the blocking reason inside the preflight body:

```text
Blocked: 3 services still use this volume.
Detach or remove those services before removing the volume.
```

Preflight anatomy: see [layout.md — Alert dialogs](layout.md#alert-dialogs).

---

## Toasts

Appear in the bottom-right corner on desktop, bottom of screen on mobile.

Visual contract:

- Surface: `--surface-2` + `--shadow-md`, 380px wide.
- Border: 1px on every side in the severity's border token (success → `--ok-border`,
  failure → `--danger-border`, warning → `--warn-border`, info → `--info-border`, a new release →
  `--release-border`); `--border-default` without a severity.
- Icon: Lucide glyph 16px matching severity, in the severity's colour.
- Body: `--text-sm 600 --fg` title + `--text-caption --fg-muted` detail.
- Action links: `--primary` colour, `--text-sm 500`.
- Close button: `✕`, `--fg-muted`, top-right.
- `border-radius: --radius-md`.

Timing:

- Success → auto-dismiss after 4 s.
- Failure → sticky until explicitly dismissed.

Live-region semantics: success uses polite (`role="status"`), failure uses
assertive (`role="alert"`). See
[notifications-and-toasts.md](../notifications-and-toasts.md) for
placement and behavioral rules.

## Banners

Full-width, rendered directly below the top bar. Non-dismissable until the
underlying condition resolves.

Visual contract:

- Background: `--danger-bg` (connection lost), `--warn-bg` (agent offline, live updates paused) or
  `--info-bg` (maintenance window, upgrade notice).
- Border-bottom: 1px `--danger-border` / `--warn-border` / `--info-border`.
- Connection lost and agent offline are assertive (`role="alert"`); live updates paused is polite
  (`role="status"`).
- Left icon: `triangle-alert` 16px on the agent banner, `cloud-off` 15px on connection lost,
  `wifi-off` 15px on live updates paused, `info` 16px on an info banner.
- Text in the severity's foreground token (`--warn-fg`, `--danger-fg`), `--text-sm` on the agent
  banner and `--text-caption` on the connection strips; the node's name is mono in `--fg`.
- Action link (e.g., *View node →*): a bordered link in the banner's own colour.

Severity colour, icon and live region of a toast, and of an inline severity:

| Severity | Lucide icon | Token group | Live region |
| --- | --- | --- | --- |
| Info | `info` | `--info` | polite |
| Success | `circle-check` | `--ok` | polite |
| Warning | `triangle-alert` | `--warn` | polite |
| Error | `octagon-x` on a toast, `circle-x` elsewhere | `--danger` | assertive |

Colour never carries severity alone — icon + text are always present.

---

## Related

- [Token reference](tokens.md)
- [Foundations](foundations.md)
- [Error, empty, and loading states](../error-empty-loading-states.md)
- [Notifications and toasts](../notifications-and-toasts.md)
- [Accessibility — Live regions](../accessibility.md#live-regions)
