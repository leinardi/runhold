# Maintenance

[Feature index](README.md) / Maintenance

## 10. Scheduled Maintenance

### 10.1 Maintenance Engine

Runhold should include a maintenance engine with three first-class scheduled job types:

- Image digest refresh.
- Image scan / monitor-only dry run.
- Docker prune.

This should be configured declaratively, ideally through a mounted config file managed by IaC.

The UI should show schedules and results, but should not initially be the source of truth for
schedule definitions.

Maintenance jobs should be predefined in IaC-managed Runhold configuration. The UI and API may
trigger configured jobs, but must not become an arbitrary command runner.

### 10.2 Scheduler Requirements

Required:

- Cron expression support.
- Timezone support.
- Next run preview.
- Last run result.
- Manual run-now button.
- Authenticated API trigger for predefined jobs.
- Operation history.
- Durable run reports.
- Locking to avoid overlapping jobs.
- Per-job enable/disable from config.
- Notifications on change/failure.

Cron expressions are the standard 5 fields and the `@` aliases; `@every` and the `CRON_TZ=` and
`TZ=` prefixes are refused, and the zone is `maintenance.timezone`. The dialect is specified in
[Backend Design §
Scheduler](https://github.com/leinardi/runhold/blob/main/docs/features/technical-stack/backend.md#scheduler)
(difference 4).

Around a half-hour DST shift, such as `Australia/Lord_Howe`'s, a schedule fires on every day its
expression names, so no maintenance run is silently lost (difference 28).

Recommended:

- Optional jitter.
- Dry-run mode.
- Label-based scopes.
- Per-target concurrency limits.
- Maintenance window support.

### 10.3 Digest Refresh Job

Purpose:

- Periodically refresh eligible services/containers to the newest digest behind the same image
  reference.

Recommended config example:

```yaml
maintenance:
  timezone: Europe/Berlin

  digest_refresh:
    enabled: true
    schedule: "0 4 * * *"
    targets:
      swarm_services:
        enabled: true
        include_labels:
          runhold.update: "digest-refresh"
        exclude_labels:
          runhold.update: "disabled"
      compose_containers:
        enabled: true
        include_labels:
          runhold.update: "digest-refresh"
    concurrency: 1
    dry_run: false
    resume_window: 1h      # 0 turns resuming an interrupted run off
    rollout_timeout: 10m   # how long one Swarm rollout may hold its slot
    notify:
      on_success: false    # emits: digest_refresh.skipped (suppressed)
      on_change: true      # emits: digest_refresh.applied
      on_failure: true     # emits: digest_refresh.failed
```

See [Notifications](notifications.md) for canonical event names and routing config.

At least one target kind must be enabled; both may be. A Compose-only deployment is as valid a
configuration as a Swarm-only one, and a job with neither kind enabled is refused rather than left
to succeed on every tick while doing nothing.

A Compose target is only dispatched when its own node says it can refresh the project, when the
node holds a credential for the image's registry (or a past check resolved it anonymously), and
when nothing has quarantined it — a target whose last outcome was never resolved may still have a
`compose up` running on the node, and the scheduler is the most likely source of a second one since
it retries on a timer with nobody watching. Everything else is recorded as a skip with its reason,
never omitted: a run that quietly passed over half the fleet would look identical to one where
everything was already current.

Every Compose refresh, manual or scheduled, ends in the same completion, which keeps two facts
apart. The audit event and the history row record the digest the agent observed running after the
refresh, never the registry's; when the agent could not confirm one, the outcome reads "updated,
running digest not confirmed" and nothing is inferred from the registry or an inventory row. Then,
as a separate step, the reference is re-checked so the cached check holds the registry's current
answer. A re-check that fails is logged and keeps the last good check: it never turns a successful
refresh into a failed one and never rewrites what was recorded. The workload's state is still
derived when it is read, from current inventory against that check, so it reads current once the
replacement containers report the digest the registry resolves — and "update available" if the tag
moved again in between, or briefly before the agent's next inventory arrives.

**Concurrency counts rollouts.** `concurrency` limits how many Swarm rollouts a run has under way,
not how many updates it has sent: Docker accepts a service update at once and replaces its tasks
afterwards. A Swarm refresh that may have landed holds its slot until its rollout is over, the
job's `rollout_timeout` (default 10 minutes) passes, or the run stops. Whether it may have landed
is read from how its dispatch ended:

- **not written:** refused before anything was sent, never sent, or refused by the engine (a 4xx,
  such as a version conflict). The slot is free at once;
- **written:** the agent answered with what it wrote, read from the live spec it updated: the
  version it wrote at, the image the spec declared before and the one it wrote, and whether that
  spec rolls out. The run waits;
- **may have landed:** the answer was lost (a timeout, a disconnect, a record that could not be
  stored), or the engine's own answer was (a timeout, a 5xx, a response that did not decode). The
  run waits too, since nobody can say nothing changed.

Nothing is waited for when the live spec the agent updated has nothing to roll out (a replicated
service at 0 replicas, or a job); the inventory's stored row never decides that, since it can be
older than the spec. Runhold's own services keep their gate instead ([Refreshing Runhold
last](#refreshing-runhold-last)), and a Compose refresh ends when its `compose up` does.

The wait reads the service as the inventory reports it, every 2 s, and believes a rollout's end
only on evidence that it is this refresh's: only a version above the one the agent wrote counts,
the spec must declare the image the refresh wrote, and a rollback or a pause counts only when the
images match it. Another update seen during the rollout (the spec declares neither image) is
recorded, and the rollout's end then reads unconfirmed. The line of a refresh the agent answered
reads as below; a timeout's parentheses name the last update state seen:

| Rollout | Line |
| --- | --- |
| completed | `updated` |
| rolled back | `failed`: "the rollout rolled back" |
| paused on a failure | `failed`: "the rollout paused on a failure" |
| ended, not attributable to this refresh | `failed`: "rollout unconfirmed: …", with why |
| the service was removed | `failed`: "the service was removed during its rollout" |
| not over within `rollout_timeout` | `failed`: "rollout not finished within 10 minutes (…)" |

A refresh that may have landed never reads `updated`: its line keeps the dispatch's own result and
detail, followed by "; rollout then completed" (or rolled back, paused on a failure, unconfirmed,
ended with the service removed, not finished within the timeout). The verdict is the run report's
only: the refresh's history row and its `digest_refresh.applied` event record the dispatch, as
before.

The wait survives a controller restart only through a resumed run ([Resuming an interrupted
run](#resuming-an-interrupted-run)). A run that cannot be resumed, because `resume_window` is `0`,
its window has passed, or it recorded no workset, tracked its rollouts in memory only: after a
restart nothing waits for them, and the next run may start a rollout beside one still under way.

An agent that predates this reports nothing of what it wrote. Its success is waited on with no
written version to tell an older rollout's end from this one's, so only a completed rollout of the
new image is believed, and any other end reads unconfirmed. Its failures other than
`spec_changed` and `service_update_unsupported`, which send nothing, may have landed.

Required behavior:

1. Discover eligible targets.
2. Resolve remote digest for the same declared/effective reference.
3. Compare with current digest.
4. Skip if no change.
5. Refresh only if same-reference digest changed.
6. Wait for Swarm convergence where applicable.
7. Record operation.
8. Notify if configured.

Heads-up:

- A digest refresh is still a runtime mutation.
- It is IaC-compatible only because the image reference remains the same.
- Registry failures should produce check failures, not restarts or forced updates.
- Pinned digest images should be skipped.

### 10.4 Image Scan / Monitor-Only Job

Purpose:

- Check image state, update eligibility, registry failures, and release availability without
  changing runtime state.

Recommended config example:

```yaml
maintenance:
  image_scan:
    enabled: true
    schedule: "30 8 * * *"
    mode: monitor-only
```

Example output:

| Resource | Current digest | Remote digest | Action |
| --- | --- | --- | --- |
| `traefik` | `sha256:aaa` | `sha256:bbb` | Would refresh |
| `postgres` | `sha256:ccc` | `sha256:ddd` | Skipped: pinned semver |
| `nextcloud` | unknown | unknown | Registry auth failed |

This mode should be available manually and on a schedule.

A scan checks every workload the Workloads view lists: Swarm services, Compose services and
standalone containers. That is what its "All workloads" scope says, and its workload and node counts
are those workloads and the nodes they run on. A line says what the check found, never more:

- A pinned image reads `skipped: pinned`, and a semver-pinned one `skipped: semver-pinned`. Only a
  current image reads `up to date`.
- A local image, built or loaded on the node and never pulled from a registry, is skipped because
  no registry holds a copy to compare it with.
- A Compose service whose containers run different images is skipped with that reason, because
  there is no single digest to compare.
- An image that names no registry repository is skipped too, because no check could succeed. A
  container running a bare image ID is one.

### 10.5 Prune Job

Purpose:

- Run safe Docker cleanup periodically on one or more nodes.

This is equivalent in spirit to:

```yaml
- docker
- system
- prune
- --force
- --filter
- "until=168h"
```

But Runhold should model it as a policy, not just arbitrary shell execution.

Recommended config example:

```yaml
maintenance:
  timezone: Europe/Berlin

  prune:
    enabled: true
    schedule: "30 4 * * 0"
    targets:
      nodes: all
    policy:
      until: 168h
      containers: true
      networks: true
      images: true
      build_cache: true
      all_images: false
      volumes: false
    concurrency_per_node: 1
    jitter: 5m
    dry_run: false
    notify:
      on_success: false           # emits: prune.completed (suppressed)
      on_reclaimed_space_over: 5GB  # emits: prune.threshold_exceeded
      on_failure: true            # emits: prune.failed
```

Required behavior:

- Run prune per node via the node agent.
- Support plan/preview mode before deleting anything.
- Report results per node.
- Show reclaimed space per node.
- Show what categories were pruned.
- Record operation.

Heads-up:

- Docker prune is node-local.
- Cluster-level success is not enough; results must be per node.
- Prune may delete stopped containers.
- Prune may delete unused networks.
- Image prune behavior depends on whether all unused images are included.
- Volume pruning is dangerous and should be disabled by default.

A node's prune answer that the controller cannot read still reports the node `pruned`, with the
decode error (`decode prune result: …`) as its detail and its audit error, since the prune ran and
only its account is unreadable (difference 33).

### 10.6 Prune Plan Preview

Before scheduled or manual prune runs, Runhold should be able to calculate and display what would be
removed.

Example:

```text
Would remove:
- 12 stopped containers
- 8 dangling images
- 3 unused networks
- 0 volumes

Estimated reclaimed space: at least 4.7 GB
```

The estimate is a floor: an image counts only the bytes no other image shares, and the build
cache only what is neither shared nor in use, so a layer shared only by images the prune removes is
freed but not counted ([Nodes — Prune preview](https://github.com/leinardi/runhold/blob/main/docs/features/ui/nodes.md)).

Requirements:

- Volumes are opt-in and protected by default.
- Label filters and age filters should be shown in the preview.
- A real prune run should reference the preview or regenerate one immediately before execution.

The preview is also available for one node on its own — the node detail page's **Prune preview** —
using the same policy and reporting the same per-target shape as the job's own dry run.

A dry run is recorded in the audit log as one, never as the operation it previews: a job's dry run
is `job.dry_run`, and its row and a node's prune preview read what they **would** do — "would
reclaim 15.1 GB · would remove 687", and a dry run's counts "would update" — wherever the event is
listed, the node's Recent node events included. A prune job's own run event, real or dry, reads as
a prune: its outcome sums what its targets reclaimed and removed, or would have, so the row reads
like each node's prune rather than as scanned and updated counts. A prune job run in which no
target reported a prune, because every one failed or was skipped, keeps its counts instead, failures
included. Its run summary stays in `prevState`. Every other job's run reads as counts.

### 10.6.1 Per-node prune (v0.7)

A node can also be pruned on its own, from its detail page, without waiting for the schedule or
pruning the whole cluster. It is the prune job's policy applied to a single target, not a second
definition of what a prune means:

- It is recorded in the same run history as a scheduled prune — job `prune`, trigger `manual`, one
  target — so prune history reads as one story whatever triggered a given run.
- It takes the prune job-type lock, so it excludes the scheduled prune job and is excluded by it.
  A conflict is recorded as a skipped run and refused; it is never queued. The lock is cluster-wide
  rather than per node; a per-node key is a possible follow-up.
- It is refused outright when the node's agent is not reporting, and nothing is recorded. A sweep
  reports an unreachable node as a failed target because it must account for every node it set out
  to visit; a request naming one node has an operator waiting for an answer about that node.
- `runhold.prune.protect` is honoured unless an admin explicitly overrides it, which records the
  same `prune.protect_override` audit event a manual job run does.
- Admin-only, and audited twice over: the run itself, and the prune dispatched to the node.

### 10.7 Maintenance Run Reports

Every scheduled update, scan, and prune run should produce a durable report.

Example summary:

```text
Run: digest-refresh
Started: 2026-05-29 03:00
Finished: 2026-05-29 03:02

Scanned: 42
Updated: 4
Skipped: 36
Failed: 2
```

Example per-resource detail:

```text
target: service/proxy_traefik
image: dhi.io/traefik:3
old digest: sha256:...
new digest: sha256:...
result: updated
duration: 37s
```

A target is named the way the audit log names its subject — a type, an ID and a name — because not
every refresh target is a Swarm service: a Compose workload has no service ID, and a report that
could only name services would have to leave it anonymous. Reports and history rows for Swarm
services keep carrying `serviceId` alongside the generic identity, so existing consumers are
unaffected.

A line's node is a node ID: the pruned node, or the node a Compose service's or a standalone
container's containers run on. A Swarm service line names none. Its tasks run on however many nodes
Swarm placed them, and the agent that reported the service is the manager that listed it, not one
of them.

Reports should be visible in the UI, available through the API, and linked from related audit
entries.

### 10.8 Scoped Maintenance Policies

Maintenance jobs should support label-based scopes so different resource classes can run on
different schedules.

Recommended config:

```yaml
maintenance:
  digest_refresh:
    enabled: true
    schedule: "0 4 * * *"
    targets:
      swarm_services:
        include_labels:
          runhold.scope: "core"
        exclude_labels:
          runhold.scope: "batch"
```

Prune targets a node set rather than a service set, so the same `runhold.scope` label applies to
node labels instead. `include_labels`/`exclude_labels` further filter the resolved `nodes` list
(`all` or an explicit ID list) so, for example, only edge nodes are pruned:

```yaml
maintenance:
  prune:
    schedule: "30 4 * * 0"
    targets:
      nodes: all
      include_labels:
        runhold.scope: "edge"
```

See [Labels](labels.md) for the canonical label catalog including `runhold.scope`,
`runhold.update`, and `runhold.prune.protect`.

Scopes should only filter configured maintenance behavior. They must not imply that Runhold owns
deployment intent.

### 10.9 HTTP and CLI Job Triggers

Runhold should expose authenticated triggers for predefined maintenance jobs.

Example API endpoints:

```text
POST /api/jobs/digest-refresh/run
POST /api/jobs/prune/run
POST /api/nodes/{id}/prune/plan
```

Job names are fixed (`digest-refresh`, `image-scan`, `prune`). There is no CLI: the
`controller` binary only takes `--config` and `--version`, and a prune plan is the
`POST /api/nodes/{id}/prune/plan` call.

Rules:

- Only configured jobs can be triggered.
- Arbitrary shell commands are forbidden.
- Manual triggers use the same operation engine as scheduled triggers.
- Every trigger must be authenticated and audited.

### 10.10 Volume Prune Safety

Volume pruning must be opt-in only.

Recommended config:

```yaml
maintenance:
  prune:
    policy:
      volumes: false
```

If enabled, require an explicit acknowledgement:

```yaml
maintenance:
  prune:
    policy:
      volumes: true
      volume_prune_acknowledgement: "I_UNDERSTAND_THIS_CAN_DELETE_DATA"
```

Heads-up:

- Volumes may contain persistent application data.
- A volume can be unused from Docker's perspective but still important.
- Scheduled volume pruning can be catastrophic.

### 10.11 Maintenance Locking

Rules:

- Never run two digest refresh jobs concurrently.
- Never run two prune jobs concurrently: the lock is per job type, cluster-wide.
- Avoid running prune while digest refresh is actively updating services.
- Avoid pruning during active service updates unless forced.
- Record skipped runs and reasons.

### 10.12 Manual and Scheduled Operations Share the Same Engine

Manual and scheduled actions should use the same operation engine.

Example:

```text
Operation:
  type: image_digest_refresh
  trigger: schedule
  actor: scheduler
  target: service/traefik
  result: updated
```

```text
Operation:
  type: node_prune
  trigger: manual
  actor: roberto
  target: node/castor
  result: success
```

This keeps audit, notifications, and UI history consistent.

### 10.13 Internal Normalized Form

At startup Runhold converts the dedicated-key config schema (`maintenance.digest_refresh`,
`maintenance.prune`, `maintenance.image_scan`) into a flat `jobs[]` list internally so the scheduler
can enumerate all job types uniformly. This internal form is not something operators configure
directly. Canonical configuration always uses the dedicated keys shown in §10.3–§10.5.

### 10.14 Runhold's Own Services and Interrupted Runs

A digest refresh can include Runhold itself: the controller's service, the agents' service, or a
Compose project an agent runs in. Refreshing one of them restarts the process doing the work, so
the run is ordered, gated and recoverable rather than left to finish by luck. The guarantee is
deliberately narrow:

1. A run that includes Runhold's own services completes every other target first, and refreshes
   Runhold last, only once each dependency is proven.
2. A run cut short by a restart resumes its own recorded workset, and only that, toward the digests
   it planned.
3. A Swarm digest refresh interrupted by a restart is not quarantined when its outcome can be
   confirmed from the service's spec within the reconciliation window.

Item 2 covers Swarm services only, and only within `resume_window`; past it, or for Compose, the
remaining targets wait for the next scheduled run.

These are still quarantined, by design:

- a Compose refresh interrupted by a restart, because nothing observable proves its outcome;
- a Swarm refresh whose fresh inventory does not arrive within the reconciliation window;
- an intent written by a controller older than this change, which carries no requested digest.

A controller that runs in a container it could not identify cannot name its own Compose
container, so a Compose refresh of it is not refused; the run's notes say the resolution was
incomplete.

#### Self identity

Each agent tells the controller what it runs as, in its `hello` and in every heartbeat's report
(`selfIdentity`, see the [wire protocol](wire-protocol.md#hello)):

- `native`: a process on the host, not in a container;
- `container`, with the container ID: the agent runs in that container;
- `undetermined`: the agent runs in a container but could not prove which.

An agent older than this field sends nothing, which the controller reads as `unknown`. The
controller detects its own identity the same way when it starts. The process's cgroup names its
container; a mount table that names another container (a process that joined another container's
network carries that container's injected files) makes the identity `undetermined`. Where the
cgroup names no container (cgroup v2 with a private cgroup namespace, Docker's default there), the
mount table is the only evidence, so a Runhold process that shares another container's network
there is taken for that container. That deployment is not supported
([edge cases](edge-cases.md#1518-runhold-sharing-another-containers-network)).

At the start of each run the controller resolves its own targets from these identities and the
inventory's container rows: the controller's service, the agents' services, and the Compose
targets that hold an agent. The resolution is incomplete when a connected agent is `unknown` or
`undetermined`, or its container is not in inventory yet. Then the ordering below covers only what
was resolved, and the run's report and its API answer carry a note (`notes`) naming each process
it could not place.

#### Compose self-exclusion

No Compose refresh may replace the agent running it. The agent enforces this itself: before it
pulls anything, it refuses a refresh (code `self-refresh`) when one of the target's live containers
is its own, or when it runs in a container it could not identify. The controller skips a target it
already knows holds a Runhold process, with the same reason and a skip audit row, before
dispatching; the workload refresh route records the same row and answers `409` with the code
`self_refresh`.

The controller also never sends a Compose refresh to an agent whose identity is `unknown`, or to
one the run's resolution did not include (it connected after the run started): such an agent may
predate the refusal above, so the target is skipped with "agent too old to prove it is not
refreshing itself". The send itself checks the connection that receives the request: a Compose
refresh goes only to a session whose `hello` carried `selfIdentity`, so an older build that
reconnected after the check never receives one.

A controller that runs in a container it could not identify may be a Compose container on any
node, so while it is `undetermined` no Compose refresh is sent at all: each target is skipped, and
the workload refresh route answers `409` `self_refresh`.

#### Refreshing Runhold last

The run takes its own Swarm targets out before evaluating the others. Every other Swarm target, and
then the Compose half, runs first, at the configured concurrency. Then each agent service is
refreshed and gated in turn, and the controller's service is the last dispatch of the run.

Before each agent service, the run records a baseline: the service's Swarm version, the agents it
runs and their container IDs, and the current inventory mark (below), all read under one complete
inventory that no write disturbs; when none holds still within the gate's wait, the agent service
is not refreshed and the phase stops. A gate then waits, for at most 5 minutes, until one of these
holds. Either way the service must have no other action in flight, and a quarantined service fails
the gate.

When a refresh was sent and answered `updated`:

- **this rollout finished:** the stored version is above the baseline, the update state is
  `completed`, and the spec's digest is the requested one;
- **its tasks were replaced, all of them:** every running task runs the requested digest and was
  not running at the baseline, and there are as many as the service needs (its desired replicas,
  or for a global service one on each node an affected agent was on, plus each other ready and
  active node the service ran on at baseline);
- **the agents were replaced:** every affected agent reports, through a live session, a container
  ID other than its baseline one, and that container is one of the new tasks. A new connection from
  the same container proves nothing;
- **inventory is fresh:** a mark newer than the baseline.

When nothing was sent (the agent service was already current, excluded by policy, or left out by
the job's selector, which still gates the controller's refresh):

- no rollout is under way (the update state is not `updating`, `paused`, `rollback_started` or
  `rollback_paused`);
- every running task runs the spec's digest, with the same coverage count;
- every affected agent is connected and runs in one of those tasks;
- inventory is fresh.

A rollback state counts only once the version has passed the baseline; before that it belongs to an
older update. The gate fails when the refresh failed or was not answered, when the rollout rolled
back or paused on a failure, or when the wait ran out. The run then stops refreshing Runhold: the
agent's line says why, and every Runhold line after it, the controller's included, is `skipped`,
naming the agent refresh that blocked it, with a `refresh.skipped` audit row (reason
`self-gate-unproven`). A dry run keeps the order but does not wait.

**The inventory mark.** The controller counts the complete inventories it accepts from the manager
that holds Swarm authority: one in which both the service list and the task list are complete, and
only after both are stored. A partial inventory does not count, and a partial service or task list
from the session that published the mark clears it, as a change of authority does: its rows no
longer stand for the marked inventory. Fresh inventory means a mark from the current authority,
newer than the one taken at the baseline, and still the current mark once the gate has read its
rows: when authority moves, or the same authority stores a newer inventory during the look, the gate
waits for the next one. An inventory is stored row by row, so a look that overlaps any inventory
being stored waits too. The mark a controller starts with proves nothing. The gate counts only the
tasks that authority's complete inventory listed, since a row no listing names can outlive its task,
and places each on the node that listing named, whoever wrote its row last.

A gate proves a dependency from the inventory it reads, at the moment it passes; nothing holds it
afterwards. An administrator who restarts or updates an agent service while the run is gating, or
after its gate passed, can leave that rollout unfinished when the controller is refreshed: Docker
can accept the action before any inventory shows it. Avoid manual actions on Runhold's own services
while a run is refreshing them.

Their rollouts do not count against the job's `concurrency`: the gate is what waits for them.

#### Shutdown

When the controller is asked to stop during a run:

- from the stop signal on, before any other step, no run, manual, scheduled or resumed, starts,
  and no running run starts another target, a scan's workload check included;
- each in-flight target is decided once, and the report uses that decision:
  - **not started:** the target was leased but not yet sent. Nothing is sent, the lease is released
    without a quarantine, and the line reads `not_started`;
  - **settled:** the agent's answer or the timeout arrived first; the line uses that outcome;
  - **handed off:** a Swarm digest refresh with no answer yet. The operation records nothing more,
    even if an answer arrives later: the next start confirms it (below). The line reads
    `unresolved`;
  - **abandoned:** any other unanswered action, Compose included. The line reads `unresolved`,
    what the run knew at the cutoff. The action keeps waiting until its agent is disconnected: an
    answer that arrives before then settles it as that answer, and one that does not is settled as
    today, as indeterminate and quarantined. An `unresolved` line therefore does not by itself
    mean the target is quarantined;
  - an answer the controller had already accepted when the cutoff came is settled as that answer,
    whatever the action, and its caller is told that answer;
- a final pass applies the same decision to every action still in flight, a refresh started from
  the API included, before the agents are disconnected;
- the run waits up to 8 s for in-flight targets, keeps 2 s to store its report, and ends with the
  status `interrupted`, which notifications count as a failure;
- a Swarm refresh whose rollout is still being waited on stops being waited on. Its line keeps its
  dispatch's result and detail, followed by "; rollout not confirmed (run stopped)", and the run
  ends `interrupted`, so a resumed run, when one may start, waits that rollout out. A refresh
  whose rollout had already ended is over, and does not make the run `interrupted`;
- a refresh that was sent records its history row even when its run was cut short, so the next run
  and an operator see what it did. One never sent records nothing, and a handed-off one records
  its row when the next start confirms it;
- a prune run follows the same rules: no further node is pruned, and a cut prune reads
  `not_started` or `unresolved`. A node's prune preview, which changes nothing, is not waited for
  past the cutoff: its line reads `unresolved`;
- the registry re-check after a Compose refresh ends at the cutoff; the refresh's history row is
  still written, and the last good check stands.

A run's `not_started` targets count as skipped in its summary, and its `unresolved` ones as
failed, in the prune failure metric too. The API answers `503` with the code `shutting_down` to
a run, a node prune included, started once the shutdown has begun, and to an action that was not
sent; an action that was sent and then cut off answers `502` `agent_disconnected` naming its
operation, since it may have taken effect.

The controller's shutdown takes up to 30 s, so the deployment must let it: see
[`stop_grace_period`](deployment-example.md#stopping-the-controller).

#### Reconciliation at startup

Each Swarm digest-refresh intent records the requested digest and the service's normalized image
reference once its request has left for the agent, never with the lease alone: a controller that
stopped between the lease and the send leaves an intent without them. At the next start the
controller holds every Swarm digest-refresh intent that has them, for up to 15 minutes, and settles
every other intent as before; a controller that cannot list them does not start. For each held
intent, on every inventory mark, judged from the services that complete inventory itself listed,
never from a stored row another report may have kept, and only while the session that published it
still holds Swarm authority:

- the service's normalized reference equals the recorded one and its digest equals the requested
  one, in the same inventory: the refresh **succeeded**. Its audit row is a success with the detail
  "confirmed from the service's digest after a controller restart", a history row is written, and
  nothing is quarantined;
- the service is gone, or its reference differs (`app:stable@B` requested, `app:canary@B`
  observed): the request can no longer land, so it is settled as orphaned and quarantined at once;
- anything else is not yet an answer: another manager can report a spec Docker has not updated
  yet. At the deadline the intent is settled as orphaned and quarantined.

A confirmed refresh whose success cannot be stored is retried as a success: by the owner until its
deadline, then on every periodic sweep, which never settles it as orphaned. Each judgment checks
again that the publishing session still holds the authority; once it does not, the rest wait for a
mark from the new holder. A later partial snapshot from the same session does not withdraw the
listing a complete one gave, and the owner takes one last look at the newest mark before the
deadline settles anything. A refresh that was never sent, because the cutoff came first, its
send failed, or the controller stopped before it, never recorded its requested digest, so the next
start settles it as orphaned rather than confirm a change it never asked for; so does one sent
just before a crash that left no time to record it.

The periodic sweep starts only once the held intents are resolved, and a resume waits for them. A
controller stopped before then leaves the intents it still holds to its next start.

#### Pinning a Swarm refresh

Every Swarm digest refresh, scheduled or manual, names the reference and the digest the service's
spec declared when it was checked, as well as the new digest. The agent refuses (`spec_changed`) if
the service no longer declares them, because someone redeployed it since, and sends nothing to
Docker; the run reports the target `skipped`, "changed since the run checked it", and the next run
checks what it declares now. The controller sends a pinned refresh only to an agent that advertises
it ([wire protocol](wire-protocol.md#actionrequest)); an older agent gets none, and the target
fails with "agent too old for a pinned refresh" until the agent is upgraded.

#### Resuming an interrupted run

**The workset.** A digest refresh records its Swarm targets when it resolves them, before
dispatching anything: each target's identity, order, image reference and current digest, and its
progress; the digest a target's refresh asks for is added when that refresh is leased. Compose
targets are not recorded: a Compose refresh pulls by tag and cannot be pinned to a digest, so a run
cut short leaves them to the next scheduled run. Progress moves in the same transaction as the
action's settlement, so a crash after a successful refresh never loses it. An agent service also
records its gate's baseline, and the gate is marked waiting when the refresh is leased; a refresh
whose baseline cannot be recorded is not sent. A gate the shutdown cut off keeps waiting, for the
resumed run to finish from its baseline, and a gate recorded for an agent service the resumed run
can no longer resolve holds the controller's refresh back.

**Rollouts.** A Swarm refresh's workset row also tracks its rollout: armed when the refresh is
leased, waiting once its settlement says it may have landed (with what the agent wrote, or the
dispatch's own line when nobody knows), and done once a run records its verdict. A refresh whose
intent the startup sweep settles as orphaned is waited on as one whose outcome is unknown, and one
the reconciliation confirms as one the agent wrote. Runhold's own services are never tracked.

**Eligibility.** A run is eligible to resume when it ends `interrupted`, or when a crashed digest
refresh is found `running` at startup, and it left work: a target not yet decided (pending, or
sent and unsettled), a gate still waiting, or a rollout not yet ended (armed or waiting). It stays
eligible across restarts until it is resumed, finished, or
`maintenance.digest_refresh.resume_window` has passed since it started (default 1h; `0` turns
resuming off).

**The claim.** The next start claims an eligible run and creates its child run (linked by
`resumedFrom`) in one transaction, so two contenders cannot both resume it. A child left
`interrupted` or `running` by another restart is reopened rather than replaced, at most 3 times.
The root then reads `done`, `expired` (the window ended) or `exhausted` (the attempts ran out);
the last two close the child as `failed` with the reason in its report.

**The resumed run** waits until the startup reconciliation is done and an inventory mark from
the current Swarm authority has arrived, and for the job's lock, retrying every 5 s up to every
60 s until its window ends. It keeps the original actor and trigger, never discovers new targets
and never refreshes Compose. Each pending target, in order and Runhold last, is checked again, and
skipped, left to the next scheduled run, when:

- it no longer exists: "no longer exists";
- the job no longer selects it: "no longer selected";
- its reference or its current digest is no longer the recorded one: "changed since the run";
- its refresh was leased before, and it is already at the digest that refresh asked for: "already
  at the planned digest";
- its refresh was leased before, and the registry now resolves its tag to another digest: "tag
  moved since the run".

Otherwise it goes through the policy as in any run, and is refreshed pinned to the digest its
refresh asked for, or, for a target the run never reached, to the one its tag resolves to now, as
the next scheduled run would. A run whose job is configured as a dry run is not resumed while it is
one.
A target already done, or skipped, is never touched again. A pending agent gate is finished from
its recorded baseline without refreshing the agent again; a failed one skips the controller.
The rollouts the run left unfinished are waited out first, each holding a slot as in any run,
and read as the run that sent them would have read them; a rollout whose verdict is recorded is
never waited on again, and a reopened child's report keeps the verdicts it recorded before the
restart.

## Related

- [Image intelligence](images.md)
- [Notifications](notifications.md)
- [Runtime actions](runtime-actions.md)
