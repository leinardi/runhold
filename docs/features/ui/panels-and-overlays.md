# Panels and Overlays

[Feature index](../README.md) / [UI](README.md) / Panels and Overlays

> **Canonical UI:** [`ui_kits/console/index.html`](../../design_system/ui_kits/console/index.html) → open Logs or Terminal from any workload; press
`Ctrl+K` for the command palette.
> Implemented in [`ui_kits/console/Overlays.jsx`](../../design_system/ui_kits/console/Overlays.jsx) —
> `<LogsDrawer>`, `<ConfirmModal>`, `<CommandPalette>`, `<Toasts>`.
>
> **Visual contracts:**
> preflight modal → [`components/layout.md`](../../design_system/components/layout.md#dangerous-action-preflight),
> states → [`components/states.md`](../../design_system/components/states.md),
> layout → [`components/layout.md`](../../design_system/components/layout.md).

---

Logs, terminal, and inspect should not feel like separate products. They should open from workload or container context as panels and overlays
that preserve the surrounding view.

## Contextual Availability

Logs and terminal must be available from every place a resource appears — list rows, detail headers, and the command palette. They must never
require navigating to an unrelated page. This is the rule that justifies the panel/overlay surfaces below.

When the controller is unreachable or an agent is offline, panels must render the relevant error state rather than silently failing. See
[Error, empty, and loading states — Connection lost and Agent offline](error-empty-loading-states.md#error) for the canonical rendering requirements.

## Progressive Panel States

Panels should escalate from inline to expanded to full-screen so the user can choose how much room they want without losing context.

```text
inline panel  →  expanded panel  →  full screen
```

`F` toggles between expanded and full-screen — see
[Keyboard shortcuts](keyboard-shortcuts.md#pane-control).

The user should never lose the originating context when opening logs or terminal — the originating workload/container is still represented in a
breadcrumb or header at the top of the panel.

## Side Drawer

Good for quick inspection:

```text
[Logs] opens a right-side drawer
[Terminal] opens a right-side drawer
```

On tablet (< 1024 px) the drawer becomes a full-height sheet that slides over the detail; on mobile (< 768 px) it is a full-screen sheet — see
[Viewports](viewports.md#workbench).

## Bottom Panel

Good for an operations-console feel where the detail and the log stream should both be visible:

```text
┌─────────────────────────────┐
│ workload detail             │
├─────────────────────────────┤
│ bottom panel: logs/terminal │
└─────────────────────────────┘
```

Below 768 px the bottom panel becomes a full-screen sheet, dismissable with a swipe-down gesture.

## Full-Screen Workspace

Best for serious log or terminal work:

```text
Open logs -> embedded panel
Expand -> full screen logs view
```

Full-screen workspaces still preserve the originating breadcrumb, so `Esc` returns the user to the source detail with their focus restored — see
[Accessibility](accessibility.md#focus-management).

## Inspect

Inspect opens inline as a tabbed view inside the side drawer (the only place [philosophy.md](philosophy.md#avoid-too-many-tabs) allows tabs):

```text
Pretty | Raw JSON | Diff
```

## Related

- [Logs observability](../observability/logs.md)
- [Terminal observability](../observability/terminal.md)
- [Actions and edge cases](actions-and-edge-cases.md)
- [Error, empty, and loading states](error-empty-loading-states.md)
- [Keyboard shortcuts](keyboard-shortcuts.md)
- [Viewports](viewports.md)
- [Accessibility](accessibility.md)
- [Layout visual contracts](../../design_system/components/layout.md)
