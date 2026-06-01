# Keyboard Shortcuts

[Feature index](../README.md) / [UI](README.md) / Keyboard Shortcuts

> **Canonical UI:** [`ui_kits/console/index.html`](../../design_system/ui_kits/console/index.html) → press `?` anywhere for the contextual overlay.
> Implemented in [`ui_kits/console/App.jsx`](../../design_system/ui_kits/console/App.jsx) — global keyboard handler.

---

DriftLock is an operations console for power users. Common navigation and contextual actions must be reachable from the keyboard so operators do not
need to leave the home row. Shortcuts are desktop and tablet (with attached keyboard) only; mobile uses the gestures defined in
[Viewports](viewports.md#touch-targets-and-gestures).

## Discoverability

Pressing `?` anywhere in the app opens a contextual overlay that lists every shortcut available in the current view. This is mandatory — shortcuts
that are not discoverable hurt new users. The overlay groups shortcuts by category and reflects the current row/detail context (e.g. when a workload
row is focused, the overlay shows `L` Logs, `T` Terminal, etc.).

## Conflict Rule

Shortcuts must never fire while a text input, textarea, code editor, or terminal pane is focused. Use the standard `Esc` to drop focus before
issuing a shortcut.

## Global Navigation

Use the Gmail-style `g` chord — press `g`, then the destination key, within 1 second.

| Chord | Destination |
|-------|-------------|
| `g d` | Dashboard   |
| `g w` | Workloads   |
| `g c` | Containers  |
| `g n` | Nodes       |
| `g r` | Resources   |
| `g m` | Maintenance |
| `g a` | Activity    |
| `g s` | Settings    |

## Search and Command Palette

| Key      | Action                                                                                                 |
|----------|--------------------------------------------------------------------------------------------------------|
| `Ctrl+K` | Open the command palette (also `Cmd+K` on macOS). See [Command palette and search](command-search.md). |
| `/`      | Focus the global search input.                                                                         |
| `?`      | Open the contextual shortcut overlay.                                                                  |

## List Navigation

| Key     | Action                               |
|---------|--------------------------------------|
| `j`     | Move focus to the next row.          |
| `k`     | Move focus to the previous row.      |
| `Enter` | Open the focused row's detail view.  |
| `Esc`   | Close drawer/panel; or back to list. |

## Row and Detail Actions

When a row or detail view is focused, these keys trigger the matching action-bar items defined in
[Actions and edge cases](actions-and-edge-cases.md#examples). The set surfaced depends on the resource type; the contextual overlay (`?`) lists
the actual bindings.

| Key | Action                                                                                                               |
|-----|----------------------------------------------------------------------------------------------------------------------|
| `L` | Logs                                                                                                                 |
| `T` | Terminal                                                                                                             |
| `I` | Inspect                                                                                                              |
| `R` | Restart                                                                                                              |
| `D` | Refresh digest                                                                                                       |
| `X` | Remove (preflight required — see [dangerous-action preflight](actions-and-edge-cases.md#dangerous-action-preflight)) |

## Pane Control

| Key   | Action                                                                                                                                  |
|-------|-----------------------------------------------------------------------------------------------------------------------------------------|
| `Esc` | Close the focused panel, drawer, or modal.                                                                                              |
| `F`   | Toggle the focused panel between expanded and full-screen — see [Panels and overlays](panels-and-overlays.md#progressive-panel-states). |
| `\`   | Toggle the sidebar between full and icons-only.                                                                                         |

## Related

- [Command palette and search](command-search.md)
- [Actions and edge cases](actions-and-edge-cases.md)
- [Panels and overlays](panels-and-overlays.md)
- [Viewports](viewports.md)
- [Accessibility](accessibility.md)
