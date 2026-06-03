# DriftLock Design System

> A control-room design language for runtime operations on Docker Swarm & Compose.

DriftLock is an **open-source, IaC-safe runtime console**. It is built for operators who deploy
infrastructure and services through Infrastructure as Code, but still need a focused interface for
runtime observability and *safe* intervention: inspecting services and containers across nodes,
restarting or removing runtime resources, refreshing images when a declared reference resolves to a
new digest, spotting possible new releases, viewing logs and terminals, and running scheduled
maintenance (image checks, prune jobs).

DriftLock is **deliberately not a deployment platform**. It does not create services, edit Compose
files, manage stacks, or replace IaC workflows. **Infrastructure as Code stays the source of truth** —
DriftLock observes and manages *runtime state*, it never authors deployments.

This repository is the brand + product design system: foundations (color, type, spacing, motion),
brand assets, and high-fidelity UI-kit recreations of the product surfaces.

---

## Product principles (these shape the UI)

1. **IaC is the source of truth.** The UI never implies it can author or own desired state.
2. **Observe + act, together.** Status and safe actions live in the same context, not separate tabs.
3. **Dangerous actions are explicit, explained, and auditable.** Destructive flows require confirmation
   that names the blast radius; everything writes to an audit log.
4. **Image updates are same-reference digest refreshes only** — never semantic version upgrades.
5. **New major/minor release awareness is informational only.** It is surfaced, never acted on.
6. **Multi-node Swarm is first-class.** Node identity and placement are always legible.
7. **Calm over noise.** A focused control room, not a busy enterprise dashboard.

---

## Sources & provenance

This system was created **from scratch** — at kickoff there were **no existing visual brand assets,
codebase, or Figma files**. There is therefore no external source of truth to defer to; everything here
is original and authored against the product brief in [`docs/features/`](../features/).

The intended frontend stack is:

> **Vue 3 + Vite + TypeScript + shadcn-vue + Reka UI + Tailwind CSS + TanStack Query**

DriftLock remains a plain Vite SPA: do not introduce a full Nuxt application, Nuxt routing, server-side rendering, or frontend-server behavior unless
a
future technical decision explicitly changes that constraint.

The UI kits in this directory are built in React/JSX + plain HTML for portability as design artifacts. They are **cosmetic, high-fidelity recreations
**
of the intended product. Production Vue screens translate the same tokens, structure, and utility-class patterns into shadcn-vue components. The token
names map cleanly onto Tailwind theme extensions and the CSS variables consumed by shadcn-vue primitives.

**The console UI kit ([`ui_kits/console/`](ui_kits/console/)) is the canonical source of truth for
current visual appearance and interaction flows.** The kit defines current behavior; the markdown specs
define the durable product contract. When the textual spec in `docs/features/ui/` and the kit disagree,
reconcile the mismatch before implementation and update the stale source.

**Visual drift rule:** any change to `colors_and_type.css`, `tokens.md`, `components/`, `preview/`,
`ui_kits/`, or screenshot-affecting UI copy must regenerate committed PNGs with `make docs-screenshots`.

---

## CONTENT FUNDAMENTALS — how DriftLock writes

The voice is that of a **calm, precise senior operator** briefing a colleague. Trustworthy, exact, never
breathless. It respects that the reader is technical and that the systems are sensitive.

### Tone & vibe

- Calm, declarative, operational. Short sentences. No hype, no exclamation marks.
- Precise about scope and consequence. We say *exactly* what an action will do before it runs.
- We never overclaim. DriftLock "observes", "refreshes", "restarts", "reports" — it does not "deploy",
  "upgrade", or "fix".

### Person & address

- Address the operator as **you** ("You're about to remove 3 containers").
- The product refers to itself as **DriftLock** or implicitly ("Detected a newer digest"), rarely "we".
- System state is described in the **third person, present tense**: "2 services have drifted", "Node
  `swarm-03` is unreachable".

### Casing

- **Sentence case** for everything human-facing: headings, buttons, menu items, table headers.
  ("Refresh image", not "Refresh Image".)
- **UPPERCASE** is reserved for small tracked eyebrow labels and status pills (e.g. `SYNCED`, `DRIFT`,
  `RUNNING`) — a control-panel convention, used sparingly.
- Identifiers keep their real casing in monospace: `nginx:1.27-alpine`, `sha256:9f2a…`, `swarm-03`.

### Numbers, time, identifiers

- Tabular monospace for all counts, digests, durations, timestamps. Relative time in UI ("4m ago"),
  absolute time on hover / in logs (`2026-05-31 14:02:11 UTC`).
- Digests shown truncated with a copy affordance: `sha256:9f2a1c…e4` — never silently hidden.

### Microcopy patterns

- Action buttons are **verb-first**: "Refresh image", "Restart service", "Run maintenance now",
  "Remove container".
- Destructive confirmations state the count and the irreversibility:
  *"Remove 3 stopped containers on `swarm-02`? This cannot be undone. IaC will not be affected."*
- Empty states are reassuring, not blank: *"No drift detected. Runtime matches the declared digests."*
- Reminders of scope appear inline near risky actions: *"DriftLock won't change your Compose files."*

### Emoji

None. The system uses no emoji. Status is carried by typography, color, and icon glyphs.

### Examples

- Heading: *"Service detail"* · *"Maintenance runs"* · *"Audit log"*
- Status line: *"Synced · digest matches declared reference"*
- Drift line: *"Drift · running digest differs from declared `nginx:1.27`"*
- Toast: *"Image refreshed. `api` now runs `sha256:1b9c…`. Recorded in audit log."*

---

## VISUAL FOUNDATIONS — overview

The aesthetic is **"control room"**: dark-first, cool, instrument-grade. Calm surfaces, hairline
structure, monospace for anything machine-truthful, and color used almost exclusively to carry
operational *meaning*.

### Theme

- **Dark is the primary theme** — terminals, log viewers, and long monitoring sessions feel native in
  it, and it sets the calm, focused mood. A precise **light "paper" theme** is a first-class
  alternative for dense tabular reading. Both are defined as semantic tokens in `colors_and_type.css`;
  switch with `data-theme="light"` on the root.
- Theme selector behavior and persistence: see [theming-and-i18n.md](../features/ui/theming-and-i18n.md).

### Color

- **Neutrals** are a cool slate-ink ramp (a hint of blue, never warm gray). Elevation in dark mode is
  built from **surface lightness + a hairline border**, not heavy drop shadows.
- **One brand accent:** a calm **cyan-teal** (`--primary`) for sync / lock / live / interactive.
  Used for primary actions, focus rings, selected state, and live indicators. Never decoratively.
- **Operational status palette** — each with a fg / soft-bg / border triad. Full table:
  [`tokens.md`](tokens.md#status-tokens).
- Color is **low-chroma and meaningful**. Large fills are neutral; saturated color appears only in
  pills, indicators, thin accents, and small soft-tinted backgrounds.

### Type

- **IBM Plex Sans** for all UI text — engineered, neutral, trustworthy (deliberately *not* Inter/Roboto).
- **IBM Plex Sans Condensed** for tracked uppercase eyebrows and dense column labels.
- **IBM Plex Mono** for everything machine-truthful: digests, IDs, image refs, counts, metrics,
  timestamps, terminals, logs. Mono is a core part of the brand texture, not just code.
- Scale runs 11→48px; dense screens lean on 13–14px. Tabular numerals everywhere numbers align.
- Headings are 600 weight with slightly negative tracking; body is 400; labels are 600 condensed.
- **Fonts are loaded from Google Fonts** (see `colors_and_type.css` header). No licensed binaries were
  bundled. *(See caveat at bottom.)*

### Spacing & layout

- **4px base grid.** Dense data UIs use 8/12/16; comfortable reading uses 16/24/32.
- Layout is **structured and orthogonal** — app shell with a fixed left nav, a top context bar, and a
  primary content column, often with a right-hand detail/side panel. Fixed chrome, scrolling content.
- Tables are first-class for instance-scoped surfaces (containers, tasks, resources, activity):
  hairline row separators, tabular-num columns, sticky headers, no zebra striping (calm),
  right-aligned numeric columns, and runtime state shown via the icon+text status badge.
- **Tables → Cards.** On narrow viewports table rows reflow into stacked cards. **Workloads** are the
  exception — they carry too much per item (status + drift badges + image + update-policy outcome +
  placement + a quick-action bar), so they are a **workload card** grid *everywhere*, not a row table.

### Backgrounds

- **No imagery, no gradients-as-decoration, no patterns** in the product UI. Backgrounds are flat
  neutral surfaces. The only "texture" is the monospace data itself and hairline borders.
- A single, very subtle radial wash is permitted on marketing/empty hero areas only (barely-there teal
  at low alpha) — never behind dense data.

### Borders, corners, cards

- **Hairline borders** (`--border-subtle` / `--border-default`) do most structural work.
- **Corner radii are moderate and precise:** inputs/buttons `7px`, cards/panels `10px`, large
  containers `14px`, pills `full`. Nothing is heavily rounded or playful.
- **Cards** = `--surface-2` + 1px `--border-subtle` + `--radius-lg`, with at most `--shadow-sm` in dark
  mode (elevation is mostly lightness). No colored left-border-accent cards. No glow.

### Shadows & elevation

- Dark mode: shadows are subtle and cool; elevation reads through surface lightness steps
  (`surface-1→4`). Popovers/menus/modals get `--shadow-lg`/`--shadow-pop` plus a border.
- Light mode: soft, low-alpha cool shadows; borders stay present.

### Transparency & blur

- Used sparingly and purposefully: modal scrims (dark, ~55% black), a subtle backdrop-blur on the
  sticky top bar and on the modal scrim, and low-alpha tints for status backgrounds. Never frosted
  glass for decoration.

### Motion

- **Calm and quick. No bounce, no spring.** Durations 120–280ms with `--ease-out` / `--ease-standard`.
- Fades and small (2–4px) translate/scale for menus, panels, toasts. Live data updates flash a brief,
  soft highlight rather than sliding. Loading uses thin progress bars / subtle skeletons, not spinners
  where avoidable.

### Interaction states

- **Hover:** surfaces step up one level (`surface-2`→`surface-3`); ghost buttons gain a faint tinted
  background; links/primary lighten slightly. Cursor + 1px border emphasis on rows.
- **Active / press:** step *down* in lightness (`--surface-4`) — a tactile "depress", no scale-shrink.
- **Focus:** a 2px `--ring` (teal, ~55% alpha) offset outline on every interactive element — focus is
  always visible (operators use keyboards).
- **Selected:** `--primary-bg` fill + `--primary` text/marker.
- **Disabled:** reduced opacity (~0.45), no pointer.
- **Destructive controls** use the `--danger` triad and require confirmation; they never trigger on a
  single unconfirmed click.

---

## OPERATIONAL VOCABULARY

The product docs (`uploads/ui`, `uploads/observability`) define runtime concepts the foundations must
carry consistently. These are the design rules for each.

### Agent status (node connectivity)

Every node surfaces one of three **agent** states, shown as a status pill in the node list, the node
detail header, and a summary card. The agent is how the controller reaches a node's Docker engine, so
its state gates what actions are possible.

| State        | Color          | Dot             | Meaning                                    | Blocks                                                       |
|--------------|----------------|-----------------|--------------------------------------------|--------------------------------------------------------------|
| **Online**   | `--ok` green   | solid (pulsing) | Heartbeat within the expected window       | nothing                                                      |
| **Degraded** | `--warn` amber | solid           | Heartbeat late / partial telemetry failing | live actions allowed; data may be stale                      |
| **Offline**  | `--warn` amber | **hollow ring** | No heartbeat past the threshold            | logs, terminal, restart, prune, remove disabled on that node |

**Offline is deliberately in the amber family, not red.** A lost heartbeat means *"attention · data may
be stale"*, not that the workload failed — red is reserved for genuine failure/destruction. Offline is
told apart from degraded by a **hollow status dot** and its label, never by hue alone. Tokens:
`--agent-online` / `--agent-degraded` / `--agent-offline`.

### Runtime drift badges

A fixed vocabulary of operational tags that describe a current *condition* on a service, container, or
node. They are **lower-key than a status pill** but share its family — a **rounded pill in condensed
caps with an icon and a short readable label** (e.g. `Digest drift`, not the raw `image-digest-drift`
key), never colour alone — so the headline status stays the headline. Each has one assigned hue
(tokens `--badge-*`). The raw key is the stable identifier; the label is what operators read:

| Key                          | Label              | Hue     | Meaning                                                       |
|------------------------------|--------------------|---------|---------------------------------------------------------------|
| `image-digest-drift`         | Digest drift       | warn    | The declared tag now resolves to a newer digest.              |
| `rollback-detected`          | Rollback detected  | danger  | Swarm rolled back from a newer service spec.                  |
| `unmanaged-resource`         | Unmanaged          | neutral | Resource exists without expected management labels.           |
| `orphaned-compose-container` | Orphaned container | neutral | Compose metadata exists, but the project is no longer active. |
| `agent-offline`              | Agent offline      | warn    | Node-local state may be stale — the agent is disconnected.    |

> **Retired:** `manual-runtime-action`. A past operator action (restart / remove / refresh) is **not a
> current runtime condition** — it is an entry in the Activity log, surfaced there with its actor,
> target, and result. The `--badge-manual` token has been removed.

### Status & update badges

Two badge families carry workload state in tables and detail headers:

- **Status badge** — the headline runtime state, **always icon + text, never colour alone**
  (`Running` ● / `Restarting` ↻ / `Pending` … / `Paused` ⏸ / `Failed` ✕). The `Running` dot pulses
  softly when live. The compact dot-and-label **status pill** remains for glanceable contexts.
- **Update badge** — discloses the image/update **policy outcome**, never a bare "update available".
  Each badge carries a tooltip stating exactly what DriftLock will (or won't) do: `Current`,
  `Update available` (same reference, new digest — DriftLock can apply it), `Major available`
  (informational; adopt via IaC), `Pinned`, `Monitor only`, `Registry auth failed`. Greyed when the
  owning agent is offline (the signal is registry-derived and may be stale). Image updates are
  **same-reference digest refreshes only** — never semantic upgrades.

### Workload type chip

Workloads carry **one canonical type label** — `Swarm` · `Compose` · `Standalone` — rendered as a
neutral `typechip`, identical in the list, the detail header, and the Containers owner column.

### Stale-data indicator

When the controller hasn't heard from an agent within its heartbeat window, affected rows get a small
amber **`stale`** marker with a tooltip naming the last-contact time. **Never silently hide stale rows
— operators must know data is lagging.** Tokens `--stale` / `--stale-bg` / `--stale-border`.

### Loading / empty / error states

Every list and detail surface declares four states besides the happy path:

- **Loading** — a skeleton that matches the final layout (same column widths), shown only on *initial*
  load. Subsequent refreshes keep existing rows and show a slim non-blocking progress bar — never a
  full-page spinner. Routine actions show inline progress (`Restart → Restarting… → Restarted ✓`), not a
  modal.
- **Empty** — reassuring and action-inviting, never blank. CTAs link to docs, filters, or runtime-only
  actions, and **never imply DriftLock can author IaC** ("Nothing needs your attention.", "You're caught
  up.").
- **Error** — defined per family: a **connection-lost** top banner (cached data stays visible with stale
  badges; mutating actions disable), an **agent-offline** detail block, an **action-failed** toast with
  `Retry` / `Report`, **permission-denied** rendered inline at the action site (button visible but
  disabled), and **blocked-by-preflight** rendered in the preflight body.
- **Update / rollback forensics** — service detail turns Docker inspection data into an operator-readable
  panel (requested ref, resolved digest, previous spec, update state, task-failure timeline, rollback
  badge). It is *observability, not deployment authoring* — it exposes no arbitrary update controls.
- **Event timeline** — merges Docker events, task state changes, DriftLock operations, notifications, and
  audit entries into one lane-tagged stream that answers *what happened, when, where, and why*.

### Token-naming convention

The product frontend references tokens by the convention in `ui/theming-and-i18n.md`
(`surface.*`, `text.*`, `status.*`, `action.*`, `border.*`, `focus.ring`). `colors_and_type.css` ships
**hyphenated aliases** (`--surface-background`, `--text-primary`, `--status-success`, `--action-danger`,
`--focus-ring`, …) so either scheme resolves to the same value. The full path→token map lives in section
2d of `colors_and_type.css`. Frontend code must reference tokens only — never hard-coded hex.

---

## ICONOGRAPHY

- **Icon system: [Lucide](https://lucide.dev).** Clean ~1.75px stroke, rounded joins, geometric — calm
  and technical, a natural match for the control-room language. Loaded from CDN
  (`https://unpkg.com/lucide@latest`); in the Vue stack use `lucide-vue-next`.
- **Stroke, not fill.** Icons are outline glyphs at 16/18/20px, inheriting `currentColor`. Filled
  shapes are reserved for tiny status dots and the logo keyhole.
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
- **Logo / brand mark:** original geometric mark in `assets/` — a dashed "drifted" node snapping into a
  solid, locked declared node with a keyhole. Available as `logomark.svg` (color) and
  `logomark-mono.svg` (currentColor); `favicon.svg` for tabs. The wordmark sets *Drift* in `--fg` and
  *Lock* in `--primary`, IBM Plex Sans 600.

---

## INDEX — what's in this repo

| Path                  | What it is                                                                                                                                                                                                                                                                                                                                                                                                                  |
|-----------------------|-----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `README.md`           | This file — index, content fundamentals, visual overview, provenance.                                                                                                                                                                                                                                                                                                                                                       |
| `SKILL.md`            | Agent-Skills entry point for using this system to design DriftLock artifacts.                                                                                                                                                                                                                                                                                                                                               |
| `tokens.md`           | **Canonical semantic token table** (surfaces, text, status, action, border, focus, operational, density, type, spacing, motion).                                                                                                                                                                                                                                                                                            |
| `components/`         | Visual contracts for badges, states, layout, and iconography.                                                                                                                                                                                                                                                                                                                                                               |
| `colors_and_type.css` | Token foundation: color primitives + semantic tokens (dark + light), type scale, spacing, radii, motion. **Import this first.**                                                                                                                                                                                                                                                                                             |
| `assets/`             | Brand assets: `logomark.svg`, `logomark-mono.svg`, `favicon.svg`.                                                                                                                                                                                                                                                                                                                                                           |
| `preview/`            | Small spec cards rendered in browser (colors, type, spacing, components — workload card, data table, status & update badges, agent status, drift badges, type & filter chips, loading skeleton, empty + error states).                                                                                                                                                                                                      |
| `ui_kits/console/`    | **Primary UI kit — canonical UI source of truth.** High-fidelity recreation of the DriftLock console: app shell, workloads + detail (digest comparison, update/rollback forensics, event timeline), node detail with agent status + prune preview, task view, logs viewer, terminal/exec session, maintenance, audit log, confirmation flows, and loading / empty / connection-lost / action-failed / agent-offline states. |
| `ui_kits/web/`        | Open-source project / landing site UI kit.                                                                                                                                                                                                                                                                                                                                                                                  |
| `screenshots/`        | Committed PNGs of each console screen and preview card. Regenerate with `make docs-screenshots` after token, component, preview, UI-kit, or screenshot-affecting copy changes.                                                                                                                                                                                                                                              |

**Start here:** read this README → open `preview/` cards in the Design System tab → open
`ui_kits/console/index.html` for the product in motion.

---

## Caveats / open questions

- **Fonts** (IBM Plex Sans / Sans Condensed / Mono) are loaded from Google Fonts, not bundled as
  binaries. If you need offline/self-hosted builds, drop the `.woff2` files into `fonts/` and swap the
  `<link>` for `@font-face`. Plex is OFL-licensed, so this is permitted.
- **No prior brand existed**, so the mark, wordmark, palette, and type pairing are all proposed
  directions, not derived from anything. Treat them as v1 to react to.
- **Icons** use Lucide from CDN (a substitution chosen for fit, since no icon set was provided). If you
  prefer a different set (e.g. Phosphor, Tabler), the system tolerates it as long as stroke weight and
  outline style stay consistent.
