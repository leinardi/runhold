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

This directory is the brand + product design system: foundations (color, type, spacing, motion),
brand assets, component visual contracts, and high-fidelity UI-kit recreations of the product
surfaces.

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

> **Vue 3 + Vite + TypeScript + Nuxt UI library (no Nuxt SSR) + Tailwind CSS + TanStack Query**

"Nuxt UI" means the component library only. DriftLock remains a plain Vite SPA: do not introduce a full Nuxt application, Nuxt routing, server-side
rendering, or frontend-server behavior unless a future technical decision explicitly changes that constraint.

The UI kits in this directory are built in React/JSX + plain HTML for portability as design artifacts. They
are **cosmetic, high-fidelity recreations** of the intended product — translate the tokens and patterns
into the Vue stack when building for production. The token names map cleanly onto Tailwind theme
extensions and Nuxt UI's `app.config` color aliases.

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

- **Dark is the primary theme.** A precise **light "paper" theme** is a first-class alternative for
  dense tabular reading. Both are defined as semantic tokens in `colors_and_type.css`; switch with
  `data-theme="light"` on the root.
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

- **IBM Plex Sans** for all UI text — engineered, neutral, trustworthy.
- **IBM Plex Sans Condensed** for tracked uppercase eyebrows and dense column labels.
- **IBM Plex Mono** for everything machine-truthful: digests, IDs, image refs, counts, metrics,
  timestamps, terminals, logs.
- Full type scale and tokens: [`tokens.md`](tokens.md#typography-tokens).

### Spacing, layout, and radii

- **4px base grid.** Full spacing scale and layout grids: [`components/layout.md`](components/layout.md).
- Corner radii: inputs/buttons `7px`, cards/panels `10px`, large containers `14px`, pills `full`.

### Interaction states

- **Hover:** surfaces step up one level; ghost buttons gain a faint tinted background.
- **Active / press:** step down in lightness — a tactile "depress", no scale-shrink.
- **Focus:** 2px `--ring` (teal, ~55% alpha) offset outline on every interactive element — always
  visible (operators use keyboards).
- **Selected:** `--primary-bg` fill + `--primary` text/marker.
- **Disabled:** reduced opacity (~0.45), no pointer.
- **Destructive controls** use the `--danger` triad and require confirmation.

### Motion

- Calm and quick. Durations 120–280ms with `--ease-out` / `--ease-standard`. No bounce, no spring.
- Full motion tokens: [`tokens.md`](tokens.md#motion-tokens).

### No imagery or gradients in the product UI

- Backgrounds are flat neutral surfaces. No imagery, no decoration gradients, no patterns.
- A single subtle radial wash is permitted on marketing/empty hero areas only.

---

## COMPONENT CONTRACTS

Visual contracts are maintained in `components/`. Each file owns the visual specification for its
topic and links back to `docs/features/ui/` for behavioral/IA rules.

| File                                                     | What it specifies                                                                                  |
|----------------------------------------------------------|----------------------------------------------------------------------------------------------------|
| [`components/badges.md`](components/badges.md)           | Status badge, update badge, drift badges, type chip, agent pill, stale marker                      |
| [`components/states.md`](components/states.md)           | Skeleton, empty, error families, action progress, toasts, banners                                  |
| [`components/layout.md`](components/layout.md)           | App shell, named grids (`.detail-grid`, `.cardgrid`), breakpoints, reflow, card anatomy, preflight |
| [`components/iconography.md`](components/iconography.md) | Lucide glyph set, status dots, logo/wordmark                                                       |

---

## INDEX — what's in this directory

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

**Start here:** read this README → consult `tokens.md` for token names →
open `preview/` cards for component specs → open `ui_kits/console/index.html`
for the product in motion.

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
