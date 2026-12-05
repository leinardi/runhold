# Exploratory QA — release readiness, 2026-11-05

**Closed** (2026-12-04): every finding was fixed and held on the lab in the
[cutover round](2026-11-27-cutover.md)'s re-check (2026-11-30). Third exploratory round, following
[round 2](2026-10-17-round-2.md). This pass targets
real user bugs and release blockers, not visual alignment with the UI-kit app. No fixes were made.

## Setup and scope

- **Commit under test:** `1a7ae1459b782e4e759b84c97605c3d9b4d7e4cf`; worktree clean before testing.
- **Stack:** fresh `make build`, `make lab-reset`, `make lab-bump`, then native `make lab-run` on
  `127.0.0.1:8080`, authentication none. Docker Engine/CLI 29.9.2, one Linux amd64 Swarm manager.
  Reset replaced lab `1d370f` with `539878`. Registry bump preceded agent startup, so the initial
  scan could see the new digest without waiting for the five-minute resolution cache.
- **Authentication:** isolated controllers on ports 8081–8083 for Basic, API tokens and trusted
  reverse proxy; proxy on 8084. Each controller had its own database and agent identity.
- **Tools:** `playwright-cli`, private headless Chromium, HTTP probes and Docker CLI/API as truth.
  Scratch evidence lives under `/tmp/opencode/qa-round3-{main,auth,workloads,terminal,resources}/`.
  Evidence is local to this run, not required to understand or reproduce the findings below.
- **Matrix:** 1440×900, 768×1024 and 390×844, light/dark, comfortable/compact. Shell additionally
  checked at widths 1280, 1024 and 820. Initial surfaces received the full matrix; individual
  stateful flows were not all repeated in every theme/density combination.
- **Areas:** shell, Dashboard, navigation/keyboard, workloads, containers, logs, terminal,
  resources, nodes, maintenance, Activity, Settings, authentication and HTTP/WebSocket boundaries.
- **Excluded:** prototype comparisons, screenshot regeneration, real prune, existing-object
  removal, non-lab runtime mutations and fixes. No general automated verification suite was run.

### Side effects and cleanup

- Lab reset recreated its fixtures; bump published a newer lab image.
- Confirmed app actions refreshed `rhlab_stale-digest` and Compose `rhlab-jobs/stale` once each,
  and restarted `rhlab_replicated` once. The standalone stale fixture was left on its old digest.
- One manual image scan and several node/job prune previews ran. All prune calls were dry runs;
  no actual prune or protected-resource removal was dispatched.
- Scratch protected network `qa3-resource-protected` was created, used for cancelled preflights
  and removed by exact name. No existing resource was removed by these tests.
- Auth probes created throwaway agent enrollments, tickets and limiter/audit records only in
  their isolated controllers. Synthetic network faults affected individual browser pages only.
- `rhlab-sh` was stopped twice through confirmation and restarted twice; final state running.
  Terminal shells were opened on `rhlab-sh`, `rhlab-bash`, one `rhlab_replicated-shell` task,
  `rhlab-nonroot` and `rhlab-readonly`. Distroless probes and an invalid custom command were tried.
  Every session ended; final session list was empty. Scratch `qa3-terminal-health` was created to
  expose a known healthcheck diagnostic, then removed by exact name.
- Every controller, agent, proxy and browser started by this round was stopped. Lab fixtures stay
  deployed; no `lab-down` or real prune was run. Scratch evidence is retained locally.

## How to use this file

IDs continue after QA-134. A fix commit names its finding, for example `Fixes QA-135`, and its
Status line records the fixing commit. A deferral states its reason. **Verified** means checked
against the API, Docker or the code after reproduction. **Observed** means seen but not independently
rechecked. Existing QA-133, QA-134 and QA-104 retain their original IDs rather than being duplicated.

## Release assessment

**No release blocker reproduced in the exercised flows.** Five new medium findings and one low
finding remain. Existing QA-133/QA-134 remain, and QA-104 only partly holds. Recommend these as
nonblocking follow-ups, not a reason to hold the release, subject to the explicit coverage limits.
This is not a guarantee against defects in untested deployments, browsers or failure modes.

## High

None reproduced. Authorization, action confirmations, same-reference refresh, terminal teardown
and audit recording passed their exercised paths.

## Medium

### QA-135: prune previews count shared image layers repeatedly and overstate reclaimable space

- **Observed:** node Prune preview and Maintenance → prune → Dry run report 103 eligible images
  totalling **96,324,296,553 bytes**, while the engine's entire image layer store, including in-use
  images, is only **79,441,967,598 bytes**. Docker reports all reclaimable image storage as
  **62,709,350,157 bytes**, before the narrower preview policy is applied. The UI promises a total
  132.9 GB reclaimable across categories. Repeated previews reproduce the contradiction.
- **Repro:** open node detail → Prune preview, or Maintenance → prune → Dry run, on an engine with
  images sharing base layers. Compare image bytes with `docker system df` or the read-only Docker
  `/system/df` response. No real prune is needed.
- **Expected:** [Nodes](../../features/ui/nodes.md), lines 148–169, describes reclaimable bytes;
  [Maintenance](../../features/ui/maintenance.md), lines 119–127, requires a meaningful prediction.
  Layer sharing must not turn the estimate into more bytes than all image storage occupies.
- **Cause:** `internal/dockerclient/prune.go:492-522` sums each eligible image's full `Size`.
  Shared layers are therefore counted once per image. `internal/dockerclient/diskusage.go:151-163`
  explains why this sum is wrong for physical storage, but the preview still uses it.
- **Evidence:** verified through repeated UI/API previews, Docker API/CLI and code. API image
  `spaceReclaimed` exactly equals the sum of eligible image summaries' full sizes. Actual freed
  bytes were deliberately not tested: no destructive prune was authorized.
- **Release assessment:** nonblocking diagnostic error. No wrong eligibility or deletion observed.
- **Status:** Fixed after the cutover: a policy-scoped floor, each image's unshared bytes and
  the build cache's unshared, unused records (see [the cutover round](2026-11-27-cutover.md)).

### QA-136: maintenance run timestamps show unmarked UTC instead of the user's local time

- **Observed:** a scan started at `2026-11-05T18:10:57Z`. An Asia/Tokyo browser shows
  `2026-11-05 18:10` in job substatus, Last run outcome and Run history, rather than November 6
  at 03:10. Recent runs on the list behaves the same. No UTC marker appears. Some hover titles
  contradict the visible date with the correctly localized November 6 time; the outcome heading
  is plain text and has no hover workaround.
- **Repro:** run the read-only image scan; open Maintenance and its detail page in a browser set
  to Asia/Tokyo. Compare visible run times with API `startedAt` and local Activity timestamps.
- **Expected:** [Activity and settings](../../features/ui/activity-settings.md), lines 125–139,
  specifies local time, including maintenance recent runs, unless explicitly UTC-sourced.
  A UTC cron schedule does not make an actual run timestamp a UTC-only field.
- **Cause:** `web/src/components/maintenance/JobLastRunSection.vue:81` uses `formatUtcStamp`.
  `JobSubstatus.vue:65`, `MaintJobRow.vue:150` and `RunHistoryTable.vue:112` use `UtcStamp` without
  the UTC badge its comment expects. `web/src/components/UtcStamp.vue:38-43` renders UTC text
  with a local-time tooltip.
- **Evidence:** verified in Chromium with explicit timezone, API and source. No runtime change
  beyond the read-only scan.
- **Release assessment:** nonblocking, but misleading during incident correlation across midnight.
- **Status:** Fixed after the cutover and held on the lab (2026-11-30) (see
  [the cutover round](2026-11-27-cutover.md)).

### QA-137: returning to Settings silently clears the user's Reduce motion choice

- **Observed:** with OS reduced-motion preference off, enable Settings → Appearance → Reduce
  motion. `data-reduce-motion=true` takes effect and remains on Activity. Navigate back to
  Settings: the attribute disappears and the switch turns off without user consent. Reload also
  forgets the choice, unlike Theme and Density.
- **Repro:** enable the switch, navigate through the ordinary Activity and Settings sidebar
  links, then inspect the switch and document attribute. No special timing or server action.
- **Expected:** [Activity and settings](../../features/ui/activity-settings.md), lines 189–194
  and 291–301, offers an explicit appearance preference;
  [Accessibility](../../features/ui/accessibility.md), lines 93–101, defines motion reduction.
  Reopening Settings must not overwrite a choice with the OS default.
- **Cause:** `web/src/pages/SettingsPage.vue:126-154` creates component-local state from the media
  query and reapplies it on every mount. The switch updates only this ref and the DOM attribute;
  no shared preference survives remount.
- **Evidence:** verified twice by the area pass and independently repeated during consolidation.
  Enabled and away values are `true`; returning yields no attribute and `aria-checked=false`.
- **Release assessment:** nonblocking broken accessibility preference. OS-level motion reduction
  was not observed to be bypassed; the bug affects Runhold's explicit override.
- **Status:** Fixed after the cutover and held on the lab (2026-11-30) (see
  [the cutover round](2026-11-27-cutover.md)).

### QA-138: a disabled Inspect tooltip clips its explanation and widens workload detail on desktop

- **Observed:** on Compose `rhlab-web/web` with two instances, at 1440×900, hover or focus the
  header's disabled Inspect action. Its reason extends from x=1137 to x=1511, clipping the final
  instruction “then Inspect there”. Document width becomes 1511 px even while the tooltip is
  transparent. Both themes and densities reproduce it; phone/tablet actions use another layout.
- **Repro:** Workloads → search `rhlab-web` → Compose `web` → disabled Inspect. The workaround is
  to use an instance's Inspect, or horizontally scroll to read the reason.
- **Expected:** [Workloads](../../features/ui/workloads.md), lines 303–315 and 414–418, requires
  the multi-instance refusal to explain how to inspect an instance. Its instruction must fit.
- **Cause:** `web/src/components/detail/WorkloadDetailHeader.vue:204-209` omits the right-edge
  `tip-end` anchor supported by `ActionBtn.vue:43-63`. `web/src/styles/overflow.css:160-177`
  centers an absolute nowrap tooltip; opacity zero does not prevent scroll overflow.
- **Evidence:** verified with Chromium geometry/hover and source. API and Docker both confirm two
  healthy instances. Distinct from the fixed QA-75/QA-101 phone/activity overflow.
- **Release assessment:** nonblocking usability failure; the instance action remains usable.
- **Status:** Fixed after the cutover and held on the lab (2026-11-30) (see
  [the cutover round](2026-11-27-cutover.md)).

### QA-140: aggregate task logs claim chronological order while retaining timestamp reversals

- **Observed:** open Swarm `rhlab_logs-levels` → Logs → All tasks; disable Live tail and retain
  the 1000-line cap. The header says “oldest first”, but one settled sample contains **159
  backwards timestamp transitions**. Consecutive rows include replica 3 at
  `18:12:29.945203381Z`, replica 1 at `18:11:11.924478493Z`, then replica 3 at
  `18:12:29.945245534Z`. Newest first reverses the interleaved list, yielding 159 transitions
  in the other wrong direction. This is engine timestamp order, not application-written dates.
- **Repro:** fetch bounded history from a service logging on several tasks. Compare adjacent
  displayed timestamps across task prefixes, then toggle ordering. Individual-task selection
  provides the workaround.
- **Expected:** [Panels and overlays](../../features/ui/panels-and-overlays.md), lines 173–178,
  calls the ordering oldest/newest first and says the cap retains the newest N lines. Lines
  214–215 make downloaded order follow displayed order. Arrival interleaving is not chronological.
- **Cause:** `web/src/components/RuntimePanel.vue:310-312` appends received chunks directly.
  `web/src/composables/useLogsDisplay.ts:56-80` concatenates arrival order, caps it, and merely
  reverses it for newest first. Its comment assumes the engine sends globally oldest-first
  lines, but Docker's aggregate service logs interleave tasks without that guarantee.
- **Evidence:** verified twice in independent browser runs, Docker service-log interleaving and
  source. Bounded history rules out a moving live edge. Distinct from the accepted one-replica
  live-follow limitation: this finding concerns ordering of already-loaded history.
- **Release assessment:** nonblocking forensic inaccuracy; use individual-task logs for chronology.
- **Status:** Fixed after the cutover and held on the lab (2026-11-30) (see
  [the cutover round](2026-11-27-cutover.md)).

## Low

| ID | Finding | Location | Status |
| --- | --- | --- | --- |
| QA-139 | At 390 and 768 widths, workload card Logs/Restart/More actions are 36×36; Compose bulk Restart/Stop/Remove controls are only 26 px high. Actions work and confirm, but touch targets fall below the 44 px mobile minimum in [Viewports](../../features/ui/viewports.md), lines 143–146. Measured in both themes/densities. | `CardActionBtn.vue:50-67`, `InstancesSection.vue:610-620,674-683`; use composition, not edits to vendored buttons | Fixed after the cutover and held on the lab (2026-11-30) (see [the cutover round](2026-11-27-cutover.md)) |

## Previous findings and fixes rechecked

### Still open or partly holding

| Existing ID | Verdict | Current evidence |
| --- | --- | --- |
| QA-133 | Fixed after the cutover and held on the lab (2026-11-30) (see [the cutover round](2026-11-27-cutover.md)) | Ordinary container detail/API still omits a healthcheck output summary even when Docker exposes output. A scratch failing healthcheck verified this. Important correction: raw Inspect **does** expose `State.Health.Log`, so Inspect is a workaround; the earlier claim that no surface shows output was too broad. |
| QA-134 | Fixed after the cutover and held on the lab (2026-11-30) (see [the cutover round](2026-11-27-cutover.md)); nonblocking | Images is still 1416 px in a 1154 px wrapper at 1440. Sticky Actions overlaps Remote digest/Last checked; sideways scrolling exposes remaining columns. Running digest remains unclipped. Same defect, no new ID. |
| QA-104 | Fixed after the cutover and held on the lab (2026-11-30) (see [the cutover round](2026-11-27-cutover.md)) | Healthy startup still briefly paints “Live updates paused” before first connect. Three fresh Chromium pages sampled with requestAnimationFrame show a fully opaque 34 px banner around 30–107 ms, fading out by about 264–290 ms. No failed request or socket was needed. `beginStreamGrace` runs only in `useEventStream`'s onMounted hook, after shell's initial render. Actual disconnect/reconnect handling passes. |

QA-104's remaining startup warning violates [Navigation](../../features/ui/navigation.md), lines
174–177. It is recorded as a recheck of the existing ID, not a new cosmetic/parity finding. No
runtime operation is blocked or changed by this transient warning.

### Holding in the exercised paths

- **Auth and HTTP:** QA-19–21, QA-29, QA-41–42, QA-56–57, QA-77–78, QA-83–89 and QA-126 hold in
  sampled browser flows and the API matrix. Basic challenges/throttling, Bearer case handling,
  trusted-proxy identity multiplicity/case, unusable config startup, viewer denials and identity
  recovery were reproduced. Missing hashed assets return 404/no-store.
- **Workloads:** QA-52, QA-54–55, QA-59, QA-63, QA-65, QA-71–75, QA-96–101, QA-105–106 and
  QA-127–132 hold in exercised paths. Swarm/Compose refresh and service restart confirmed first,
  preserved declared references, audited success, and updated Instances/history/activity live.
  Compose refresh activity was reproduced end-to-end, not only through its regression test.
- **Resources/nodes/maintenance:** QA-25, QA-28, QA-35, QA-37, QA-47–48, QA-51, QA-66–70,
  QA-82, QA-90–95, QA-115 and QA-129 hold in sampled paths, apart from known QA-134. Consumer
  comparisons covered every network, volume, config and secret against Docker; no double counting
  or bogus links found. Prune footer wording holds; QA-135 is the underlying byte calculation.
- **Shell:** QA-76, QA-102–103, QA-106–109, QA-111–114 and QA-127 hold in exercised paths. Skip
  link, drawer focus/Esc/navigation dismissal, palette no-results close, contextual-key isolation,
  all navigation chords and 1-second expiry passed. All Dashboard problem links reached the
  appropriate object, including the filtered Images route. No dashboard overflow in 24 shell
  width/theme/density combinations; topbar phone targets are at least 44×44.
- **Containers/logs/terminal:** QA-07, QA-28, QA-53, QA-60–66, QA-79–81, QA-101 and QA-117–125
  hold in exercised paths. Real headless terminal detach/reopen restored the selected Swarm task
  and offered Resume; End removed the actual extra shell and audited `processOutcome: exited`.
  Resize changed `stty size` from 12×144 to 29×43. Custom bash, nonroot UID 65534, readonly
  container exec, no-shell fallback, named downloads and prefix highlighting worked. QA-133 and
  the new aggregate-log ordering defect are the exceptions noted above.

These are behavioral rechecks, not a claim every historical finding was retested from every entry
point. Limits are explicit below; passing a sampled route does not certify every related route.

## By design, no action

Previous decisions remain authoritative: [round 1](2026-10-16-pre-release.md#decisions) and
[round 2](2026-10-17-round-2.md#decisions). This pass did not refile API-token browser sign-in,
the shell-less terminal probe, startup Swarm authority confirmation, config/secret resync delay,
foreign-Origin plain-text refusal or primary-confirm focus as bugs. See the earlier reports'
[by-design notes](2026-10-17-round-2.md#by-design-no-action).

## Verification and limitations

- `make build`: passed, with embedded fresh SPA and native binaries.
- `make audit-deps`: passed. No reachable Go vulnerability; no unaccepted high-or-higher npm
  advisory. Separate production-only npm audit returned zero advisories. Moderate development
  advisories printed by npm install are not evidence of exploitable shipped runtime code.
- Auth matrix: 21 protected mutation/admin-read probes returned 403 for viewers. Targets were
  nonexistent, so accidental permission bypass would not change actual objects. Tickets were
  tested for single use, expiry, wrong route/target, viewer terminal denial and foreign Origin.
- Synthetic page-local WebSocket closure produced Degraded then Connected. Aborted REST plus
  Refresh produced Controller unreachable/cached-data warning; restored requests plus Refresh
  recovered. Context offline toggling alone did not close existing sockets in this harness and
  was not treated as application evidence.
- Nodes/resources/maintenance/Activity/Settings received 240 initial route/matrix visits without
  page JavaScript errors or page-level sideways overflow. Individual Images table overflow is
  still QA-134. Activity CSV/NDJSON downloads included full matching results, not only loaded rows.
- Protected-resource removal preflights and dry-run sheets trapped focus, closed on Esc and
  restored focus. No destructive removal or prune execution was attempted.
- Single node only; no multi-node partition, agent revocation race, unavailable Docker daemon,
  disk-full/audit-write failure or real registry-credential rotation. No packaged-image test,
  sustained load/soak test or screen-reader certification. Browser was Chromium, not Safari/Firefox.
- Card/palette refresh dispatch was not repeated after successful detail refresh consumed the
  updates. Confirmations were checked separately; no real Force refresh or all-instance removal.
- Asset 404/recovery support was inspected; upgrade-in-place with an already-open old build was
  not simulated. Basic browser wrong-password prompt and oversized WebSocket frames not tested.
- New findings require no unresolved product decision. Fixes and any agreed plan split are
  separate work; nothing was silently accepted into a parity baseline.
- Long terminal idle timeout, multi-user session takeover, quantitative CPU/memory accuracy and
  custom log-range datetime validation were not exhaustively tested. No actual Remove was sent.

## Suggested next work

No blocker-fix plan is needed based on this pass. For nonblocking follow-up, one small plan could
cover QA-135–140 plus the existing QA-104/QA-133/QA-134 remainder. Keep prune accounting separate
from display-only fixes inside that plan, and preserve chronological log semantics across display
and downloads. This is a proposal, not an agreed split or an implementation plan.
