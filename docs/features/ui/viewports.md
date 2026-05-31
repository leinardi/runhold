# Viewports and Responsive Design

[Feature index](../README.md) / [UI](README.md) / Viewports

DriftLock targets **full feature parity** across desktop, tablet, and smartphone. Every workflow — including dashboards, workload restart, logs,
terminal, maintenance jobs, and notification acknowledgement — must be reachable on a phone. Surfaces that cannot be rendered identically on a small
screen degrade to a sequential or single-pane equivalent; they are never disabled.

## Breakpoints

| Viewport | Width range | Default layout                                                                    |
|----------|-------------|-----------------------------------------------------------------------------------|
| Desktop  | ≥ 1280 px   | Full workbench: persistent sidebar, multi-pane drawers, dense tables.             |
| Tablet   | 768–1279 px | Sidebar collapses to icons; panels stack vertically below 1024 px; tables remain. |
| Mobile   | < 768 px    | Off-canvas hamburger nav; tables become card lists; panels become full sheets.    |

A secondary breakpoint at **1024 px** flips dense tables (Workloads list, Containers list, Activity log) to a card-list rendering with the same
column priority and sort/filter parity.

## Layout Reflow

### Sidebar

```text
desktop:  full sidebar with text labels (Dashboard, Workloads, …)
tablet:   icons-only rail with tooltip labels
mobile:   hidden; opened via hamburger button in top bar
```

### Workbench

The desktop workbench uses a header + action bar + multi-pane body. Reflow:

```text
desktop / wide tablet:
┌──────────────────────────────────────┐
│ header + action bar                  │
├──────────────┬───────────────────────┤
│ detail body  │ logs / terminal pane  │
└──────────────┴───────────────────────┘

narrow tablet / mobile:
┌──────────────────────────────────────┐
│ header + action bar (sticky)         │
├──────────────────────────────────────┤
│ detail body                          │
├──────────────────────────────────────┤
│ logs / terminal pane (full sheet)    │
└──────────────────────────────────────┘
```

Side drawers become full-height sheets below 1024 px. Bottom panels become full-screen sheets below 768 px and dismiss with a swipe-down gesture.

### Tables → Cards

Below 1024 px, list pages such as Workloads, Containers, Activity, and Nodes render as cards. Cards must:

- Lead with the same primary column (workload name, container name, node, event time).
- Preserve status badge visibility above the fold.
- Expose the same quick actions as the desktop row's `Actions` column, via a touch-friendly action drawer.

## Dense-Surface Notes

Surfaces that cannot trivially reflow need explicit mobile design:

- **Workload list:** card layout with status, image, update, primary action. Filters move into a bottom sheet.
- **Multi-replica terminal selector:** desktop dropdown becomes a full-screen list on mobile; user picks the replica, then enters terminal.
- **xterm.js terminal:** full-screen sheet on mobile; on-screen toolbar exposes `Esc`, `Tab`, `Ctrl`, arrow keys; pinch-to-zoom for font sizing.
- **Log viewer:** full-height sheet on mobile; filter chips pin to top; `Follow tail` toggle stays visible.
- **Audit log filters:** filter chips collapse into a bottom-sheet form on mobile.
- **Action bar:** desktop sticky bar becomes a fixed bottom action bar on mobile, with the primary safe action exposed and the rest in a menu.

## Touch Targets and Gestures

- Minimum touch target: **44 × 44 px** on mobile.
- Hover-only affordances must have a touch equivalent — typically a tap to reveal, or a swipe.
- Suggested gestures:
    - Swipe-left on a list row reveals quick actions.
    - Swipe-down from the top of a full-sheet panel dismisses it.
    - Long-press on a status badge opens its explanation tooltip (mobile substitute for hover).

## Dangerous-Action Preflight

The preflight panel defined in [Actions and edge cases](actions-and-edge-cases.md#dangerous-action-preflight) renders as a full-screen sheet on
mobile so the `Used by / Protected labels / Last seen used / What will happen / Whether action is blocked` content is never truncated. The
confirmation button stays pinned at the bottom of the sheet.

## Degradation Rule

When a surface cannot be reproduced identically on a phone (e.g. side-by-side terminal + log panes), it degrades to the same content rendered
sequentially or as separate full-screen sheets — never to a "desktop only" notice. Every action that exists on desktop must be reachable on mobile,
even if it takes one extra tap.

## Related

- [Navigation and layout](navigation.md)
- [Keyboard shortcuts](keyboard-shortcuts.md) (desktop/tablet keyboards; mobile uses gestures defined here)
- [Panels and overlays](panels-and-overlays.md)
- [Accessibility](accessibility.md)
