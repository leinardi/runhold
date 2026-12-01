# Runhold Layout — Visual Contracts

Visual specification for the app shell, named layout grids, breakpoints, and
reflow rules. Behavioral rules (navigation items, attention counts, topbar
contract) live in [navigation.md](../navigation.md) and
[viewports.md](../viewports.md).

Implementation:

- `web/src/layouts/` — `AppShell.vue`, `Sidebar.vue`, `Topbar.vue`, the banners
- `web/src/styles/tables.css` — the `.tbl` data-table contract (density-aware cells, sortable
  headers, pager footer); `web/src/styles/dialog.css` — the alert dialog

---

## App shell

The shell is a two-column CSS grid: a **236px fixed sidebar** and the main
content column.

```text
┌──────────────────────────────────────────────────────────────────┐
│ 236px sidebar   │ health | search/palette | refresh | theme | user│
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

1. Logo + wordmark — `Run` in `--fg`, `hold` in `--primary`, IBM Plex Sans 600.
2. Vertical nav list — 8 items, `role="navigation"`, labelled `Main`.
3. Keyboard shortcut hint pinned at bottom.

Topbar holds five elements: controller health indicator, search/palette trigger, refresh, quick
theme cycle, user chip. See [navigation.md — Top Bar](../navigation.md#top-bar).

The agent-offline banner renders **below** the topbar, full-width over the
content column. See [states.md — Agent offline](states.md#agent-offline).

Page content scrolls inside `.content` with **24px padding** on all sides (→
14px, `--space-3-5`, at ≤ 768 px).

## Runtime panel (`.rpanel`)

The logs / terminal / inspect / consumers surface is a **bottom dock inside the
content column**, not a side drawer: `.shell__body` wraps `.shell__page` (top
bar, banners and content) + `.rpanel`, and with a panel open `.shell__page`
scrolls instead of the document. It has no padding of its own, so the top bar and
the detail band stick to its top edge as they stick to the window's.

```text
┌─────────────────┬────────────────────────────────────────────────┐
│ 236px sidebar   │ Top bar (sticky; the detail band covers it)    │
│                 ├────────────────────────────────────────────────┤
│                 │ Banners + content — full width, scrolls, live  │
│                 ├═══════ drag handle (row-resize) ═══════════════┤
│                 │ .rpanel — header (tabs right) + tab body       │
└─────────────────┴────────────────────────────────────────────────┘
```

| Property | Value |
| --- | --- |
| Surface / border | `--surface-1`, 1px `--border-default` top |
| Default height | 380px (remembered per session) |
| Min panel / min page above | 200px / 240px |
| Auto full screen below | 440px of workspace height, always ≤ 768px |
| Full screen | `position: fixed; inset: 0`, `--z-overlay` |
| Scrim | none — it pushes, it does not cover |

The handle is the 11px strip straddling the top edge: a 3px `--primary` rule on
hover/drag, a 36px `--border-strong` grip at rest. `.drawer-h` is a
`container-type: inline-size` header — title/sub-line ellipsize, and the reason
chip, sub-line and lead icon drop out in that order as the panel narrows, so the
controls cluster never leaves the edge. Behavioral spec:
[panels-and-overlays.md](../panels-and-overlays.md#runtime-panel-bottom-dock).

## Named layout grids

| Grid | Desktop columns | At ≤ 1024 px |
| --- | --- | --- |
| `.wd-grid` (Workload, Container and Job Detail) | 12 columns; each section spans some | Single column |
| `.detail-grid` (Node Detail) | `1fr 320px` | Single column |
| `.settings-grid` | `232px 1fr` | Single column; left rail becomes a horizontally-wrapping row of buttons |
| `.nd-grid` (Node Detail summary tiles) | 5 columns | 2 columns |
| `.cardgrid` (Workloads, Containers, Nodes) | `repeat(auto-fill, minmax(min(340px, 100%), 1fr))` | Breakpoint-free reflow |

`.wd-grid` is the canonical resource detail layout: a 12-column grid of titled
sections. Node Detail keeps `.detail-grid`, a main column and a 320px right
sidebar. See
[philosophy.md — Resource Detail Pattern](../philosophy.md#resource-detail-pattern).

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
no shadow at rest. Hover: `--surface-1` background, cursor `pointer`, 1px
`--border-default`, `--shadow-sm`. No coloured left-border accent. No glow.

The workload name is the primary identifier: the project before it is recessive, and
is cut before the name is. A card's position in the grid agrees with the badges it
shows ([workloads.md § Attention tiers](../workloads.md#attention-tiers)).

## Tables (`.tbl`)

Hairline row separators (`1px --border-subtle`), tabular-num columns, sticky
`<thead>`, no zebra striping (calm), right-aligned numeric columns. The
implementation is `web/src/styles/tables.css`; cell padding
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
ascending → descending → unsorted.

### Pagination (`.pager`)

Bounded result sets page with a mono tabular range label (`1–50 of 1,204`) +
prev/next `.iconact` controls. Log-style streams use `.pager.stream`: a
centered *Load older* ghost button grows the list (rows are never replaced),
loading shows the slim `.progress-top` bar — never a spinner — and the end of
the stream is an explicit `.pg-end` “Beginning of log” marker.

### Timestamps (`.reltime` / `.tz-badge`)

`RelTime` renders the relative form in mono with the absolute form, in the
viewer's zone, in `title=` and a machine-readable `<time datetime>`. It is the one
implementation of that pair. A `.tz-badge` (“UTC”) sits beside timestamps that are UTC
at their source: the log toolbar. See
[Timestamp precision rules](../activity-settings.md#timestamp-precision-rules).

### Disabled action tooltips in a table

In a right-hand Actions column the reason tooltip anchors to the control's right edge
and opens leftward (`.tip-end`). Centred, it would overshoot the table's scroll
container and add an empty horizontal scroll.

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
| Tablet | ≤ 1024 px | Sidebar → 60px icon rail; `.wd-grid` / `.detail-grid` / `.settings-grid` → single column; `.nd-grid` 5→2 cols |
| Mobile | ≤ 768 px | Sidebar → off-canvas drawer; `.tbl.flip` activates; modals → bottom sheets; padding → 14px |

Sidebar reflow:

- **Desktop:** 236px, logo, nav labels, keyboard hint.
- **Tablet (≤ 1024 px):** 60px icon rail; labels, wordmark, hint hidden; badge repositions to icon
  top-right.
- **Mobile (≤ 768 px):** off-canvas (`translateX(-100%)`); hamburger in topbar; nav items 44px tall
  with labels.

## Alert dialogs

Every confirmation is ONE component — `ConfirmDialog` in `web/src/components/confirm/`, styled by
`web/src/styles/dialog.css`. Pick the variant by consequence, never by where the button sits. Ask
in order: does it touch running state? is anything lost? is the effect one line or several facts?

| Variant | Config | Use when | Actions |
| --- | --- | --- | --- |
| 1 · Confirm | `kind:"primary"` | Recreates runtime state; nothing lost | Restart (workload, container), Run job now |
| 2 · Review preflight | `kind:"primary", preflight` (+ `diff`) | Replaces running bits on the recommended path | Refresh digest |
| 3 · Destructive confirm | `kind:"danger"` | Irreversible Runhold-side deletion, nothing running touched | None today: a job is file-defined, so nothing deletes it |
| 4 · Destructive preflight | `kind:"danger", preflight` | Removes, replaces or halts runtime state | Remove (workload, container, network, volume, config, secret), Stop, Run prune, Force refresh |
| 5 · Consequence list | `kind:"danger", steps, note, wide` | Withdraws trust / ends a session — effect is several facts | Revoke agent credential, End terminal session (Settings, runtime panel) |
| 4b · Blocked | + `blocked:{reason, remedy}` [+ `override:{label, detail}`] | Preflight verdict is Yes | Remove an unused protected volume (`pg_backup_2025`) |
| Discouraged | + `note, noteKind:"warn"` | Allowed but rarely right | Swarm task Restart / Stop / Remove |

Slot order (never reordered; all but header, scope and footer optional):
header (`.mh`: verb icon · question title · body) → preflight (`Used by` / `Protected labels` /
`Last seen used` / [diff] / `What will happen` / `Blocked?` / [override]) → steps → note →
scope strip → footer ([hint] · Cancel · confirm).

Visual contract:

- Desktop: centred, 452px (`.wide` 540px), `--surface-2`, `--shadow-pop`, `--radius-xl`;
  scrolls internally past `100vh − --space-8` with the footer sticky.
- Phone (≤ 768 px): bottom sheet, full width, top corners `--radius-xl`, preflight rows stack,
  footer pinned with full-width buttons so the confirm is never truncated.
- Danger tone: `role="alertdialog"`, `--danger` icon tile, `danger-solid` confirm, **initial focus
  on Cancel**. Primary tone: `role="dialog"`, focus on the confirm.
- Blocked: verdict row in `--danger-bg` / `--danger-fg` with a remedy line; confirm stays focusable
  (`aria-disabled`) and `.mf-hint` says why. An override is an explicit, audited checkbox inside
  the preflight — ticking it flips the verdict to "Overridden". The override lifts a protect
  label only: a hard block (removal unsupported, safety unknown) is never overridable, so a dialog
  carrying one offers no override at all, protected or not. A decided "in use" never reaches the
  dialog — it blocks at the button tooltip.
- Dismissal: a scrim click cancels, for every variant, and Esc belongs to the dialog — it cancels
  the dialog and reaches nothing behind it (the runtime panel, page shortcuts).

Copy rules:

- Title is a question — `Verb object?`. Never "Are you sure?".
- Header icon is the verb glyph and the confirm button repeats it (Remove = `trash-2`, never a
  generic alert triangle). Confirm label repeats the title's verb — never OK / Yes / Confirm.
- Scope strip is always present and uses the canonical line for its target:
  *"Runtime action — Runhold won't change your Compose files or IaC."* ·
  a Swarm service's *"Runtime action — Runhold won't change your service definitions, stack files
  or IaC."* · *"Runhold-side change — your Compose files, IaC and running workloads are not
  touched."* A standalone container's action says instead that nothing declares it, so there is
  no IaC to change.
  Action-specific context (policy untouched, workloads skipped) goes in the note.
- A "discouraged" steer lives in the warn note, not the body; the body stays factual.

See
[actions-and-edge-cases.md](../actions-and-edge-cases.md#dangerous-action-preflight)
for the behavioral requirements.

## Corner radii

| Element | Radius token | px |
| --- | --- | --- |
| Buttons, inputs | `--radius-md` | 7 |
| Cards, panels | `--radius-lg` | 10 |
| Large containers, modals | `--radius-xl` | 14 |
| Type chips, release badges | `--radius-xs` | 3 |
| Pills and every other badge | `--radius-full` | 9999 |

## Shadows / elevation

Dark mode elevation reads primarily through **surface lightness steps**, not
shadows. Shadows accent elevated surfaces:

| Context | Token |
| --- | --- |
| Cards, on hover | `--shadow-sm` |
| Toasts, reason tooltips | `--shadow-md` |
| Modals, menus, popovers, command palette | `--shadow-pop` |

Light mode uses soft, low-alpha cool shadows; borders remain present.

## Transparency and blur

Used sparingly:

- Modal scrim: dark, ~55% black (`--scrim`).
- Topbar and sticky detail band: subtle `backdrop-filter: blur(8px)`.
- Modal scrim also gets a subtle backdrop blur.
- Low-alpha tints for status backgrounds (badge soft-bg tokens).
- No frosted glass for decoration.

---

## Related

- [Token reference](tokens.md)
- [Foundations](foundations.md)
- [Navigation and layout](../navigation.md)
- [Viewports](../viewports.md)
- [Philosophy — Resource Detail Pattern](../philosophy.md#resource-detail-pattern)
