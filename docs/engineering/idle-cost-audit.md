# Idle-cost audit — 2026-09-21

What a controller and an agent cost a 24/7 host when nothing is happening, measured rather than
reasoned about. This is a **report**: it fixes nothing, and every row is ranked by what it was
measured to cost, not by how expensive it looks in the source.

It was run immediately after the exec-event fix (`fix(agent): stop health-check exec events from
re-collecting the inventory`), which is what made auditing the remainder worth doing — before it,
one defect accounted for essentially all of the idle cost and hid everything else.

## What was measured

- **Host**: the local engine after `make lab-reset` (no `lab-churn`), Docker 29.8.1, 43 running
  containers, of which the Compose fixtures are health-checked. No browser open.
- **Build**: `GOFLAGS=-tags=pprof make go-build` at commit `cbaa651`, controller and agent started
  by hand with the environment `make run` uses plus `RUNHOLD_PPROF_ADDR` on loopback.
- **Protocol**: the one in [`health-audit.md`](health-audit.md) — 95 s warm-up, profile-free CPU
  windows read from `/proc/<pid>/stat`, each paired with its own `docker events` census, profiles
  only afterwards. Windows are **11 minutes**, so each contains two 5-minute resyncs, ~22
  heartbeats, two declaration publications — the declarations interval is deliberately the
  collector's own resync interval — and one disk-telemetry tick. **Five windows per condition**,
  reported as median (range); profiles are 400 s, long enough to contain a resync.
- **Log level**: `info`. `debug` was measured against it during the exec-event fix and was
  indistinguishable, so it is not a variable here.

Three conditions, differing in one thing each:

| Condition | What is running |
| --- | --- |
| `lab` | controller + agent with the lab's two `compose_projects` — the system as `make lab-run` runs it |
| `noprojects` | the same pair with **no config file at all**; that file declares nothing but the two projects, so this is a clean discriminator for everything Compose-project-driven |
| `floor` | neither process — what the daemon owes its own healthchecks |

Every window of every condition saw **3129–3144 events, all of them `exec_*`** (≈4.75/s) and no
other action at all, so the conditions are comparable on equal event load.

All figures are **percent of one core**, median (range) over five 11-minute windows.

## The totals

| Condition | controller | agent (own) | agent (children) | dockerd |
| --- | --- | --- | --- | --- |
| `lab` | **0.03** (0.03–0.04) | **0.07** (0.06–0.07) | **0.11** (0.11–0.14) | **1.40** (1.39–1.42) |
| `noprojects` | 0.03 (0.03–0.04) | 0.06 (0.06–0.07) | 0.04 (0.04–0.05) | 1.38 (1.38–1.39) |
| `floor` | — | — | — | 0.55 (0.55–0.56) |

"Children" is `cutime`+`cstime`: reaped-child CPU, which is where every `docker compose` fork lands
and which the agent's own `utime`/`stime` never shows.

Two quantities follow by difference, and both are the point of running three conditions:

- **Runhold's share of the daemon** = 1.40 − 0.55 = **0.85**. That is more than the controller,
  the agent and everything the agent forks *put together* (0.21) — four times as much.
- **The declarations loop's share of child CPU** = 0.11 − 0.04 = **0.07**, leaving **0.04** for the
  heartbeat's own probe. `cutime`/`cstime` cannot attribute a fork to a caller, so the only way to
  split it is to remove one caller and measure again, which is what `noprojects` does.

Runhold's total idle cost on this host: **≈1.06** of one core-percent
(0.03 + 0.07 + 0.11 + 0.85). The whole system with Runhold running measures ≈1.61, of which 0.55 is
the daemon running healthchecks nobody asked Runhold about.

## Ranked by measured cost

| # | What | Measured | Profile evidence | Call path | Suggested fix | Estimated gain |
| --- | --- | --- | --- | --- | --- | --- |
| 1 | **What Runhold asks the daemon to do** | 0.85 = 1.40 (1.39–1.42) − 0.55 (0.55–0.56) | None possible: the work is inside dockerd, not in a Go profile of ours | The 5-minute resync's full snapshot — one container list plus **one inspect per container** — `docker info` every 30 s, `system df` every 10 minutes, and delivery of ~4.75 events/s | **Not split.** Naming a fix here would mean guessing which of the four dominates; each needs its own discriminating condition, which this audit did not run | unknown, and deliberately not estimated |
| 2 | **Compose declarations loop, every 5 minutes** | 0.07 of child CPU, by difference: 0.11 (0.11–0.14) − 0.04 (0.04–0.05) | None, and that is the finding: the loop's own Go work is forking, waiting, and parsing the name lists (`declarations.go`'s `names`), none of which produced a sample in 400 s. What it costs is in the children it reaps, which no Go profile can see — hence the discriminating condition | `agent.(*Client).declarationsLoop` (5 min) → `composereport.Builder.Declarations` → `declare` → one `docker compose config` fork **per subcommand per project** (`--services`, `--networks`, `--volumes`) — 6 forks per cycle for this lab's two projects | Enumerate once per project and reuse, or re-enumerate only when the project's own files change (`composescan` already reads exactly those paths); the published set is a cache of files on disk, and files on disk are what a watch or a stat can answer | ~0.07 of a core — a third of everything the agent costs, including its children |
| 3 | **Heartbeat Compose capability, every 30 s** | 0.04 (0.04–0.05) of child CPU, measured directly in `noprojects`; 40 ms of the agent's 210 ms own samples (19%) | `composereport.(*Builder).Build` 40 ms cum, of which `environment` → `composeprobe.DetectContainerized` → `readProc` 30 ms, and `projectError` → `composescan.Scan` → `scanFile` 10 ms (the Compose files are read on the heartbeat path, not by row 2) | `heartbeatLoop` → `sendHeartbeat` → `composeCapability` → `Builder.Build` → `composeprobe.ProbeCLI` (fork of `docker compose version`) and `DetectEnvironment` (reads `/proc`; the self-inspect leg below it never ran here — see the caveat) | Cache the CLI answer against the plugin file's identity (path, size, mtime), and detect containerization once per process rather than per heartbeat — neither answer can change while the binary and the cgroup do not | ~0.04 of a core plus most of the 19% of agent samples |
| 4 | **Controller inventory intake on the 5-minute resync** | the whole controller: 0.03 (0.03–0.04) | `handleInventorySnapshot` 120 ms of 160 ms (75%); volume `UpsertAndPrune` and `UpsertVolume` 80 ms (50%); `UpsertContainer` 20 ms; `GetContainerByID`, `UpsertInventoryCoverage` 10 ms each — all under `database/sql` autocommits on a one-connection pool | `runSession` → `handleMessage` → `handleInventorySnapshot` → `snapshotSteps` → `inventorystore.Store.Upsert*` | One transaction per kind instead of an autocommit per row, and skipping a row whose content has not changed (`collected_at` moves every time, so every row is rewritten every time) | ≤0.03 of a core today; the argument for it is that this scales with inventory size, not that it is expensive now |
| 5 | **Agent side of the 5-minute resync** | ~0.007 of a core (20 ms of 210 ms over 400 s ≈ 1.3 resyncs, so ~15 ms per resync) | `sendSnapshot` 20 ms cum = `buildFullSnapshot` 10 ms + marshalling and sending the payload 10 ms. `ListContainers` shows 20 ms cum but has two callers, and the peek splits it evenly: 10 ms under `buildFullSnapshot` (this row) and 10 ms under `sendContainerUpdate` (a real event, see the caveat). Under it, `applyContainerState` → `ContainerInspect` — the per-container inspect decode | `collector.Run` → `runEvents` ticker → `sendSnapshot` → `buildFullSnapshot` → `dockerclient.ListContainers` | Nothing on the agent side is worth changing at this size; what the same call costs the *daemon* is inside row 1 | negligible in the agent |
| 6 | **Reading and decoding the event stream** | ~0.013 of a core (40 ms of 210 ms, 19%) | `docker/client.(*Client).Events.func1` 40 ms, of which `json.Decoder.Decode` 30 ms. This is the SDK's own decoder goroutine and is **not** under `runEvents`, whose own 40 ms is handling (20 ms) plus the resync of row 5 (20 ms) — the two must not be added | daemon event stream → SDK decoder goroutine → `collector.runEvents` → `handleEvent`, which returns immediately for an `exec_*` action | Nothing: the exec-event fix already drops these before any work, and a daemon-side filter was rejected with reasons (see `isExecAction`). This is the cost of the JSON the daemon sends | none worth taking |
| 7 | **Docker health probe every 30 s** | ~0.003 of a core (10 ms of 210 ms) | `dockerhealth.(*Probe).check` → `dockerclient.(*Client).Info` 10 ms | `dockerhealth.Probe.Run` ticker | None proposed: it is what makes "degraded" honest, and it costs a thousandth of what the audit's top row does | none |

Rows 1–3 are what an optimisation pass should start with; rows 4–7 are recorded so that the next
audit has a number to compare against, not because they are worth acting on now.

## Cleared by measurement, not by argument

Zero samples in a 400-second profile, in both processes. At 100 Hz sampling that means below ~10 ms
of CPU in 400 s — under 0.0025% of a core — not literally nothing:

- **Heartbeat intake**: `handleHeartbeat` and its three unconditional writes —
  `UpdateAgentLastSeen`, `UpdateAgentComposeCapability` (no change detection, unlike
  `updateDockerHealth`) and `UpsertAgentTelemetry`. Suspected on reading; invisible on measurement.
- **`ListNodes` on every inventory message** and **`markMountedVolumesUsed` on every container
  snapshot**: both suspected of multiplying per-snapshot work; neither appears.
- **The triple JSON parse** of a snapshot payload: not separable, and the whole of
  `handleInventorySnapshot`, every parse included, is 120 ms per 400 s.
- **Controller timers**: the 60-second dispatcher sweep, the four hourly retention sweeps, the
  30-second per-agent ping, the one-shot startup sweep, and the notifier — the only permanent bus
  subscriber — cost nothing observable.
- **Disk telemetry, agent side**: `system df` every 10 minutes produced no agent samples in this
  profile (the tick fell outside the 400-second window). Its cost to the *daemon* is unmeasured and
  sits inside row 1.
- **The read-only group**, confirmed absent as expected: `problems` (request-only), `runtimestats`
  (on-demand), `logstream` (browser-driven), the browser WebSocket path (no subscriber without a
  client), `scheduler` (every job disabled by default), `wsticket` and `ratelimit` (no janitors),
  `terminal` and `maintenance`.

## What these numbers do not say

- **Row 1 is a subtraction, not an attribution.** 0.85 is what the daemon does *because Runhold is
  there*; which of the resync, `docker info`, `system df` or event delivery dominates it is not
  measured. Splitting it needs one condition per suspect, the same way `noprojects` split the child
  CPU.
- **The heartbeat's self-inspect was never exercised.** The agent ran as a host process, so
  `DetectContainerized` answered false and `DetectEnvironment` returned before its `MountLookup`
  leg — the profile shows `readProc` and no daemon inspect. The shipped shape is a *containerized*
  agent, which additionally inspects its own container on every heartbeat, and that cost is not in
  any number here. Row 3 therefore understates the heartbeat for the deployment that matters most.
- **The profiles saw a slightly busier system than the CPU windows did.** Every census window
  carried only `exec_*` events, but the agent profile shows `handleEvent` → `sendContainerUpdate`
  (10 ms) and `sendVolumeUpdate` (10 ms), so a few real container and volume events landed during
  the profile window. That 20 ms is what a handful of real events cost — useful, but it is not idle
  cost, and it is why half of `ListContainers` in row 5 belongs to the event path rather than to
  the resync.
- A profile with 160–210 ms of samples has coarse resolution. Every "cleared" item is cleared at
  that resolution and no finer.
- One host, one lab, one Docker version, and a container count (43 running) that decides how
  expensive a resync is. The *shape* — a fork per heartbeat, a fork per subcommand per project, an
  inspect per container per resync, `system df` on a timer — is what generalises; the percentages
  are not.
- Nothing here was measured under load. This audit is about what the system costs when nobody is
  asking it for anything.
