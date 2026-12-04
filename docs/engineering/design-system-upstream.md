# Design system changes to send upstream

The design lives in two claude.ai artifacts, pinned unedited in `docs/design_system/`
([Design export](../README.md#design-export)). A change the repository needs from the design is
never made in the snapshot: it is listed here, then worked off by publishing it to the artifacts and
syncing (`design-sync`). Remove an entry in the sync commit that brings it.

Paths are relative to `docs/design_system/`, the snapshot the notes were last checked against
(2026-12-04); a `features/` path is the spec page under `docs/features/`. The fixture,
`prototype/assets/8b6f14c5….js`, is `web/src/demo/data.js` as of the batch (a) sync.

The notes are worked off in batches, one sync commit each, in this order. A note that touches more
than one batch sits in the one that carries most of it, and names the others under "Also in".

## (a) Fixture

Done in the batch (a) sync (2026-12-04): the prototype loads `web/src/demo/data.js` as
`prototype/assets/8b6f14c5….js`. The notes it fixed only in part moved to (c), and an (a) still
named under "Also in" is a fixture part `data.js` does not carry yet.

## (b) Copy and wording

Done in the batch (b) sync (2026-12-04). Its two parts in design-system component files moved to
(d), which rebuilds `components/bundle.js`.

## (c) States and behavior

| Change | Where in the snapshot | What the snapshot does today | Also in |
| --- | --- | --- | --- |
| A node's disk pressure is the used share reaching 85%, the fixture stand-in for `node_disk_pressure`, and reclaimable space is never evidence of it; the Nodes card's disk label reads the used percentage ("53% used") and Node Detail's pressure badge names the used-of-total share | components/src/MiscViews.jsx `NodeCard`, `nodePressure`; prototype/NodeDetail.dc.html pressure badge (`pressure`, `nodeDisk`); components/src/common.jsx disk-pressure tip | Pressure is reclaimable above 5 GB, so castor reads "Disk pressure" at 53% used, and the card's label reads "64 / 120 GB" | (b) |
| A Swarm workload shows a Refresh history section after the forensics: Started (the browser's local date and time), Outcome chip, Actor, Old digest, New digest, Detail, with an empty state, and the Section Grid lists the section | components/src/WorkloadParts.jsx `RefreshHistoryTable`; prototype/WorkloadDetail.dc.html Refresh history section; features/ui/workloads.md § Section Grid | Partly done: the section renders from the fixture's `refreshHistory` (traefik's three runs, `[]` elsewhere) with Started in the browser's locale. Still missing: show the section for Swarm workloads only (now on every type); place it after the forensics (now after Instances); the `.rht-*`/`.outcome-*` CSS (it reuses `.tbl` and `RunOutcome`). The Section Grid spec line is on the repo side. | (d) |
| A Compose or standalone workload renders the container-backed sections: Identity names the Compose project, service, instance count and ownership (or the container name) with a copyable container ID; Placement lists the nodes; Runtime resources, Configuration metadata and Logs support read one named instance, with no CPU or memory and no Open logs button | prototype/WorkloadDetail.dc.html `idRows`, Placement `KV`, Runtime resources, Logs support (no `representativeOf`/`ContainerIdentity`/`ContainerBackedSections`) | Every workload renders the Swarm sections: service name, Source and Created, Mode/Replicas/Platform, CPU and memory, the workload's own labels and an Open logs button | (d) |
| A container-backed workload's Instances carry an "All instances" bar (Restart all, Stop all, Remove all) and an Actions column (Logs, Terminal, Restart/Stop/Remove this instance), and the instance name is the button that opens Container Detail | components/src/WorkloadParts.jsx `InstancesTable`; prototype/WorkloadDetail.dc.html Instances section | Every instance row is a button opening Container Detail, with no actions | (d) |
| Workload cards refuse Logs and Restart on a Compose or standalone workload ("Available for Swarm services only"). The rest of this row (Restart while an update is in flight, a stopped container's Terminal and an offline agent's Inspect on container cards) is done in the batch (d2f) sync. Open: the console's `WorkloadCard.vue` allows Logs and Restart on a single-container Compose or standalone workload and refuses them only with several instances ("use instance actions"); Terminal, Inspect and Remove are the Swarm-only ones | components/src/Workloads.jsx `CardActions` | The card refuses Logs and Restart only for an offline agent | (b) |
| A Swarm service's Placement has no Platform row, and the registry-auth signal names no platform: the Service API reports none | prototype/WorkloadDetail.dc.html Placement `KV`; components/src/WorkloadParts.jsx `workloadSignals` registry-auth signal | Placement lists "Platform linux/amd64" | (b) |
| Image & update ends with the server's sentence for why a digest refresh is unavailable ("an agent backing this workload is offline", "digest refresh is not available for this workload type"), as `workloads.md` § Per-type section rendering asks | components/src/WorkloadParts.jsx `ImagePanel` (no `refreshUnavailableOf`); prototype/WorkloadDetail.dc.html `refreshTip` | No reason is given | (b) |
| Activity's Export is a menu, Export as CSV and Export as NDJSON, each downloading every event the filters match; `OverflowMenu` takes `text` and `icon` for a labelled trigger | prototype/Activity.dc.html page head (PageHead actions slot); components/src/common.jsx `OverflowMenu`; features/ui/activity-settings.md | Export is a plain button with no action | (d) |
| A maintenance job card reads the schedule as its cron and cadence with no zone or scope (`0 2 * * * · Daily · 02:00`), counts every target that cannot run in its offline marker (an offline agent or an unreachable Docker daemon; none on a scan job, which never dispatches), dates its last run beside the run's counts line ("Failed last run 2026-06-03 02:00 · 2 refreshed · 1 failed"), and renders the last-run and next-run times through `RelTime` | components/src/Maintenance.jsx `MaintRow`, `offlineTargets` (no `cadenceOf`, no `countsLine`); fixture `schedule`/`scope` | `0 2 * * * · Daily · 02:00 UTC · All workloads` (a zone and a scope the API does not carry), only offline agents counted and the marker on the scan job too, the run's hand-written detail, plain-text times | (a) |
| Maintenance's Recent runs When, the job page's run history When and its last run render as dated times (the rest of this row, `RelTime` in Settings and Images, is done in the batch (d2c) sync). Open: the console renders these through `LocalStamp`, an absolute time in the viewer's zone, not an age, and `maintenance.md` says run times read in the viewer's zone, which the Recent runs card's `UTC` meta contradicts | components/src/Maintenance.jsx, prototype/Maintenance.dc.html, prototype/MaintenanceDetail.dc.html | Plain-text UTC stamps | (d) |
| The container card's badge and attention sort read an exited or dead container as Failed, as `containers.md` specifies: the fixture's backup-runner.1.b1k2u3 is exited Open: the console's `containerStatus` reads an exited container with exit code 0 as Complete, and the fixture's backup-runner.1.b1k2u3 exited 0, so this row and the console disagree on it | components/src/NodeDetail.jsx `ContainerCard`; prototype/Containers.dc.html `C_TIER` | Only `failed` and `rejected` read as Failed, so the exited container sorts as settled | — |

## (d) Components and CSS

This section's rows are done in the batch (d1) and (d2a) syncs (2026-12-04). An open (c) or (e)
row that names (d) under "Also in" still has a component or CSS part, which ships with that row:
`components/bundle.js` is rebuilt from `components/src/`, and `bundle.css` repeats each style edit.

## (e) Tokens

| Change | Where in the snapshot | What the snapshot does today | Also in |
| --- | --- | --- | --- |
| `--modal-w: 452px` and `--modal-icon: 36px` | tokens.json / tokens.css / tokens.md § Modal tokens; colors_and_type.css; components/styles/dialog.css `.modal`, `.mi` | The kit's `dialog.css` writes 452px and 36px | (d) |
| A Shell tokens table with `--topbar-h: 54px` in `tokens.json` and `tokens.md` (the spec: visual/tokens.md § Shell; `web/src/styles/tokens.css` defines it) | `tokens.json`, `tokens.md` | No shell token; the top bar's height is a literal | — |
