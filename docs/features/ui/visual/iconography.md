# Runhold Iconography — Visual Contracts

Visual specification for icon usage, the glyph set, status dots, and brand
mark. No behavioural content lives here.

---

## Icon system

**[Lucide](https://lucide.dev)** — ~1.75px stroke, rounded joins, geometric.
Calm and technical; a natural match for the control-room aesthetic.

- **Stroke, not fill.** Icons are outline glyphs. Filled shapes are reserved for
  tiny status dots and the logo's runtime object.
- **Colour:** `currentColor` — icons inherit their context's text colour.
- **Sizes:** 16 / 18 / 20 px. Use 16px for table cells, 18px
  for action bars, 20px for empty-state illustrations. A badge's glyph is 11–13px, the
  size [badges.md](badges.md) gives it. A small (`.sm`, 28px) button
  draws a 13–14px icon, sized to its caption text, so the button keeps its height
  and width.
- **Stroke width:** `stroke-width="1.75"`, which a button sets on its own glyph. The stale
  marker's 11px glyph is drawn at 2 and an empty section's large glyph at 1.5; a component that
  sets no width draws at Lucide's default of 2.
- **No emoji. No Unicode pictographs as UI icons.** Unicode is permitted only in
  monospace data contexts (`→`, `·`, `…`) as typographic punctuation.

The package is `@lucide/vue`.

## Common glyph table

| Glyph name | Usage |
| --- | --- |
| `server` | Nodes |
| `boxes` | Services / workloads overview |
| `container` | Containers |
| `network` | Resources |
| `terminal-square` | Terminal / exec session |
| `scroll-text` | Logs |
| `git-compare` | Digest comparison, `image-digest-drift` badge |
| `refresh-cw` | Image digest refresh action |
| `shield-check` | Safe / locked state, IaC-safety callout |
| `lock` | Pinned / immutable |
| `calendar-clock` | Maintenance nav, scheduled maintenance |
| `history` | Activity nav, audit log, update history |
| `trash-2` | Prune / remove |
| `circle-dot` | Live / online state |
| `triangle-alert` | Drift / warn condition |
| `circle-check` | Synced / healthy |
| `circle-x` | Failed / unreachable |
| `arrow-up-circle` | New release available |
| `copy` | Copy digest / ID affordance |
| `settings` | Settings nav |
| `layout-dashboard` | Dashboard nav |
| `search` | Search / command palette trigger |
| `monitor` | System theme setting |
| `sun` | Light theme setting |
| `moon` | Dark theme setting |
| `chevron-right` | Row navigation affordance (`›`) |
| `info` | Info banner / tooltip trigger |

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

Geometric mark — **Rails**: a solid runtime object (rounded square) held between two open
brackets, with a live runtime line passing through.

- `web/src/assets/logomark.svg` — colour version (teal object, slate rails + line).
- A monochrome version draws the whole mark in `currentColor`, so it works on any surface. The
  console does not use it, so no file ships.
- `web/public/favicon.svg` — tab icon; bolder rails hugging a larger object, line dropped for
  16px legibility.

Wordmark: *Run* in `--fg`, *hold* in `--primary`, IBM Plex Sans 600 — one word, subtle two-tone
split.

The mark embodies the product promise: the brackets are safe operational **boundaries**, the centre
block is a **runtime object** (service, container, node…), and the line is **live runtime flow**
continuing past the rails. The brackets are *open*, not closed — restraint, not locking: no
padlock, shield, hexagon or nautical imagery. The object
uses a filled shape (with the tiny status dots, the only filled marks in the system).

## Typography as data iconography

**IBM Plex Mono** carries machine-truthful information — digests, IDs, image
refs, counts, metrics, timestamps, terminals, logs. Mono is core brand texture,
not just code formatting.

Key conventions:

- Digests truncated with a copy affordance, always the same way — the first 9 and the last 4
  characters, `sha256:9f2a1c7b0…e4a0` — never silently hidden. Copying gives the full value.
- Tabular numerals everywhere numbers align (`font-variant-numeric: tabular-nums`).
- Relative time in UI (`4m ago`), absolute time on hover, in the viewer's own zone and naming it.
  UTC appears only where the source is UTC, such as log lines, and is marked `UTC`. See
  [Timestamp precision rules](../activity-settings.md#timestamp-precision-rules).

---

## Related

- [Token reference](tokens.md)
- [Badges](badges.md)
- [Accessibility — Status Colours and
  Badges](../accessibility.md#status-colours-and-badges)
