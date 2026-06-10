# Workload Detail + Container Detail — redesign notes

A design pass over the two detail screens of the DriftLock console UI kit. Both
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
3. **Spec sections** — Image & update leads (it's the DriftLock-specific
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
  showing an empty stream. Not framed as a DriftLock failure.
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
