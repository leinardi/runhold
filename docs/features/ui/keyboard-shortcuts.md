# Keyboard Shortcuts

[Feature index](../README.md) / [UI](README.md) / Keyboard Shortcuts

> **Canonical UI:** [`ui_kits/console/index.html`](../../design_system/ui_kits/console/index.html) →
> press `?` anywhere for the contextual overlay. Implemented in
> [`ui_kits/console/App.jsx`](../../design_system/ui_kits/console/App.jsx) — global keyboard
> handler.

---

Runhold is an operations console for power users. Common navigation and contextual actions must be
reachable from the keyboard so operators do not need to leave the home row. Shortcuts are desktop
and tablet (with attached keyboard) only; mobile uses the gestures defined in
[Viewports](viewports.md#touch-targets-and-gestures).

## Discoverability

Pressing `?` anywhere in the app opens a contextual overlay that lists every shortcut available in
the current view. This is mandatory — shortcuts that are not discoverable hurt new users. The
overlay groups shortcuts by category and reflects the current row/detail context (e.g. when a
workload row is focused, the overlay shows `L` Logs, `T` Terminal, etc.).

## Conflict Rule

Shortcuts must never fire while a text input, textarea, code editor, or terminal pane is focused.
`Esc` in a search field takes two steps: in a field with text it clears the search and keeps focus;
in an empty field it leaves the field, so `j`/`k` and the action letters reach the list again.
Neither press also gives up the list's focused row.

Two further cases follow from the same principle — a shortcut may not take a key its target already
owns:

- **While a dialog, drawer or overlay is open**, the contextual keys (`j`/`k`/`Enter`/`Esc`, the
  letter actions, `F`) reach only that dialog. The surface behind it does not move, open, or act —
  an `x` read off the shortcut overlay must not open a removal preflight the operator cannot see.
  The global keys stop there too: Ctrl/Cmd+K opens no palette over it, `\` does not fold the
  sidebar under it, and the `g` chord does not navigate the page behind it.
- **`Enter` belongs to whatever is focused.** With a button, link, tab or menu item focused, `Enter`
  activates it; only when focus is on the row itself (or nowhere in particular) does `Enter` open
  the focused row.

- **`Esc` in an alert dialog belongs to the dialog.** It cancels the dialog and reaches nothing
  behind it: the dialog takes the key before any other handler sees it, so one press never also
  steps the runtime panel down or gives up row focus.

The `?` overlay is sampled the moment before it opens, so it lists what a key would have reached:
with a drawer or a confirmation already on screen it shows that surface's keys, not the page's. It
is a dialog of its own, on top of that surface: it takes focus and holds it, the first `Esc` closes
it and nothing under it, and focus goes back to where it was when `?` was pressed.

## Global Navigation

Use the Gmail-style `g` chord — press `g`, then the destination key, within 1 second.

| Chord | Destination |
| --- | --- |
| `g d` | Dashboard |
| `g w` | Workloads |
| `g c` | Containers |
| `g n` | Nodes |
| `g r` | Resources |
| `g m` | Maintenance |
| `g a` | Activity |
| `g s` | Settings |

## Search and Command Palette

| Key | Action |
| --- | --- |
| `Ctrl+K` | Open the command palette (also `Cmd+K` on macOS). See [Command palette and search](command-search.md). |
| `/` | Focus the search input of the surface in view. On a page with no search field it opens the command palette instead — the console has no separate always-present search box (`ui_kits/console/App.jsx` binds `/` straight to the palette), and the palette is the other place an operator types to find something. Either way the key lands the cursor somewhere. |
| `?` | Open the contextual shortcut overlay. |

## List Navigation

| Key | Action |
| --- | --- |
| `j` | Move focus to the next row. |
| `k` | Move focus to the previous row. |
| `Enter` | Open the focused row's detail view. On Resources only an Images row responds, by expanding; the `?` overlay lists `Enter` only where it does something, with what it does. |
| `Esc` | Close the runtime panel (full screen → docked → closed); or back to list — leaving the focused row. Each panel, drawer and dialog dismisses itself on `Esc`; the global handler only gives up row focus, and it is inert while any dialog is open, so one keypress never closes two things. |

## Row and Detail Actions

When a row or detail view is focused, these keys trigger the matching action-bar items defined in
[Actions and edge cases](actions-and-edge-cases.md#examples). The set surfaced depends on the
resource type; the contextual overlay (`?`) lists the actual bindings.

| Key | Action |
| --- | --- |
| `L` | Logs |
| `T` | Terminal |
| `I` | Inspect |
| `R` | Restart |
| `D` | Refresh digest |
| `X` | Remove (preflight required — see [dangerous-action preflight](actions-and-edge-cases.md#dangerous-action-preflight)) |

On a list page the letters act on the row `j`/`k` focused — a workload or a container card. Each
goes where the command palette's command for it goes: the row's detail page, with the runtime panel
(`L`, `T`, `I`) or the confirmation (`R`, `X`) already open, so a keystroke never restarts or
removes anything by itself. `D` is a detail-page action and has no row binding. A letter the row's
action gate blocks — agent offline, viewer role, a rollout in flight, or a Compose or standalone
workload with several containers, whose actions belong to its instance rows — stays bound and
answers with that reason as a toast, because the row it applies to changes with every `j`/`k`. A
detail page leaves a blocked letter out instead.

## Pane Control

| Key | Action |
| --- | --- |
| `Esc` | Step back down the panel ladder: full screen → docked → closed. Closes the focused drawer or modal outright. When full screen was forced (workspace under 440px tall, or a phone) one press closes the panel. |
| `F` | Toggle the runtime panel between docked and full screen; inert while full screen is forced — see [Panels and overlays](panels-and-overlays.md#progressive-panel-states). |
| `\` | Toggle the sidebar between full and icons-only. |

## Related

- [Command palette and search](command-search.md)
- [Actions and edge cases](actions-and-edge-cases.md)
- [Panels and overlays](panels-and-overlays.md)
- [Viewports](viewports.md)
- [Accessibility](accessibility.md)
