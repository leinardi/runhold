# Runhold Badges — Visual Contracts

This file owns the **visual specification** for all badge and pill components.
Behavior (when they appear, what actions they block) lives in the linked
`docs/features/ui/` pages.

Prototype implementation: [`ui_kits/console/common.jsx`](../ui_kits/console/common.jsx) —
`<Pill>`, `<StatusBadge>`, `<UpdateBadge>`, `<AgentPill>`, `<ConditionBadge>`, `<Stale>`.
Canonical CSS: [`ui_kits/console/badges.css`](../ui_kits/console/badges.css) — one
definition shared by the console kit and every preview spec card.

> **Colour is never the only signal.** Every badge pairs a colour token with
> a text label and, where space allows, an icon glyph. This is mandatory for
> WCAG AA accessibility. See
> [accessibility.md](../../features/ui/accessibility.md).

---

## Status badge

The **headline runtime state** of a workload or container. Always icon + text;
never colour alone.

| State | Icon | Token | Pulse? |
| --- | --- | --- | --- |
| `Running` | ● | `--ok` | Soft pulse on live dot |
| `Restarting` | ↻ | `--warn` | No |
| `Pending` | … | `--info` | No |
| `Paused` | ⏸ | neutral (`--fg-muted` on `--surface-3`) | No |
| `Update paused` | ⏸ | `--warn` | No |
| `Failed` | ✕ | `--danger` | No |
| `Stopped` | ■ | neutral (`--fg-muted` on `--surface-3`) | No |
| `Scaled to 0` | ■ | neutral (`--fg-muted` on `--surface-3`) | No |
| `Replaced` | ⇄ | neutral (`--fg-muted` on `--surface-3`) | No |

> **Two kinds of "paused".** `Paused` is an intentional state (docker pause) —
> neutral, no failure implied. `Update paused` is a Swarm update/rollback that
> stopped mid-flight after the failure ratio was hit — warn, it needs operator
> attention. Never collapse the two into one badge.
>
> **Ended is not failed.** `Stopped` is a container that ended the way `docker stop` ends one
> (SIGTERM or SIGKILL, with no OOM kill and no Engine error). `Replaced` is a Swarm task the
> scheduler shut down to put a newer one in its place. Both are neutral; an OOM kill, a failed or
> rejected task, or any other exit code is `Failed`. `Scaled to 0` is a replicated Swarm service an
> operator scaled to zero: nothing exited, so it is neither `Exited` nor `Failed`.

The compact form — a coloured dot + short text label — is the **status pill**
for glanceable contexts (node cards, sidebar badge). The running dot pulses
softly at `--dur-slow` using a fade-in/out keyframe at 50% opacity minimum;
honour `prefers-reduced-motion` by removing the animation.

Anatomy (`.sbadge` in badges.css): `border-radius: --radius-full`, height 22px,
inline-flex, icon 13px at `currentColor`, label in `--font-cond --text-micro 600`
uppercase with `--tracking-caps-tight`, 1px border from the status triad.

## Update badge

Discloses the **image/update policy outcome** — never a bare "update available".
Each label carries a tooltip stating exactly what Runhold will or won't do.

| Label | Token group | Tooltip hint |
| --- | --- | --- |
| `Current` | quiet neutral (`--fg-subtle`, hairline border, no fill) | Running digest matches the declared reference. |
| `Update available` | `--info` | Same reference, new digest — Runhold can apply it. |
| `Major available` | neutral (`--surface-3` + `--fg-muted`) | Newer major exists — informational; adopt via IaC. |
| `Pinned` | neutral (`--surface-3` + `--fg-muted`) | Semver-pinned tag; automatic refresh disabled by policy. |
| `Monitor only` | neutral (`--surface-3` + `--fg-muted`) | Policy: observe but never refresh. |
| `Unknown` | neutral (`--surface-3` + `--fg-muted`) | Running digest could not be read, so nothing was compared; no refresh is offered. |
| `Registry auth failed` | `--danger` | Cannot authenticate to registry; digest check skipped. |

> `Update available` is **info blue, not warn amber** — an applicable digest
> refresh is an opportunity, not a problem. Amber is reserved for drift and
> attention states. `Major available` is deliberately **neutral**, not violet:
> the violet `--release` family is for release-awareness pills/banners; in the
> update column the outcome is "Runhold will not act", which reads neutral.

When the owning agent is offline, the badge is greyed **as an effect**
(`opacity 0.5 + grayscale(0.5)` — `.is-stale`, not a palette token) with a
tooltip: *"Agent offline — this is registry data and may be stale."*

## Condition badges

A fixed vocabulary of **operational tags** describing a current runtime
condition. They are lower-key than the headline status pill — a rounded pill in
condensed caps with an icon — and use the badge tokens defined in
[`tokens.md`](../tokens.md#operational-tokens). They appear alongside (never
instead of) the status badge.

> **Retired:** `manual-runtime-action`. A past operator action (restart /
> remove / refresh) is an Activity-log event, not a current runtime condition.
> The `--badge-manual` token has been removed.

| Key | Readable label | Token | Icon |
| --- | --- | --- | --- |
| `image-digest-drift` | Digest drift | `--badge-drift` | `git-compare` |
| `rollback-detected` | Rollback detected | `--badge-rollback` | `undo-2` |
| `unmanaged-resource` | Unmanaged | `--badge-unmanaged` | `circle-help` |
| `orphaned-compose-container` | Orphaned container | `--badge-orphaned` | `unplug` |
| `agent-offline` | Agent offline | `--badge-agent` | `wifi-off` |

> `unmanaged-resource` reads `runhold.managed` where it is declared. A Swarm task container's
> answer is its service's labels, since the label sits on the service spec and Swarm does not copy
> it to the containers it creates; only a task container whose service row is gone, and a
> standalone or Compose container, read their own labels.
>
> `orphaned-compose-container` is emitted from the declared Compose project model only: the
> container's project must be configured on the node it runs on (`compose_projects`), that node's
> declarations must be current, and the project must no longer declare the container's service.
> Every other case — an unconfigured project, a stale or partial declaration set, an offline agent —
> shows no badge, because none of them can tell a deliberately stopped project from an orphaned one,
> and a badge that says "safe to delete" must not be guessed.

Anatomy (`.badge` in badges.css): `border-radius: --radius-full`, height 21px,
IBM Plex Sans Condensed 600, `--text-micro` (11px), `--tracking-caps-tight`,
icon 12px, `text-transform: uppercase`. Background: soft tinted bg from the
token family; border: token border.

## Agent status pill

Surfaces node-agent connectivity as one of three states. `Degraded` means the agent is
connected but cannot reach its local Docker daemon. Appears in the node
card header, node detail header, and node-scoped summary tiles.

| State | Token | Dot shape | Blocks |
| --- | --- | --- | --- |
| `Online` | `--agent-online` | Solid (pulsing) | Nothing |
| `Degraded` | `--agent-degraded` | Solid | Logs, terminal, restart, prune, remove on this node |
| `Offline` | `--agent-offline` | **Hollow ring** | Logs, terminal, restart, prune, remove on this node |

**Offline stays in the amber/attention family — not red.** Offline is
distinguished from Degraded solely by the **hollow ring dot** and its label;
hue is identical. See [nodes.md — Agent Status](../../features/ui/nodes.md#agent-status)
for the behavioral matrix.

The Online dot pulses identically to the Running status dot. Honour
`prefers-reduced-motion`.

## Release badge

The repository publishes a newer version **tag** than the one running. Purely
informational (`principles.md` § 2.4): adopting a release means editing a
declared reference, which is the deployment's change to make, so this badge
offers nothing to click.

Rendered as `.relbadge` — violet `--release-bg` / `--release-border` /
`--release-fg`, `--radius-xs`, height 20px, an `arrow-up-circle` glyph, the kind
(`Patch` · `Minor` · `Major`) and the version in mono at 85% opacity.

It sits **beside** the update badge, never replacing it: `update` is what Runhold
may do to the declared reference, `release` is only what upstream published. The
one exception is a `Major available` update badge, which already names the newer
version — saying it twice adds nothing.

**Never amber.** A newly published tag is awareness, not a warning. On the Images
tab the same information is a `.pill` instead, and there it must answer for every
status, not only the three that name a version: violet `.pill.release` when
something newer exists, neutral for every explanatory answer (nothing newer, a tag
scheme not read, a failed check, a digest-pinned reference, detection off). The
colour means "there is something newer", never "something is wrong".

## Filter-bar controls

The filter bar has **four control roles in a fixed order**, and a page uses only
the ones it needs — never a fifth. See the [Filter bar](../preview/filter-bar.html)
spec card.

1. **Search** — free text over the row's identifying fields. Always leftmost.
2. **Quick filters** (`.fb-seg` + `.seg[role=radio]`) — the page's **one
   exclusive axis**, segmented in a single track with live counts. The enclosing
   track is what says "pick exactly one of these", which loose chips could not
   once facet menus joined the same bar. `--surface-2` track, `--border-default`,
   `--radius-full`; the checked segment takes `--primary-bg` / `--primary-border`
   / `--primary`. The track never breaks internally — the bar wraps and the group
   moves down whole.
3. **Facet chip** (`.chip.filter` + a value menu) — single-select menu for an axis
   with many values (Type, Project, Node, Role, Time range), AND-ed with the quick
   filter. The chip shows the facet name while unset and the **chosen value** once
   set, and turns selected, so an active filter is never invisible. Counts are
   computed against the other active filters, and a value with no rows is omitted:
   a menu never offers a filter that returns nothing.
4. **Toggle chip** (`.chip`) — independent boolean narrowing ("Safe to remove",
   "Check failed"). Stays a loose chip precisely because it is *not* part of an
   axis.

**Tail** — `Clear filters` appears the moment any control leaves its default,
then the `X of Y` tally. Both pinned right and kept together when the bar wraps.

## Type chip

One canonical type label per workload: `Swarm` · `Compose` · `Standalone`.
Rendered as a neutral `typechip` (badges.css) — `--surface-3` background,
`--border-subtle` border, `--fg-muted` text, `--radius-xs` (3px),
`--font-sans --text-micro 600`, height 20px (`.lg` 24px for detail headers).
The label is identical everywhere the workload appears: list, detail header,
Containers owner column.

## Stale marker

When the controller hasn't heard from an agent within its heartbeat window,
affected rows get a small `stale` marker.

Token: `--stale` fg / `--stale-bg` / `--stale-border`. Same amber family as warn.
Anatomy: small pill (same condensed caps style as condition badges), with a tooltip
naming the last-contact time.

**Never silently hide stale rows.** Operators must know when data is lagging.
See [states.md — Stale data](states.md#stale-data) for the rendering context.

---

## Related

- [Token reference](../tokens.md)
- [Prototype: `common.jsx`](../ui_kits/console/common.jsx)
- [Preview: `status-badges.html`](../preview/status-badges.html)
- [Preview: `update-badges.html`](../preview/update-badges.html)
- [Preview: `filter-bar.html`](../preview/filter-bar.html)
- [Preview: `drift-badges.html`](../preview/drift-badges.html)
- [Preview: `agent-status.html`](../preview/agent-status.html)
- [Preview: `status-pills.html`](../preview/status-pills.html)
- [Nodes — Agent status](../../features/ui/nodes.md#agent-status)
- [Accessibility](../../features/ui/accessibility.md#status-colours-and-badges)
