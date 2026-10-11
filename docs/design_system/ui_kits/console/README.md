# Runhold Console — UI kit

High-fidelity, interactive recreation of the **Runhold runtime console**. This is a cosmetic
prototype (mock data, no real Docker connection) that demonstrates the product's screens,
components, and signature safe-action flows so they can be translated into the production Vue 3 +
Vite stack using shadcn-vue components on Reka UI primitives.

## Run it

Open `index.html`. It loads React 18 + Babel from CDN, Lucide for icons, the design-system tokens
(`../../colors_and_type.css`), and the kit styles (`console.css`).

## Try the flows

Navigation taxonomy is canonical per `navigation.md`: **Dashboard · Workloads · Containers ·
Resources · Nodes · Maintenance · Activity · Settings** (no Docs item; docs are empty-state CTA
targets only).

- **Dashboard** is exception-first: a small inventory strip, then **Problems** (clickable rows that
  jump to the affected workload/node), **Available maintenance** (digest refreshes + configured
  prune previews, plus the new-major row that shipped in v0.7), and a compact **Recent activity**
  stream. Shows a **loading skeleton** on first paint. The inventory strip's tiles are entry points:
  each navigates to the list view that owns that resource (Agents → Nodes, which is where agent
  state is a column).
- **Workloads** is the most-used screen — Type (Swarm/Compose/Standalone), icon-paired status
  badges, an **Update** column that always discloses the policy outcome, node chips, and the
  canonical quick-action toolbar (Logs / Restart / Refresh digest / ⋯).
- **Open a workload** → detail with the canonical action bar, an **Image & update** panel (declared
  / running / remote digest + framing), and **Update & rollback** forensics (open `traefik`).
- **Refresh a digest** → a dangerous-action **preflight** names the new digest target and the
  rolling- restart cost, reassures IaC is untouched → status resolves with a *View in activity*
  toast (the action is recorded in the Activity log, not surfaced as a runtime condition badge).
- **Containers** — instance-scoped escape hatch with a full **Actions** column (Logs / Terminal /
  Restart / Inspect; disabled on offline-agent rows). Owner uses the canonical workload-type label.
- **Resources** — Networks / Volumes / Configs / Secrets / Images; removals open the
  dangerous-action **preflight**. Secrets show metadata only. Images follow the column contract in
  `features/ui/resources.md` — identity (reference · registry) → verdict (update state · release) →
  weight and failure (size · failure) → governance (policy source) → evidence (running digest ·
  remote digest) → freshness (last checked) → blast radius (used by) → actions. **Release** and
  **Update state** stay separate columns: one says whether the tag already running has moved, the
  other whether a newer version exists behind a different tag, and only the first is something
  Runhold can act on. **Re-check** is monitor-only with inline button progress, and a **Check
  failed** chip finds the failed rows across a long list. **Inspect** and **Show consumers** are the
  same read-only pair on every tab: both open the shared runtime panel in resource mode
  (**Consumers | Inspect**) — Inspect prints `docker <kind> inspect` JSON (secrets stay
  metadata-only), Consumers lists the workloads that declare the object, derived from the workload
  specs (networks / volume mounts / configs / secrets / image ref), each row opening that workload.
  **Safe to remove?** has three states: an offline or incomplete consumer inventory reports
  **Unknown**, never safe.
- **Nodes → a row** → node detail with **agent status** + expandable **prune preview**. `helios` is
  offline: its detail, the `redis-cache` / `rabbitmq` workloads, and instance rows show **stale**
  markers and **disabled** actions with reason tooltips.
- **Agent-offline banner** is always shown under the top bar while an agent is unreachable
  (assertive), with *View node →*. **Connection lost** — use the sidebar **Demo state** switch
  (kit-only debug scaffolding, not a product control) to toggle the controller-unreachable banner.
  The top-bar health indicator opens a **diagnostics dropdown** (controller readiness, event stream,
  cached-data freshness, agent roll-up, last scan) — read-only detail behind the one-word summary.
- **Command palette** — `Ctrl+K` / `⌘K` or `/`; destructive commands are tagged *confirm* and open
  the same preflight as the buttons — they never run on Enter. **g-chord** nav (`g d`, `g w`, …) and
  `?` shortcuts.
- **Logs viewer** (single **Live tail** toggle / search / download; `rabbitmq` shows the **driver-
  unavailable** state) and a resumable **terminal/exec** session — the shell is **auto-detected** by
  probing the policy candidates in order (read-out, not a picker), with a custom-command override
  and a **no shell found** recovery state listing every candidate tried. Drive all three from *Demo
  state → Terminal shell detection*.
- **Activity** — the audit/event log: snake_case action types, `HH:MM:SS`, actor, target, and a
  result detail column; filters include Resource / Node / Action type / Result / Trigger / Time
  range.
- **Settings → Appearance** owns the full **theme** selector (**System / Light / Dark**) and
  reduce-motion; the top bar includes a quick theme-cycle button that uses the same theme state.

> **Bundle note:** `docs/design_system/_ds_bundle.js` is an upstream Claude Design export, not built
> from this directory by any repo script. Edits made to the `.jsx` sources here reach `index.html`
> (it loads them directly) and the committed screenshots, but the bundle keeps the previously
> exported copy until the next export — so it can lag on kit copy such as the terminal session bar.

## Files

| File | Role |
| --- | --- |
| `index.html` | App shell; loads deps and mounts `<App>`. |
| `data.js` | Mock cluster data on `window.DL` (nodes + agent/disk/prune, **workloads** + type/status/update/flags/forensics, tasks, containers, resources, merged timeline, maintenance, activity, logs, shells). |
| `icons.jsx` | `<Icon name size>` — renders a Lucide glyph as inline SVG (React-safe). |
| `pickers-utils.js` | Framework-free date/time helpers on `window.DLPick` — locale labels, configurable format/parse, clamping, calendar-grid + range math. |
| `DatePicker.jsx` | `<Calendar>` (keyboard-navigable month grid) + `<DatePicker>` (parsing input · popover/inline · min/max · disabled dates · week numbers · validation states). |
| `TimePicker.jsx` | `<TimePicker>` — column picker (hour/minute/second/AM·PM), 12h/24h, granularity, min/max, presets, timezone, validation states. |
| `RangePicker.jsx` | `<RangePicker>` — **composes** DatePicker + TimePicker for From/To; preset rail, shared range-highlight calendar, draft/commit, Apply/Cancel/Clear, full range validation. Drives the Logs time window. |
| `common.jsx` | `<Pill>`, `<StatusBadge>` (icon+text), `<UpdateBadge>`, `<AgentPill>`, `<ConditionBadge>`, `<Stale>`, `<Skeleton>`, `<Empty>`, `<Copyable>` (real button · copies the full value · announced), `<BlockedBtn>` (aria-disabled + focus-visible reason tooltip), `<FilterBar>` + `<QuickFilters>` + `<FilterChip>` + `facetOptions` (the four filter-bar roles — see the **Filter bar** spec card), `<SortChip>` + `sortCards`/`sortOptions` (presentation order for the card grids — every grid defaults to **Attention first**, bucketed by health tier so cards only move when they cross a tier; renders in `.fb-tail` and is **not** cleared by "Clear filters"), `<MenuChip>` (popover shell shared by FilterChip + SortChip), `<ReleaseBadge>`/`<ReleasePill>`/`hasNewRelease` (release detection, informational), `<RelTime>`, `<Pager>`, `<SortTh>`/`sortRows`, `<RetryCountdown>` + maps + `MOD_KEY`. |
| `Shell.jsx` | `<Sidebar>` (canonical 8-item nav, ARIA `navigation`, attention-only count, plus the debug-only *Demo state* switch) and `<Topbar>` (health indicator + diagnostics dropdown · search · palette · theme · user). |
| `Dashboard.jsx` | Exception-first dashboard: inventory strip, Problems, Available maintenance, Recent activity. |
| `Workloads.jsx` | Workload table with Type / status / update / flags / quick actions + filters + empty state. |
| `WorkloadDetail.jsx` | Signature screen: action bar, Image & update panel, update/rollback forensics, instances, timeline. |
| `ContainerDetail.jsx` | Instance-level detail route (ownership-aware actions, sibling navigation, full field groups). |
| `DetailParts.jsx` | Shared detail primitives: `<DetailActionBar>`, `<ActionBtn>` / `<ProgressBtn>` (disabled-with-reason + inline run progress), `<Section>`, `<KV>`, `<CopyableId>`, `<Signal>`, `<PortsTable>` / `<NetworksTable>` / `<MountsTable>`, `<ChipList>` (redacted env/labels), `<LogsSupport>`, `<SiblingList>`, `ownerType()`. |
| `NodeDetail.jsx` | `<NodeDetail>` (agent status, summary cards, workloads, prune preview) and `<Containers>` (instance table). |
| `Resources.jsx` | Networks / Volumes / Configs / Secrets / Images, with removal preflight. |
| `Settings.jsx` | Settings IA; Appearance (theme + reduce-motion + density) is wired. |
| `MiscViews.jsx` | `<Nodes>` (operational list), `<Activity>` + shared `<ActivityRows>`. |
| `Maintenance.jsx` | Maintenance job list (rows open detail; Run now / Dry run inline). |
| `MaintenanceDetail.jsx` | Job detail on the single-scroll pattern: scope & targets, schedule, last-run report, run history. |
| `MaintenanceOverlays.jsx` | Dry-run sheet (blast-radius + *would refresh / would delete* framing) and the creation/edit flow. |
| `Overlays.jsx` | `<ConfirmModal>` (with preflight block), `<CommandPalette>`, `<RuntimePanel>` (the bottom-docked logs / terminal / inspect / consumers surface — push layout, drag-resizable, auto full screen), `<Toasts>`. |
| `App.jsx` | State, routing for the 8 nav items, global keyboard (g-chord / palette / esc), banners, and confirm/panel/toast orchestration. The `.ws-body` wrapper is the workspace the page and the runtime panel share. |
| `buttons.css` | **Canonical `.btn` component** — variants / sizes / states (+ `.lg` marketing size) and the `.has-tip` disabled-reason tooltip pattern; single source shared with the preview cards and the web kit. |
| `badges.css` | **Canonical status & indicator vocabulary** — `.pill` / `.sbadge` / `.ubadge` / `.badge` / `.typechip` / `.stale` / `.chip` / `.qa` `.iconact`, single source shared with the preview cards. |
| `inputs.css` | **Canonical form-input contract** — field/label/input shell, focus ring, invalid/help messages (`.fmsg`/`.fhelp`). |
| `surfaces.css` | **Canonical shared surfaces** — card, skeleton + progress bar, empty state, banner family, agent-offline block, connection-lost strip, toast. |
| `forensics.css` | **Canonical digest & diff vocabulary** — `.digest`/`.digline`/`.hash declared\|same\|diff` + the compact preflight `.pf-diff`. |
| `tables.css` | **Canonical data table & list furniture** — `.tbl` contract (density-aware), sortable `.th-sort` headers, `.pager` (+ `.stream`), `.reltime`, `.tz-badge`. |
| `dialog.css` | **Canonical confirm-dialog shell + dangerous-action preflight** — `.modal`/`.mh`/`.mi`/`.mt`/`.md`/`.scope`/`.mf` and the `.preflight`/`.pf-row` blast-radius block; single source shared with the preview cards (confirm-dialog, dangerous-action). |
| `console.css` | App-shell + screen styles; imports the seven canonical component files first and only **extends** their contracts (pinned columns, mobile `.flip`, palette/dryrun modal reuse, app chrome). |
| `maintenance.css` | Maintenance list/detail, dry-run sheet, job editor styles. |
| `pickers.css` | Date / time / range picker styles. |

## Detail pages & state coverage

Workload, Container, and Maintenance-job detail share one **single-scroll pattern**: a sticky
identity

- canonical action band → only the state signals that apply right now (most-urgent first, always
  icon + text, never color alone) → a grid of grouped spec sections, activity/timeline last. Unknown
  Docker-API fields render as a muted `—`; env/secret **values** are always redacted (names only).

- **Cross-screen links:** Instances row → Container Detail (or **task inspect** when a Swarm task
  failed before a container existed, `containerId: null`); Container Detail → parent workload (when
  ownership is derivable) + sibling instances; both → Node detail.
- **Ownership-aware container actions:** Swarm task restart/stop is *discouraged* (steers to the
  service-level rolling action); Compose warns the container may be recreated; standalone applies
  directly. Runtime actions disable on offline agents (inventory stays read-only + stale-marked).
- **Maintenance:** one verb — **Dry run** (never "preview"); scans have no dry run (already
  non-mutating). `file`-configured jobs disable Enable/Edit/Delete with a reason tooltip; `ui` jobs
  are fully editable. Run progress is inline on the button (`Run now → Running… → Done ✓`), not
  modal.
- **State galleries:** `preview/detail-states.html` (all detail states incl. offline, failed,
  rollback, registry-auth, distroless/no-shell, unsupported-logging-driver, digest-pinned) and
  `preview/maintenance-job.html` (job spec card).

## Notes for production

- The **pickers** (`DatePicker` / `TimePicker` / `RangePicker`) are styled in `pickers.css`,
  entirely on design-system tokens. `RangePicker` portals its popover to `<body>` so it never clips
  against the runtime panel; it composes the other two rather than reimplementing date/time logic. A
  standalone gallery of all three (states, formats, presets, inline/popover) lives in
  `preview/pickers.html`.
- Each `.jsx` exports its components to `window` (Babel scripts don't share scope). In production,
  use real ES modules / SFCs.
- Icons are Lucide; in Vue use `@lucide/vue` with `stroke-width="1.75"`. `index.html` pins the
  Lucide version `web/` resolves for `@lucide/vue`; bump both together.
- Components are intentionally cosmetic — wire real state to TanStack Query and the Runhold API.
- All destructive actions route through `ConfirmModal` with an explicit blast-radius description and
  an IaC-safety reassurance line. Keep that pattern.
