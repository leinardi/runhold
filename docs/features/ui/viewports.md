# Viewports and Responsive Design

[Feature index](../README.md) / [UI](README.md) / Viewports

> **Canonical UI:** [`ui_kits/console/index.html`](../../design_system/ui_kits/console/index.html) —
> resize the browser window to see sidebar collapse and card reflow.
>
> **Visual contracts:** layout grids, breakpoints, card/table anatomy →
> [`docs/design_system/components/layout.md`](../../design_system/components/layout.md).

---

Runhold targets **full feature parity** across desktop, tablet, and smartphone. Every workflow —
including dashboards, workload restart, logs, terminal, maintenance jobs, and notification
acknowledgement — must be reachable on a phone. Surfaces that cannot be rendered identically on a
small screen degrade to a sequential or single-pane equivalent; they are never disabled.

## Breakpoints

Desktop is the implicit default (no media query). Two override breakpoints drive all reflow:

| Viewport | Trigger | Reflow rule |
| --- | --- | --- |
| Desktop | default (no query) | Full shell: 236px sidebar, multi-column grids, dense tables. |
| Tablet | `≤ 1024 px` | Sidebar collapses to 60px icon rail; `detail-grid` and `settings-grid` go single-column; `nd-grid` 4→2 columns; the runtime panel stays a bottom dock, clamped so 240px of page remains. |
| Mobile | `≤ 768 px` | Sidebar becomes off-canvas drawer (hamburger in topbar); `.tbl.flip` activates; activity rows 7-col→2-col; modals become bottom sheets. |

## Layout Reflow

### Sidebar

```text
desktop:
  236px sidebar with logo, nav labels, and keyboard shortcut hint

tablet (≤ 1024 px):
  collapses from 236px to 60px icon rail
  wordmark, nav labels, and keyboard hint hidden
  icons centred; count badge repositions to icon top-right corner

mobile (≤ 768 px):
  off-canvas modal drawer, not rendered until opened
  hamburger button appears in topbar (aria-expanded, Open/Close label)
  scrim covers the page below the topbar when open
  Close button in the drawer; Esc, the scrim or a navigation close it
  nav items are 44px tall and show labels again
```

### Workbench

```text
desktop / tablet (workspace ≥ 440px tall):
┌──────────────────────────────────────┐
│ top bar + banners (pinned)           │
├──────────────────────────────────────┤
│ detail body (scrolls, full width)    │
├──────────────────────────────────────┤
│ logs / terminal panel (bottom dock)  │
└──────────────────────────────────────┘

workspace < 440px tall, or phone (≤ 768 px):
┌──────────────────────────────────────┐
│ logs / terminal panel (full screen)  │
└──────────────────────────────────────┘
```

The runtime panel docks at the **bottom of the workspace at every width** and pushes the page above
it — it never becomes a side drawer and never covers the page. It goes full screen automatically
when the workspace cannot seat a 200px panel plus 240px of page, and always on a smartphone (≤ 768
px) — see [Panels and overlays](panels-and-overlays.md#runtime-panel-bottom-dock).

### Tables → Cards

Card grids (Workloads, Containers, Nodes) use `repeat(auto-fill, minmax(min(340px, 100%), 1fr))` — a
breakpoint-free reflow. On a wide desktop this gives 3–4 columns; on tablet 2; on phone 1, all
without any media query on the grid itself.

The `.tbl.flip` pattern activates at ≤ 768 px and applies to Resources tables, Maintenance recent
runs, and detail-view instance/task tables — but **not** to card-grid views (Workloads, Containers,
Nodes), which reflow naturally.

Visual contract for `.tbl.flip`:
[`docs/design_system/components/layout.md`](../../design_system/components/layout.md#tables--cards-tblflip).

Every `<td>` in a flipping table carries a `data-label`, which is what the reflowed card renders in
place of the column header the pattern hides — see `layout.md` for the two exemptions and for how an
action column is marked.

## Detail and Settings Grids

Named layout grids used throughout the kit:

| Grid | Desktop columns | At ≤ 1024 px |
| --- | --- | --- |
| `.detail-grid` | `1fr 320px` | Single column (`!important` override of any inline width). |
| `.settings-grid` | `232px 1fr` | Single column; the settings left rail becomes a horizontally wrapping row of buttons. |
| `.nd-grid` (Node Detail summary tiles) | 4 columns | 2 columns. |

`.detail-grid` is used by Workload Detail and Node Detail. See [UX Philosophy — Resource Detail
Pattern](philosophy.md#resource-detail-pattern) for the canonical layout description.

## Dense-Surface Notes

Surfaces that cannot trivially reflow need explicit mobile design:

- **Workload list:** card layout with status, image, update, primary action. Filters move into a
  bottom sheet.
- **Topbar search:** collapses to icon-only at ≤ 768 px (label text hidden). User chip hides name
  and role text.
- **Content padding:** 24px → 14px (`--space-3-5`) at ≤ 768 px, the same token the detail band's
  negative margins pull back by, so the band meets both edges. Page header stacks vertically
  (`flex-direction: column`). H1 shrinks to 21px.
- **Activity rows:** drop 7-column grid for a 2-column layout (icon | stacked text) at ≤ 768 px.
  Jump button hidden.
- **Maintenance job rows:** wrap at ≤ 768 px; result line and action toolbar each go full-width on
  their own lines.
- **Resources tab strip:** `overflow-x: auto` with `flex-wrap: nowrap` at ≤ 768 px so all tabs
  scroll horizontally.
- **Runtime panel:** always full screen at ≤ 768 px (resize and the full-screen toggle are disabled,
  with the reason in the header). The command palette becomes a full-height sheet (100vw, no
  border-radius on sides). The sheet drops its keyboard hints (`esc`, `↑↓ navigate`, `↵ select`)
  and keeps the destructive-command note; since it covers the backdrop, a 44 px Close button
  dismisses it, which matters most when a query matches nothing.
- **Modals:** anchor to the bottom of the screen (bottom sheet pattern, top corners rounded) at ≤
  768 px. Alert dialogs follow the rule in [Dangerous-Action Preflight](#dangerous-action-preflight)
  below.
- **Multi-replica terminal selector:** desktop dropdown becomes a full-screen list on mobile; user
  picks the replica, then enters terminal.
- **xterm.js terminal:** full-screen sheet on mobile; on-screen toolbar exposes `Esc`, `Tab`,
  `Ctrl`, arrow keys; pinch-to-zoom for font sizing.
- **Log viewer:** full-height sheet on mobile; filter chips pin to top; `Follow tail` toggle stays
  visible.
- **Audit log filters:** filter chips collapse into a bottom-sheet form on mobile.
- **Action bar:** desktop sticky bar becomes a fixed bottom action bar on mobile, with the primary
  safe action exposed and the rest in a menu. An action chosen from that menu closes it before the
  confirmation or panel it opens, including an item of the page's own overflow menu inside it, so
  nothing it opens sits under the menu.

Implemented at ≤ 768 px in `components/detail/DetailActionBar.vue` (fixed bottom bar, primary safe
action plus an overflow sheet), `components/FilterSheet.vue` (filters behind a "Filters (n)"
button), `components/TerminalSession.vue` (the on-screen key row) and `components/RuntimePanel.vue`
(the replica picker as a full-screen list, and the always-full-screen rule). All four read the same
breakpoint through `composables/useMediaQuery.ts` rather than restating it.

## Touch Targets and Gestures

- Minimum touch target: **44 × 44 px** on mobile. A control that is a box (a button, a chip, a tab,
  a menu item, a search field) grows to it. A control set in a line of text (a copyable ID, an
  inline link, a disclosure) keeps its look and takes the taps on an invisible 44 px box centred on
  it, unless the cell it sits in clips its overflow, where it grows instead.
- Hover-only affordances must have a touch equivalent — typically a tap to reveal, or a swipe.
- Suggested gestures:
  - Swipe-left on a list row reveals quick actions. **Not implemented.** A card's actions are
      already on the card, and a hidden gesture that removes a workload is not one to add before
      there is a reason to.
  - Swipe-down from the top of a full-sheet panel dismisses it — `composables/useSwipeDismiss.ts`,
      on the header rather than the body, since the content of a sheet scrolls.
  - Long-press on a status badge opens its explanation tooltip (mobile substitute for hover) —
      `composables/useLongPress.ts`, on the two pills whose whole point is the explanation they
      carry: `UpdateBadge` and `SafeToRemoveCell`.

## Dangerous-Action Preflight

Every alert dialog, the preflight panel defined in [Actions and edge
cases](actions-and-edge-cases.md#dangerous-action-preflight) included, becomes a bottom sheet at ≤
768 px: full width, anchored to the bottom of the screen, top corners rounded. The preflight rows
stack (label above value) so the
`Used by / Protected labels / Last seen used / What will happen / Blocked?` content is never
truncated. A sheet taller than the screen scrolls inside itself, and its footer stays pinned at the
bottom with full-width buttons, so the confirm label is never cut and the reason a blocked confirm
gives stays visible above the buttons.

Visual contract for the preflight modal:
[`docs/design_system/components/layout.md`](../../design_system/components/layout.md#alert-dialogs).

## Degradation Rule

When a surface cannot be reproduced identically on a phone (e.g. side-by-side terminal + log panes),
it degrades to the same content rendered sequentially or as separate full-screen sheets — never to a
"desktop only" notice. Every action that exists on desktop must be reachable on mobile, even if it
takes one extra tap.

## Related

- [Navigation and layout](navigation.md)
- [Keyboard shortcuts](keyboard-shortcuts.md) (desktop/tablet keyboards; mobile uses gestures
  defined here)
- [Panels and overlays](panels-and-overlays.md)
- [Accessibility](accessibility.md)
- [Layout visual contracts](../../design_system/components/layout.md)
