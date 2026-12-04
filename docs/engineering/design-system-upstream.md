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
| The workload card's Refresh digest is refused while an update is in flight ("Update in progress — wait for completion"), as Restart beside it is and as the refresh matrix in `workloads.md` says | components/src/Workloads.jsx `CardActions` (rendered via WorkloadCard on prototype/Workloads.dc.html) | Only an offline agent refuses it, so payments, mid paused rollback, offers it on the card while its detail page refuses it | — |
| A node's disk pressure is the used share reaching 85%, the fixture stand-in for `node_disk_pressure`, and reclaimable space is never evidence of it; the Nodes card's disk label reads the used percentage ("53% used") and Node Detail's pressure badge names the used-of-total share | components/src/MiscViews.jsx `NodeCard`, `nodePressure`; prototype/NodeDetail.dc.html pressure badge (`pressure`, `nodeDisk`); components/src/common.jsx disk-pressure tip | Pressure is reclaimable above 5 GB, so castor reads "Disk pressure" at 53% used, and the card's label reads "64 / 120 GB" | (b) |
| A Swarm workload shows a Refresh history section after the forensics: Started (the browser's local date and time), Outcome chip, Actor, Old digest, New digest, Detail, with an empty state, and the Section Grid lists the section | components/src/WorkloadParts.jsx `RefreshHistoryTable`; prototype/WorkloadDetail.dc.html Refresh history section; features/ui/workloads.md § Section Grid | Partly done: the section renders from the fixture's `refreshHistory` (traefik's three runs, `[]` elsewhere) with Started in the browser's locale. Still missing: show the section for Swarm workloads only (now on every type); place it after the forensics (now after Instances); the `.rht-*`/`.outcome-*` CSS (it reuses `.tbl` and `RunOutcome`). The Section Grid spec line is on the repo side. | (d) |
| A Compose or standalone workload renders the container-backed sections: Identity names the Compose project, service, instance count and ownership (or the container name) with a copyable container ID; Placement lists the nodes; Runtime resources, Configuration metadata and Logs support read one named instance, with no CPU or memory and no Open logs button | prototype/WorkloadDetail.dc.html `idRows`, Placement `KV`, Runtime resources, Logs support (no `representativeOf`/`ContainerIdentity`/`ContainerBackedSections`) | Every workload renders the Swarm sections: service name, Source and Created, Mode/Replicas/Platform, CPU and memory, the workload's own labels and an Open logs button | (d) |
| The Networks table always has an IP column, "—" where the address is unknown, as on a Swarm service whose spec names networks but not task addresses; the network name is plain text and the address caption-sized monospace | components/src/DetailParts.jsx `NetworksTable` | The IP column appears only when some network carries an address | (d) |
| A container-backed workload's Instances carry an "All instances" bar (Restart all, Stop all, Remove all) and an Actions column (Logs, Terminal, Restart/Stop/Remove this instance), and the instance name is the button that opens Container Detail | components/src/WorkloadParts.jsx `InstancesTable`; prototype/WorkloadDetail.dc.html Instances section | Every instance row is a button opening Container Detail, with no actions | (d) |
| A redacted environment variable chip shows the name alone, with no "••••" value placeholder: the list's label says values are redacted | components/src/DetailParts.jsx `ChipList` | Each redacted chip carries a "••••" value | (b) |
| Workload cards refuse Logs and Restart on a Compose or standalone workload ("Available for Swarm services only") and Restart while an update is in flight ("Update in progress — wait for completion"); container cards refuse Terminal on a stopped container ("Container is not running") and Inspect when the agent is offline | components/src/Workloads.jsx `CardActions`; components/src/NodeDetail.jsx `ContainerCard` | The cards refuse only for an offline agent, and a container card's Inspect never | (b) |
| A workload that declares `runhold.description` shows it verbatim under the header line | prototype/WorkloadDetail.dc.html detail band (no `.wl-description`) | The description appears only among the labels | (d) |
| A Swarm service's Placement has no Platform row, and the registry-auth signal names no platform: the Service API reports none | prototype/WorkloadDetail.dc.html Placement `KV`; components/src/WorkloadParts.jsx `workloadSignals` registry-auth signal | Placement lists "Platform linux/amd64" | (b) |
| Image & update names a standalone container's own image as its declared reference, as on the other kinds | components/src/WorkloadParts.jsx `ImagePanel` Declared row | A standalone container reads "— (no declared reference)" | — |
| Image & update carries release information in one line under the status note: the release badge with "Upstream published … — informational; adopt it in your IaC." for a newer version, the release candidates as chips when there are several, and "Release check failed — …" or "Version scheme not read — …" when the check could not answer; nothing newer says nothing | components/src/WorkloadParts.jsx `ImagePanel`; components/src/common.jsx `RELEASE_BADGE`/`hasNewRelease`; prototype/assets/8b6f14c5….js (fixture) | Partly done (WorkloadParts.jsx:101-108 shows ReleaseBadge plus 'Upstream published … — informational; adopt it in your IaC.' in one rel-list line under the note. But :86 still renders a separate pinned `w.releases` list.). Still missing: Drop the separate pinned `releases` list. Show release candidates as chips when there are several. Add the 'Release check failed — …' and 'Version scheme not read — …' lines: there is no RELEASE_UNANSWERED, and RELEASE_BADGE (common.jsx:137) covers only patch/minor/major, so the fixture's scheme-not-understood (:456) shows nothing. Add the `.rel-all` CSS. | (d) |
| Image & update ends with the server's sentence for why a digest refresh is unavailable ("an agent backing this workload is offline", "digest refresh is not available for this workload type"), as `workloads.md` § Per-type section rendering asks | components/src/WorkloadParts.jsx `ImagePanel` (no `refreshUnavailableOf`); prototype/WorkloadDetail.dc.html `refreshTip` | No reason is given | (b) |
| Activity's Export is a menu, Export as CSV and Export as NDJSON, each downloading every event the filters match; `OverflowMenu` takes `text` and `icon` for a labelled trigger | prototype/Activity.dc.html page head (PageHead actions slot); components/src/common.jsx `OverflowMenu`; features/ui/activity-settings.md | Export is a plain button with no action | (d) |
| The Images row header is the reference alone: platform is surfaced through the multi-arch row expansion, as `resources.md` § Images says | prototype/Resources.dc.html images row header (`sortOfIm` ref render); components/styles/screens.css `.imgtbl .im-plat` | The platform is printed under every reference | (d) |
| A maintenance job card reads the schedule as its cron and cadence with no zone or scope (`0 2 * * * · Daily · 02:00`), counts every target that cannot run in its offline marker (an offline agent or an unreachable Docker daemon; none on a scan job, which never dispatches), dates its last run beside the run's counts line ("Failed last run 2026-06-03 02:00 · 2 refreshed · 1 failed"), and renders the last-run and next-run times through `RelTime` | components/src/Maintenance.jsx `MaintRow`, `offlineTargets` (no `cadenceOf`, no `countsLine`); fixture `schedule`/`scope` | `0 2 * * * · Daily · 02:00 UTC · All workloads` (a zone and a scope the API does not carry), only offline agents counted and the marker on the scan job too, the run's hand-written detail, plain-text times | (a) |
| Every row time renders through `RelTime`, a `<time>` with its absolute form on hover: Settings → Agents' Last seen and Revoked, Terminal's Started and Last input, Maintenance's Recent runs When, the job page's run history When and last run, and Images' Last checked ("failed " before it). Given only an age, `RelTime` dates it back from the dataset's clock; `mono={false}` keeps an age in a sans cell | components/src/common.jsx `RelTime` (no `absFromRel`, no `mono` prop); prototype/Settings.dc.html, components/src/Maintenance.jsx, prototype/Maintenance.dc.html, prototype/MaintenanceDetail.dc.html, prototype/Resources.dc.html (no `CheckAge`) | Only Activity used `RelTime`; the other times were plain text | (d) |
| Volumes' Last seen used renders through `RelTime`, an age with its absolute form on hover, as the console's other row times do | prototype/Resources.dc.html volumes Last seen used column | Plain text ("now", "94d ago") with no `<time>` | — |
| The container card's badge and attention sort read an exited or dead container as Failed, as `containers.md` specifies: the fixture's backup-runner.1.b1k2u3 is exited | components/src/NodeDetail.jsx `ContainerCard`; prototype/Containers.dc.html `C_TIER` | Only `failed` and `rejected` read as Failed, so the exited container sorts as settled | — |

## (d) Components and CSS

This section's rows are done in the batch (d1) and (d2a) syncs (2026-12-04). An open (c) or (e)
row that names (d) under "Also in" still has a component or CSS part, which ships with that row:
`components/bundle.js` is rebuilt from `components/src/`, and `bundle.css` repeats each style edit.

## (e) Tokens

| Change | Where in the snapshot | What the snapshot does today | Also in |
| --- | --- | --- | --- |
| `--modal-w: 452px` and `--modal-icon: 36px` | tokens.json / tokens.css / tokens.md § Modal tokens; colors_and_type.css; components/styles/dialog.css `.modal`, `.mi` | The kit's `dialog.css` writes 452px and 36px | (d) |
| A Shell tokens table with `--topbar-h: 54px` in `tokens.json` and `tokens.md` (the spec: visual/tokens.md § Shell; `web/src/styles/tokens.css` defines it) | `tokens.json`, `tokens.md` | No shell token; the top bar's height is a literal | — |
