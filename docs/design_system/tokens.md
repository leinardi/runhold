# Runhold Design Tokens — Canonical Reference

This file is the **single source of truth** for semantic token names. Frontend
code must reference tokens only — never hard-coded hex values. Both naming
conventions resolve to the same `colors_and_type.css` value via the aliases in
§2d of that file.

> **Theme switching:** apply `data-theme="light"` on the root element for the
> paper theme. Dark is the default (`:root`). See
> [theming-and-i18n.md](../features/ui/theming-and-i18n.md) for the theme
> selector behavior and user-preference persistence contract.

---

## Surface tokens

| Semantic name | CSS variable | Usage |
| --- | --- | --- |
| `surface.background` | `--bg-base` | Page background, main content area |
| `surface.elevated` | `--surface-2` | Cards, modals, dropdowns |
| `surface.muted` | `--surface-1` | Sidebar, panels, subtle inset areas |
| *(app void)* | `--bg-void` | Outermost shell / behind all surfaces |
| *(inputs / hover)* | `--surface-3` | Input backgrounds, row hover |
| *(active / pressed)* | `--surface-4` | Active/pressed state step |

## Text tokens

| Semantic name | CSS variable | Usage |
| --- | --- | --- |
| `text.primary` | `--fg` | All primary body text |
| `text.secondary` | `--fg-muted` | Secondary labels, sub-lines |
| `text.muted` | `--fg-subtle` | Timestamps, help text, less-critical |
| `text.faint` | `--fg-faint` | Placeholder, disabled label text |
| `text.inverse` | `--fg-on-accent` | Text on solid accent / primary fill |

## Status tokens

Each status token has a **foreground / soft-bg / border triad** for building
badges, pills, and tinted backgrounds without hard-coding colours.

| Meaning | Foreground | Soft bg | Border | Hue |
| --- | --- | --- | --- | --- |
| Synced / healthy | `--ok` | `--ok-bg` | `--ok-border` | Green |
| Drift / attention | `--warn` | `--warn-bg` | `--warn-border` | Amber |
| Danger / destructive | `--danger` | `--danger-bg` | `--danger-border` | Red |
| Neutral info | `--info` | `--info-bg` | `--info-border` | Blue |
| New release (info only) | `--release` | `--release-bg` | `--release-border` | Violet |

> **`--release` (violet) is informational only.** It surfaces "a newer release
> exists" — it is never used for actions Runhold will perform. Its distinct
> hue prevents it from being read as a warning that must be acted on.

Aliased by convention for frontend code:

| Conventional name | Resolves to |
| --- | --- |
| `status.info` | `--info` |
| `status.success` | `--ok` |
| `status.warning` | `--warn` |
| `status.error` | `--danger` |

## Action tokens

| Semantic name | CSS variable | Usage |
| --- | --- | --- |
| `action.primary` | `--primary` | Primary buttons, focus ring, live dots |
| `action.danger` | `--danger` | Destructive action buttons |
| `action.disabled` | `--fg-faint` + 0.45 opacity | Disabled controls |

Primary family tokens: `--primary` / `--primary-hover` / `--primary-active` /
`--primary-fg` / `--primary-bg` / `--primary-border`.

## Border tokens

| Semantic name | CSS variable | Usage |
| --- | --- | --- |
| `border.default` | `--border-default` | Default hairline borders on cards, rows |
| `border.strong` | `--border-strong` | Prominent separators, active cell borders |
| *(subtle)* | `--border-subtle` | Very light structural dividers |

## Focus token

| Semantic name | CSS variable | Usage |
| --- | --- | --- |
| `focus.ring` | `--ring` | 2px outline on every focused interactive |

The focus ring is always visible — never suppressed. It uses the teal primary
colour at ~55% alpha against any surface.

## Operational tokens

Defined in `colors_and_type.css` §2c. Used by
[components/badges.md](components/badges.md) and
[components/states.md](components/states.md).

| Token | Resolves to | Meaning |
| --- | --- | --- |
| `--agent-online` | `--ok` | Agent heartbeat within expected window |
| `--agent-degraded` | `--warn` | Agent connected but its Docker daemon is unreachable |
| `--agent-offline` | `--warn` | No heartbeat (amber, not red — see note below) |
| `--badge-drift` | `--warn` | `image-digest-drift` runtime condition |
| `--badge-rollback` | `--danger` | `rollback-detected` runtime condition |
| `--badge-unmanaged` | `--fg-subtle` | `unmanaged-resource` (neutral) |
| `--badge-orphaned` | `--fg-subtle` | `orphaned-compose-container` (neutral) |
| `--badge-agent` | `--warn` | `agent-offline` badge on workload/container |
| `--stale` | `--warn` | Stale-data foreground marker |
| `--stale-bg` | `--warn-bg` | Stale-data tinted background |
| `--stale-border` | `--warn-border` | Stale-data border |

> **Agent offline is amber, not red.** A lost heartbeat means "attention · data
> may be stale", not that the workload failed. Red is reserved for genuine
> failure or destructive actions. Offline is distinguished from Degraded by a
> **hollow status dot** + its label — never by hue alone.

## Density tokens

Density is user-selectable (Settings → Appearance) and applied with
`data-density="compact"` on the root element. Defined in
`colors_and_type.css` §2f; comfortable is the default.

| Token | CSS variable | Comfortable | Compact | Usage |
| --- | --- | --- | --- | --- |
| `density.row-height` | `--density-row-height` | 48px | 36px | Table rows, card list items |
| `density.cell-padding-y` | `--density-cell-padding-y` | 12px | 8px | Table cell vertical padding |
| `density.section-gap` | `--density-section-gap` | 24px | 16px | Space between page sections |

All list tables, card grids, and timeline feeds consume density tokens. Drawers,
modals, and the top bar are not density-sensitive (fixed sizing). See
[theming-and-i18n.md](../features/ui/theming-and-i18n.md#density) for the
Settings → Appearance selector behavior.

## Overlay & utility tokens

Defined in `colors_and_type.css` §2e. One value per overlay concept — never
re-derive these locally.

| Token | Usage |
| --- | --- |
| `--scrim` | Single backdrop for every overlay (modal, drawer, mobile nav) |
| `--surface-glass` | Translucent fill for sticky bars that blur content beneath |
| `--edge-shadow` | Horizontal fade under a pinned (sticky) table column |
| `--fg-on-solid` | Foreground on a saturated solid fill (danger-solid, switch) |
| `--danger-solid-hover` | Hover for the solid destructive button |
| `--card-highlight` | 1px inset top light on dark cards (transparent in light theme) |
| `--card-highlight-hover` | Hover step of the card highlight |

## Z-scale tokens

Layer order for floating chrome, defined in `colors_and_type.css` §3. Paired
elements offset with `calc()` (a drawer sits at `--z-overlay - 1` so a confirm
modal at `--z-overlay` opens above it; its scrim one step lower again).
Single-digit intra-component stacking (sticky table headers, pinned columns)
stays raw — those are local orderings, not app layers.

| Token | Value | Layer |
| --- | --- | --- |
| `--z-sticky` | 20 | Sticky bands / bars over scrolling content |
| `--z-tooltip` | 30 | Hover tooltips |
| `--z-popover` | 40 | Dropdown / overflow menus, picker popovers |
| `--z-overlay` | 50 | Scrims, drawers, modals, command palette |
| `--z-toast` | 60 | Toast stack |
| `--z-nav` | 80 | Mobile off-canvas navigation |
| `--z-skip-link` | 100 | Skip-to-content link |

## Typography tokens

Defined in `colors_and_type.css` §3.

| Variable | Value | Usage |
| --- | --- | --- |
| `--font-sans` | IBM Plex Sans | All UI body text |
| `--font-cond` | IBM Plex Sans Condensed | Tracked uppercase eyebrows, labels |
| `--font-mono` | IBM Plex Mono | Digests, IDs, timestamps, terminals |
| `--text-sm` | 13px | Dense table text, status labels |
| `--text-base` | 14px | Default body |
| `--text-lg` | 16px | Comfortable body, sub-headings |
| `--tracking-caps` | 0.08em | Eyebrow / condensed label tracking |

## Spacing and radii

4px base grid. Key values:

| Token | px | Usage |
| --- | --- | --- |
| `--space-1` | 4px | Micro gaps |
| `--space-2` | 8px | Icon padding, tight row gaps |
| `--space-3` | 12px | Dense cell padding |
| `--space-4` | 16px | Standard padding |
| `--space-6` | 24px | Page padding, section gaps |
| `--space-8` | 32px | Comfortable section spacing |
| `--radius-md` | 7px | Buttons, inputs |
| `--radius-lg` | 10px | Cards, panels |
| `--radius-xl` | 14px | Large containers |
| `--radius-full` | 9999px | Pills, full-radius elements |

## Runtime panel tokens

The bottom-docked runtime panel's resize edge
([panels-and-overlays.md § Resize](../features/ui/panels-and-overlays.md#resize)).
Off the 4px grid on purpose: the hit area straddles the panel's top border
evenly, and the grip is a fixed affordance width. The grip's 3px thickness is
derived (`--panel-handle-hit` − `--space-2`), not a token of its own.

| Token | Value | Usage |
| --- | --- | --- |
| `--panel-handle-hit` | 11px | Height of the draggable top edge |
| `--panel-grip-w` | 36px | Width of the grip drawn on that edge |

### Runtime panel breakpoints

Written literally in the stylesheet, because CSS cannot read a custom property
inside an `@container` or `@media` condition. Named here so the spec and the
CSS cite the same numbers.

| Name | Value | Condition | Effect |
| --- | --- | --- | --- |
| `panel-note` | 680px | `@container rpanel (max-width)` on the panel | The forced full-screen note drops its reason, keeping its icon and label |
| `panel-sub` | 560px | `@container rpanel (max-width)` on the panel | The sub-line (image ref, resource kind) hides |
| `panel-lead` | 440px | `@container rpanel (max-width)` on the panel | The header's lead icon hides and its padding tightens |
| `mobile` | 768px | `@media (max-width)` | The panel is always full screen; its tabs take a row of their own ([viewports.md](../features/ui/viewports.md)) |

The panel's geometry — 380px default, 200px minimum, 240px of page, 24px
keyboard step, and the 440px split minimum — is behaviour, not styling. It
lives as named constants in `web/src/composables/useRuntimePanelGeometry.ts`.

### Log colour tokens

The 16 colours a log line's ANSI SGR escapes select in the Logs tab
([logs.md](../features/observability/logs.md)). 256-colour and truecolour
escapes resolve to the nearest of these 16, so no other colour ever reaches the
log view. Defined in `colors_and_type.css` §2c.

The tokens are **theme-independent**: each is defined once, in the block shared
by both themes, because they are only ever drawn on `--term-bg`, which is dark
in both themes. Black is `--slate-7` rather than true black so black text stays
visible on that surface.

| ANSI | Normal | Bright |
| --- | --- | --- |
| black | `--ansi-black` → `--slate-7` | `--ansi-bright-black` → `--slate-5` |
| red | `--ansi-red` → `--red-5` | `--ansi-bright-red` → `--red-4` |
| green | `--ansi-green` → `--green-5` | `--ansi-bright-green` → `--green-4` |
| yellow | `--ansi-yellow` → `--amber-5` | `--ansi-bright-yellow` → `--amber-4` |
| blue | `--ansi-blue` → `--blue-5` | `--ansi-bright-blue` → `--blue-4` |
| magenta | `--ansi-magenta` → `--violet-5` | `--ansi-bright-magenta` → `--violet-4` |
| cyan | `--ansi-cyan` → `--teal-5` | `--ansi-bright-cyan` → `--teal-4` |
| white | `--ansi-white` → `--slate-3` | `--ansi-bright-white` → `--slate-0` |

## Shell tokens

| Token | Value | Usage |
| --- | --- | --- |
| `--topbar-h` | 54px | Height of the top bar; the phone navigation scrim starts below it |

## Modal tokens

The confirmation modal's widths and its header icon tile.

| Token | Value | Usage |
| --- | --- | --- |
| `--modal-w` | 452px | The default confirmation width (`.modal`) |
| `--modal-w-wide` | 540px | A confirmation whose body is an account — a steps list and a note — rather than a sentence (`.modal.wide` in the kit, `.confirm--wide` in the console) |
| `--modal-icon` | 36px | The verb icon tile in a confirmation's header (`.mi`), and the job icon tile of a maintenance row, which mirrors it |

`--modal-w` and `--modal-icon` were added on the repository side, where the kit still writes 452px
and 36px. They are listed in
[`docs/engineering/design-system-upstream.md`](../engineering/design-system-upstream.md), so the
next Claude Design export carries them rather than dropping them.

## Motion tokens

Calm and quick — no bounce, no spring:

| Token | Value | Usage |
| --- | --- | --- |
| `--ease-out` | `cubic-bezier(0.22,1,0.36,1)` | Panel open, menu appear |
| `--dur-fast` | 120ms | Micro interactions, fades |
| `--dur-base` | 180ms | Most transitions |
| `--dur-slow` | 280ms | Large panel transitions |

Honour `prefers-reduced-motion` — see
[theming-and-i18n.md](../features/ui/theming-and-i18n.md#reduced-motion) for
the degradation rules.

---

## Related

- [`colors_and_type.css`](colors_and_type.css) — all tokens defined here.
- [Badges](components/badges.md) — how operational tokens render as components.
- [States](components/states.md) — skeleton, empty, error visual patterns.
- [Theming and i18n](../features/ui/theming-and-i18n.md) — theme selector behavior, i18n.
