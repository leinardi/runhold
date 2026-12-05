# Runhold Layout — Visual Contracts

The app shell, the runtime panel's look, the named grids, the card anatomy, tables, breakpoints,
radii, elevation and blur are the design snapshot's
[layout.md](../../../design_system/docs/components/layout.md) ([foundations.md](foundations.md)).
This page keeps what the spec owns. Behavioral rules (navigation items, attention counts, topbar
contract) live in [navigation.md](../navigation.md) and [viewports.md](../viewports.md).

Implementation:

- `web/src/layouts/` — `AppShell.vue`, `Sidebar.vue`, `Topbar.vue`, the banners
- `web/src/styles/tables.css` — the `.tbl` data-table contract (density-aware cells, sortable
  headers, pager footer); `web/src/styles/dialog.css` — the alert dialog

---

## App shell

The snapshot's [App shell](../../../design_system/docs/components/layout.md#app-shell).

- The vertical nav list has 8 items, `role="navigation"`, labelled `Main`.
- The topbar holds five elements: controller health indicator, search/palette trigger, refresh,
  quick theme cycle, user chip. See [navigation.md — Top Bar](../navigation.md#top-bar).
- The agent-offline banner: [states.md — Agent offline](states.md#agent-offline).

## Runtime panel (`.rpanel`)

The snapshot's [Runtime
panel](../../../design_system/docs/components/layout.md#runtime-panel-rpanel). Its geometry is
behaviour: a 380px default height remembered per session, a 200px minimum panel with 240px of page
above it, and full screen below 440px of workspace height and always at ≤ 768 px. Behavioral spec:
[panels-and-overlays.md](../panels-and-overlays.md#runtime-panel-bottom-dock).

## Named layout grids

The snapshot's [Named layout
grids](../../../design_system/docs/components/layout.md#named-layout-grids). See [philosophy.md —
Resource Detail Pattern](../philosophy.md#resource-detail-pattern).

## Workload card (`.wcard`) anatomy

The snapshot's [Workload card
anatomy](../../../design_system/docs/components/layout.md#workload-card-wcard-anatomy).

The workload name is the primary identifier: the project before it is recessive, and is cut before
the name is. A card's position in the grid agrees with the badges it shows
([workloads.md § Attention tiers](../workloads.md#attention-tiers)).

## Tables (`.tbl`)

The snapshot's [Tables](../../../design_system/docs/components/layout.md#tables-tbl). Row hover and
pointer are **opt-in** via `.rowlink`, so the affordance always matches behaviour.

Every `<td>` must carry a `data-label` attribute for the `.tbl.flip` mobile pattern: it is what the
reflowed card renders in place of the column header the pattern hides. Two kinds of cell are exempt,
because neither holds data about the row — a cell that carries only the row's own affordances (a
jump link, an expand chevron), and a `colspan` cell (an empty state, an expanded detail panel). An
action column carries its label and the `.col-actions` class, which groups the buttons to the right
and suppresses the printed label.

### Sortable header (`.th-sort`)

The whole `th` content is one button; `aria-sort` lives on the `th`. Cycle: unsorted → ascending →
descending → unsorted. Its look is the snapshot's [Sortable
header](../../../design_system/docs/components/layout.md#sortable-header-th-sort).

### Pagination (`.pager`)

Bounded result sets page with a range label (`1–50 of 1,204`) and prev/next controls. Log-style
streams grow the list with *Load older* (rows are never replaced), loading shows the slim progress
bar — never a spinner — and the end of the stream is an explicit “Beginning of log” marker. Its look
is the snapshot's [Pagination](../../../design_system/docs/components/layout.md#pagination-pager).

### Timestamps (`.reltime` / `.tz-badge`)

`RelTime` renders the relative form with the absolute form, in the viewer's zone, in `title=` and a
machine-readable `<time datetime>`. It is the one implementation of that pair. A `.tz-badge`
(“UTC”) sits beside timestamps that are UTC at their source: the log toolbar. See
[Timestamp precision rules](../activity-settings.md#timestamp-precision-rules).

### Disabled action tooltips in a table

In a right-hand Actions column the reason tooltip opens leftward, so it never overshoots the table's
scroll container: the snapshot's [Disabled with a
reason](../../../design_system/docs/components/states.md#disabled-with-a-reason-blockedbtn).

## Tables → Cards (`.tbl.flip`)

The snapshot's [Tables →
Cards](../../../design_system/docs/components/layout.md#tables--cards-tblflip). The header stays
available to screen readers.

## Breakpoints

The snapshot's [Breakpoints](../../../design_system/docs/components/layout.md#breakpoints); the two
page breakpoints are [viewports.md](../viewports.md#breakpoints)'s. At ≤ 768 px the phone navigation
items are 44px tall.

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

The dialog's look — sizes, surfaces, the phone bottom sheet — is the snapshot's [Alert
dialogs](../../../design_system/docs/components/layout.md#alert-dialogs). What the spec owns:

- Phone (≤ 768 px): the confirm is never truncated; the footer stays pinned with full-width buttons.
- Danger tone: `role="alertdialog"`, **initial focus on Cancel**. Primary tone: `role="dialog"`,
  focus on the confirm.
- Blocked: a verdict row with a remedy line; the confirm stays focusable (`aria-disabled`) and
  `.mf-hint` says why. An override is an explicit, audited checkbox inside the preflight — ticking
  it flips the verdict to "Overridden". The override lifts a protect label only: a hard block
  (removal unsupported, safety unknown) is never overridable, so a dialog carrying one offers no
  override at all, protected or not. A decided "in use" never reaches the dialog — it blocks at the
  button tooltip.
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

The snapshot's [Corner radii](../../../design_system/docs/components/layout.md#corner-radii).

## Shadows / elevation

The snapshot's [Shadows /
elevation](../../../design_system/docs/components/layout.md#shadows--elevation).

## Transparency and blur

The snapshot's [Transparency and
blur](../../../design_system/docs/components/layout.md#transparency-and-blur).

---

## Related

- [Token reference](tokens.md)
- [Foundations](foundations.md)
- [Navigation and layout](../navigation.md)
- [Viewports](../viewports.md)
- [Philosophy — Resource Detail Pattern](../philosophy.md#resource-detail-pattern)
