# DriftLock Console — UI kit

High-fidelity, interactive recreation of the **DriftLock runtime console**. This is a cosmetic
prototype (mock data, no real Docker connection) that demonstrates the product's screens, components,
and signature safe-action flows so they can be translated into the production Vue 3 + Vite stack using
shadcn-vue components on Reka UI primitives. This does **not** imply a full Nuxt app, Nuxt routing, SSR,
or any frontend-server behavior.

## Run it

Open `index.html`. It loads React 18 + Babel from CDN, Lucide for icons, the design-system tokens
(`../../colors_and_type.css`), and the kit styles (`console.css`).

## Try the flows

Navigation taxonomy is canonical per `navigation.md`: **Dashboard · Workloads · Containers ·
Resources · Nodes · Maintenance · Activity · Settings** (no Docs item; docs are empty-state CTA
targets only).

- **Dashboard** is exception-first: a small inventory strip, then **Problems** (clickable rows that
  jump to the affected workload/node), **Available maintenance** (digest refreshes + new-major rows with
  policy framing), and a compact **Recent activity** stream. Shows a **loading skeleton** on first paint.
- **Workloads** is the most-used screen — Type (Swarm/Compose/Standalone), icon-paired status badges, an
  **Update** column that always discloses the policy outcome, node chips, and the canonical quick-action
  toolbar (Logs / Restart / Refresh digest / ⋯).
- **Open a workload** → detail with the canonical action bar, an **Image & update** panel (declared /
  running / remote digest + framing), and **Update & rollback** forensics (open `traefik`).
- **Refresh a digest** → a dangerous-action **preflight** names the new digest target and the rolling-
  restart cost, reassures IaC is untouched → status resolves with a *View in activity* toast (the action
  is recorded in the Activity log, not surfaced as a runtime-drift badge).
- **Containers** — instance-scoped escape hatch with a full **Actions** column (Logs / Terminal /
  Restart / Inspect; disabled on offline-agent rows). Owner uses the canonical workload-type label.
- **Resources** — Networks / Volumes / Configs / Secrets / Images; removals open the dangerous-action
  **preflight**. Secrets show metadata only.
- **Nodes → a row** → node detail with **agent status** + expandable **prune preview**. `helios` is
  offline: its detail, the `redis-cache` / `rabbitmq` workloads, and instance rows show **stale** markers
  and **disabled** actions with reason tooltips.
- **Agent-offline banner** is always shown under the top bar while an agent is unreachable (assertive),
  with *View node →*. **Connection lost** — click the top-bar health indicator to toggle the
  controller-unreachable banner.
- **Command palette** — `Ctrl+K` / `⌘K` or `/`; destructive commands are tagged *confirm* and open the same
  preflight as the buttons — they never run on Enter. **g-chord** nav (`g d`, `g w`, …) and `?` shortcuts.
- **Logs viewer** (single **Live tail** toggle / search / download; `rabbitmq` shows the **driver-
  unavailable** state) and a resumable **terminal/exec** session (task + shell pickers, kill session).
- **Activity** — the audit/event log: snake_case action types, `HH:MM:SS`, actor, target, and a result
  detail column; filters include Resource / Node / Action type / Result / Trigger / Time range.
- **Settings → Appearance** owns the full **theme** selector (**System / Light / Dark**) and reduce-motion;
  the top bar includes a quick theme-cycle button that uses the same theme state.

## Files

| File                 | Role                                                                                                                                                                                                 |
|----------------------|------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `index.html`         | App shell; loads deps and mounts `<App>`.                                                                                                                                                            |
| `data.js`            | Mock cluster data on `window.DL` (nodes + agent/disk/prune, **workloads** + type/status/update/flags/forensics, tasks, containers, resources, merged timeline, maintenance, activity, logs, shells). |
| `icons.jsx`          | `<Icon name size>` — renders a Lucide glyph as inline SVG (React-safe).                                                                                                                              |
| `common.jsx`         | `<Pill>`, `<StatusBadge>` (icon+text), `<UpdateBadge>`, `<AgentPill>`, `<DriftBadge>`, `<Stale>`, `<Skeleton>`, `<Empty>`, `<Copyable>` + maps + `MOD_KEY`.                                          |
| `Shell.jsx`          | `<Sidebar>` (canonical 8-item nav, ARIA `navigation`, attention-only count) and `<Topbar>` (health indicator · search · palette · theme · user).                                                     |
| `Dashboard.jsx`      | Exception-first dashboard: inventory strip, Problems, Available maintenance, Recent activity.                                                                                                        |
| `Workloads.jsx`      | Workload table with Type / status / update / flags / quick actions + filters + empty state.                                                                                                          |
| `WorkloadDetail.jsx` | Signature screen: action bar, Image & update panel, update/rollback forensics, instances, timeline.                                                                                                  |
| `NodeDetail.jsx`     | `<NodeDetail>` (agent status, summary cards, workloads, prune preview) and `<Containers>` (instance table).                                                                                          |
| `Resources.jsx`      | Networks / Volumes / Configs / Secrets / Images, with removal preflight.                                                                                                                             |
| `Settings.jsx`       | Settings IA; Appearance (theme + reduce-motion + density) is wired.                                                                                                                                  |
| `MiscViews.jsx`      | `<Nodes>` (operational list), `<Maintenance>` (job action bar), `<Activity>` + shared `<ActivityRows>`.                                                                                              |
| `Overlays.jsx`       | `<ConfirmModal>` (with preflight block), `<CommandPalette>`, `<LogsDrawer>` (logs toolbar + resumable terminal), `<Toasts>`.                                                                         |
| `App.jsx`            | State, routing for the 8 nav items, global keyboard (g-chord / palette / esc), banners, and confirm/drawer/toast orchestration.                                                                      |

## Notes for production

- Each `.jsx` exports its components to `window` (Babel scripts don't share scope). In production, use
  real ES modules / SFCs.
- Production Vue UI uses shadcn-vue primitives from `web/src/components/ui/`; compose them into DriftLock
  components instead of changing generated primitive internals.
- Token values come from DriftLock semantic tokens and are bridged to shadcn-vue CSS variables.
- Icons are Lucide; in Vue use `lucide-vue-next` with `stroke-width="1.75"`.
- Components are intentionally cosmetic — wire real state to TanStack Query and the DriftLock API.
- All destructive actions route through `ConfirmModal` with an explicit blast-radius description and an
  IaC-safety reassurance line. Keep that pattern.
- After changing tokens, component contracts, preview cards, UI-kit screens, or screenshot-affecting copy,
  regenerate committed screenshots with `make docs-screenshots`.
