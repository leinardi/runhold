# Maintenance

[Feature index](../README.md) / [UI](README.md) / Maintenance

> **Canonical UI:** [`ui_kits/console/index.html`](../../design_system/ui_kits/console/index.html) →
> Maintenance. Implemented in
> [`ui_kits/console/Maintenance.jsx`](../../design_system/ui_kits/console/Maintenance.jsx) (list),
> [`ui_kits/console/MaintenanceDetail.jsx`](../../design_system/ui_kits/console/MaintenanceDetail.jsx)
> (job detail), and
> [`ui_kits/console/MaintenanceOverlays.jsx`](../../design_system/ui_kits/console/MaintenanceOverlays.jsx)
> (dry run + job creation). Spec card:
> [`preview/maintenance-job.html`](../../design_system/preview/maintenance-job.html).
>
> **Visual contracts:**
> layout → [`components/layout.md`](../../design_system/components/layout.md),
> states → [`components/states.md`](../../design_system/components/states.md).

---

Maintenance is one of the few places where a feature-category page makes sense because jobs are
their own objects. A maintenance job **schedules a runtime action** — refreshing same-reference
digests, scanning registries, or pruning unused runtime objects. No maintenance surface authors
deployments: a digest refresh is never a version upgrade, and nothing here edits Compose files,
service definitions, or image tags.

## Page layout (list)

There are no filters on the Maintenance page. The page header includes a secondary **"New job"**
button.

Jobs are grouped into three separate `.card` blocks, each with a card header (icon + title + count):

- **Image digest refresh jobs**
- **Image scan / monitor-only jobs**
- **Prune jobs**

All three group cards always render. An **empty group** shows an invitation row (icon tile +
one-sentence explanation + a "New … job" button that opens the creation flow with the type
preselected). Empty-group copy invites creating a job and never implies Runhold edits IaC.

Within each card, jobs render as `.maint-row` horizontal rows. **The whole row opens the job's
detail page** (click / Enter / Space, with a trailing chevron affordance). A row contains:

- An icon tile (the job-type glyph).
- Name + schedule/scope sub-line.
- A schedule-state pill — **Enabled** (ok) or **Disabled** (neutral). The pill is the schedule
  state; it is never conflated with the last run's outcome.
- An **offline-target marker** when any targeted node's agent is offline: an amber pill (`wifi-off`
  icon + "N targets offline") with a tooltip naming the nodes. Offline targets are skipped and
  reported — never silently hidden. If **all** targeted agents are offline, Run now and Dry run
  disable with that reason; otherwise they stay enabled.
- A last-run outcome line (monospace): outcome glyph + label (`OK / Partial / Skipped / Failed`,
  icon + text, never colour alone), the run timestamp, and its one-line detail. A job with no runs
  yet reads *"No runs yet — first run \<next\>."*
- A next-run label (`next in 12h`, or `paused` when disabled).
- A quick-action toolbar: **Run now** (primary, inline progress) + **Dry run** (secondary). Scan
  jobs render Dry run disabled-with-reason ("Monitor-only — every scan run is already
  non-mutating"). History and config live on the job detail page, not in the row.

**Run now is inline progress, never a modal:** `Run now → Running… → Done ✓` on the button itself
(resets after ~3 s). Mutating job types confirm first — digest refresh gets a standard confirmation
(it rolls tasks), prune gets the dangerous-action preflight. An image scan reads registries and
changes nothing on a node, so its Run now starts it with no confirmation. The *run* itself always
reports inline plus a completion toast with a "View in activity" action.

Below the three job cards, a fourth card shows **Recent runs** as a `.tbl.flip` table with columns:
When, Job, Result, Detail, Duration, plus a per-row jump (`arrow-up-right`) to the run's audit
entries in Activity. Rows are clickable and open the run's job detail.

The `.tbl.flip` pattern activates on mobile — see [Viewports — Tables →
Cards](viewports.md#tables--cards). At ≤ 768 px, maintenance job rows wrap; the result line and
action toolbar each go full-width on their own lines.

## Job detail

Each job has a detail page. It follows the **detail-redesign pattern** — a **single scrollable
page**, *not* the legacy `.detail-grid` (`1fr 320px`) two-column layout:

1. **Sticky identity + canonical action band** — back link, job name + type chip (`Digest refresh` /
   `Image scan` / `Prune`), substatus (schedule pill · cadence · next run · last-run outcome, all
   mono where machine-truthful), and the canonical actions: **Run now** (primary, inline progress) ·
   **Dry run** · **Enable/Disable** · **Edit schedule** · **⋯ → Delete job** (danger).
2. **State signals**, most-urgent first — each icon + title + body, never colour alone:
    - *Last run failed* (danger, `circle-x`) — names the failing run and points at the per-target
      results below.
    - *Registry authentication is failing* (danger, `lock`) — names the registry, the error, the
      affected target, and where to fix it (Settings → Registries).
    - *A targeted node is unreachable* (warn, `wifi-off`) — names the node (s) + last contact,
      states that offline targets are skipped and reported, with a "View node" CTA. If **all**
      targets are offline, Run now / Dry run disable with that reason.
    - *Job is disabled* (info, `pause`) — scheduled runs paused; Run now and Dry run still work.
3. **Grouped sections** (12-column `.wd-grid`):
    - **Scope & targets** (col-8) — scope, workload/node counts, clickable node chips (offline nodes
      carry a `wifi-off` mark), policy exclusions (pinned / monitor-only are skipped), and a
      one-line statement of what a run does — runtime-only framing, always. Prune jobs show the
      policy keys in mono with a plain-language gloss (`until=168h`, `volumes=false`,
      `all_images=false`) and a "Never touched" line.
    - **Schedule** (col-4) — cadence, next run (absolute, mono), overlap rule, on-failure behaviour,
      and **config source**. A cadence's time of day is the schedule's zone's
      (`maintenance.timezone`), so wherever a cadence is shown it names that zone (`Daily · 08:30
      UTC`), while run times read in the viewer's zone. The config source is either *"Created in
      Runhold by \<actor\>"* (UI-managed) or the job's config key (`maintenance.digest_refresh`)
      with *"UI editing disabled — this file is the source of truth."* — never the config file's
      path, which would tell every signed-in user, viewers included, where the controller keeps its
      configuration. File-managed jobs disable Enable/Disable, Edit schedule, and Delete with that
      reason; Run now and Dry run remain available.
    - **Last run outcome** (col-12) — outcome + timestamp + trigger + duration in the header; the
      run's summary count line and a **per-target results table in monospace** (Target · Node ·
      Result · Detail), with a trailing "N more targets · no change" line and a "View audit entries
      →" link.
    - **Run history** (col-12) — When · Trigger · Result · Summary · Duration. Each row **expands in
      place** to its per-target results (monospace) and carries an `arrow-up-right` jump to the
      run's audit entries in Activity. History is the record of runs; Activity is the audit log —
      the affordance links them, it does not duplicate them.

## Dry run (preflight)

Dry run is the maintenance preflight. It opens a result sheet (bottom sheet on mobile) that **names
the blast radius precisely before anything runs**:

- A brief "computing against live runtime state" progress line, then:
- A headline **blast-radius summary** — e.g. *"Would refresh 2 workloads on castor and pollux · 2
  skipped: pinned tag, monitor-only · 1 unreachable: helios."* Prune: *"Would delete 11 stopped
  containers, 34 dangling images, and 1.8 GB of build cache across castor, pollux, and rhea · ~11.1
  GB reclaimable · helios skipped: agent offline."*
  The skipped count names its reasons, each with its count when more than one target shares it:
  *"Would refresh 0 of 18 scanned services · 18 skipped: semver pinned (12), monitor-only (6)"*
  (QA-188).
- The per-target table (mono) using the shared result vocabulary plus the prediction kind **Would
  refresh / Would delete** (`circle-dashed`, info hue). A Swarm service's line names no node of its
  own, so its Node cell lists the nodes the service runs on.
- Policy notes, always ending with the IaC reassurance. Prune dry-run lists exactly what would be
  deleted and states **"IaC will not be affected."**
- Footer: the runtime-only scope line + **Close** and **Run now…** — Run now routes through the same
  confirmation as the action-bar button. A dry run itself never mutates anything and requires no
  confirmation.

Scan jobs have no dry run (the button is disabled with the reason) — a scan is already non-mutating.
Node detail's "Prune preview" is the node-scoped sibling of the prune job's dry run; both share the
"running resources are never touched / volumes opt-in" framing.

## New job flow

"New job" (page header, or an empty group's invite) opens a creation overlay:

1. **Job type** — three cards: *Image digest refresh* ("…Same reference only — never a version
   upgrade."), *Image scan* ("Monitor-only — a scan never changes anything."), *Prune* ("…Running
   resources are never touched.").
2. **Configure** — name, scope (all / selected), cadence + time (UTC), and per-type options: prune
   exposes the age filter and a volumes opt-in (off by default, flagged as permanently deleting
   data); digest refresh states — not asks — that update policies always apply and majors stay
   informational.

The footer always carries: *"Runtime only — this never edits Compose files, service definitions, or
image tags."* Creating, enabling/disabling, rescheduling, and deleting a job are all auditable;
their toasts say so. Deleting confirms with count + irreversibility (*"…This cannot be undone. Past
runs and their audit entries are kept. IaC will not be affected."*). UI-created jobs are
`source: ui` (fully editable); file-declared jobs are `source: file` (read-only in the UI, as
above).

Run reports use the loading, empty, and error patterns defined in [Error, empty, and loading
states](error-empty-loading-states.md). Result toasts for `Run now` and `Dry run` follow
[Notifications and toasts](notifications-and-toasts.md#toast-results).

## Related

- [Scheduled maintenance](../maintenance.md)
- [Notifications](../notifications.md)
- [Activity and settings](activity-settings.md)
- [Error, empty, and loading states](error-empty-loading-states.md)
- [Notifications and toasts](notifications-and-toasts.md)
