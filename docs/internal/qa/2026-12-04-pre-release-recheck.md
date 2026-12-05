# Exploratory QA — the pre-release re-check, 2026-12-04

**Closed.** A targeted lab re-check before the first release, not a full round: it covers what the
16 commits after the [cutover round](2026-11-27-cutover.md) closed (`2fca03a8..b3a7495f`) changed
in the running console, plus a smoke pass of the main surfaces. No fixes were made.

## Setup and scope

- **Commit under test:** `419d6465` (`main`), worktree clean; `make build`, `make lab-reset`,
  `make lab-bump`, then `make lab-run` on `127.0.0.1:8080`, authentication none. Docker Engine
  29.10.1, one Linux amd64 Swarm manager `ch7`.
- **Tools:** private headless Chromium through `web/node_modules/playwright`, `curl` against the
  API and the `docker` CLI as the source of truth.
- **Matrix:** 1440×900 and 390×844, the default theme and density. No other theme, density or auth
  mode was exercised.
- **Excluded:** every area those commits did not touch beyond the smoke pass, and the build and hook
  changes (`make run`, the licence-header, sqlx and rustdoc hooks), which the hooks themselves
  exercise on every commit. The SQLite allocation-statistics flag (`15879493`) is held by its own
  test, which reads the setting back from SQLite.

### Side effects and cleanup

- Lab reset recreated its fixtures; bump published a newer lab image.
- A scratch image `qa-local/app:1`, built from `alpine:3.20`, and a container `qa-local` from it
  were created to exercise the local-image state, and removed by name at the end.
- No action was dispatched: only pages, the Logs tab, the range picker and the panel were opened.
- The stack was stopped; the lab fixtures stay deployed.

## Results

| Commit | Change | Verdict | Evidence |
| --- | --- | --- | --- |
| `b3a7495f` | Locally built images read `local-image` | Holds | `qa-local` and `herdquay` read `local-image`, `informational`, no registry check, in `/api/workloads` and `/api/images`; the workload page and the Images tab show the Local image badge and reason. The registry-backed `rhlab_stale-digest` still reads `update-available`. |
| `00bf275c` | The unmanaged badge and `runhold.managed` are retired | Holds | No "unmanaged" text on any of 14 surfaces at either viewport; neither word appears in `/api/workloads`. |
| `0a87d36d` | The Logs task selector offers only a service's own tasks | Holds | `rhlab_replicated` offers All tasks and its 3 tasks; the single-container Compose `pinned`, opened after the Containers page cached the cluster's containers, shows no task selector. |
| `2aae6f3f` | An empty log view says what it has received | Holds | A silent `json-file` container reads "No log lines received yet for “Last 15 minutes”. New lines appear here as they are written."; with Live tail off, "The stream ended without any log lines." |
| `cb24c5e9` | The range picker follows the clock and the panel | Holds | A preset picked after the picker had been open for several seconds is accepted, and it survives switching to Inspect and back. |
| `afc0858d` | Detail pages scroll the same with the runtime panel open | Holds | A 400 px scroll carries into the panel layout on open and back on close. |

**Smoke pass:** Dashboard, Workloads, Containers, Nodes, Resources (images, networks),
Maintenance, Activity, Settings and five workload detail pages, at 1440×900 and 390×844: no console
error, no page error, no failed API request and no sideways scroll.

## Lab notes

- The host's `busybox:latest` (`sha256:d2482869…`) has no repo digest: it was built, re-tagged or
  loaded locally, not pulled. Runhold correctly reads it as `local-image`, so the four fixtures that
  run it (`rhlab-latest`, `rhlab-update-digest-refresh`, `rhlab-update-monitor-only` and
  `rhlab-update-disabled`) no longer exercise registry checks or update policies on this host. A
  `docker pull busybox:latest` restores them; it was not run, since it would re-tag an image this
  round did not create.
