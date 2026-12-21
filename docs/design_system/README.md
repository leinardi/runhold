# Runhold Design System

> A control-room design language for runtime operations on Docker Swarm & Compose.

The visual language, tokens and React components for the Runhold console. It stands on its own — no
external design-system dependency.

**Source:** created from scratch against the product brief — at kickoff there were no existing visual brand
assets, codebase or Figma files, so there is no external source of truth to defer to. The console screens
live on the [Runhold prototype](https://claude.ai/artifact/Wwk3FcwA5WjtzPDWJUCnz3) Design canvas, the source of truth for what the product renders;
they are built from this system's components.

**Caveats:** the product spec is not part of this system — it lives in the Runhold repo (`features/…`) and
decides content and behaviour; paths to it below are repo paths, not files here. The mark, wordmark, palette
and type pairing were proposed with no prior brand: treat them as v1 to react to. The console mounts
components for every control, status element and surface; what it still writes itself is layout,
screen-specific composition (detail grids, card rows, the logs and terminal panes) and the typographic
utilities (`.mono`, `.subtle`, `.faint`, `.num`).

Production stack: **Vue 3 + Vite + TypeScript + shadcn-vue + Reka UI + Tailwind CSS + TanStack Query**,
`@lucide/vue` for icons. The React components here are the console prototype's own code; the production
frontend recreates them 1:1 from these components, their spec cards and the contracts in `docs/components/`.

## Product context

Runhold is an **open-source, IaC-safe runtime console**. It is built for operators who deploy
infrastructure and services through Infrastructure as Code, but still need a focused interface for
runtime observability and *safe* intervention: inspecting services and containers across nodes,
restarting or removing runtime resources, refreshing images when a declared reference resolves to a
new digest, spotting possible new releases, viewing logs and terminals, and running scheduled
maintenance (image checks, prune jobs).

Runhold is **deliberately not a deployment platform**. It does not create services, edit Compose
files, manage stacks, or replace IaC workflows. **Infrastructure as Code stays the source of truth** —
Runhold observes and manages *runtime state*, it never authors deployments.

Screens: **Dashboard** (exception-first), **Workloads** and workload detail, **Containers** and container
detail, **Resources** (networks, volumes, configs, secrets, images), **Nodes** and node detail, **Maintenance**
and job detail, **Activity** (the audit log), **Settings**, plus the logs, terminal and inspect panels, the
command palette and every confirmation dialog.

### Product principles (these shape the UI)

1. **IaC is the source of truth.** The UI never implies it can author or own desired state.
2. **Observe + act, together.** Status and safe actions live in the same context, not separate tabs.
3. **Dangerous actions are explicit, explained, and auditable.** Destructive flows require confirmation
   that names the blast radius; everything writes to an audit log.
4. **Image updates are same-reference digest refreshes only** — never semantic version upgrades.
5. **New major/minor release awareness is informational only.** It is surfaced, never acted on.
6. **Multi-node Swarm is first-class.** Node identity and placement are always legible.
7. **Calm over noise.** A focused control room, not a busy enterprise dashboard.

## Index

The system is layered: **tokens → base → components → contracts → screens (the prototype canvas)**. Each rule lives in
exactly one layer; a higher layer composes the one below and never restyles it.

| Path | Layer | What it is |
| --- | --- | --- |
| `tokens.json` → `tokens.css` | tokens | Every token value (`tokens.css` is generated from it): IBM Plex `@font-face`, primitives, semantic colours (dark + light), operational colours, shadows, type styles, spacing, radii, sizes, z-scale. |
| `colors_and_type.css` | tokens | What tokens can't express: `color-scheme`, glass and edge-shadow values built from other tokens, density, motion, the `.ds-*` type classes. |
| `components/styles/base.css` | base | Element defaults: box model, body type, selection, buttons, focus ring, reduced motion, `.sr-only`. |
| `components/styles/*.css` | components | One file per group — buttons, badges, inputs, surfaces, forensics, tables, dialog, then the console layers (shell, workspace, panels, dashboard, screens, cards, responsive, detail, polish), maintenance, pickers. |
| `components/bundle.css` | entry | `colors_and_type.css` and `components/styles/*.css` in cascade order. Link `tokens.css`, then this. A selector that relates a component to its parent or siblings (`.wd-grid > .col-4 > .card`, `.prob-row:last-child`) also carries a variant that matches through a Design canvas's component wrapper, with the same specificity; outside a canvas it matches exactly as written. |
| `components/src/*.jsx` | components | React sources, one file per family; `components/bundle.js` is built from them. |
| `components/<Comp>/` | components | Each component's `README.md` (guidelines), `<Comp>.d.ts` (props) and live `preview.html`; spec cards for patterns and alert dialogs. |
| `docs/components/*.md` | contracts | Visual and behaviour contracts, checked against the CSS: `badges`, `states`, `layout`, `iconography`. |
| `tokens.md` | docs | Semantic-token reference: names, tables, conventions, density, z-scale, the runtime-panel and ANSI tables. |
| `assets/` | assets | Logo marks, favicons, app icons, web manifest. Fonts are in `fonts/` (IBM Plex woff2, SIL OFL 1.1). |

## Components

All exported on the bundle namespace (`window.RunholdDesignSystem_2aa18d`); looks come from the group CSS
and tokens. Components take data from props — the console's sample data stays in the kit.

Grouped by family:

- **brand** — `Icon` (+ `ICON_NAMES`)
- **actions** — `Button`, `IconButton`, `LinkButton`, `JumpButton`, `ActionBtn`, `ProgressBtn`, `BlockedBtn`, `DisabledAction`, `DetailActionBar`, `OverflowMenu`, `CheckBtn`, `Copyable`, `CopyableId`
- **status** — `StatusBadge`, `StatusPill`, `Pill`, `UpdateBadge`, `ReleaseBadge`, `ReleasePill`, `AgentPill`, `ConditionBadge`, `TypeChip`, `Stale`, `RunOutcome`, `SafeCell`, `ReclaimBadge`, `Bool`
- **lists and filtering** — `FilterBar`, `SearchInput`, `QuickFilters`, `FilterChip`, `MenuChip`, `SortChip`, `SortTh`, `Pager`, `RelTime`
- **layout** — `PageHead`, `Card`, `CardNote`, `Table` (+ `TableWrap`), `Section`, `KV`, `ChipList`, `NodeChip`, `NodeChips`, `SpecEmpty`, `Slot` (element props from markup on a Design canvas)
- **feedback** — `Modal`, `ConfirmModal` (+ the confirmation builders in `Dialogs.jsx`), `Toasts`, `Signal`, `Skeleton`, `Empty`, `RetryCountdown`, `ConnLostBanner`, `AgentOfflineBanner`, `NodeOfflineBlock`
- **dashboard** — `InventoryStrip`, `DashSection`, `ProblemRow`, `MaintOpportunity`, `ActivityRows`
- **cards** — `WorkloadCard`, `CardActions`, `ContainerCard`, `NodeCard`
- **detail panels** — `PortsTable`, `NetworksTable`, `MountsTable`, `LogsSupport`, `SiblingList`, `TargetResults`, `ImagePanel`, `InstancesTable`, `RefreshHistoryTable`
- **settings** — `SecHead`, `SetRow`, `Seg`, `Switch`, `SetEmpty`
- **maintenance** — `MaintRow`, `MaintGroup`, `DryRunSheet`, `JobEditor`
- **date and time** — `Calendar`, `DatePicker`, `TimePicker`, `RangePicker` (+ `window.DLPick` utilities)

### Intentional additions

- `Icon` — React wrapper over the bundled Lucide glyph map, so nothing loads from a CDN.
- `Slot` — lets a Design canvas pass an element prop (`actions`, `meta`, `body`…) as markup; the bundle makes every component accept it (`applySlots`, run once after loading). JSX callers are unaffected.
- Design-canvas selector variants in `components/bundle.css` — every mounted component sits in the canvas runtime's `display:contents` wrapper, so child, sibling and first/last-child selectors get a variant that sees through it (see Files). Pages without the wrapper are unaffected.
- The confirmation builders (`refreshDigestDialog(w)`, `removeResourceDialog(r)`, …) — every alert dialog's copy in one place; the spec cards call the same builders.
- `PageHead`, `Card`, `CardNote`, `Table`, `Modal`, `IconButton`, `LinkButton`, `JumpButton`, `NodeChip`, `SpecEmpty`, `ReclaimBadge` and the dashboard family — pieces the console wrote by hand; now one definition each. `Button`, `Card`, `Table` and `Modal` take the BitGauge system's prop names.

## Prototype

The console lives on the [Runhold prototype](https://claude.ai/artifact/Wwk3FcwA5WjtzPDWJUCnz3) Design canvas, which installs this system. Its
Prototype page has the whole console in motion on a desktop board (`Main`) and a phone board (`Phone`):
every screen, the logs / terminal / inspect panels, the command palette, every confirmation dialog, the
loading, empty, connection-lost and agent-offline states, dark and light. Board tweaks set the demo state
(controller connection, terminal shell detection) and the start view. Its Screens page has one board per
screen, plus the runtime panel and the command palette; `Main` imports them. The sample data is an
uploaded asset (`data.js`). Every board mounts this system's components with `x-import`.

## Content fundamentals

The voice is that of a **calm, precise senior operator** briefing a colleague. Trustworthy, exact, never
breathless. It respects that the reader is technical and that the systems are sensitive.

### Tone

- Calm, declarative, operational. Short sentences. No hype, no exclamation marks.
- Precise about scope and consequence. We say *exactly* what an action will do before it runs.
- We never overclaim. Runhold "observes", "refreshes", "restarts", "reports" — it does not "deploy",
  "upgrade", or "fix".

### Person and address

- Address the operator as **you** ("You're about to remove 3 containers").
- The product refers to itself as **Runhold** or implicitly ("Detected a newer digest"), rarely "we".
- System state is described in the **third person, present tense**: "2 services have drifted", "Node
  `swarm-03` is unreachable".

### Casing

- **Sentence case** for everything human-facing: headings, buttons, menu items, table headers. ("Refresh image", not "Refresh Image".)
- **UPPERCASE** is reserved for small tracked eyebrow labels and status pills (e.g. `SYNCED`, `DRIFT`,
  `RUNNING`) — a control-panel convention, used sparingly.
- Identifiers keep their real casing in monospace: `nginx:1.27-alpine`, `sha256:9f2a…`, `swarm-03`.

### Numbers, time and identifiers

- Tabular monospace for all counts, digests, durations, timestamps. Relative time in UI ("4m ago"),
  absolute time on hover / in logs (`2026-05-31 14:02:11 UTC`).
- Digests shown truncated with a copy affordance, always the first 9 and the last 4 characters:
  `sha256:9f2a1c7b0…e4a0` — never silently hidden. Copying gives the full value.

### Microcopy patterns

- Action buttons are **verb-first**: "Refresh image", "Restart service", "Run maintenance now",
  "Remove container".
- Destructive confirmations state the count and the irreversibility:
  *"Remove 3 stopped containers on `swarm-02`? This cannot be undone. IaC will not be affected."*
- Empty states are reassuring, not blank: *"No drift detected. Runtime matches the declared digests."*
- Reminders of scope appear inline near risky actions: *"Runhold won't change your Compose files."*

### Emoji

None. The system uses no emoji. Status is carried by typography, color, and icon glyphs.

### Examples

- Heading: *"Service detail"* · *"Maintenance runs"* · *"Audit log"*
- Status line: *"Synced · digest matches declared reference"*
- Drift line: *"Drift · running digest differs from declared `nginx:1.27`"*
- Toast: *"Image refreshed. `api` now runs `sha256:1b9c4e7d2…a3f0`. Recorded in audit log."*

## Visual foundations

The aesthetic is **"control room"**: dark-first, cool, instrument-grade. Calm surfaces, hairline
structure, monospace for anything machine-truthful, and color used almost exclusively to carry
operational *meaning*.

### Theme

- **Dark is the primary theme** — terminals, log viewers, and long monitoring sessions feel native in
  it, and it sets the calm, focused mood. A precise **light "paper" theme** is a first-class
  alternative for dense tabular reading. Both are defined as semantic tokens in `colors_and_type.css`;
  switch with `data-theme="light"` on the root.

### Color

- **Neutrals** are a cool slate-ink ramp (a hint of blue, never warm gray). Elevation in dark mode is
  built from **surface lightness + a hairline border**, not heavy drop shadows.
- **One brand accent:** a calm **cyan-teal** (`--primary`) meaning *sync / hold / live / interactive*.
  Used for primary actions, focus rings, selected state, and live indicators. It is never used
  decoratively.
- **Operational status palette**, each with a fg / soft-bg / border triad:
    - `--ok` **green** — synced, healthy, running.
    - `--warn` **amber** — drift detected, attention, degraded.
    - `--danger` **red** — destructive actions, failed, unreachable.
    - `--info` **blue** — neutral information, in-progress.
    - `--release` **violet** — *new release available*; deliberately a distinct hue so "informational
      awareness" never reads as a "warning you must act on".
- Color is **low-chroma and meaningful**. Large fills are neutral; saturated color appears only in
  pills, indicators, thin accents, and small soft-tinted backgrounds.

### Type

- **IBM Plex Sans** for all UI text — engineered, neutral, trustworthy (deliberately *not* Inter/Roboto).
- **IBM Plex Sans Condensed** for tracked uppercase eyebrows and dense column labels.
- **IBM Plex Mono** for everything machine-truthful: digests, IDs, image refs, counts, metrics,
  timestamps, terminals, logs. Mono is a core part of the brand texture, not just code.
- Scale runs 10→48px; dense screens lean on 13–14px. Tabular numerals everywhere numbers align.
- Headings are 600 weight with slightly negative tracking; body is 400; labels are 600 condensed.
- **Fonts are self-hosted**: the IBM Plex `.woff2` binaries live in `fonts/` and are loaded
  by the `@font-face` block in `tokens.css` — no host `<link>`, no font CDN. Plex ships under the
  SIL OFL 1.1, so redistribution is permitted.

### Spacing and layout

- **4px base grid.** Dense data UIs use 8/12/16; comfortable reading uses 16/24/32.
- Layout is **structured and orthogonal** — app shell with a fixed left nav, a top context bar, and a
  primary content column, often with a right-hand detail/side panel. Fixed chrome, scrolling content.
- Tables are first-class for instance-scoped surfaces (containers, tasks, resources, activity):
  hairline row separators, tabular-num columns, sticky headers, no zebra striping (calm),
  right-aligned numeric columns, and runtime state shown via the icon+text status badge.
- **Tables → Cards.** On narrow viewports table rows reflow into stacked cards. **Workloads** are the
  exception — they carry too much per item (status + condition badges + image + update-policy outcome +
  placement + a quick-action bar), so they are a **workload card** grid *everywhere*, not a row table.

### Backgrounds

- **No imagery, no gradients-as-decoration, no patterns** in the product UI. Backgrounds are flat
  neutral surfaces. The only "texture" is the monospace data itself and hairline borders.
- A single, very subtle radial wash is permitted on marketing/empty hero areas only (barely-there teal
  at low alpha) — never behind dense data.

### Borders, corners and cards

- **Hairline borders** (`--border-subtle` / `--border-default`) do most structural work.
- **Corner radii are moderate and precise:** inputs/buttons `7px`, cards/panels `10px`, large
  containers `14px`, pills `full`. Nothing is heavily rounded or playful.
- **Cards** = `--surface-2` + 1px `--border-subtle` + `--radius-lg`, with at most `--shadow-sm` in dark
  mode (elevation is mostly lightness). No colored left-border-accent cards. No glow.

### Shadows and elevation

- Dark mode: shadows are subtle and cool; elevation reads through surface lightness steps (`surface-1→4`). Popovers, menus, modals and the
  command palette get `--shadow-pop` plus a border.
- Light mode: soft, low-alpha cool shadows; borders stay present.

### Transparency and blur

- Used sparingly and purposefully: modal scrims (dark, ~55% black), a subtle backdrop-blur on the
  sticky top bar, the sticky detail band and the modal scrim, and low-alpha tints for status backgrounds. Never frosted
  glass for decoration.

### Motion

- **Calm and quick. No bounce, no spring.** Durations 120–280ms with `--ease-out` / `--ease-standard`.
- Fades and small (2–4px) translate/scale for menus, panels, toasts. Live data updates flash a brief,
  soft highlight rather than sliding. Loading uses thin progress bars / subtle skeletons, not spinners
  where avoidable.

### Interaction states

- **Hover:** a clickable card moves to `--surface-1` with a `--border-default` border, a clickable
  row to `--surface-1`; a button moves one surface step (ghost and secondary) or to
  `--primary-hover`; a link underlines or lightens.
- **Active / press:** a primary button darkens to `--primary-active`. Nothing shrinks or moves, and
  no other control has a press style.
- **Focus:** a 2px `--ring` (teal, ~55% alpha) offset outline on every interactive element — focus is
  always visible (operators use keyboards).
- **Selected:** `--primary-bg` fill + `--primary` text/marker.
- **Disabled:** reduced opacity (0.45; 0.4 on an icon or card action), no pointer.
- **Destructive controls** use the `--danger` triad and require confirmation; they never trigger on a
  single unconfirmed click.

## Operational vocabulary

The product docs (`uploads/ui`, `uploads/observability`) define runtime concepts the foundations must
carry consistently. These are the design rules for each.

### Agent status (node connectivity)

Every node surfaces one of three **agent** states, shown as a status pill in the node list, the node
detail header, and a summary card. The agent is how the controller reaches a node's Docker engine, so
its state gates what actions are possible.

| State | Color | Dot | Meaning | Blocks |
| --- | --- | --- | --- | --- |
| **Online** | `--ok` green | solid (pulsing) | Heartbeat within the expected window | nothing |
| **Degraded** | `--warn` amber | solid | Connected, but cannot reach its local Docker daemon | logs, terminal, restart, prune, remove disabled on that node |
| **Offline** | `--warn` amber | **hollow ring** | No heartbeat past the threshold | logs, terminal, restart, prune, remove disabled on that node |

**Offline is deliberately in the amber family, not red.** A lost heartbeat means *"attention · data may
be stale"*, not that the workload failed — red is reserved for genuine failure/destruction. Offline is
told apart from degraded by a **hollow status dot** and its label, never by hue alone. Colours: the `ok`
and `warn` status triads.

### Runtime condition badges

A fixed vocabulary of operational tags that describe a current *condition* on a service, container, or
node. They are **lower-key than a status pill** but share its family — a **rounded pill in condensed
caps with an icon and a short readable label** (e.g. `Digest drift`, not the raw `image-digest-drift`
key), never colour alone — so the headline status stays the headline. Each has one assigned hue (a status triad). The raw key is the stable
identifier; the label is what operators read:

| Key | Label | Hue | Meaning |
| --- | --- | --- | --- |
| `image-digest-drift` | Digest drift | warn | The declared tag now resolves to a newer digest. |
| `rollback-detected` | Rollback detected | danger | Swarm rolled back from a newer service spec. |
| `unmanaged-resource` | Unmanaged | neutral | Resource exists without expected management labels. |
| `orphaned-compose-container` | Orphaned container | neutral | The container's configured Compose project no longer declares its service. |
| `agent-offline` | Agent offline | warn | Node-local state may be stale — the agent is disconnected. |

> **Retired:** `manual-runtime-action`. A past operator action (restart / remove / refresh) is **not a
> current runtime condition** — it is an entry in the Activity log, surfaced there with its actor,
> target, and result. The `--badge-manual` token has been removed.

### Status and update badges

Two badge families carry workload state in tables and detail headers:

- **Status badge** — the headline runtime state, **always icon + text, never colour alone**
  (`Running` ● / `Restarting` ↻ / `Pending` … / `Paused` ⏸ / `Failed` ✕). The `Running` dot pulses
  softly when live. The compact dot-and-label **status pill** remains for glanceable contexts.
- **Update badge** — discloses the image/update **policy outcome**, never a bare "update available".
  Each badge carries a tooltip stating exactly what Runhold will (or won't) do: `Current`,
  `Update available` (same reference, new digest — Runhold can apply it), `Major available`
  (informational; adopt via IaC), `Pinned`, `Monitor only`, `Registry auth failed`. Greyed when the
  owning agent is offline (the signal is registry-derived and may be stale). Image updates are **same-reference digest refreshes only** — never
  semantic upgrades.

### Workload type chip

Workloads carry **one canonical type label** — `Swarm` · `Compose` · `Standalone` — rendered as a
neutral `typechip`, identical in the list, the detail header, and the Containers owner column.

### Stale-data indicator

When the controller hasn't heard from an agent within its heartbeat window, affected rows get a small
amber **`stale`** marker with a tooltip naming the last-contact time. **Never silently hide stale rows
— operators must know data is lagging.** Colours `--stale-bg` / `--stale-border` with `--warn-fg` text.

### Loading, empty and error states

Every list and detail surface declares four states besides the happy path:

- **Loading** — a skeleton that matches the final layout (same column widths), shown only on *initial*
  load. Subsequent refreshes keep existing rows and show a slim non-blocking progress bar — never a
  full-page spinner. Routine actions show inline progress (`Restart → Restarting… → Restarted ✓`), not a
  modal.
- **Empty** — reassuring and action-inviting, never blank. CTAs link to docs, filters, or runtime-only
  actions, and **never imply Runhold can author IaC** ("Nothing needs your attention.", "You're caught
  up.").
- **Error** — defined per family: a **connection-lost** top banner (cached data stays visible with stale
  badges; mutating actions disable), an **agent-offline** detail block, an **action-failed** toast with
  `Retry` / `Report`, **permission-denied** rendered inline at the action site (button visible but
  disabled), and **blocked-by-preflight** rendered in the preflight body.
- **Update / rollback forensics** — service detail turns Docker inspection data into an operator-readable
  panel (requested ref, resolved digest, previous spec, update state, task-failure timeline, rollback
  badge). It is *observability, not deployment authoring* — it exposes no arbitrary update controls.
- **Event timeline** — merges Docker events, task state changes, Runhold operations, notifications, and
  audit entries into one lane-tagged stream that answers *what happened, when, where, and why*.

### Token-naming convention

The product frontend references tokens by the convention in `ui/theming-and-i18n.md`
(`surface.*`, `text.*`, `status.*`, `action.*`, `border.*`, `focus.ring`). `colors_and_type.css` ships **hyphenated aliases** (`--surface-background`,
`--text-primary`, `--status-success`, `--action-danger`,
`--focus-ring`, …) so either scheme resolves to the same value. The full path→token map lives in section
2d of `colors_and_type.css`. Frontend code must reference tokens only — never hard-coded hex.

## Iconography

- **Icon system: [Lucide](https://lucide.dev) 1.71.0 (ISC).** Clean ~1.75px stroke, rounded joins, geometric — calm
  and technical, a natural match for the control-room language. `Icon` renders from a glyph map bundled into
  `components/bundle.js` (`components/src/icons.jsx`, exported as `ICON_NAMES`): only the glyphs the console uses, no
  library file, no CDN, and the `<svg>` is in the first render. A name missing from the map renders an empty span marked
  `data-icon-missing` — add the glyph to the map. In the Vue stack use `@lucide/vue`.
- **Stroke, not fill.** Icons are outline glyphs at 16/18/20px, inheriting `currentColor`. Filled
  shapes are reserved for tiny status dots and the logo's runtime object.
- **Common glyphs:** `server` / `boxes` (nodes & services), `box` (containers), `terminal-square`
  (terminal), `scroll-text` / `logs` (logs), `git-compare` / `diff` (digest comparison & drift),
  `refresh-cw` (image refresh), `shield-check` / `lock` (safe/locked state), `calendar-clock`
  (maintenance), `history` (audit / update history), `trash-2` (prune/remove), `circle-dot` (live),
  `triangle-alert` (drift/warn), `circle-check` (synced), `circle-x` (failed/unreachable),
  `arrow-up-circle` (new release), `copy` (copy digest).
- **Status dots:** small filled circles in the status colors, paired with a text pill — color is never
  the *only* signal (a label always accompanies it) for accessibility.
- **No emoji. No unicode pictographs as UI icons.** Occasional unicode is allowed only in monospace data
  contexts (`→`, `·`, `…`) as typographic punctuation, not as iconography.

## Logo

The mark is **"Rails"**: a solid runtime object (a rounded square) held between two **open** brackets, with a
live runtime line passing through. The brackets are safe operational boundaries; the block is a runtime object
(service, container, node…); the line is live runtime flow continuing past the rails. Open shape = restraint,
not locking — no padlock, shield, hexagon, or nautical imagery. The wordmark sets *Run* in `--fg` and *hold* in
`--primary`, IBM Plex Sans 600 — a single word with a subtle two-tone split, not two products.

Files in `assets/`: `logomark.svg` (teal object, slate rails), `logomark-mono.svg` (`currentColor`; inline its
SVG to tint it — in an `<img>` it renders black) and `favicon.svg` (bolder rails and a larger object, line
dropped for 16 px).

### Favicons and web manifest

The favicons, app icons and `site.webmanifest` are served from the **app's base path** (the directory that serves
`index.html`), not from an `assets/` subfolder. The manifest's `start_url`, `scope` and `id` are `./` and its icon
`src`s are bare filenames, so they resolve against the manifest's own URL under any base path; head tags use
relative paths for the same reason. `favicon-16.png` and `favicon-32.png` are transparent renders of
`favicon.svg`; the app icons (`apple-touch-icon.png`, `icon-192.png`, `icon-512.png`, `icon-512-maskable.png`) put
the logomark on the dark `bg-base` tile (`#0b0f14`), which carries its own ground.

```html
<link rel="icon" href="favicon.svg" type="image/svg+xml">
<link rel="icon" href="favicon-32.png" sizes="32x32" type="image/png">
<link rel="icon" href="favicon-16.png" sizes="16x16" type="image/png">
<link rel="apple-touch-icon" href="apple-touch-icon.png">
<link rel="manifest" href="site.webmanifest">
```

## Files in this system

| Path | What it is |
| --- | --- |
| `tokens.json` | Every token value: colours (dark first, then light), shadows, type faces, families and styles, spacing, radii, sizes, z-scale. Edit values here. |
| `tokens.css` | Generated from `tokens.json`: `@font-face`, the theme blocks, the scales and the type classes. Never edit by hand. |
| `colors_and_type.css` | Imports `tokens.css`; keeps only what tokens can't express. |
| `components/styles/` | The stylesheet sources, one per group (see Index). |
| `components/bundle.css` | The built stylesheet. Link it after `tokens.css`. |
| `components/bundle.js` | The compiled bundle: one classic script assigning `window.RunholdDesignSystem_2aa18d`. Needs React 18 and ReactDOM 18 loaded first; nothing else. |
| `components/index.d.ts` | Every component's props, generated from the per-component `<Comp>.d.ts` files. |
| `components/src/` | The JSX sources the bundle is built from. |
| `docs/components/` | The visual contracts. |
| `tokens.md` | The semantic-token reference. |
| `assets/` | `logomark.svg`, `logomark-mono.svg`, `favicon.svg`, `favicon-16.png`, `favicon-32.png`, `apple-touch-icon.png`, `icon-192.png`, `icon-512.png`, `icon-512-maskable.png`, `site.webmanifest`. |
| `fonts/` | The self-hosted IBM Plex `.woff2` files. |

---

## Consuming this system (generated — do not edit)

Every path named below is under `project/` in this design system: read `project/api/tokens.md`, not `api/tokens.md`.

`components/bundle.js` defines `window.RunholdDesignSystem_2aa18d` (109 components); `components/bundle.css` is its stylesheet; `tokens.css` is every token as a CSS variable plus `@font-face` for the fonts. `components/bundle.css` reads its variables from `tokens.css`. The bundle needs react 18 (not packed in this system: bring your own copy) (`window.React`), react-dom 18 (not packed in this system: bring your own copy) (`window.ReactDOM`), loaded before it. Build any UI by mounting these components; never hand-build a control or draw an icon the system provides.

- **Standalone page:** inline `tokens.css` and `components/bundle.css` in a `<style>`, then the library files and `components/bundle.js` as classic scripts (a file containing `</style`, `</script` or `<!--` breaks an inline element: write the sequence `<\/style`, `<\/script` or `\x3C!--` in your copy, or load that file by URL).
- **Design canvas:** bring `tokens.css`, `components/bundle.css`, `components/bundle.js` and `components/index.d.ts` (for the editor’s props panel) onto the canvas in full, as the canvas type’s design-system components reference says (a server-side copy first where it offers one); in each artboard that uses this system, right after the `support.js` line, load `tokens.css` first, then the stylesheet, then the script; skip the library files (the artboard supplies React); mount with `<x-import component-from-global-scope="RunholdDesignSystem_2aa18d.<Comp>" …>`.
- **Slides deck, or any surface that cannot run the bundle:** tokens and fonts — the values are on `api/tokens.md`; the deck takes `tokens.json` by file path for its colour pickers, and fonts as “Fonts” below says.

Fonts: `tokens.css` loads each font from its file, by path.

- **Design canvas:** copy `fonts/ibm-plex-sans-400.woff2`, `fonts/ibm-plex-sans-500.woff2`, `fonts/ibm-plex-sans-600.woff2`, `fonts/ibm-plex-sans-700.woff2`, `fonts/ibm-plex-sans-condensed-500.woff2`, `fonts/ibm-plex-sans-condensed-600.woff2`, `fonts/ibm-plex-mono-400.woff2`, `fonts/ibm-plex-mono-500.woff2`, `fonts/ibm-plex-mono-600.woff2`, `fonts/ibm-plex-sans-ext-400.woff2`, `fonts/ibm-plex-sans-ext-500.woff2`, `fonts/ibm-plex-sans-ext-600.woff2`, `fonts/ibm-plex-sans-ext-700.woff2`, `fonts/ibm-plex-sans-condensed-ext-500.woff2`, `fonts/ibm-plex-sans-condensed-ext-600.woff2`, `fonts/ibm-plex-mono-ext-400.woff2`, `fonts/ibm-plex-mono-ext-500.woff2`, `fonts/ibm-plex-mono-ext-600.woff2`, `fonts/ibm-plex-sans-cyrillic-400.woff2`, `fonts/ibm-plex-sans-cyrillic-500.woff2`, `fonts/ibm-plex-sans-cyrillic-600.woff2`, `fonts/ibm-plex-sans-cyrillic-700.woff2`, `fonts/ibm-plex-sans-condensed-cyrillic-500.woff2`, `fonts/ibm-plex-sans-condensed-cyrillic-600.woff2`, `fonts/ibm-plex-mono-cyrillic-400.woff2`, `fonts/ibm-plex-mono-cyrillic-500.woff2` and `fonts/ibm-plex-mono-cyrillic-600.woff2` to the same paths under the canvas’s `project/ds/<folder>/` (`<folder>` is the folder you install this system under; `fonts/ibm-plex-sans-400.woff2` lands on `project/ds/<folder>/fonts/ibm-plex-sans-400.woff2`), in the same call that installs this system; the copy of `tokens.css` that each artboard links loads them from there. If the install’s reply leaves a font out, bring that font in as for any other page.
- **Slides deck:** for each family you use in the deck (`faces` holds at most the number of typefaces Slides’ `deck-files.md` gives), install its file with the system and name the path it lands on as that family’s `src` in `project/deck.json` `faces`, under the key in the Slides column. A deck takes a font as a file only under the rule in Slides’ `fonts.md` (no space or leading underscore in its path, for two): any other font, or one kept by id, is uploaded as `fonts.md` says.
- **Any other page:** one file per family is enough (below: the upright face nearest regular weight; bold and italic synthesize). Fetch it as the fetch column says (Artifact tool `read`, that id or path as `path`), upload it as an asset (`publish`, `file_path`, `asset:true`) and declare it with an `@font-face { font-family: "<family>"; src: url(<uploaded>) }` rule.

| family | file | fetch | CSS | Slides `faces` key |
| --- | --- | --- | --- | --- |
| IBM Plex Sans | `fonts/ibm-plex-sans-400.woff2` (weight 400) | `read` the file with `project/` in front | `var(--font-sans)` | `ibm-plex-sans` |
| IBM Plex Sans Condensed | `fonts/ibm-plex-sans-condensed-500.woff2` (weight 500) | `read` the file with `project/` in front | `var(--font-cond)` | `ibm-plex-sans-condensed` |
| IBM Plex Mono | `fonts/ibm-plex-mono-400.woff2` (weight 400) | `read` the file with `project/` in front | `var(--font-mono)` | `ibm-plex-mono` |
| IBM Plex Sans Ext | `fonts/ibm-plex-sans-ext-400.woff2` (weight 400) | `read` the file with `project/` in front | `var(--font-sans)` | `ibm-plex-sans-ext` |
| IBM Plex Sans Condensed Ext | `fonts/ibm-plex-sans-condensed-ext-500.woff2` (weight 500) | `read` the file with `project/` in front | `var(--font-cond)` | `ibm-plex-sans-condensed-ext` |
| IBM Plex Mono Ext | `fonts/ibm-plex-mono-ext-400.woff2` (weight 400) | `read` the file with `project/` in front | `var(--font-mono)` | `ibm-plex-mono-ext` |
| IBM Plex Sans Cyrillic | `fonts/ibm-plex-sans-cyrillic-400.woff2` (weight 400) | `read` the file with `project/` in front | `var(--font-sans)` | `ibm-plex-sans-cyrillic` |
| IBM Plex Sans Condensed Cyrillic | `fonts/ibm-plex-sans-condensed-cyrillic-500.woff2` (weight 500) | `read` the file with `project/` in front | `var(--font-cond)` | `ibm-plex-sans-condensed-cyrillic` |
| IBM Plex Mono Cyrillic | `fonts/ibm-plex-mono-cyrillic-400.woff2` (weight 400) | `read` the file with `project/` in front | `var(--font-mono)` | `ibm-plex-mono-cyrillic` |

**Read, per thing:** a component’s props, parts and examples: `api/components/<Comp>.md`; token values: `api/tokens.md`; stored assets and their paths: `api/assets/<Group>.md`. After this README, fetch the cards and fonts you need in ONE message as parallel calls — none depends on another.

**Two rules.** Before you use a thing — a component, a token group, an icon, an asset — read its card from the index below; a value you did not read from a card is a guess. `tokens.json`, `manifest.json`, `components/index.d.ts` and `design-system.json` are sources for tools: hand them over. `components/<Comp>/README.md` is the long-form second read a card links to; `SKILL.md` and `artifact-type/` beside them are authoring guidance, not needed to consume the system.

## Index (generated — do not edit)

**Tokens**

- `api/tokens.md` — Every token: surface, text, fill, border, palette, type, spacing, radius, shadow, size, font-size, line-height, font-weight, letter-spacing, z-index. (36.2k)

**Icons and assets**

- `api/assets/Other.md` — 9 files, by path. (0.6k)

**Guidelines** (the rest of this brand book, a file each)

- `docs/components/badges.md` · `docs/components/iconography.md` · `docs/components/layout.md` · `docs/components/states.md` · `tokens.md`

**Components** (`api/components/<Comp>.md`, 109)

- **Foundations**: `Icon` — Renders a Lucide glyph as inline SVG at stroke 1.75, inheriting currentColor
- **Status & badges**: `Pill` — Dot + label pill in one of the status families (ok, warn, danger, info, release, neutral, offline) · `StatusPill` — Compact status pill for glanceable contexts, mapped from a status key to its family and label · `StatusBadge` — Headline runtime state of a workload, task or container — always icon + text, never colour alone · `UpdateBadge` — Image/update policy outcome, never a bare "update available"; its tooltip states what Runhold will or won't do · `ReleaseBadge` — Upstream has published a newer version tag — informational only, violet, shown beside the update badge · `ReleasePill` — Release column answer for every release status; violet only when a newer version exists, neutral otherwise · `TypeChip` — Workload / owner type chip — one label form per type, everywhere it appears (list, detail header, owner column) · `AgentPill` — Node-agent connectivity pill: online, degraded or offline (offline is a hollow amber dot, not red) · `ConditionBadge` — Runtime condition badge — one badge vocabulary with the status family: same chip shape, same casing, readable labels (review 2.3, accessibility.md) · `Stale` — Stale-data marker — controller has not heard from the agent in-window · `SafeCell` — Three states, not two · `ReclaimBadge` — Marks a resource a prune would reclaim (Resources › Volumes) · `RunOutcome` — Outcome of a maintenance run or target: ok, warning, skipped, failed, would change
- **Actions**: `OverflowMenu` — Overflow (⋯) menu — the canonical home for rare/destructive actions (workloads.md § Quick Actions) · `BlockedBtn` — A disabled button that explains why, with the reason in a tooltip on hover and keyboard focus · `Copyable` — Copy affordance — a real button in the tab order (review 3.5): announced label, copies the FULL value (never a truncated display string — §7.2), and confirms w… · `Button` — Verb-first action button — the one definition of .btn markup; one primary per view · `JumpButton` — The small arrow at the end of a row that jumps to its audit entries or affected resource · `LinkButton` — Inline text link that performs an action — "View all", "View audit entries" · `IconButton` — Square, borderless control for the top bar and panel headers (refresh, theme, full screen, close) · `DetailActionBar` — Canonical action bar · `ActionBtn` — One action button · `ProgressBtn` — Inline action progress (states.md): [Run now] → [Running…] → [Done ✓] · `CheckBtn` — Per-image update re-check · `Buttons` — Buttons
- `MenuChip` — Filter chip with a value menu — the canonical filter-bar control for single-select facets (activity log and other audit surfaces) · `FilterChip` — Facet chip with a value menu; shows the facet name while unset and the chosen value once set · `SortChip` — Sort chip — presentation ORDER, not narrowing · `QuickFilters` — ---- Filter bar ---------------------------------------------------------- ONE bar shape for every list view, four control roles in a fixed order: 1 · `TableWrap` — The horizontal-scroll container a wide table sits in (.tbl-wrap); the console pins the actions column inside it · `NodeChips` — A wrapped row of clickable node chips; see NodeChip · `CopyableId` — Copyable monospace identifier (container/service/task ID) · `NetworksTable` — Compact spec table of attached networks and addresses · `MountsTable` — Compact spec table of mounts with type, source, destination and RO/RW mode · `SecHead` — Section header: title + description on the left, optional action on the right · `Seg` — Segmented control for a small set of exclusive options, each with an optional icon · `Switch` — On/off switch for a single setting · `Bool` — Yes / No cell for boolean table columns · `ProblemRow` — One actionable problem on the Dashboard; the whole row navigates to the affected resource · `MaintOpportunity` — An available maintenance action on the Dashboard — an opportunity, not a problem · `Slot` — Fills a component's element prop from markup — what a Design canvas needs, since an x-import attribute cannot hold an element
- **Lists & filtering**: `FilterBar` — The one filter-bar shape for every list view: search, quick filter, facet chips, then sort and a shown/total count · `RelTime` — Relative timestamp — "4m ago" displayed, absolute on hover + a machine datetime (review 4.5) · `Pager` — Pagination footer — table variant (review 4.1): range label + prev/next · `SortTh` — Sortable column header (review 4.2) — aria-sort on the th, whole content is the toggle button · `SearchInput` — Shared filter-bar search input — one look for filtering every list view (Workloads / Containers / Resources / Nodes)
- **Feedback & states**: `RetryCountdown` — Reconnect countdown — honest about backoff (review §7.6): "retry in 4s · attempt 3", mono/tabular · `Skeleton` — Initial-load skeleton — matches the final table layout (shimmer rows) · `Empty` — Empty state — invites the next action, never implies Runhold authors IaC · `Modal` — A centred overlay on a scrim that is modal while open: the page behind is inert, focus moves inside and Tab wraps, and focus returns on close · `Signal` — State-specific troubleshooting signal · `ConnLostBanner` — Controller unreachable — the danger strip under the top bar (role="alert") · `AgentOfflineBanner` — An agent is offline — the warn strip under the top bar (role="alert"), with a View node button · `NodeOfflineBlock` — Node detail — the explicit read-only block shown while the node's agent is unreachable · `ConfirmModal` — The ONE alert dialog · `Toasts` — Toast stack — a polite live region of confirmations with optional actions · `DryRunSheet` — Dry run — the maintenance preflight · `JobEditor` — New / edit maintenance job — type cards, name, scope, schedule (cadence + time, cron preview) and the prune policy with inline .fmsg validation
- **Layout**: `Card` — The surface panel — surface-2, hairline border, radius-lg — with an optional header row · `CardNote` — The muted info line under a settings table: an info glyph and one or two sentences · `PageHead` — The title block at the top of every list screen: h1, a one-line subtitle, optional actions · `Table` — Data table — the only place .tbl markup is written: condensed caps heads, mono numeric columns, row links, card list on phones
- **Detail layout**: `NodeChip` — The node a resource runs on; a button that opens the node when onClick is given · `SpecEmpty` — The one-line "nothing here" inside a detail section · `Section` — Titled section — same card vocabulary as the rest of the console · `KV` — Spec grid — label : value · `PortsTable` — Compact spec table of published ports · `ChipList` — Chip list — environment-variable NAMES (values redacted) or label entries · `LogsSupport` — Logging driver / API-read support · `SiblingList` — Sibling instances — other containers/tasks of the same parent workload · `RefreshHistoryTable` — One row per digest-refresh attempt (manual or scheduled); outcome uses the RunOutcome vocabulary · `ImagePanel` — Image & update panel on Workload Detail — declared / running / remote digests, the update outcome with its reason, release awareness, and Refresh digest when i… · `InstancesTable` — Workload instances — ≤6 columns; a row opens Container Detail, or task inspect for a Swarm task that never got a container (task tag) · `TargetResults` — Per-target run results — Target · Node · Result · Detail, monospace
- **Settings controls**: `SetRow` — A single labelled control row (label + help on the left, control on the right) · `SetEmpty` — In-panel empty state for a settings section, with an optional call to action
- **Cards**: `MaintRow` — Maintenance job row — schedule (cron + words), enabled pill, offline-target marker, last outcome, next run, and the canonical quick actions (Run now with inlin… · `MaintGroup` — One job-category group on the Maintenance page — header with count, then a per job, or an empty state that invites creating one · `CardActions` — Canonical quick-action set · `WorkloadCard` — The primary workload unit: status and condition badges, image, update outcome, release, placement and quick actions, in a card that reflows in a grid · `DisabledAction` — An action that is unavailable, rendered as a disabled button with its reason · `ContainerCard` — Containers view — instance-scoped escape hatch behind Workloads · `NodeCard` — Node as a card: agent health, role, a disk-usage gauge with the reclaimable amount, and service/container counts
- **Date & time**: `Calendar` — Month grid shared by the date and range pickers · `DatePicker` — Date field with a popover calendar, display/value formats, min/max and validation states · `TimePicker` — Time field with a popover, presets (now, start/end of day), 12/24-hour formats and validation · `RangePicker` — Time-window picker composed from the date and time pickers, with presets such as Last 15 minutes
- **Dashboard**: `InventoryStrip` — The Dashboard's orientation tiles; each tile is a button into the list it counts · `DashSection` — A titled Dashboard region — Problems, Available maintenance, Recent activity · `ActivityRows` — The audit/event rows shared by the Dashboard stream and the Activity log
- **Patterns**: `AgentStatus` — AgentStatus · `BlockedAction` — BlockedAction · `DetailStates` — DetailStates · `DigestCard` — DigestCard · `EmptyStates` — EmptyStates · `ErrorStates` — ErrorStates · `MaintenanceJob` — MaintenanceJob · `TypeChips` — TypeChips
- **Alert dialogs**: `ConfirmDialog` — ConfirmDialog · `DangerousAction` — DangerousAction · `DialogBlocked` — DialogBlocked · `DialogConsequences` — DialogConsequences · `DialogDestroy` — DialogDestroy · `DialogDiscouraged` — DialogDiscouraged · `DialogMobile` — DialogMobile · `DialogReview` — DialogReview
- **CSS components**: `Inputs` — Inputs
- **Brand**: `Logo` — Logo
