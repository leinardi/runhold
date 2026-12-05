# Exploratory QA — pre-release, 2026-10-16

**Closed.** Hand-driven QA of the first release candidate, done to find what the automated suites
cannot see. Every finding below is fixed, each **Status** naming the commits that fixed it, and
every item under [To investigate](#to-investigate) has a verdict from the final lab pass of
2026-10-17.

- **Commit under test:** `7786f59e` (`main`).
- **Stack:** `make lab-up`, then `make lab-run` (controller + agent, `auth.mode: none`) on a
  single-node Swarm manager. Authentication was tested on throwaway controllers on `:8081`–`:8083`
  in `local_admin`, `api_tokens` and `reverse_proxy` modes, each with its own agent and database.
- **Tooling:** `playwright-cli` sessions at 1440×900, 768×1024 and 390×844; `curl` against the API;
  the `docker` CLI as the source of truth.
- **Areas:** dashboard and global chrome, command palette and shortcuts, workloads, containers,
  logs and terminal, resources, nodes, maintenance, activity, settings, authentication.

## How to use this file

- Each finding has a stable ID. A fix commit names it in its body (`Fixes QA-07.`), and the
  finding's **Status** line then records the short hash: `Fixed in abc1234`.
- A finding that will not be fixed for the first release says so on its **Status** line with the
  reason (`Deferred: …`), and moves to a GitHub issue when the repository goes public.
- **Evidence** says how far the finding was confirmed: *verified* means it was re-checked against
  the live API or the code after the session; *observed* means it was seen in the browser, with the
  cause located but not re-checked.
- Locations are as of the commit under test.

## Decisions

Product questions the session raised, decided on 2026-10-16. Each lands with the finding it
unblocks, including the spec change it names.

### D-1: a Swarm stack service's declared reference is its `com.docker.stack.image` label

`docker stack deploy` resolves the declared tag to a digest and writes `tag@sha256:…` into the
service spec, so today every stack-deployed service reads as digest-pinned and can never be
refreshed, and the Pinned copy ("change the pinned digest in your IaC") is wrong for a user whose
Compose file says `alpine:3.20`. Docker also stamps the reference the user declared into the
service's `com.docker.stack.image` label.

**Decision.** When a Swarm service carries `com.docker.stack.image` and that value names no digest,
it is the service's declared reference: the service is treated as a floating tag — update state,
release detection and, when its policy allows, same-reference refresh (`tag@sha256:old` →
`tag@sha256:new`, the shape [images §9.2](../../features/images.md) already describes). A service
without the label (`docker service create`), or whose label itself names a digest, stays
digest-pinned exactly as today. The label is only ever read, never written.

**Spec change.** [Images §9.3](../../features/images.md) replaces its "a tool may not always know"
heads-up with this rule; [Labels](../../features/labels.md) lists `com.docker.stack.image` as a
label Runhold reads. Unblocks QA-12 and the Pinned half of QA-11.

### D-2: Inspect redacts environment values on the controller

The detail pages already show environment variable names only, but `GET
/api/containers/{id}/inspect` (and the service inspect) return `Config.Env` with its values, so the
raw Inspect panel shows every value. Runhold never exports a secret value, and an environment value
often is one.

**Decision.** The controller replaces every environment value with a redaction marker before an
inspect payload leaves it; names stay. Treated as a bug, QA-28.

**Spec change.** The Inspect panel's section in
[Panels and overlays](../../features/ui/panels-and-overlays.md) states the redaction.

### D-3: Settings stays admin-only

[Security](../../features/security.md) lists "View settings" as admin-only, but a viewer can open
every Settings section and `GET /api/server/info` (auth mode, token names and roles, registry hosts)
answers a viewer with 200.

**Decision.** Enforce the spec: fail closed. Treated as a bug, QA-29. No spec change.

### D-4: `api_tokens` mode is API-only for the first release

In `api_tokens` mode a browser has no way to present a token, so the console shows "Controller
unreachable".

**Decision.** Documented as API-only for the first release; a token-entry screen is later work.
QA-19 still gives the console an honest "authentication required" state instead of "unreachable".

**Spec change.** [Configuration](../../features/configuration.md) and
[Security](../../features/security.md) say the mode serves the API only.

## High

### QA-01: Swarm task containers are shown as standalone

- **Observed:** every Swarm task container carries the Standalone chip and offers a direct container
  Restart on the Containers page; its link to the owning service is lost.
- **Cause:** the containers handler sends `swarmServiceId` / `swarmTaskId`
  (`internal/api/containers/handler.go:58`), while `api/openapi.yaml` and the console read
  `serviceId` / `taskId` (`web/src/composables/useContainerWorkloads.ts:115`). It also sends
  `finishedAt`, which the spec lacks — the response-parity test did not catch either drift.
- **Evidence:** verified (live API).
- **Status:** Fixed in e25fa3f4.

### QA-02: container start time, finish time and exit code are always null

- **Observed:** `startedAt`, `finishedAt` and the exit code are null for every container. Cards show
  "Uptime –", container detail Timing is empty, `rhlab-oom` reads "Container stopped with exit code
  ?." and OOMKilled is not shown. Without an exit code the Containers page marks every exited
  container Failed — jobs that exited 0 and tasks replaced by a normal restart included
  (`web/src/lib/containerStatus.ts`).
- **Evidence:** verified (live API).
- **Status:** Fixed in f746928b.

### QA-03: Compose and standalone workloads can never read "current"

- **Observed:** every Compose and standalone workload with a remote digest is "Update available"
  plus "Digest drift", even when the running digest equals the remote one; no non-Swarm workload is
  ever `current`. Container detail and the refresh dialog render the running value as
  `sha256:localhost…`.
- **Cause:** `checkDigestState` (`internal/imagestate/imagestate.go:269`) compares the running value
  in `repo@sha256:…` form with the remote `sha256:…`.
- **Evidence:** code read and API values.
- **Status:** Fixed in 70853b75.

### QA-04: the Volumes tab shows only the first 100 volumes

- **Observed:** with 961 volumes the tab says "100 of 100"; the name filter, the "Safe to remove"
  chip and the command palette only see that page, so `rhlab-orphan-vol` cannot be found.
- **Cause:** `listVolumes` is called with no limit and the server defaults to 100
  (`web/src/pages/ResourcesPage.vue:205`, `web/src/composables/useCommandRegistry.ts:364`).
- **Evidence:** verified (live API: 100 items, `total` 961).
- **Status:** Fixed in 1a553f52.

### QA-05: Activity Export does not open on a mouse click

- **Observed:** clicking Export does nothing and logs `TypeError: Cannot read properties of
  undefined (reading 'defaultPrevented')`; Enter and Space open it.
- **Cause:** `ActivityExportMenu.vue:59` wraps `ActionBtn` in `DropdownMenuTrigger as-child`;
  `ActionBtn` declares `emits: ['click']` and re-emits without the event, so Reka's trigger handler
  reads `defaultPrevented` on `undefined`.
- **Evidence:** observed.
- **Status:** Fixed in c18f0157.

### QA-06: terminal lines overlap

- **Observed:** xterm rows are 11 px for a 15 px font, so lines are drawn over each other.
- **Cause:** `web/src/composables/useXterm.ts:87` passes `fontFamily: 'var(--font-mono)'`; xterm
  measures on a canvas, which cannot resolve a CSS variable, and falls back to a 10 px sans-serif.
- **Evidence:** observed.
- **Status:** Fixed in 8ea1b2a0.

## Medium

### QA-07: ending a terminal session leaves the shell running

- **Observed:** after confirming End session, `terminal.end` is audited but `/bin/sh` is still
  running in the container (`rhlab_replicated-shell.3`) 15 s later. The dialog and
  [Panels and overlays](../../features/ui/panels-and-overlays.md) both say the shell exits on
  end-of-input, which a TTY shell does not.
- **Evidence:** observed (`docker top`).
- **Status:** Fixed in c3bf33f0.

### QA-08: a Swarm service waiting to be scheduled reads "Failed"

- **Observed:** `rhlab_pending` (task Pending, "no suitable node") shows FAILED / "Workload is
  failed" and counts in Needs attention, which [Workloads](../../features/ui/workloads.md) excludes
  for pending services. A service still pulling its image would read the same.
- **Cause:** `swarmStatus` returns failed whenever no replica runs
  (`internal/api/workloads/derive.go`).
- **Evidence:** observed.
- **Status:** Fixed in 6b984545.

### QA-09: the page is stale after a Compose refresh

- **Observed:** after refreshing `rhlab-jobs/stale` (the new container runs the new digest), the
  detail page keeps the old remote digest, "Update available" and an enabled Refresh; the audit row
  says "updated, digest unreadable" although Docker reports the repo digest. May share a cause with
  QA-03.
- **Evidence:** observed.
- **Status:** Fixed in 27c70fa5.

### QA-10: the Networks "Safe to remove" column ignores the server

- **Observed:** `host` and `none` show "Safe to remove", count in the chip and have Remove enabled,
  though the API says `removalEligible: false` and the preflight then blocks them as predefined.
  `docker_gwbridge` shows "0 used" while Docker lists `gateway_*` endpoints on it.
- **Cause:** the cell and `canAttemptRemoval` in
  `web/src/components/resources/ResourceTable.vue:103` do not read `removalEligible`.
- **Evidence:** observed (API values checked).
- **Status:** Fixed in 87f99549.

### QA-11: the Images tab loses update state

- **Observed:** container-only references (`busybox:latest`, `registry:2`,
  `gcr.io/distroless/…:nonroot`) have no update state although their workloads report
  `update-available`; `localhost:5055/rhlab/app:stable` reads Pinned (from the Swarm service) while
  its Compose and standalone containers are `update-available`. Each reference and its
  `tag@sha256` form are separate rows, the digest row with no state.
- **Evidence:** observed.
- **Status:** Fixed in f005eeb8 and ea653e1a.

### QA-12: image scan and digest refresh misreport Swarm services and their scope

- **Observed:** the image-scan job's scope reads "All workloads" but it scans only the 18 Swarm
  services; the digest-refresh dry run and the scan report those services "up to date" while their
  workload pages say Pinned.
- **Cause:** a resolved `tag@digest` lands in `ClassNotEligible` → "up to date"
  (`internal/maintenance/runner.go:930`) instead of `ClassDigestOnlyPinned`.
- **Evidence:** observed.
- **Status:** Fixed in f005eeb8 and c2bd8284.

### QA-13: run reports name the agent, not the node

- **Observed:** the NODE column of the digest-refresh and image-scan dry-run sheets and their last
  run outcome shows a truncated agent UUID (`f1d3bebc-2b5`); the prune dry run shows `ch7`.
- **Evidence:** observed.
- **Status:** Fixed in 80b811ba.

### QA-14: global services report zero desired replicas

- **Observed:** `rhlab_global` reads `1 / 0` on node detail; `replicasDesired` is 0 for global and
  global-job services.
- **Cause:** `resolveServiceMode` never sets `desired` for global modes
  (`internal/dockerclient/services.go:394`).
- **Evidence:** observed.
- **Status:** Fixed in 77938042.

### QA-15: workload cards disable Logs and Restart for single-container workloads

- **Observed:** Compose and standalone cards disable Logs and Restart with "Available for Swarm
  services only" (`web/src/components/WorkloadCard.vue:297`), while
  [Workloads](../../features/ui/workloads.md) and the detail page allow both, and the palette offers
  them.
- **Evidence:** observed.
- **Status:** Fixed in a3ed176a.

### QA-16: the command palette offers a blocked Restart

- **Observed:** "Restart rhlab_update-paused" is listed, labelled "confirm", although the card and
  the detail page block it; choosing it only opens the detail page.
  [Command search](../../features/ui/command-search.md) says a blocked action is left out or shows
  the action bar's reason.
- **Evidence:** observed.
- **Status:** Fixed in a3ed176a.

### QA-17: palette matching is a plain substring check

- **Observed:** "restart rhlab_bash" matches, but "logs rhlab_bash", "terminal rhlab_bash" and
  "rhlab_bash logs" find nothing, because those labels read "Logs — rhlab_bash". The spec's own
  examples ("traefik logs", "show failed services") do not work.
- **Cause:** `web/src/components/CommandPalette.vue:57`.
- **Evidence:** observed.
- **Status:** Fixed in 5fe15282.

### QA-18: any 4xx turns the console "Degraded"

- **Observed:** opening `/workloads/doesnotexist` flips the top bar to Degraded for about 5 s; any
  400 or 409 from an action does the same. [Navigation](../../features/ui/navigation.md) defines
  Degraded as the controller answering while something behind it is not.
- **Cause:** `recordFailureOutcome` counts every 4xx (`web/src/api/client.ts:56`).
- **Evidence:** observed.
- **Status:** Fixed in 45e12be0.

### QA-19: the console has no "authentication required" state

- **Observed:** when the credential stops being valid the pill says Degraded, pages say "Failed to
  load …" with zeroed chips while sidebar badges and the account chip keep stale values, and every
  401 is retried three times. With no credential at all the console says "Controller unreachable…
  Reconnecting" over a blank page. Only `web/src/lib/instanceRun.ts:123` looks at 401.
- **Evidence:** observed (auth controllers).
- **Status:** Fixed in f594efd7.

### QA-20: a wrong Basic password gets no challenge

- **Observed:** `curl -si -u admin:wrong /api/me` answers 401 without `WWW-Authenticate`, so a
  browser does not prompt again after a typo; with no credential the header is present.
- **Cause:** the wrong-password branch of `internal/auth/localadmin/localadmin.go:80` skips the
  header set at :70.
- **Evidence:** observed (curl).
- **Status:** Fixed in 7fcfb988.

### QA-21: failed authentication is neither throttled nor logged

- **Observed:** 40 rapid wrong Basic passwords all answer 401, never 429, and nothing is logged even
  at debug, leaving the local admin password to online guessing. Enrollment, by contrast, is limited
  after 10 attempts. A user header from an untrusted peer in `reverse_proxy` mode is also dropped
  silently, which hides a common misconfiguration (`localhost` arriving over `::1`).
- **Evidence:** observed (curl).
- **Status:** Fixed in 7fcfb988.

### QA-22: the terminal does not take focus

- **Observed:** opening or resuming a terminal leaves focus on the panel, so the first keystrokes
  fire page shortcuts — one switched the panel to Inspect while the action bar still highlighted
  Terminal.
- **Evidence:** observed.
- **Status:** Fixed in 8ea1b2a0.

### QA-23: the dry-run sheet is not keyboard-accessible

- **Observed:** focus stays on the Dry run button behind the sheet, nothing traps it, and Escape
  only closes the sheet after tabbing into it.
- **Cause:** a hand-rolled modal with `@keydown.esc` on the scrim
  (`web/src/components/maintenance/DryRunSheet.vue:104`).
- **Evidence:** observed.
- **Status:** Fixed in c18f0157.

### QA-24: the top bar overflows at phone width

- **Observed:** at 390 px the top bar is 530 px wide; refresh, theme and account sit off-screen and
  the page scrolls sideways. [Viewports](../../features/ui/viewports.md) makes search icon-only and
  hides the user chip's name at ≤768 px; neither happens.
- **Evidence:** observed.
- **Status:** Fixed in a708f178.

### QA-25: node detail is wider than the viewport

- **Observed:** at 1440 px the page is 1541 px wide: digest references (`busybox@sha256:…`) in the
  workloads table do not wrap and push "Recent node events" off-screen. On the Images tab the same
  long references push the Releases column under the sticky Actions column.
- **Evidence:** observed.
- **Status:** Fixed in 046fb1c7.

### QA-26: Activity search filters only the loaded page

- **Observed:** searching "ch7" shows 6 rows under "6 of 14 events" while the footer says "1–14 of
  14" (`web/src/pages/ActivityPage.vue:369`); older pages are never searched, and a container ID
  shown in the Target column finds nothing.
- **Evidence:** observed.
- **Status:** Fixed in 710801ca.

### QA-27: a viewer can press Restart all, Stop all and Remove all

- **Observed:** the instance bulk actions are not gated on the admin role
  (`web/src/components/detail/InstancesSection.vue:379`); the dialog then blocks with copy meant for
  partly eligible instances ("act on the eligible instances one at a time instead"). Every other
  action is disabled up front with "Admin role required". The API refuses correctly.
- **Evidence:** observed (auth controllers).
- **Status:** Fixed in a3ed176a.

### QA-28: Inspect returns environment values

- **Observed:** see D-2.
- **Evidence:** observed (API).
- **Status:** Fixed in ce7fc271.

### QA-29: a viewer can read Settings

- **Observed:** see D-3.
- **Evidence:** observed (auth controllers).
- **Status:** Fixed in 98be68d4.

## Low

| ID | Finding | Location | Status |
| --- | --- | --- | --- |
| QA-30 | The workload Networks table shows the overlay network ID (`lr533n7a9p2n…`) instead of `rhlab_appnet` for every Swarm service: `Spec.TaskTemplate.Networks[].Target` is an ID. *Verified.* | `web/src/lib/containerInspect.ts:277` | Fixed in 87f99549 |
| QA-31 | A paused update disables Restart with "Update in progress — wait for completion"; a paused update never completes on its own. | `web/src/components/WorkloadCard.vue:135`, `workloads.json` `inFlight` | Fixed in a3ed176a |
| QA-32 | The workload card shows Node(s) "—" for a failed service whose detail lists `ch7`. | workload list | Fixed in 046fb1c7 |
| QA-33 | Dates use the browser's locale ("16 ott 2026", "16/10/2026") in an English UI; [Theming and i18n](../../features/ui/theming-and-i18n.md) formats through the i18n locale. | `useTimeFormat.ts:43,74`, `eventFormat.ts:21`, `logsRange.ts:25` | Fixed in bc0c8f4d |
| QA-34 | Terminal audit events have no `targetName`; Activity shows a truncated container ID. | terminal audit | Fixed in 80b811ba |
| QA-35 | Many audit actions fall back to a 1 px dot icon (`network.remove`, `config.remove`, `container.stop`, `job.dry_run`, `job.run`, `compose.refresh_digest`, …). | `web/src/components/ActivityRow.vue:47` | Fixed in e39d16f9 |
| QA-36 | The account chip has a chevron but no handler or menu ([Navigation](../../features/ui/navigation.md) promises session controls); its aria-label is hard-coded English. | `web/src/layouts/Topbar.vue:255` | Fixed in a708f178 |
| QA-37 | A dry-run prune reads "would reclaim 15.1 GB · 687 removed" in Activity; its `job.dry_run` audit records `updated: 1`; node "Recent node events" shows it as a plain `node.prune` ✓. | `web/src/lib/auditOutcome.ts:284` | Fixed in e39d16f9 |
| QA-38 | Maintenance copy: policy shows a raw Go duration ("unused ≥ 168h0m0s"); "18 across 1 nodes"; the prune sheet says "27 unused images" under a dangling-only policy; the Swarm-only digest-refresh footer says "won't change your Compose files". | `maintenance.json:143` | Fixed in bc0c8f4d |
| QA-39 | Invisible `.tip` tooltips widen the Maintenance page sideways (41 px at 1440, 52 px at 768). | `web/src/styles/overflow.css:151` | Fixed in a708f178 |
| QA-40 | The Secrets Labels column is always "—" by design (`kinds.ts:259`) but reads as "no labels". | `kinds.ts:259` | Fixed in 87f99549 |
| QA-41 | No security headers on HTML, assets or API (CSP / `frame-ancestors`, `X-Content-Type-Options`, `Referrer-Policy`); `/assets/` serves a directory listing. | `internal/server` | Fixed in 20184149 |
| QA-42 | HTTP edges: unknown `/api/*` answers plain-text 404, not the error envelope; `HEAD /api/me` is 405; a Bearer 401 has no `WWW-Authenticate: Bearer`; API JSON has no `Cache-Control: no-store`; hashed assets have no long-lived cache header. | `internal/server` | Fixed in 7fcfb988 and 20184149 |
| QA-43 | The terminal replica picker lists tasks by service ID (`qfbpfv4j….1`) instead of `rhlab_replicated-shell.1 on ch7`; global and job task names keep their node ID on container cards. | terminal panel, container cards | Fixed in 8ea1b2a0 |
| QA-44 | `rhlab-start-failed` (created, exit 127, missing entrypoint) reads Pending; the start error is shown nowhere. | container status | Fixed in f746928b |
| QA-45 | `rhlab_job-fail` reads "Exited" on Workloads but is a Failed tasks problem on the Dashboard. | workload status | Fixed in 6b984545 |
| QA-46 | Searching Workloads for a project name finds nothing, against [Workloads](../../features/ui/workloads.md) saying the project is searchable. | `internal/api/workloads/handler.go:415` | Fixed in 85a4f45d |
| QA-47 | `network.remove` audit has `nodeId: null` for a node-local bridge network, so the node's events miss it. | network removal audit | Fixed in 80b811ba |
| QA-48 | The consumers drawer for `rhlab_appnet` says "41 workloads declare this network": 24 task containers plus 17 services. | consumers drawer | Fixed in 85a4f45d |
| QA-49 | Copy and accessibility nits: the toast's "View in activity" overlaps its ✕; rollout detail repeats "Update completed · update completed"; container remove dialog says "USED BY" the container itself; log search does not highlight matches; confirm dialogs and the "All projects" menu item have no accessible name; Activity search has two clear buttons; Settings → Authentication repeats its sentence; the status popover's "Audit sinks: none configured" alarms and "Last scan" is ambiguous; unknown `?section=` and `/resources/<tab>` silently fall back; a missing workload gets a bare line instead of the empty state; the dashboard maintenance row omits the project; the collapsed sidebar hides attention badges; compact density changes nothing on workload cards. | various | Fixed in 7905bc4c, 440cdba8 and 811be624 |
| QA-50 | On list pages, L/T/I/R/X do nothing on a row focused with j/k, and the `?` overlay agrees; [Keyboard shortcuts](../../features/ui/keyboard-shortcuts.md) promises them "when a row or detail view is focused" and lists them in the row context. Only the detail pages call `bindActions`. *Verified.* | `web/src/composables/useListRowFocus.ts` | Fixed in 1012697f |
| QA-51 | Node detail relative times ("heartbeat 56s ago") only change when the node is refetched: the node files call `formatRelative(…, Date.now())` during render, which no clock re-runs. *Verified.* | `NodeDetailHeader.vue:60`, `NodeSummaryTiles.vue:48`, `NodeEventsCard.vue:67` | Fixed in 046fb1c7 |

## To investigate

Seen once, or possibly by design. Each was looked at on 2026-10-17, and what needed the lab was
re-checked in the final lab pass the same day (`make lab-reset`, `make lab-run`, `playwright-cli` at
1440×900, 768×1024 and 390×844).

- **The dashboard's Available maintenance was empty while five workloads read
  `update-available`.** By design: the section lists a Compose service only when Runhold may
  refresh it ([Dashboard](../../features/ui/dashboard.md#available-maintenance)), and the five
  readings were the false positives of QA-03. **Lab pass: by design.** After `make lab-bump` and an
  image check, the four stale fixtures read `update-available`, and the section listed the two
  Runhold may refresh, `rhlab / stale-digest` and `rhlab-jobs / stale`, at all three viewports. The
  standalone `rhlab-stale-digest` and `rhlab-latest` are not offered: a standalone container has no
  digest refresh.
- **On list pages, L/T/I/R/X do nothing on a row focused with j/k.** A real bug: QA-50.
- **Node detail relative times looked frozen for about 10 s.** A real bug: QA-51.
- **Node "Disk reclaimable" stays "—" after a prune preview found about 15 GB.** The tile reads the
  agent's disk telemetry (`internal/agent/collector/telemetry.go`, `readReclaimable`), not the
  prune dry run, so the two are not expected to agree. The agent sends no figure when the engine's
  disk-usage call fails or the volume interval is zero. **Lab pass: by design, dropped.**
  `volume_interval` was the default `6h`. The agent's first sample, taken as it started and sent
  its first inventory, timed out: its debug log says `engine could not report reclaimable space`
  with `context deadline exceeded` on the 30 s sample budget, because the volume-sizing
  `system df` is slow on a busy engine (11 s on this host when idle). Until the next sample the API
  reported no reclaimable figure, which the tile shows as "—": no reading, rather than zero. The
  next sample, one `disk_interval` (10 min) later, reported 118.3 GB.
- **For the first minutes after start, `ingress` and `rhlab_appnet` read "Unknown — no agent
  currently holds confirmed Swarm cluster authority".** By design, fail closed: authority is
  confirmed only after consecutive cluster-wide snapshots from the same session
  (`clusterAuthorityConfirmThreshold`, `internal/transport/hub/authority.go`), and until then the
  removal verdict says it does not know.
- **`local_admin` accepts any username with the right password, and the actor is always `admin`.**
  By design, but undocumented. Documented now in
  [Configuration](../../features/configuration.md#1311-authentication-mode-authmode) and
  [Security §5.3](../../features/security.md#53-authorization).
- **In `reverse_proxy` mode a user outside `role_map` becomes a viewer; the docs do not say so.**
  By design, but undocumented. Documented now in the same two places.

## By design, no action

- Live logs of a multi-replica service under "All tasks" keep updating only one replica: `docker
  service logs -f` behaves the same on this engine. Streaming per task would avoid it, as a feature.
- The top bar's refresh button is hidden on Settings and while a runtime panel is open
  ([Navigation](../../features/ui/navigation.md), `Topbar.vue:100`).
