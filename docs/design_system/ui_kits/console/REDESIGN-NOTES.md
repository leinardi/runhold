# Workload Detail + Container Detail — redesign notes

A design pass over the two detail screens of the Runhold console UI kit. Both
are now **single scrollable pages**: a sticky identity + canonical action band,
then state-specific troubleshooting signals, then a 12-column grid of grouped
spec sections. Comfortable density is the default; compact and light/dark are
inherited from the existing token system. Desktop / tablet / mobile collapse the
grid (12 → 6 → 1) and wrap the action bar.

Files: `WorkloadDetail.jsx` (rewritten), `ContainerDetail.jsx` (new),
`DetailParts.jsx` (new shared parts), `data.js` (enriched), `App.jsx` +
`NodeDetail.jsx` (routing & list wiring), `console.css` (new detail layout),
`preview/detail-states.html` (state-reference gallery).

## How information is prioritized

Most operator-urgent first, top to bottom:

1. **Identity + status + canonical actions** — pinned in a sticky band so the
   answer to "what is this, is it healthy, what can I do" never scrolls away.
2. **State signals** — only the banners that apply right now (offline, failed,
   updating, rollback, registry-auth, job, no-shell, unsupported logs, desired ≠
   current), most-urgent first. Each is icon + title + body, never color alone.
3. **Spec sections** — Image & update leads (it's the Runhold-specific
   decision), then identity/placement/runtime, then configuration, instances,
   and activity/timeline last as reference.

Within a section we show only what the Docker API actually provides; unknown
fields render as a muted `—`, never a guessed value. Env and secret **values**
are always redacted (names only).

## How the two screens link to each other

- **Workload Detail → Container Detail.** The Instances table row opens the
  Container Detail for that instance's container ID. Rows are real buttons:
  click, Enter, or Space, with `aria-label` and `focus-visible`.
- **Workload Detail → task inspect.** If a Swarm task failed *before* a
  container existed (`containerId: null`, e.g. a rejected/unschedulable task),
  the row is tagged `task` and opens **task inspect** on the parent workload
  instead — there is no instance page to show.
- **Container Detail → Workload Detail.** When ownership can be derived (Swarm
  service name or Compose project/service labels) the detail shows a breadcrumb
    - an "Open parent workload" affordance + an inline parent link in Ownership.
      Standalone containers omit it — there is no parent to link to.
- **Container Detail → siblings.** A Sibling-instances section lists the other
  containers of the same workload (and any failed-pre-container tasks, which
  route to task inspect). The current instance is marked and non-navigable.
- **Both → Node detail** via the node chips and the agent CTA.

## How the Instances section avoids unnecessary navigation

The table is compact (6 columns, the spec ceiling): **Instance · Node · State ·
Health/error · Age · Digest**. Those six answer the common debugging questions
— which replica, where, healthy or not, why (exit code / OOM / scheduling
error), how long, and is it on the expected image digest — without opening
Container Detail at all. State also shows `→ desired` when Swarm's desired state
differs from current. You only drill in when you need the full instance field
set (network, storage, process, limits, full IDs).

## How key states are represented (non-color-only, every time)

- **Agent offline** — amber `wifi-off` signal with last-contact time; *all*
  runtime actions (logs, terminal, restart, refresh, stop, remove) disabled with
  a reason tooltip; read-only inventory stays visible and stale-marked. "View
  node" CTA. Same treatment on Container Detail for the instance's node.
- **Agent degraded** — distinct amber `activity` signal; actions stay **enabled**
  (the agent can still reach Docker) but telemetry is flagged as possibly lagging.
- **Failed / exited** — red `circle-x` signal carrying the error, exit code, and
  finished time; the failed instances and timeline sit right below.
- **Rollback (started / paused / completed)** — phase-aware signal +
  `Rollback detected` badge + a dedicated **Update & rollback forensics** panel
  (requested ref, resolved digest, previous spec, update state, window, and a
  per-task failure timeline).
- **Unsupported logging driver** — a Logs-support block states the driver
  doesn't expose logs to the Docker API; opening Logs explains this rather than
  showing an empty stream. Not framed as a Runhold failure.
- **Distroless / no shell** — Terminal disabled with "no shell to attach";
  framed as expected, with an info signal.
- **Registry auth / platform failure** — honest "registry auth failed" update
  state instead of a misleading "Current"; platform mismatch shown.
- **Digest-pinned** — Image panel explains there's no same-reference digest to
  refresh to; Refresh stays visible-but-disabled with that reason.

A static gallery of all 14 states lives at `preview/detail-states.html`.

## Action safety (observe, don't author)

- Runtime actions disable when the relevant agent is offline; inventory stays
  read-only + stale-marked.
- **Swarm service restart** is framed as rolling task recreation, not a service
  *definition* change. No arbitrary service-update controls are exposed.
- **Swarm task** restart/stop/remove on Container Detail are *discouraged*: the
  ownership signal and the confirmation copy steer you to the service-level
  action, and the toast notes Swarm will recreate the task.
- **Compose** container actions are allowed but the copy warns Compose/IaC may
  recreate the container later; **standalone** actions apply directly.
- Every dangerous action runs the existing preflight and reassures that the
  declared IaC / source definition is **not** edited.

## New reusable components (in `DetailParts.jsx`)

`<DetailActionBar>` (sticky canonical action bar) · `<ActionBtn>` (action with a
disabled-with-reason tooltip) · `<Section>` (titled card section) · `<KV>`
(label/value spec grid) · `<CopyableId>` (monospace id + copy) · `<Signal>`
(state troubleshooting banner: danger/warn/info/ok) · `<PortsTable>`
`<NetworksTable>` `<MountsTable>` (compact spec tables) · `<ChipList>` (env/label
chips with redaction) · `<LogsSupport>` (logging-driver support block) ·
`<SiblingList>` (sibling-instance links) · `ownerType()` helper. `StatusBadge`
gained `complete / exited / rejected / updating / starting / healthy` states.

## Docs to update after this pass

- **`features/ui/workloads.md`** — document the single-scroll layout, the
  required info groups, and the Instances→Container-Detail / →task-inspect rules.
- **`features/ui/containers.md`** — Container Detail now exists as a real
  instance-level route (not "click container → opens workload"); document the
  field groups, ownership-aware actions, and sibling navigation.
- **`features/ui/actions-and-edge-cases.md`** — record the ownership-aware
  container action matrix (Swarm discouraged / Compose recreate-hint / standalone
  direct) and the disabled-with-reason tooltip pattern.
- **`features/ui/error-empty-loading-states.md`** — add the Logs-support
  (unsupported-driver) and distroless/no-shell representations.
- **`features/observability/tasks.md`** — note the "failed before container
  existed → task inspect" path surfaced from the Instances table.

---

## Maintenance — redesign notes (second pass)

Brings Maintenance up to the detail-redesign bar. Files: `Maintenance.jsx`
(list, split out of `MiscViews.jsx`), `MaintenanceDetail.jsx` (new job detail),
`MaintenanceOverlays.jsx` (dry-run sheet + creation/edit flow), `maintenance.css`,
`data.js` (run history with per-target results; fixtures for a failed run, a
partially-skipped run, and an offline-agent target), `App.jsx` (routing +
handlers), `preview/maintenance-job.html` (spec card).
`features/ui/maintenance.md` was rewritten to match — it is the contract.

## Spec conflicts found, and how each was resolved

1. **`.detail-grid` (1fr 320px) vs the single-scroll detail pattern.**
   maintenance.md pointed job detail at the legacy two-column grid that the
   Workload/Container redesign superseded. Resolved: job detail **adopts the
   new pattern** (sticky identity + canonical action band → signals → grouped
   `.wd-grid` sections); the spec now says so explicitly. philosophy.md's
   `.detail-grid` reference remains accurate only for Node Detail.
2. **Row action set (`Run now / Dry run / History / View config` icons) vs
   canonical band.** History and config are not actions — they are detail
   content. Resolved: rows keep Run now + Dry run; the row itself opens the
   detail page, where the canonical band is Run now / Dry run / Enable–disable /
   Edit schedule / ⋯ Delete.
3. **"Configured by file · UI editing disabled" vs the new-job flow.** The old
   spec implied all jobs were file-configured, which contradicts a creation
   flow. Resolved with a per-job **config source**: `ui` jobs are fully
   editable; `file` jobs disable Enable/disable, Edit schedule, and Delete with
   the disabled-with-reason tooltip (the file stays the source of truth). Run
   now / Dry run work for both.
4. **"Preview" (prune) vs "Dry run".** One verb everywhere now: **Dry run**.
   Node Detail's "Prune preview" remains as the node-scoped sibling and shares
   the same framing.
5. **Scan example said "Updated: 0 (dry run)".** That conflated monitor-only
   with dry-run. Resolved: scans report what they *saw*, never "updated 0"; and
   scan jobs have **no dry run** (disabled with the reason — every scan run is
   already non-mutating).
6. **Modal-vs-inline run progress.** The old kit confirmed every Run now in a
   modal and reported via toast only. Resolved per states.md: confirmation
   happens *before* the run where the run mutates (digest refresh → standard
   confirm; prune → danger preflight; scan → none), but progress is always
   **inline on the button** (`Run now → Running… → Done ✓`), with a completion
   toast carrying "View in activity".

## How information is prioritized (job detail)

1. **Identity + schedule state + canonical actions** — sticky, so "what is this
   job, is it on, what can I do" never scrolls away. The Enabled/Disabled pill
   (schedule state) and the last-run outcome (terminal result) stay distinct.
2. **State signals** — only what applies right now, most-urgent first: last run
   failed → registry auth failing → targeted node offline (with View node) →
   job disabled. Icon + label always; offline stays in the amber family.
3. **Sections** — Scope & targets leads (it is the blast radius at rest), then
   Schedule, then the last-run report, then run history as reference. Per-target
   results are monospace — they are machine truth.

## How dry-run framing protects the IaC invariant

The dry run is where a maintenance job is most tempted to sound like a deploy
tool, so the sheet is built around three guards: (1) the **blast radius is a
headline sentence naming targets, nodes, skips, and unreachables** before any
button runs anything; (2) the prediction vocabulary is *Would refresh / Would
delete* — outcome language, never "will upgrade/deploy"; policy skips
(pinned, monitor-only) are shown as policy, and digest changes are shown as
`old → new` digests for the *same* reference; (3) every sheet ends with the
explicit reassurance — prune names permanence ("Deletion is permanent … IaC
will not be affected"), refresh names the non-upgrade rule. "Run now" from the
sheet still routes through the normal confirmation; the dry run itself never
mutates and never needs confirming.

## Parts reused vs extended

**Reused as-is** from `DetailParts.jsx`: `Section`, `KV`, `Signal`,
`ActionBtn` (disabled-with-reason throughout: file-managed jobs, scan dry-run,
all-targets-offline), `DetailActionBar`, `CopyableId`; plus `Pill`,
`StatusBadge` vocabulary, `OverflowMenu`, `Empty`, `Stale` conventions from
`common.jsx`, and the existing `.modal` / preflight / toast surfaces.

**Extended (one genuine gap):** `ProgressBtn` added to `DetailParts.jsx` — the
inline action-progress button states.md mandates (`idle → running → done`,
never a modal) existed nowhere as a part. It composes the same
disabled-with-reason tooltip contract as `ActionBtn`.

**New, maintenance-scoped (views, not parallel primitives):** `RunOutcome`
(shared run-result vocabulary + the `would` prediction kind), `TargetResults`
(mono per-target table), `DryRunSheet`, `JobEditor`, `MaintRow`.
