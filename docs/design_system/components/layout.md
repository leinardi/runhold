# Runhold Layout — Visual Contracts

Visual specification for the app shell, named layout grids, breakpoints, and
reflow rules. Behavioral rules (navigation items, attention counts, topbar
contract) live in [navigation.md](../../features/ui/navigation.md) and
[viewports.md](../../features/ui/viewports.md).

Prototype implementation:

- [`ui_kits/console/Shell.jsx`](../ui_kits/console/Shell.jsx) — `<Sidebar>`, `<Topbar>`
- [`ui_kits/console/App.jsx`](../ui_kits/console/App.jsx) — global shell, banners, routing
- [`ui_kits/console/console.css`](../ui_kits/console/console.css) — `.shell`, `.sidebar`,
  `.content`, `.detail-grid`, `.tbl.flip`, `.cardgrid`, and all grid helpers
- [`ui_kits/console/tables.css`](../ui_kits/console/tables.css) — the canonical `.tbl`
  data-table contract (density-aware cells, sortable headers, pager footer)

---

## App shell

The shell is a two-column CSS grid: a **236px fixed sidebar** and the main
content column.

```text
┌──────────────────────────────────────────────────────────────────┐
│ 236px sidebar   │ Top bar: health | search/palette | theme | user│
├─────────────────┼──────────────────────────────────────────────── │
│  [logo]         │ Agent-offline banner (when applicable)         │
│                 ├────────────────────────────────────────────────┤
│  Dashboard      │ Main content (.content — 24px padding)         │
│  Workloads      │                                                │
│  Containers     │ Resource list / detail / workbench             │
│  Resources      │                                                │
│  Nodes          │                                                │
│  Maintenance    │                                                │
│  Activity       │                                                │
│  Settings       │                                                │
│                 │                                                │
│  [kb hint]      │                                                │
└─────────────────┴────────────────────────────────────────────────┘
```

Sidebar contents (top → bottom):

1. Logo + wordmark — `Drift` in `--fg`, `Lock` in `--primary`, IBM Plex Sans 600.
2. Vertical nav list — 8 items, `role="navigation"`, labelled `Main`.
3. Keyboard shortcut hint pinned at bottom.

Topbar holds four elements: controller health indicator, search/palette trigger,
quick theme cycle, user chip. See [navigation.md — Top Bar](../../features/ui/navigation.md#top-bar).

The agent-offline banner renders **below** the topbar, full-width over the
content column. See [states.md — Agent offline](states.md#agent-offline).

Page content scrolls inside `.content` with **24px padding** on all sides (→
13px at ≤ 768 px).

## Named layout grids

| Grid | Desktop columns | At ≤ 1024 px |
| --- | --- | --- |
| `.detail-grid` | `1fr 320px` | Single column |
| `.settings-grid` | `232px 1fr` | Single column; left rail becomes a horizontally-wrapping row of buttons |
| `.nd-grid` (Node Detail summary tiles) | 4 columns | 2 columns |
| `.cardgrid` (Workloads, Containers) | `repeat(auto-fill, minmax(340px, 1fr))` | Breakpoint-free reflow |
| `.cardgrid.narrow` (Nodes) | `repeat(auto-fill, minmax(300px, 1fr))` | Breakpoint-free reflow |

`.detail-grid` is the canonical resource detail layout: left column (main) +
320px right sidebar. Used by Workload Detail, Node Detail, Container Detail,
and all future detail views. See
[philosophy.md — Resource Detail Pattern](../../features/ui/philosophy.md#resource-detail-pattern).

## Workload card (`.wcard`) anatomy

Card grid items replace table rows on the primary lists. `.wcard` layout:

```text
┌──────────────────────────────────────────────────┐
│  [icon tile]  Name                  [Type chip]  │
│               replicas · CPU sub-line            │
├──────────────────────────────────────────────────┤
│  [StatusBadge]  [stale?]  [ConditionBadge…]          │
├──────────────────────────────────────────────────┤
│  Image  ████████████████████  (monospace)        │
│  Update  [badge]                                 │
│  Node(s)  [chip][chip]                           │
├──────────────────────────────────────────────────┤
│  [Logs]  [Restart]  ⋯  [Refresh digest →]        │
└──────────────────────────────────────────────────┘
```

Token details: `--surface-2` background, `1px --border-subtle`, `--radius-lg`,
`--shadow-sm` at most. Hover: `--surface-3` background, cursor `pointer`, 1px
`--border-default`. No coloured left-border accent. No glow.

See [`preview/workload-card.html`](../preview/workload-card.html) for the spec
card and [`ui_kits/console/Workloads.jsx`](../ui_kits/console/Workloads.jsx) for the
prototype implementation.

## Tables (`.tbl`)

Hairline row separators (`1px --border-subtle`), tabular-num columns, sticky
`<thead>`, no zebra striping (calm), right-aligned numeric columns. The
canonical contract lives in `ui_kits/console/tables.css`; cell padding
consumes `--density-cell-padding-y`, and row hover/pointer is **opt-in** via
`.rowlink` so the affordance always matches behaviour.

Every `<td>` must carry a `data-label` attribute for the `.tbl.flip` mobile
pattern: it is what the reflowed card renders in place of the column header the
pattern hides. Two kinds of cell are exempt, because neither holds data about
the row — a cell that carries only the row's own affordances (a jump link, an
expand chevron), and a `colspan` cell (an empty state, an expanded detail
panel). An action column carries its label and the `.col-actions` class, which
groups the buttons to the right and suppresses the printed label.

### Sortable header (`.th-sort`)

The whole `th` content is one button; `aria-sort` lives on the `th`. Unsorted
columns keep a faint `arrow-up-down` glyph visible and strengthen it on
hover/focus; the active sort glyph is the only `--primary` element in the header. Cycle: unsorted →
ascending → descending → unsorted. Spec card: `preview/sortable-header.html`.

### Pagination (`.pager`)

Bounded result sets page with a mono tabular range label (`1–50 of 1,204`) +
prev/next `.iconact` controls. Log-style streams use `.pager.stream`: a
centered *Load older* ghost button grows the list (rows are never replaced),
loading shows the slim `.progress-top` bar — never a spinner — and the end of
the stream is an explicit `.pg-end` “Beginning of log” marker. Spec card:
`preview/pagination.html`.

### Timestamps (`.reltime` / `.tz-badge`)

`<RelTime>` (common.jsx) renders the relative form in mono with the absolute
form in `title=` and a machine-readable `<time datetime>`. A `.tz-badge`
(“UTC”) sits beside timestamp-dense toolbars. Spec card: `preview/reltime.html`.

## Tables → Cards (`.tbl.flip`)

Activates at ≤ 768 px for Resources tables, Maintenance recent runs, and
detail-view instance/task tables. At ≤ 768 px:

- `<thead>` hidden (accessible SR-only text).
- `<tbody>` and `<tr>` become `display: block`.
- Each `<td>` becomes a flex row; `data-label` renders as a `::before`
  pseudo-element, creating a stacked key:value card per row.

Card-grid views (Workloads, Containers, Nodes) do **not** use `.tbl.flip` —
they reflow naturally via CSS grid `auto-fill`.

## Breakpoints

Desktop is the implicit default (no media query). Two override breakpoints:

| Viewport | Trigger | Key changes |
| --- | --- | --- |
| Desktop | default | 236px sidebar, multi-column grids, dense tables |
| Tablet | ≤ 1024 px | Sidebar → 60px icon rail; `.detail-grid` / `.settings-grid` → single column; `.nd-grid` 4→2 cols |
| Mobile | ≤ 768 px | Sidebar → off-canvas drawer; `.tbl.flip` activates; modals → bottom sheets; padding → 13px |

Sidebar reflow:

- **Desktop:** 236px, logo, nav labels, keyboard hint.
- **Tablet (≤ 1024 px):** 60px icon rail; labels, wordmark, hint hidden; badge repositions to icon top-right.
- **Mobile (≤ 768 px):** off-canvas (`translateX(-100%)`); hamburger in topbar; nav items 44px tall with labels.

## Dangerous-action preflight

Confirmation modal rendered by
[`ui_kits/console/Overlays.jsx`](../ui_kits/console/Overlays.jsx) — `<ConfirmModal>`.

Visual contract:

- Modal on desktop: centred, max-width 480px, `--surface-2` bg, `--shadow-pop`,
  `--radius-xl` top corners.
- Mobile: bottom sheet (full width, top corners rounded at `--radius-xl`).
- Confirmation button stays pinned at the bottom of the sheet on mobile so it is
  never truncated.
- Contains: `Used by` / `Protected labels` / `Last seen used` / `What will
  happen` / `Whether action is blocked`.
- Destructive confirm button uses `--danger` token family.
- Every preflight includes an IaC-safety reassurance line:
  *"Runhold won't change your Compose files."*

See [actions-and-edge-cases.md](../../features/ui/actions-and-edge-cases.md#dangerous-action-preflight)
for the behavioral requirements.

## Corner radii

| Element | Radius token | px |
| --- | --- | --- |
| Buttons, inputs | `--radius-md` | 7 |
| Cards, panels | `--radius-lg` | 10 |
| Large containers, modals | `--radius-xl` | 14 |
| Pills, type chips, badges | `--radius-full` | 9999 |

## Shadows / elevation

Dark mode elevation reads primarily through **surface lightness steps**, not
shadows. Shadows accent elevated surfaces:

| Context | Token |
| --- | --- |
| Cards (dark mode) | `--shadow-sm` |
| Modals, menus | `--shadow-lg` |
| Popovers, command palette | `--shadow-pop` |

Light mode uses soft, low-alpha cool shadows; borders remain present.

## Transparency and blur

Used sparingly:

- Modal scrim: dark, ~55% black (defined in `colors_and_type.css`).
- Topbar: subtle `backdrop-filter: blur(12px)` on the sticky bar.
- Modal scrim also gets a subtle backdrop blur.
- Low-alpha tints for status backgrounds (badge soft-bg tokens).
- No frosted glass for decoration.

---

## Related

- [Token reference](../tokens.md)
- [Preview: `spacing-scale.html`](../preview/spacing-scale.html)
- [Preview: `radii.html`](../preview/radii.html)
- [Preview: `elevation.html`](../preview/elevation.html)
- [Preview: `card.css`](../preview/card.css)
- [Prototype: `console.css`](../ui_kits/console/console.css)
- [Navigation and layout](../../features/ui/navigation.md)
- [Viewports](../../features/ui/viewports.md)
- [Philosophy — Resource Detail Pattern](../../features/ui/philosophy.md#resource-detail-pattern)
