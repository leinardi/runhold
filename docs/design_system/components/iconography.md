# DriftLock Iconography — Visual Contracts

Visual specification for icon usage, the glyph set, status dots, and brand
mark. No behavioural content lives here.

Prototype implementation:
[`ui_kits/console/icons.jsx`](../ui_kits/console/icons.jsx) — `<Icon name size>` renders
a Lucide glyph as inline SVG.

Preview: [`preview/iconography.html`](../preview/iconography.html)

---

## Icon system

**[Lucide](https://lucide.dev)** — ~1.75px stroke, rounded joins, geometric.
Calm and technical; a natural match for the control-room aesthetic.

- **Stroke, not fill.** Icons are outline glyphs. Filled shapes are reserved for
  tiny status dots and the logo keyhole.
- **Colour:** `currentColor` — icons inherit their context's text colour.
- **Sizes:** 16 / 18 / 20 px. Use 16px for table cells and badge interiors, 18px
  for action bars, 20px for empty-state illustrations.
- **Stroke width:** always `stroke-width="1.75"`. In `lucide-vue-next`, set this
  as a default prop.
- **No emoji. No Unicode pictographs as UI icons.** Unicode is permitted only in
  monospace data contexts (`→`, `·`, `…`) as typographic punctuation.

CDN import (prototype): `https://unpkg.com/lucide@latest`
Vue production: `lucide-vue-next`

## Common glyph table

| Glyph name         | Usage                                         |
|--------------------|-----------------------------------------------|
| `server`           | Nodes                                         |
| `boxes`            | Services / workloads overview                 |
| `box`              | Containers                                    |
| `terminal-square`  | Terminal / exec session                       |
| `scroll-text`      | Logs                                          |
| `git-compare`      | Digest comparison, `image-digest-drift` badge |
| `refresh-cw`       | Image digest refresh action                   |
| `shield-check`     | Safe / locked state, IaC-safety callout       |
| `lock`             | Pinned / immutable                            |
| `calendar-clock`   | Scheduled maintenance                         |
| `history`          | Audit log / update history                    |
| `trash-2`          | Prune / remove                                |
| `circle-dot`       | Live / online state                           |
| `triangle-alert`   | Drift / warn condition                        |
| `circle-check`     | Synced / healthy                              |
| `circle-x`         | Failed / unreachable                          |
| `arrow-up-circle`  | New release available                         |
| `copy`             | Copy digest / ID affordance                   |
| `settings`         | Settings nav                                  |
| `activity`         | Activity / audit nav                          |
| `wrench`           | Maintenance nav                               |
| `layout-dashboard` | Dashboard nav                                 |
| `search`           | Search / command palette trigger              |
| `monitor`          | System theme setting                          |
| `sun`              | Light theme setting                           |
| `moon`             | Dark theme setting                            |
| `chevron-right`    | Row navigation affordance (`›`)               |
| `info`             | Info banner / tooltip trigger                 |

## Status dots

Small filled circles in the status colour, always paired with a text label:

```text
●  Running    --ok (green, pulse animation)
●  Restarting --warn (amber, no pulse)
●  Failed     --danger (red)
○  Offline    --warn (amber, hollow ring — distinct from Degraded)
```

Colour is **never the only signal** — a label always accompanies the dot.
See [badges.md — Agent status pill](badges.md#agent-status-pill) for the
Online/Degraded/Offline rendering contract.

## Logo and brand mark

Original geometric mark in [`assets/`](../assets/):

- `logomark.svg` — colour version (teal keyhole on dark slate).
- `logomark-mono.svg` — `currentColor`; works in any surface.
- `favicon.svg` — tab icon.

Wordmark: *Drift* in `--fg`, *Lock* in `--primary`, IBM Plex Sans 600.

The mark depicts a dashed "drifted" node snapping into a solid, locked declared
node with a keyhole — embodying the product's runtime-lock concept. The keyhole
uses a filled shape (the only filled icon in the system).

## Typography as data iconography

**IBM Plex Mono** carries machine-truthful information — digests, IDs, image
refs, counts, metrics, timestamps, terminals, logs. Mono is core brand texture,
not just code formatting.

Key conventions:

- Digests truncated with a copy affordance: `sha256:9f2a1c…e4` — never silently
  hidden.
- Tabular numerals everywhere numbers align (`font-variant-numeric: tabular-nums`).
- Relative time in UI (`4m ago`), absolute time on hover / in logs (`2026-05-31 14:02:11 UTC`).

---

## Related

- [Token reference](../tokens.md)
- [Preview: `iconography.html`](../preview/iconography.html)
- [Prototype: `icons.jsx`](../ui_kits/console/icons.jsx)
- [Badges](badges.md)
- [Accessibility — Status Colours and Badges](../../features/ui/accessibility.md#status-colours-and-badges)
