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

## Related

- [Image intelligence](images.md)
- [Notifications](notifications.md)
- [Runtime actions](runtime-actions.md)
