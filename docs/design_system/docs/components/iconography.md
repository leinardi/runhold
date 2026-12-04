# Runhold Iconography — Visual Contracts

Visual specification for icon usage, the glyph set, status dots, and brand
mark. No behavioural content lives here.

Prototype implementation:
[`components/src/icons.jsx`](../../components/src/icons.jsx) — `<Icon name size>` renders
a Lucide glyph as inline SVG.

Preview: [`components/Icon/preview.html`](../../components/Icon/preview.html)

---

## Icon system

**[Lucide](https://lucide.dev)** — ~1.75px stroke, rounded joins, geometric.
Calm and technical; a natural match for the control-room aesthetic.

- **Stroke, not fill.** Icons are outline glyphs. Filled shapes are reserved for
  tiny status dots and the logo's runtime object.
- **Colour:** `currentColor` — icons inherit their context's text colour.
- **Sizes:** `<Icon>` defaults to 16px. The console mostly sets smaller sizes
  inline: 15px in buttons and action bands, 14px in compact buttons and
  dialog confirms, 13px in status badges and small buttons, 12px in condition
  badges, 11px in stale markers. 16px is for toasts, the theme toggle and
  table/nav glyphs; 20px for empty-state tiles.
- **Stroke width:** `stroke-width="1.75"`, which a button sets on its own glyph. The stale
  marker's 11px `clock-alert` glyph is drawn at 2 and an empty section's large glyph at 1.5; a
  component that sets no width draws at Lucide's default of 2.
- **No emoji. No Unicode pictographs as UI icons.** Unicode is permitted only in
  monospace data contexts (`→`, `·`, `…`) as typographic punctuation.

Library (prototype and spec cards): the glyph map bundled into `components/bundle.js`
(`components/src/icons.jsx`, Lucide 1.71.0 paths, `ICON_NAMES`) — no library file, no CDN.
Vue production: `@lucide/vue`

## Common glyph table

| Glyph name         | Usage                                         |
|--------------------|-----------------------------------------------|
| `server`           | Nodes                                         |
| `boxes`            | Services / workloads overview                 |
| `container`        | Containers nav                                |
| `box`              | A single container (detail header, tiles)     |
| `network`          | Resources nav                                 |
| `terminal-square`  | Terminal / exec session                       |
| `scroll-text`      | Logs                                          |
| `git-compare`      | Digest comparison, `image-digest-drift` badge |
| `refresh-cw`       | Image digest refresh action                   |
| `shield-check`     | Safe / locked state, IaC-safety callout       |
| `lock`             | Pinned / immutable                            |
| `calendar-clock`   | Maintenance nav, scheduled maintenance        |
| `history`          | Activity nav, audit log / update history      |
| `trash-2`          | Prune / remove                                |
| `circle-dot`       | Live / online state                           |
| `triangle-alert`   | Drift / warn condition                        |
| `circle-check`     | Synced / healthy                              |
| `circle-x`         | Failed / unreachable                          |
| `arrow-up-circle`  | New release available                         |
| `copy`             | Copy digest / ID affordance                   |
| `settings`         | Settings nav                                  |
| `activity`         | Runtime status section header                 |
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

Geometric mark in [`assets/`](../../assets/) — **Rails**: a solid runtime object (rounded square)
held between two open brackets, with a live runtime line passing through.

- `logomark.svg` — colour version (teal object, slate rails + line).
- `logomark-mono.svg` — `currentColor`; works in any surface.
- `favicon.svg` — tab icon; bolder rails hugging a larger object, line dropped for 16px legibility.

Wordmark: *Run* in `--fg`, *hold* in `--primary`, IBM Plex Sans 600 — one word, subtle two-tone split.

The mark embodies the product promise: the brackets are safe operational **boundaries**, the centre
block is a **runtime object** (service, container, node…), and the line is **live runtime flow**
continuing past the rails. The brackets are *open*, not closed — restraint, not locking. The object
uses a filled shape (with the tiny status dots, the only filled marks in the system).

## Typography as data iconography

**IBM Plex Mono** carries machine-truthful information — digests, IDs, image
refs, counts, metrics, timestamps, terminals, logs. Mono is core brand texture,
not just code formatting.

Key conventions:

- Digests truncated with a copy affordance, always the same way — the first 9 and the last 4
  characters, `sha256:9f2a1c7b0…e4a0` — never silently hidden. Copying gives the full value.
- Tabular numerals everywhere numbers align (`font-variant-numeric: tabular-nums`).
- Relative time in UI (`4m ago`), absolute time on hover / in logs (`2026-05-31 14:02:11 UTC`).

---

## Related

- [Token reference](../../tokens.md)
- [Preview: `components/Icon/preview.html`](../../components/Icon/preview.html)
- [Source: `icons.jsx`](../../components/src/icons.jsx)
- [Badges](badges.md)
- Product behaviour: `docs/features/ui/accessibility.md#status-colours-and-badges` (Runhold repo)
