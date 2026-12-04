# Runhold Badges — Visual Contracts

This file owns the **visual specification** for all badge and pill components.
Behavior (when they appear, what actions they block) lives in the product
spec (`docs/features/ui/` in the Runhold repo).

Implementation: [`components/src/common.jsx`](../../components/src/common.jsx) —
`<Pill>`, `<StatusBadge>`, `<UpdateBadge>`, `<AgentPill>`, `<ConditionBadge>`, `<Stale>`, `<ReleaseBadge>`, `<TypeChip>`.
Canonical CSS: [`components/styles/badges.css`](../../components/styles/badges.css) — one
definition shared by the console and every preview spec card.

> **Colour is never the only signal.** Every badge pairs a colour token with
> a text label and, where space allows, an icon glyph. This is mandatory for
> WCAG AA accessibility. See
> `docs/features/ui/accessibility.md`.

---

## Status badge

The **headline runtime state** of a workload or container. Always icon + text;
never colour alone.

| State           | Icon (Lucide)  | Class / token                          | Pulse?                 |
|-----------------|----------------|----------------------------------------|------------------------|
| `Running`       | `circle-check` | `ok`                                   | Soft pulse on live dot |
| `Healthy`       | `circle-check` | `ok`                                   | No                     |
| `Complete`      | `check`        | neutral (`--fg-muted` on `--surface-3`) | No                    |
| `Restarting`    | `rotate-cw`    | `warn`                                 | No                     |
| `Update paused` | `pause`        | `warn`                                 | No                     |
| `Pending` · `Starting` · `Updating` | `loader` | `info`                       | No                     |
| `Paused`        | `pause`        | neutral (`--fg-muted` on `--surface-3`) | No                    |
| `Failed` · `Exited` · `Rejected` | `circle-x` | `danger`                       | No                     |

The status key `synced` renders as `Running`. Implementation: `<StatusBadge status pulse>` (`components/src/common.jsx`).

> **Two kinds of "paused".** `Paused` is an intentional state (docker pause) —
> neutral, no failure implied. `Update paused` is a Swarm update/rollback that
> stopped mid-flight after the failure ratio was hit — warn, it needs operator
> attention. Never collapse the two into one badge.

The compact form — a coloured dot + short text label — is the **status pill**
for glanceable contexts (node cards, sidebar badge). The running dot pulses with
the `dlpulse` ring — a `box-shadow` that grows from `0 0 0 0` (current colour at
55%) to a transparent 5px ring over **1.9s** with `--ease-out`, looping. The dot
itself never fades. The global reduce-motion rules in base.css
(`prefers-reduced-motion` and `[data-reduce-motion]`) remove the animation.

Anatomy (`.sbadge` in badges.css): `border-radius: --radius-full`, height 22px,
inline-flex, icon 13px at `currentColor`, label in `--font-cond --text-micro 600`
uppercase with `--tracking-caps-tight`, 1px border from the status triad.

## Update badge

Discloses the **image/update policy outcome** — never a bare "update available".
Each label carries a tooltip stating exactly what Runhold will or won't do.

| Key / label                            | Icon (Lucide)       | Token group                          | Tooltip                                                                |
|----------------------------------------|---------------------|--------------------------------------|------------------------------------------------------------------------|
| `current` · Current                    | `check`             | quiet neutral (`--fg-subtle`, hairline border, no fill) | Running digest matches the declared reference.      |
| `available` · Update available         | `arrow-down-circle` | `--info`                             | Digest refresh available · same reference, new digest. Runhold can apply this. |
| `major` · Major available              | `arrow-up-circle`   | neutral (`--surface-3` + `--fg-muted`) | Informational only: automatic major upgrades are disabled. Update your IaC to adopt. |
| `pinned` · Pinned                      | `pin`               | neutral (`--surface-3` + `--fg-muted`) | Semver-pinned tag; automatic refresh disabled by policy.             |
| `monitor` · Monitor only               | `eye`               | neutral (`--surface-3` + `--fg-muted`) | Runhold observes this workload but will not act on it.               |
| `registry-auth` · Registry auth failed | `lock`              | `--danger`                           | Could not authenticate to the registry to check for updates.           |

With `from` and `to`, Major reads `Major available — 7.2 → 7.4`. Implementation: `<UpdateBadge update from to stale>`.

> `Update available` is **info blue, not warn amber** — an applicable digest
> refresh is an opportunity, not a problem. Amber is reserved for drift and
> attention states. `Major available` is deliberately **neutral**, not violet:
> the violet `--release` family is for release-awareness pills/banners; in the
> update column the outcome is "Runhold will not act", which reads neutral.

When the owning agent is offline, the badge is greyed (`.is-stale`: no fill,
`--border-default` border, `--fg-faint` text) with a
tooltip: *"Agent offline — this is registry data and may be stale."*

## Condition badges

A fixed vocabulary of **operational tags** describing a current runtime
condition. They are lower-key than the headline status pill — a rounded pill in
condensed caps with an icon — and use the status triads (see
[`tokens.md`](../../tokens.md#operational-tokens)). They appear alongside (never
instead of) the status badge.

> **Retired:** `manual-runtime-action`. A past operator action (restart /
> remove / refresh) is an Activity-log event, not a current runtime condition.
> The `--badge-manual` token has been removed.

| Key                          | Readable label     | Colours      | Icon          |
|------------------------------|--------------------|--------------|---------------|
| `image-digest-drift`         | Digest drift       | `warn` triad | `git-compare` |
| `rollback-detected`          | Rollback detected  | `danger` triad | `undo-2`    |
| `unmanaged-resource`         | Unmanaged          | neutral      | `circle-help` |
| `orphaned-compose-container` | Orphaned container | neutral      | `unplug`      |
| `agent-offline`              | Agent offline      | `warn` triad | `wifi-off`    |

Anatomy (`.badge` in badges.css): `border-radius: --radius-full`, height 21px,
IBM Plex Sans Condensed 600, `--text-micro` (11px), `--tracking-caps-tight`,
icon 12px, `text-transform: uppercase`. Background: soft tinted bg from the
token family; border: token border.

## Agent status pill

Surfaces node-agent connectivity as one of three states. Appears in the node
card header, node detail header, and node-scoped summary tiles.

| State      | Colours            | Dot shape       | Blocks                                              |
|------------|--------------------|-----------------|-----------------------------------------------------|
| `Online`   | `ok` triad         | Solid (fading)  | Nothing                                             |
| `Degraded` | `warn` triad       | Solid           | Live actions allowed; data may be stale             |
| `Offline`  | `warn` triad       | **Hollow ring** | Logs, terminal, restart, prune, remove on this node |

**Offline stays in the amber/attention family — not red.** Offline is
distinguished from Degraded solely by the **hollow ring dot** and its label;
hue is identical. See `docs/features/ui/nodes.md#agent-status`
for the behavioral matrix.

The Online dot fades to 0.4 opacity and back over 2s (`.heartbeat`,
`dlfade`) — a heartbeat, not the Running dot's `dlpulse` ring — and the same
reduce-motion rules remove it.

## Type chip

One canonical type label per workload: `Swarm` · `Compose` · `Standalone`.
Rendered as a neutral `typechip` (badges.css) — `--surface-3` background,
`--border-subtle` border, `--fg-muted` text, `--radius-xs` (3px),
`--font-sans --text-micro 600`, height 20px (`.lg` 24px for detail headers).
The label is identical everywhere the workload appears: list, detail header,
Containers owner column. Implementation: `<TypeChip lg>` (`components/src/common.jsx`);
spec cards: `components/TypeChip/preview.html`, `components/TypeChips/preview.html`.

## Release badge

Marks a **new Runhold release** wherever release awareness surfaces (Settings →
About, the release banner). It is the only badge in the violet `--release`
family; never use it for image updates (see the Update badge note above).

Anatomy (`.relbadge` in badges.css): inline-flex, height 20px, `--radius-xs`
(3px) — a tag, not a pill — `--text-micro 600`, `--release-bg` background,
1px `--release-border`, `--release-fg` text. The version (`.v`) is set in
`--font-mono` regular at 85% opacity. Implementation: `<ReleaseBadge>`.
Spec card: `components/ReleaseBadge/preview.html`.

## Stale marker

When the controller hasn't heard from an agent within its heartbeat window,
affected rows get a small `stale` marker.

Colours: `--stale-bg` / `--stale-border` with `--warn-fg` text. Same amber family as warn.
Anatomy (`.stale` in badges.css): `--radius-full` pill, height **18px**, condensed
caps (`--font-cond 600`, `--text-nano`, `--tracking-caps-tight`), icon 11px —
one step smaller than a condition badge — with a tooltip naming the last-contact
time. Implementation: `<Stale>`.

**Never silently hide stale rows.** Operators must know when data is lagging.
See [states.md — Stale data](states.md#stale-data) for the rendering context.

---

## Related

- [Token reference](../../tokens.md)
- [Source: `components/src/common.jsx`](../../components/src/common.jsx)
- [Preview: `components/StatusBadge/preview.html`](../../components/StatusBadge/preview.html)
- [Preview: `components/UpdateBadge/preview.html`](../../components/UpdateBadge/preview.html)
- [Preview: `components/ConditionBadge/preview.html`](../../components/ConditionBadge/preview.html)
- [Preview: `components/AgentStatus/preview.html`](../../components/AgentStatus/preview.html)
- [Preview: `components/StatusPill/preview.html`](../../components/StatusPill/preview.html)
- Product behaviour: `docs/features/ui/nodes.md#agent-status`, `docs/features/ui/accessibility.md` (Runhold repo)
