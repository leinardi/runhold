# DriftLock Badges — Visual Contracts

This file owns the **visual specification** for all badge and pill components.
Behavior (when they appear, what actions they block) lives in the linked
`docs/features/ui/` pages.

Prototype implementation: [`ui_kits/console/common.jsx`](../ui_kits/console/common.jsx) —
`<Pill>`, `<StatusBadge>`, `<UpdateBadge>`, `<AgentPill>`, `<DriftBadge>`, `<Stale>`.

> **Colour is never the only signal.** Every badge pairs a colour token with
> a text label and, where space allows, an icon glyph. This is mandatory for
> WCAG AA accessibility. See
> [accessibility.md](../../features/ui/accessibility.md).

---

## Status badge

The **headline runtime state** of a workload or container. Always icon + text;
never colour alone.

| State        | Icon | Token        | Pulse?                 |
|--------------|------|--------------|------------------------|
| `Running`    | ●    | `--ok`       | Soft pulse on live dot |
| `Restarting` | ↻    | `--warn`     | No                     |
| `Pending`    | …    | `--info`     | No                     |
| `Paused`     | ⏸    | `--fg-muted` | No                     |
| `Failed`     | ✕    | `--danger`   | No                     |

The compact form — a coloured dot + short text label — is the **status pill**
for glanceable contexts (node cards, sidebar badge). The running dot pulses
softly at `--dur-slow` using a fade-in/out keyframe at 50% opacity minimum;
honour `prefers-reduced-motion` by removing the animation.

Anatomy: `border-radius: --radius-full`, inline-flex, icon 16px at
`currentColor`, label in `--font-sans --text-sm 500`.

## Update badge

Discloses the **image/update policy outcome** — never a bare "update available".
Each label carries a tooltip stating exactly what DriftLock will or won't do.

| Label                  | Token group   | Tooltip hint                                               |
|------------------------|---------------|------------------------------------------------------------|
| `Current`              | `--ok`        | Running digest matches remote.                             |
| `Update available`     | `--warn`      | Same reference, new digest — DriftLock can apply it.       |
| `Major available`      | `--release`   | Newer major version exists — informational; adopt via IaC. |
| `Pinned`               | `--fg-subtle` | Semver-pinned tag; automatic refresh disabled by policy.   |
| `Monitor only`         | `--fg-subtle` | Policy: observe but never refresh.                         |
| `Registry auth failed` | `--danger`    | Cannot reach registry; digest check skipped.               |

When the owning agent is offline, the badge is greyed (`--fg-faint`, no tinted
bg) with a tooltip: *"Agent offline — digest check may be stale."*

## Drift badges

A fixed vocabulary of **operational tags** describing a current runtime
condition. They are lower-key than the headline status pill — a rounded pill in
condensed caps with an icon — and use the badge tokens defined in
[`tokens.md`](../tokens.md#operational-tokens). They appear alongside (never
instead of) the status badge.

> **Retired:** `manual-runtime-action`. A past operator action (restart /
> remove / refresh) is an Activity-log event, not a current runtime condition.
> The `--badge-manual` token has been removed.

| Key                          | Readable label     | Token               | Icon hint        |
|------------------------------|--------------------|---------------------|------------------|
| `image-digest-drift`         | Digest drift       | `--badge-drift`     | `git-compare`    |
| `rollback-detected`          | Rollback detected  | `--badge-rollback`  | `triangle-alert` |
| `unmanaged-resource`         | Unmanaged          | `--badge-unmanaged` | (none)           |
| `orphaned-compose-container` | Orphaned container | `--badge-orphaned`  | (none)           |
| `agent-offline`              | Agent offline      | `--badge-agent`     | `triangle-alert` |

Anatomy: `border-radius: --radius-full`, IBM Plex Sans Condensed 600,
`--text-caption` (12px), `--tracking-caps` (0.08em), icon 14px, `text-transform: uppercase`.
Background: soft tinted bg from the token family; border: token border.

## Agent status pill

Surfaces node-agent connectivity as one of three states. Appears in the node
card header, node detail header, and node-scoped summary tiles.

| State      | Token              | Dot shape       | Blocks                                              |
|------------|--------------------|-----------------|-----------------------------------------------------|
| `Online`   | `--agent-online`   | Solid (pulsing) | Nothing                                             |
| `Degraded` | `--agent-degraded` | Solid           | Live actions allowed; data may be stale             |
| `Offline`  | `--agent-offline`  | **Hollow ring** | Logs, terminal, restart, prune, remove on this node |

**Offline stays in the amber/attention family — not red.** Offline is
distinguished from Degraded solely by the **hollow ring dot** and its label;
hue is identical. See [nodes.md — Agent Status](../../features/ui/nodes.md#agent-status)
for the behavioral matrix.

The Online dot pulses identically to the Running status dot. Honour
`prefers-reduced-motion`.

## Type chip

One canonical type label per workload: `Swarm` · `Compose` · `Standalone`.
Rendered as a neutral `typechip` — `--surface-3` background, `--border-default`
border, `--fg-muted` text, `--radius-sm` (5px), `--font-sans --text-caption 500`.
The label is identical everywhere the workload appears: list, detail header,
Containers owner column.

## Stale marker

When the controller hasn't heard from an agent within its heartbeat window,
affected rows get a small `stale` marker.

Token: `--stale` fg / `--stale-bg` / `--stale-border`. Same amber family as warn.
Anatomy: small pill (same condensed caps style as drift badges), with a tooltip
naming the last-contact time.

**Never silently hide stale rows.** Operators must know when data is lagging.
See [states.md — Stale data](states.md#stale-data) for the rendering context.

---

## Related

- [Token reference](../tokens.md)
- [Prototype: `common.jsx`](../ui_kits/console/common.jsx)
- [Preview: `status-badges.html`](../preview/status-badges.html)
- [Preview: `update-badges.html`](../preview/update-badges.html)
- [Preview: `drift-badges.html`](../preview/drift-badges.html)
- [Preview: `agent-status.html`](../preview/agent-status.html)
- [Preview: `status-pills.html`](../preview/status-pills.html)
- [Nodes — Agent status](../../features/ui/nodes.md#agent-status)
- [Accessibility](../../features/ui/accessibility.md#status-colours-and-badges)
