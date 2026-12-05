# Runhold Iconography — Visual Contracts

The icon system, the glyph set, the status dots and the brand mark are the design snapshot's
[iconography.md](../../../design_system/docs/components/iconography.md) and its README's
[Iconography](../../../design_system/README.md#iconography) and
[Logo](../../../design_system/README.md#logo) ([foundations.md](foundations.md)). This page keeps
what the spec owns.

---

## Icon system

The snapshot's [Icon system](../../../design_system/docs/components/iconography.md#icon-system). The
package is `@lucide/vue`.

## Common glyph table

The snapshot's [Common glyph
table](../../../design_system/docs/components/iconography.md#common-glyph-table).

## Status dots

The snapshot's [Status dots](../../../design_system/docs/components/iconography.md#status-dots).
Colour is **never the only signal** — a label always accompanies the dot. See [badges.md — Agent
status pill](badges.md#agent-status-pill) for the Online/Degraded/Offline rendering contract.

## Logo and brand mark

The snapshot's [Logo and brand
mark](../../../design_system/docs/components/iconography.md#logo-and-brand-mark). The app ships the
colour mark as `web/src/assets/logomark.svg` and the tab icon as `web/public/favicon.svg`; the
console uses no monochrome mark, so none ships.

## Typography as data iconography

Machine-truthful information is monospace, with tabular numerals where numbers align: the snapshot's
[Typography as data
iconography](../../../design_system/docs/components/iconography.md#typography-as-data-iconography).

- Digests truncated with a copy affordance, always the same way — the first 9 and the last 4
  characters, `sha256:9f2a1c7b0…e4a0` — never silently hidden. Copying gives the full value.
- Relative time in UI (`4m ago`), absolute time on hover, in the viewer's own zone and naming it.
  UTC appears only where the source is UTC, such as log lines, and is marked `UTC`. See
  [Timestamp precision rules](../activity-settings.md#timestamp-precision-rules).

---

## Related

- [Token reference](tokens.md)
- [Badges](badges.md)
- [Accessibility — Status Colours and
  Badges](../accessibility.md#status-colours-and-badges)
