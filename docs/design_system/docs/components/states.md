# Runhold States — Visual Contracts

Visual specification for loading, empty, error, toast, and banner states.
Behavioral content (which surfaces must declare which states, copy, retry
semantics) lives in the product spec (`docs/features/ui/` in the Runhold repo).

Prototype implementation:

- Skeleton & empty: [`components/src/common.jsx`](../../components/src/common.jsx) — `<Skeleton>`, `<Empty>`
- Toasts: [`components/src/Overlays.jsx`](../../components/src/Overlays.jsx) — `<Toasts>`
- Banners: [`components/src/Banners.jsx`](../../components/src/Banners.jsx) — `<ConnLostBanner>`, `<AgentOfflineBanner>`, `<NodeOfflineBlock>`
- Preview: [`components/Skeleton/preview.html`](../../components/Skeleton/preview.html),
  [`components/EmptyStates/preview.html`](../../components/EmptyStates/preview.html),
  [`components/ErrorStates/preview.html`](../../components/ErrorStates/preview.html),
  [`components/Toasts/preview.html`](../../components/Toasts/preview.html)

---

## Loading — skeleton

Skeletons appear **only on initial load**. Subsequent refreshes keep existing
rows visible and show a slim non-blocking progress bar near the top bar — never
a full-page spinner.

Visual contract:

- Skeleton matches the final layout exactly: same column widths, same card
  proportions. A skeleton that doesn't match its resolved state produces layout
  shift and destroys operator trust.
- Shimmer: a 90° gradient at `background-size: 200% 100%`, swept by the
  `shimmer` keyframe over **1.4s** `--ease-standard`, looping. Rows (`.skel` in
  surfaces.css): `--surface-2` with a `--surface-3` highlight. Cards
  (`SkeletonCard`, on a `--surface-2` card): `--surface-3` with a `--surface-4`
  highlight.
- Border-radius: `--radius-sm` for row cells, and a `.skel-row` keeps the real
  row's padding and hairline; `--radius-md` for the lines of a skeleton card,
  whose shell is `--radius-lg` as a card's is.
- The global reduce-motion rules stop the shimmer and keep the static
  skeleton shape.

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

- A small amber pill (`--stale-bg` / `--stale-border`, text `--warn-fg`) with the
  text `stale` in condensed caps, placed at the end of the status area.
- Tooltip: last-contact timestamp in absolute format (`2026-05-31 14:02 UTC`).
- Stale rows remain fully visible; affected actions are disabled with
  explanatory tooltips.

See [badges.md — Stale marker](badges.md#stale-marker) for the pill anatomy.
See `docs/features/ui/error-empty-loading-states.md` for
the per-surface stale triggering rules.

## Empty states

Empty states are not errors. Visual contract:

- Icon + heading + body copy + optional CTA (link or button).
- Icon: 46px tile (`--surface-3`, `1px --border-subtle`, `--radius-lg`) with a 20px Lucide glyph in `--fg-subtle`.
- Layout (`.empty` in surfaces.css): centred column, `--space-2-5` gap,
  `--space-12` / `--space-6` padding.
- Heading: `--text-base 600 --fg`.
- Body: `--text-sm --fg-subtle`, max-width 420px, line-height 1.55.
- CTA: secondary small button (`--surface-3`, `--border-default`, `--text-caption 600`); never primary.
- Card shell: `--surface-2` background, `1px --border-subtle`, `--radius-lg`.
- Never use coloured status backgrounds for empty states.

Copy and CTA rules live in
`docs/features/ui/error-empty-loading-states.md#empty`.
CTAs must never imply Runhold can author IaC.

## Error families

### Connection lost (controller unreachable)

Full-width strip — `<ConnLostBanner>` (`.conn-lost`, surfaces.css) — at the top of
every surface, below the top bar:

- Token: `--danger` family (assertive — `role="alert"`) — the controller link
  is Runhold's own lifeline, a harder failure than a single stale agent
  (which stays amber).
- Cached data stays visible with stale badges per row.
- Mutating actions and the command palette disable.
- Controller health indicator in the top bar switches to disconnected state.
- `<RetryCountdown>` (common.jsx) states the backoff honestly —
  `retry in 4s · attempt 3`, mono/tabular; delay doubles per attempt, capped
  at 16s. Spec card: `components/RetryCountdown/preview.html`.

### Agent offline

A `role="alert"` amber banner — `<AgentOfflineBanner>` — renders **below the top bar**
while any agent is offline, with a *View node →* button. Affected rows on Workloads, Containers, and
Node list carry the `agent-offline` condition badge (the agent pill on a node) and stale marker.

Node detail shows an explicit block, `<NodeOfflineBlock>`:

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
- A tooltip does not wrap. Free text of any length (an agent's error, a
  daemon's message) is a disclosure that can be read and copied, never a
  tooltip.

Spec card: `components/BlockedAction/preview.html`.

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

- Stack (`.toasts`): fixed bottom-right at `--space-5`, `--z-toast`,
  `--space-2-5` gap; at ≤ 768 px it spans the width with 12px insets.
- Toast (`.toast` in surfaces.css): 380px wide (auto on mobile),
  `--surface-2`, `--radius-md`, `--shadow-md`, and a full **1px border in the
  severity's `-border` token** (`ok` / `info` / `warn` / `danger` / `release`).
  No coloured left accent. Slides in from 10px right at `--dur-slow`
  `--ease-out`.
- Icon: Lucide glyph 16px in the severity colour (default `circle-check`).
- Title: `--text-sm 600`. Message: `--text-caption --fg-muted`, line-height
  1.45; mono spans inside it go to `--fg`.
- Actions: small buttons — the first `btn sm secondary`, the rest
  `btn sm ghost`. An action dismisses the toast.
- Close: an `x` icon button (`.copybtn`, 14px glyph) in `--fg-faint`.

Timing:

- Auto-dismiss after 4 s unless the toast is created `sticky: true`.
- Failures that need reading or a retry (e.g. *Image check incomplete*) are
  created sticky.

Live-region semantics: all toasts render inside one polite
`role="status"` / `aria-live="polite"` container, failures included —
assertive announcements are reserved for the banners. See
`docs/features/ui/notifications-and-toasts.md` for
placement and behavioral rules.

## Banners

Full-width, rendered directly below the top bar. Non-dismissable until the
underlying condition resolves. Flex with a `--space-2-5` gap, horizontal
padding `--space-6` (→ `--space-3-5` at ≤ 768 px). Connection lost and agent
offline are assertive (`role="alert"`); live updates paused is polite
(`role="status"`). The agent banner is `--text-sm`; the connection strips are
`--text-caption`.

| Strip | Class | Colours | Notes |
| --- | --- | --- | --- |
| Connection lost | `.conn-lost` (surfaces.css) | `--danger-bg`, 1px `--danger-border` bottom, `--danger-fg` text | `cloud-off` 15px; mono detail in `--fg-muted`; carries `<RetryCountdown>` |
| Live updates paused | `.conn-lost` in the `--warn` family | `--warn-bg`, 1px `--warn-border` bottom, `--warn-fg` text | `wifi-off` 15px; every action still dispatches |
| Agent offline | `.agent-banner` (dashboard.css) | `--warn-bg`, 1px `--warn-border` bottom, `--warn-fg` text | `triangle-alert` 16px; node name in mono `--fg 600`; *View node* is a bordered warn button (`.ba-link`: 1px `--warn-border`, `--radius-md`, `--text-sm 600`) |

In-page banners (release notes, inline danger/warn callouts) use the rounded
`.banner` family in surfaces.css — `--radius-md`, 1px border, tinted from the
`release` / `danger` / `warn` triads — and are not live regions.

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

- [Token reference](../../tokens.md)
- [Source: `components/src/common.jsx`](../../components/src/common.jsx)
- [Source: `components/src/Overlays.jsx`](../../components/src/Overlays.jsx)
- [Source: `components/src/Banners.jsx`](../../components/src/Banners.jsx)
- Product behaviour: `docs/features/ui/error-empty-loading-states.md`, `docs/features/ui/notifications-and-toasts.md`, `docs/features/ui/accessibility.md#live-regions` (Runhold repo)
