# Data Model

[Feature index](README.md) / Data Model

SQLite (WAL mode) for v0.1. Most tables use `INTEGER PRIMARY KEY` (SQLite rowid alias); `agents`,
`agent_telemetry`, `image_tag_lists` and others key on a `TEXT` or composite primary key. UUIDs
stored as `TEXT`. Timestamps stored as `TEXT` in RFC 3339 UTC (`2006-01-02T15:04:05Z`).
JSON blobs stored as `TEXT` (SQLite has no native JSON column type but `json_*` functions
work fine).

sqlx manages the schema, from `.sql` migrations embedded in the controller
(`crates/runhold-controller/migrations/`) and applied at startup. The schema starts from one
baseline migration, `0001_baseline.sql`. A database that carries goose's `goose_db_version` table,
which a Go release wrote, is refused at startup; the fix is a fresh volume (difference 11;
[decisions
§15](https://github.com/leinardi/runhold/blob/main/docs/features/technical-stack/decisions.md#15-single-migration-baseline-rust-port)).
Forward migrations follow it:

- `0002_image_check_failing_since.sql` adds `image_checks.failing_since`, Unix seconds: when a
  platform's current run of failed registry checks began. A failure after a success, or with no row
  before it, sets it to that check's time; a failure after a failure keeps it, NULL included; a
  success clears it. A row already failing when the migration runs has no recoverable onset and
  stays NULL, never guessed from `last_check_at`.
- `0003_service_completed_tasks.sql` adds `services.completed_tasks`: the daemon's count of a
  Swarm job's current-run tasks that completed (`ServiceStatus.CompletedTasks`), 0 for a service
  that is not a job. The stored tasks also keep an earlier run's, so they cannot answer it. A row
  written before the migration stays NULL until the service is collected again.
- `0004_agent_self_identity.sql` adds `agents.self_identity`: what the agent last said it runs
  as. A row written before the migration stays NULL, read as `unknown`, until the agent's next
  hello.
- `0005_action_intent_params.sql` adds `action_intents.params`: what a Swarm digest refresh asked
  for, written once its request has left. An intent written before the migration stays NULL and is
  settled as before.
- `0006_ops_history_interrupted.sql` rebuilds `ops_history` so its status check admits
  `interrupted`; every row and index is kept.
- `0007_ops_run_workset.sql` adds `ops_run_targets`, a digest refresh's workset, and
  `ops_history.recovery`, `resumed_from` and `attempts`. An existing run reads `none`: it was
  never eligible to resume.

---

## agents

Registered Runhold agents. One row per agent process / Docker node. The table has no Swarm node
column: the link to the node ID reported by the Docker Engine lives in `agent_node_bindings`.

| Column | Type | Constraints | Description |
| --- | --- | --- | --- |
| `agent_id` | TEXT | PK | Stable opaque ID assigned at enrollment (UUID v4). |
| `display_name` | TEXT | NOT NULL DEFAULT `''` | What an operator calls this host (migration 037, backfilled from `hostname`). Kept apart from `hostname` because the two answer different questions: `hostname` is what the machine calls itself and is rewritten from every hello, while this survives a rename of the host. The hub sets it from the hello's hostname **only while empty**, so a later hello cannot overwrite a chosen name. Empty means nobody has named this one — one absent value rather than a NULL and an empty string meaning the same thing — and every reader (API, `useNodeHostname`) falls back to `hostname`. **No endpoint changes it in v0.7**: the admin CLI that would carry one is out of scope for the milestone, so the only writer is enrollment and the hello backfill. |
| `token_hash` | TEXT | NOT NULL | SHA-256 hex digest of the persistent agent token (difference 10). |
| `hostname` | TEXT | NOT NULL | As reported by Docker `Info.Name`. |
| `os` | TEXT | NOT NULL | e.g. `linux`. |
| `arch` | TEXT | NOT NULL | The OCI architecture, with its variant when the kernel name implies one: `amd64`, `arm64`, `arm/v7`. The agent normalises Docker's kernel spelling (`x86_64`, `aarch64`, `armv7l`) before it reports. |
| `engine_version` | TEXT | NOT NULL | Docker engine version string. |
| `swarm_role` | TEXT | NOT NULL DEFAULT 'none' | `manager`, `worker`, or `none` (not in Swarm). |
| `status` | TEXT | NOT NULL DEFAULT 'offline' | `online`, `degraded`, `offline`. |
| `enrolled_at` | TEXT | NOT NULL | Enrollment timestamp (RFC 3339). |
| `last_seen_at` | TEXT |  | Timestamp of last successful heartbeat. |
| `last_error` | TEXT |  | Most recent transport-level error, if any. |
| `offline_since` | TEXT |  | v0.6 Phase 2 (migration 029). Set the instant this agent's WebSocket session actually disconnects; cleared on reconnect. NULL whenever `status` is not `offline`. See "Inventory completeness" — this is what the 30-minute node-binding conflict-quarantine handoff measures, not `last_seen_at`. |
| `agent_version` | TEXT | NOT NULL DEFAULT `''` | Migration 039. The Runhold build the agent reported in its last hello (`runhold_protocol::buildinfo`), shown in Settings → Agents and compared with the controller's own build. Written on every hello, an empty version included, so a build that no longer reports one clears what an earlier build said. Empty means the agent did not say, and the API answers null. |
| `self_identity` | TEXT |  | Migration 0004. What the agent runs as, from its last hello or heartbeat: `native`, `container:<64-hex ID>`, `undetermined` (also for a container ID that is not 64 lowercase hex characters) or `unrecognized` (a kind from a newer build). NULL, read as `unknown`, for an agent that predates the field; the hello of such an agent writes NULL, so a downgrade does not leave a stale identity behind. Used to find Runhold's own services in a digest refresh ([Maintenance §10.14](maintenance.md#1014-runholds-own-services-and-interrupted-runs)). |
| `revoked_at` | TEXT |  | Migration 041. When an admin withdrew this agent's credential (`POST /api/agents/{agentId}/revoke`), NULL while it is enrolled. Revocation also overwrites `token_hash` with a sentinel that no SHA-256 hex digest can equal, so no token can verify against it even if a reader forgot to check this column. The row is kept rather than deleted: audit, history and inventory all reference `agent_id`. |

Indexes: `CREATE UNIQUE INDEX ON agents(agent_id)`, `CREATE UNIQUE INDEX ON agents(hostname)`
(migration 041 — a hostname belongs to one agent, which is what makes concurrent first enrollments
of one host resolve to a single row).

### Revocation

Revocation is a controller-local mutation, audited as `agent.revoke`, and never an instruction sent
to the agent — the host may be unreachable, and is in any case no longer trusted to be told
anything. The order is: take the hub's per-agent fence (the same lock that serializes one agent's
message handling and its online/offline transitions), stamp `revoked_at` and the sentinel hash and
append the audit row in **one transaction**, commit, announce the audit event, then mark the live
session revoked and force-close it. A failed insert or commit changes nothing: the token still
verifies and the session is untouched.

The projections keep the two facts apart. `status` still means what it always meant — whether the
agent's session is up — so a revoked agent reads `offline`, and revocation is reported separately
as `revokedAt`. The controller-status summary counts revoked agents on their own and excludes them
from `total` and the per-status numbers; the problems feed raises no row for them, and an
intentional revocation publishes `agent.revoked` rather than the offline status change, so it never
becomes an outage notification.

Enrolling a revoked hostname again reclaims the same row — same `agent_id`, fresh token hash,
`revoked_at` cleared — so everything referring to that agent still refers to this host.

---

## agent_telemetry

v0.7 (migration 038). The host facts only the agent's own machine can answer, one row per agent,
replaced wholesale by each sample. It is the current reading and not a series: retaining history
here would make this a metrics store, which Prometheus already is
([Configuration section 13.1](configuration.md)) and this deliberately is not.

Keyed by agent rather than by node, and carried on the agent's heartbeat rather than in a node
record, because a `node` record comes from a Swarm manager listing the whole cluster: the manager
sees that a node exists and what Docker thinks of it, never that node's filesystem. A host running
no Swarm has no node record to hang the reading on at all.

| Column | Type | Constraints | Description |
| --- | --- | --- | --- |
| `agent_id` | TEXT | PK, FK → `agents.agent_id` ON DELETE CASCADE | A revoked agent's last reading is not a current fact about anything, so it goes with the agent. |
| `disk_available` | INTEGER | NOT NULL, 0 or 1 | Whether a reading could be taken at all. `0` is the ordinary outcome for an agent in a container without the host's data root mounted into it — not a failure. Every byte column below is meaningless when it is `0`. |
| `docker_root_dir` | TEXT | NOT NULL DEFAULT `''` | The path the reading was taken at, kept even when it could not be: "cannot see `/var/lib/docker`" tells an operator what to mount. |
| `disk_total_bytes` | INTEGER |  | The filesystem holding `docker_root_dir`, not Docker's own accounting — what fills a disk is everything on it. NULL when unmeasured: `0` would render as a disk of no size. |
| `disk_used_bytes` | INTEGER |  | Same filesystem. NULL when unmeasured: `0` would render as an empty disk. |
| `reclaimable_bytes` | INTEGER |  | Sum of the four categories below. Stored rather than recomputed because it is what a summary reads. All five are NULL together: the agent reports the engine half as one object, present or absent. |
| `images_reclaimable_bytes` | INTEGER |  | What images are occupying on disk without being used, as `docker system df` prints it: from Engine API 1.52 the daemon's own `ImageUsage.Reclaimable`; before it, total layer size minus what the in-use images exclusively occupy, so a layer shared between images is counted once. Deliberately a different figure from the image prune's dry run, which answers what *that policy* would free. |
| `containers_reclaimable_bytes` | INTEGER |  | What a container prune would free (writable layers of non-running containers). |
| `volumes_reclaimable_bytes` | INTEGER |  | What a volume prune would free (unreferenced volumes of known size) — a lower bound. Measured on its own cadence (`telemetry.volume_interval`), so it is at most `volume_interval` older than `collected_at`, and at most `volume_interval + disk_interval` old to a reader. |
| `build_cache_reclaimable_bytes` | INTEGER |  | What a build-cache prune would free, matching the planner in `crates/runhold-docker/src/prune.rs`. |
| `collected_at` | TEXT | NOT NULL | When the *sample* was taken, not when the heartbeat carrying it arrived. Sampling has its own cadence (`telemetry.disk_interval`), so one reading rides several heartbeats and a reader has to be able to tell how old it is. |

The reclaimable columns are written whether or not `disk_available` is `1`: they come from the
engine, the disk figures come from the filesystem, and either can answer when the other cannot. When
the engine does not answer they are all NULL — never `0`, which would claim a prune would free
nothing on a host nobody asked.

`docker_root_dir` is bounded and stripped of control characters before it is stored, like every
other agent-reported string that reaches an API response. `collected_at` is replaced with the
arrival time when the agent reports none or reports one more than five minutes in the future: the
column exists so a consumer can tell how old a reading is, and a time that cannot be true would make
a stale reading look permanently fresh. Both readers — the problems feed and the nodes API — judge
it by the controller's `telemetry.disk.stale_after`: an older row raises no disk-pressure problem
and is omitted from the node, so a row left by an agent that stopped sampling does not stay current.

An agent with **no row** has never reported a reading — it has not sampled yet, or was configured
not to (`telemetry.disk_interval: 0`). That is a different fact from a row with
`disk_available = 0`, which says a reading was attempted and could not be taken, and both are
different from "no disk pressure". No writer ever collapses the three.

---

## nodes

Swarm node inventory. Updated by the controller from agent heartbeats + Swarm API.
For non-Swarm deployments this table is empty (standalone containers have no Swarm node
record; they are linked to an agent row instead).

| Column | Type | Constraints | Description |
| --- | --- | --- | --- |
| `id` | INTEGER | PK |  |
| `node_id` | TEXT | NOT NULL UNIQUE | Docker Swarm node ID. |
| `agent_id` | TEXT |  | The agent bound to this node via `agent_node_bindings` (v0.6 Phase 2) — never the last agent that merely *reported* the node's facts. NULL if no agent currently claims it. |
| `hostname` | TEXT | NOT NULL |  |
| `role` | TEXT | NOT NULL | `manager` or `worker`. |
| `availability` | TEXT | NOT NULL | `active`, `pause`, `drain`. |
| `status` | TEXT | NOT NULL | `ready`, `down`, `disconnected`, `unknown`. |
| `manager_status` | TEXT |  | `leader`, `reachable`, `unavailable`, or NULL. |
| `engine_version` | TEXT | NOT NULL |  |
| `os` | TEXT | NOT NULL |  |
| `arch` | TEXT | NOT NULL | The OCI architecture, normalised as `agents.arch` is (`amd64`, never `x86_64`); the controller normalises again before a platform check, so a row an older agent wrote reads the same. |
| `addr` | TEXT |  | Node address as reported by Swarm. |
| `labels` | TEXT |  | JSON object of Docker node labels. |
| `cpu_count` | INTEGER |  | Logical CPU count. |
| `mem_bytes` | INTEGER |  | Total memory in bytes. |
| `last_seen_at` | TEXT |  | Timestamp of last inventory update. |
| `last_prune_at` | TEXT |  | Timestamp of last successful prune run. |
| `last_prune_result` | TEXT |  | JSON summary of last prune result (v0.4b). |
| `removed_at` | TEXT |  | v0.6 Phase 2 (migration 029). Set to the time a confirmed Swarm leader's authoritative snapshot first found this node absent; NULL means only "not found absent", **not** "current member". Membership is a state, never a deletion — see "Inventory completeness" below. |
| `membership_confirmed_at` | TEXT |  | v0.6 Phase 2 (migration 029). Stamped only by `ApplyNodeMembership`, i.e. only by a confirmed, complete Swarm leader snapshot that listed this node. NULL means unconfirmed — the row exists because some agent reported the node's facts, which any manager does whether or not it is the leader. |

Membership is a triple, and **neither column decides it alone**: a node is a current member only
when `membership_confirmed_at IS NOT NULL AND removed_at IS NULL`. The coverage projection's
`is_current_member` (`inventory/consumers/snapshot.rs`) is the single derivation — never re-derive
membership from `removed_at` by itself. Full state table and rationale under "Inventory
completeness" below.

Index: `CREATE UNIQUE INDEX ON nodes(node_id)`.
Index: `CREATE INDEX ON nodes(agent_id)`.

---

## agent_node_bindings

v0.6 Phase 2 (migration 029). Maps each agent to the Swarm node it is actually running on, keyed
by `agent_id` (not `node_id`) so an agent whose node is unknown, or which is not in a Swarm at
all, still has a row to claim. See "Inventory completeness" below for the full model.

| Column | Type | Constraints | Description |
| --- | --- | --- | --- |
| `agent_id` | TEXT | PK, FK → `agents.agent_id` ON DELETE CASCADE | Removing the agent releases its binding automatically. |
| `state` | TEXT | NOT NULL CHECK IN (`unknown`, `non_swarm`, `swarm_node`) | The agent's own self-report — not an inference. `unknown` means Docker was unreachable when last reported; never conflated with `non_swarm`. |
| `node_id` | TEXT | UNIQUE | Populated if and only if `state = 'swarm_node'` (enforced by a CHECK). Only one agent may bind a given node at a time. |
| `session_id` | TEXT | NOT NULL | The controller-assigned WebSocket session identity (never an agent-generated epoch) that reported this binding. |
| `observed_at` | TEXT | NOT NULL | RFC 3339 UTC timestamp of the report this binding reflects. |

No index beyond the PK and the `node_id` UNIQUE constraint — the table is small (one row per
agent) and always looked up by one of those two keys.

---

## inventory_coverage

v0.6 Phase 2 (migration 029). Records, per `(agent_id, kind)`, the most recent `inventory.snapshot`
that agent reported — the raw claim, independent of whether it was cluster-wide authoritative (see
"Inventory completeness" below).

| Column | Type | Constraints | Description |
| --- | --- | --- | --- |
| `agent_id` | TEXT | PK (composite), FK → `agents.agent_id` ON DELETE CASCADE | Removing the agent releases its coverage rows automatically. |
| `kind` | TEXT | PK (composite) | One of `runhold_protocol::wire::InventoryKind`'s values (`node`, `service`, `task`, `container`, `network`, `volume`, `config`, `secret`). |
| `session_id` | TEXT | NOT NULL | The controller-assigned session identity that sent this snapshot. |
| `generation` | INTEGER | NOT NULL | That session's own per-connection monotonic counter — comparable only within one `session_id`. |
| `complete` | INTEGER | NOT NULL | Boolean (0/1). Whether the agent's own collection of this kind completed this cycle. |
| `collected_at` | TEXT | NOT NULL | RFC 3339 UTC. |

Primary key: `(agent_id, kind)` — one row per kind per agent, overwritten on every snapshot.

---

## services

Swarm service inventory snapshot. The controller refreshes this from the Docker Swarm API
on each connected manager agent. This is a cache of Docker's authoritative data; the
controller never edits service specs.

| Column | Type | Constraints | Description |
| --- | --- | --- | --- |
| `id` | INTEGER | PK |  |
| `service_id` | TEXT | NOT NULL UNIQUE | Docker service ID. |
| `name` | TEXT | NOT NULL | Service name. |
| `image_ref` | TEXT | NOT NULL | Declared image reference (tag or digest). |
| `image_digest` | TEXT |  | Resolved current digest (populated by v0.2 image intelligence). |
| `mode` | TEXT | NOT NULL | `replicated`, `global`, `replicated-job`, `global-job`. |
| `replicas_desired` | INTEGER |  | Desired replica count; NULL for global services. |
| `replicas_running` | INTEGER |  | Currently running tasks. |
| `completed_tasks` | INTEGER |  | A job's current-run completed tasks, the daemon's count; 0 for a service that is not a job, NULL before it was collected. |
| `update_state` | TEXT |  | `updating`, `paused`, `rollback_started`, `rollback_completed`, etc. |
| `stack` | TEXT |  | Value of `com.docker.stack.namespace` label, if present. |
| `labels` | TEXT |  | JSON object of all service labels. |
| `spec_json` | TEXT |  | Full service spec as returned by Docker inspect (JSON). **Never populated** — a spec may reference secrets, so the sanitized reference columns below carry what the consumer projection needs instead. |
| `collected_at` | TEXT | NOT NULL | When this snapshot was taken. |
| `network_refs_json` | TEXT |  | v0.6 Phase 2.1 (migration 029). JSON array of `ObjectRef` — the networks this service is attached to. |
| `config_refs_json` | TEXT |  | v0.6 Phase 2.1 (migration 029). JSON array of `{id, name}` — the Swarm configs this service mounts. |
| `secret_refs_json` | TEXT |  | v0.6 Phase 2.1 (migration 029). JSON array of `{id, name}` — the Swarm secrets this service mounts. **Identity only; values are never read, transported, or stored.** |

The three reference columns are the *declared* half of the v0.6 consumer projection, and for
configs and secrets they are the whole of it: Docker config and secret objects are Swarm-only, so a
service's references are the complete answer to "what is using this", scaled-to-zero services
included.

**While a rollout is in flight, they cover the previous spec too.** A Swarm rolling update runs old
and new tasks side by side, so during `updating`, `paused`, `rollback_started` and
`rollback_paused` a task from `PreviousSpec` may still be mounting a config or secret, or attached
to a network, that the current spec no longer names. Reading only the current spec would report
those resources consumed by nothing, and the projection would call them safe to remove while they
are genuinely in use — the exact failure the "never falsely `safe`" invariant forbids. The two
terminal states, `completed` and `rollback_completed`, mean the service has converged, so the
previous spec's references are correctly retired; a state this build does not recognise is treated
as in flight, since assuming convergence is the unsafe guess.

**`ObjectRef` has three shapes, and the third is what stops the agent guessing.** A Swarm service
declares each network as a single `Target` string that is a network ID *or* a network name,
whichever the operator typed, and nothing available where it is collected can always settle which.
Docker's resolved `Endpoint.VirtualIPs` settle it when they exist — but a service with
`endpoint_mode: dnsrr` has no VirtualIPs at all, so "absent from VirtualIPs" does not mean "not an
ID". So:

| Shape | Meaning |
| --- | --- |
| `{id}` (optionally with `name`) | The referent's identity is definitely known |
| `{name}` | The name is definitely known and the ID is not |
| `{target}` | An ID-or-name string, undecidable at collection. **The controller resolves it against the `networks` table, matching either column** |

Asserting an interpretation at collection time would produce a reference that matches the wrong
network, or nothing — and "matches nothing" reads downstream as "this network is unused".

NULL means the reporting agent predates Phase 2.1, which is *not* the same as `[]`; the upsert
COALESCEs, so a pre-2.1 agent mid-rolling-upgrade cannot erase what a 2.1 agent already reported.
Correspondingly, a Phase 2.1 agent **always** sends a list, empty when the service references
nothing — only that positive claim can retire a config's or network's last consumer.

Index: `CREATE UNIQUE INDEX ON services(service_id)`.
Index: `CREATE INDEX ON services(stack)`.

---

## tasks

Swarm task (service instance) inventory. Tasks are ephemeral; historical tasks are retained
for the forensic panel (§7.3.1) but pruned after a configurable retention window (default: 7
days for completed/failed tasks).

A task that has not finished leaves when the confirmed Swarm leader's complete task list omits it
and carries a task at a higher Swarm `version` than the row's: Swarm versions are indexes of one
cluster-wide store, so that list was read after the task's last change. No timestamp decides it,
since agents' clocks need not agree, and a row with `version` 0 never leaves this way. The removal
tombstones the row in `resource_tombstones` (kind `task`) in the same transaction, and a task upsert
checks that tombstone in its own, so a follower's delayed list cannot insert the task back; a
confirmed leader list that holds the task lifts it. Without this, a running task whose last change
the controller missed would be counted as a replica after Swarm had dropped it from its task
history.

| Column | Type | Constraints | Description |
| --- | --- | --- | --- |
| `id` | INTEGER | PK |  |
| `task_id` | TEXT | NOT NULL UNIQUE | Docker task ID. |
| `service_id` | TEXT |  | FK → `services.service_id`, ON DELETE SET NULL. |
| `slot` | INTEGER |  | Replica slot number; NULL for global tasks. |
| `node_id` | TEXT |  | FK → `nodes.node_id`, ON DELETE SET NULL. |
| `desired_state` | TEXT | NOT NULL | `running`, `shutdown`, etc. |
| `current_state` | TEXT | NOT NULL | `running`, `failed`, `complete`, `rejected`, etc. |
| `error` | TEXT |  | Error message if state is failed/rejected. |
| `exit_code` | INTEGER |  | Container exit code, once the task has reached a terminal state. Null while it runs: Swarm reports 0 beside a running container. |
| `image_ref` | TEXT | NOT NULL | Image used by this task. |
| `container_id` | TEXT |  | Docker container ID, if started. |
| `created_at` | TEXT |  |  |
| `started_at` | TEXT |  | When the task started: the first start observed, from a snapshot taken while the task ran as Swarm wanted (current `running`, desired `running`, or `complete` for a job's task). A Swarm task runs only once, so a later snapshot never moves it, and a running task told to shut down records none. Null when the task never ran. |
| `finished_at` | TEXT |  |  |
| `collected_at` | TEXT | NOT NULL | When this snapshot was taken. |

Index: `CREATE INDEX ON tasks(service_id)`.
Index: `CREATE INDEX ON tasks(node_id)`.
Index: `CREATE INDEX ON tasks(current_state)`.

---

## containers

Standalone and Swarm-task container inventory. Agent-reported; one row per container per
collection. Swarm tasks have a matching row in `tasks`; the link is via `swarm_task_id`.

| Column | Type | Constraints | Description |
| --- | --- | --- | --- |
| `id` | INTEGER | PK |  |
| `container_id` | TEXT | NOT NULL UNIQUE | Docker container ID (short or full; store full). |
| `name` | TEXT | NOT NULL | Container name (strip leading `/`). |
| `agent_id` | TEXT |  | FK → `agents.agent_id`, ON DELETE SET NULL (which node reported this). |
| `node_id` | TEXT |  | FK → `nodes.node_id`, ON DELETE SET NULL (NULL for non-Swarm). |
| `image_ref` | TEXT | NOT NULL | The declared image reference: the container's `Config.Image`, never the image ID. Docker's summary reports the ID once the tag the container was created from moves to another image, and the agent then takes the reference from the inspect. A container run from an ID has no other name and keeps it; such a row is left out of image checks and the Images view. |
| `image_id` | TEXT |  | Image ID (sha256 hash). |
| `status` | TEXT | NOT NULL | Docker status string (e.g. `running`, `exited`). |
| `health_status` | TEXT |  | `healthy`, `unhealthy`, `starting`, or NULL. |
| `restart_count` | INTEGER | NOT NULL DEFAULT 0 |  |
| `swarm_task_id` | TEXT |  | Docker task ID if container is a Swarm task. |
| `swarm_service_id` | TEXT |  | Docker service ID (denormalized for query performance); not a foreign key. |
| `compose_project` | TEXT |  | `com.docker.compose.project` label value, if present. |
| `compose_service` | TEXT |  | `com.docker.compose.service` label value, if present. |
| `labels` | TEXT |  | JSON object of all container labels. |
| `ports` | TEXT |  | JSON array of port binding objects. |
| `created_at` | TEXT |  |  |
| `started_at` | TEXT |  | When the container last started, from the agent's per-container inspect. NULL when it never started, or no inspect has answered. |
| `finished_at` | TEXT |  | When the container last stopped, from the same inspect. NULL when it has never stopped. A running container keeps its previous run's value. |
| `exit_code` | INTEGER |  | Migration 044. The last run's exit code, from the same inspect. NULL = unknown, never a clean exit. |
| `oom_killed` | INTEGER |  | Migration 044. 1 when the kernel OOM-killed the last run, 0 when not, NULL = unknown. |
| `error` | TEXT |  | Migration 044. The engine's error string, typically why a `created` container could not start. NULL when there is none or it is unknown. |
| `collected_at` | TEXT | NOT NULL | When this snapshot was taken. |
| `networks_json` | TEXT |  | v0.6 Phase 2.1 (migration 029). JSON array of `{id, name}` — the networks this container is attached to. |
| `mounts_json` | TEXT |  | v0.6 Phase 2.1 (migration 029). JSON array of `{type, name, destination, driver}`. **The host-side source path is deliberately not carried** — see `runhold_protocol::wire::MountRef`. |
| `platform_os` | TEXT |  | v0.6 Phase 2.1 (migration 029). This container's own OS, read from the list response's image manifest descriptor where the daemon populates one (containerd image store) and otherwise from the inspect of the image the container runs — never from the node. Empty string = reported, unknown. NULL = not reported. |
| `platform_arch` | TEXT |  | v0.6 Phase 2.1 (migration 029). This container's own architecture, not its node's. Same empty-versus-NULL rule. |
| `restart_count_changed_at` | TEXT |  | v0.7 (migration 038). When `restart_count` was last observed to increase. Derived by `UpsertContainer` from the incoming count against the stored one — never supplied by a caller, because the upsert is the only place both counts exist. Strictly greater, so a recreated container counting from 0 again is not read as a restart. NULL until an increase is seen, including for every row written before the migration: backfilling would date every container's last restart to the upgrade. |

`networks_json` and `mounts_json` are the *live* half of the v0.6 consumer projection, taken from
the container list response the agent already makes — no extra inspect call. NULL means the
reporting agent predates Phase 2.1 and does not report the field, which is *not* the same as `[]`
("reported, attached to nothing"); the upsert COALESCEs so a pre-2.1 snapshot cannot erase a 2.1
agent's evidence mid-rolling-upgrade, while a genuine detachment (an explicit `[]`) still lands.
A Phase 2.1 agent therefore **always** sends both lists — empty rather than omitted when the
container is attached to nothing — since only that positive claim can retire a resource's last
consumer.

Platform is per container because a node's own architecture is not a substitute: a node can run
containers of another platform under emulation, and a Compose service's instances can straddle
nodes. Unknown is a first-class state that later phases treat as "cannot refresh", never as a guess.

The platform columns carry the same reported-versus-unreported distinction as the lists, but they
are plain strings with no nil form of their own, so the *lists* supply the signal: an agent that
reports the evidence block always sends both, so their presence means "this agent reports platform
too". A supporting agent that found no platform writes the **empty string**, which overwrites and
clears a stale value; a non-reporting agent writes NULL, which the COALESCE preserves. Without that
split, a recreated container on a daemon that stopped populating the manifest descriptor would keep
the previous container's platform indefinitely — see `ContainerRecord::reports_consumer_evidence`
(`runhold_protocol::wire`).

Index: `CREATE UNIQUE INDEX ON containers(container_id)`.
Index: `CREATE INDEX ON containers(agent_id)`.
Index: `CREATE INDEX ON containers(swarm_service_id)`.
Index: `CREATE INDEX ON containers(node_id)`.

---

## networks

Docker network inventory. Agent-reported; refreshed on each collection cycle.

| Column | Type | Constraints | Description |
| --- | --- | --- | --- |
| `id` | INTEGER | PK |  |
| `network_id` | TEXT | NOT NULL UNIQUE | Docker network ID. |
| `name` | TEXT | NOT NULL |  |
| `driver` | TEXT | NOT NULL | `overlay`, `bridge`, `host`, `macvlan`, etc. |
| `scope` | TEXT | NOT NULL | `swarm`, `local`, `global`. |
| `internal` | INTEGER | NOT NULL DEFAULT 0 | Boolean (0/1). |
| `labels` | TEXT |  | JSON object of labels. |
| `ipam_json` | TEXT |  | IPAM config JSON blob. |
| `collected_at` | TEXT | NOT NULL |  |

A row leaves the inventory by scope, because the two scopes are different kinds of object:

- **Node-local** (`scope` other than `swarm`): the reporting node's own object. It is removed when
  the owning agent's next complete network list omits it (`PruneLocalNetworksNotIn`, scoped to that
  agent). An older agent's removal delta deletes it too, but only when that agent owns the row.
- **Swarm-scoped** (`scope = 'swarm'`): one cluster-wide object that every node running one of its
  tasks reports, and that a node stops listing as soon as its last such task leaves. `agent_id` is
  just whichever agent reported it last. No one node's list or destroy event can say it is gone:
  it is pruned only from the confirmed Swarm leader's complete network list, under the same
  per-envelope authority decision as services, configs and secrets (`PruneSwarmNetworksNotIn`), and
  every pruned row is tombstoned in `resource_tombstones` (kind `network`, version 0) in the same
  transaction, so a worker's delayed snapshot cannot insert it back.

---

## volumes

Docker volume inventory. Agent-reported per node; a named volume may appear on multiple
nodes (each row is node-scoped).

| Column | Type | Constraints | Description |
| --- | --- | --- | --- |
| `id` | INTEGER | PK |  |
| `volume_name` | TEXT | NOT NULL | Volume name. |
| `agent_id` | TEXT |  | FK → `agents.agent_id`, ON DELETE SET NULL. |
| `driver` | TEXT | NOT NULL |  |
| `scope` | TEXT | NOT NULL | `local` or `global`. |
| `labels` | TEXT |  | JSON object. |
| `mountpoint` | TEXT |  | Host path (may be empty for plugin volumes). |
| `collected_at` | TEXT | NOT NULL |  |
| `first_seen_at` | TEXT |  | v0.6 Phase 2.1 (migration 029). When the **controller** first observed this volume. Stamped once on insert and never moved. |
| `last_seen_used_at` | TEXT |  | v0.6 Phase 2.1 column; populated by the consumer projection in Phase 2.2. Most recent time a container was observed mounting it. |

Both feed reclaim-candidacy. `first_seen_at` is what stops a long-lived, important named volume
that Runhold has only just discovered from being marked reclaimable on its first collection cycle,
when "never seen in use" really means "never seen at all".

It is stamped from **controller receipt time, never the agent's `collected_at`**: the agent's clock
is not trusted for this. A skewed or long-delayed agent could otherwise backdate a volume the
controller is seeing for the very first time past the reclaim threshold, defeating the
observation-age gate the column exists to provide.

Index: `CREATE UNIQUE INDEX ON volumes(volume_name, agent_id)`.

---

## configs

Docker Swarm config inventory. Controller-reported (manager node API).

| Column | Type | Constraints | Description |
| --- | --- | --- | --- |
| `id` | INTEGER | PK |  |
| `config_id` | TEXT | NOT NULL UNIQUE | Docker config ID. |
| `name` | TEXT | NOT NULL |  |
| `labels` | TEXT |  | JSON object. |
| `created_at` | TEXT |  |  |
| `updated_at` | TEXT |  |  |
| `collected_at` | TEXT | NOT NULL |  |

---

## secrets

Docker Swarm secret inventory. Metadata only — secret values are never stored by Runhold.

| Column | Type | Constraints | Description |
| --- | --- | --- | --- |
| `id` | INTEGER | PK |  |
| `secret_id` | TEXT | NOT NULL UNIQUE | Docker secret ID. |
| `name` | TEXT | NOT NULL |  |
| `labels` | TEXT |  | JSON object. |
| `created_at` | TEXT |  |  |
| `updated_at` | TEXT |  |  |
| `collected_at` | TEXT | NOT NULL |  |

---

## audit_events

Immutable append-only log. Every mutating action creates a row. Observational reads — inspects,
stats, log streams — are not audited; the one read that is, as a stated exception, is an explicit
maintenance preview (the prune dry run), because a preview of a destructive operation is worth
recording.
External sink delivery (v0.5: webhook, syslog) reads from this table.

The audit log's text search matches the stored text directly: every row is redacted when it is
written (`error_details` passes through the credential redactor at insert), so no redaction runs at
query time (difference 11).

| Column | Type | Constraints | Description |
| --- | --- | --- | --- |
| `id` | INTEGER | PK |  |
| `operation_id` | TEXT | NOT NULL UNIQUE | UUID v4. Stable external reference; included in API responses. |
| `trigger` | TEXT | NOT NULL | `manual`, `schedule`, `api_token`. |
| `actor` | TEXT | NOT NULL | Username, token name, or `system`. |
| `target_type` | TEXT | NOT NULL | `service`, `container`, `node`, `agent`, `job`, `agent_token`, and from v0.6 `network`, `volume`, `config`, `secret`, `compose_service`. |
| `target_id` | TEXT | NOT NULL | Docker ID of the target resource. |
| `target_name` | TEXT |  | Human-readable name at time of action. |
| `node_id` | TEXT |  | Node where the action executed (if applicable). |
| `action` | TEXT | NOT NULL | Canonical action name, e.g. `service.restart`, `container.remove`. |
| `prev_state` | TEXT |  | JSON snapshot of relevant before-state. |
| `result` | TEXT | NOT NULL | `success`, `failure`, `partial`, and from v0.6 `indeterminate`. |
| `error_details` | TEXT |  | Error message or stack trace excerpt if `result = failure`. |
| `started_at` | TEXT | NOT NULL |  |
| `ended_at` | TEXT |  |  |
| `run_id` | TEXT |  | The maintenance run that produced this event, `NULL` for manual work (v0.4a) and for a preview, whose run is never saved (QA-164). |
| `outcome` | TEXT |  | v0.6 (migration 040). JSON: what the operation actually did, as a discriminated union keyed on `kind` — `lifecycle`, `digest`, `prune`, `run`, `reason`, `terminal`, `error`. Structured, never prose: enums, counts, bytes, digests and hostnames only. `NULL` for rows written before it existed and for actions whose own name is the whole phrase. |

`outcome` is what the console renders the Activity "Detail" column and the service timeline from.
It is structured rather than a sentence for two reasons: the console is localized, so English
stored here could not be translated; and a column with no free text in it has nothing to redact —
the fields an agent or a registry can influence are closed vocabularies, and the two that carry
arbitrary prose (a Compose refusal's `detail`, the engine's own registry failure text) are
forbidden by construction. Every reader goes through one total validator, and a stored value it
cannot name is omitted rather than returned.

`indeterminate` (v0.6) is a **terminal** result, not a "still running" one: it records that the
outcome of a mutation can no longer be learned — a forced kill, a lost transport, or an intent the
sweep settled — so the action may or may not have taken effect. A row is still appended only once
an outcome is decided, and is never updated afterwards; in-flight state lives in `action_intents`
below. A target settled this way is quarantined from further dispatch until an operator
acknowledges it.

Index: `CREATE UNIQUE INDEX ON audit_events(operation_id)`.
Index: `CREATE INDEX ON audit_events(started_at)`.
Index: `CREATE INDEX ON audit_events(target_type, target_id)`.
Index: `CREATE INDEX ON audit_events(actor)`.
Index: `CREATE INDEX ON audit_events(run_id)`.

---

## action_intents

In-flight mutations. Introduced in v0.6 (migration `030_action_lifecycle.sql`).

`audit_events` is append-only and external sinks read from it, so an in-flight action cannot be
represented there as a `pending` row that is later updated — that would break the stated contract
and leak non-events to sinks. Intent therefore lives in its own table, which is **never exported**:
a row is inserted before dispatch and deleted in the same transaction that appends the action's one
terminal audit event.

Insertion is also the **dispatch lease**. The unique index on `(target_type, target_id)` means a
second action against a target already in flight cannot insert its intent, so it never reaches the
agent and is rejected with `409 Conflict` naming the operation that holds the lease. Because the
lease is taken before dispatch and released only by the settling transaction, a target is never
momentarily unguarded between "action in flight" and "outcome recorded".

If the intent insert fails, the action is **not dispatched** — an unrecordable mutation must not
happen.

| Column | Type | Constraints | Description |
| --- | --- | --- | --- |
| `operation_id` | TEXT | PK | UUID v4, the same ID the eventual audit event carries. |
| `trigger` | TEXT | NOT NULL | `manual`, `schedule`, `api_token`. |
| `actor` | TEXT | NOT NULL |  |
| `target_type` | TEXT | NOT NULL |  |
| `target_id` | TEXT | NOT NULL |  |
| `target_name` | TEXT |  |  |
| `node_id` | TEXT |  |  |
| `action` | TEXT | NOT NULL |  |
| `prev_state` | TEXT |  | Carried into the audit event so the before-state survives a crash. |
| `run_id` | TEXT |  | Captured before the operation detaches from its caller, so scheduled work stays linked to its run. |
| `started_at` | TEXT | NOT NULL | Age is what the sweep measures. |
| `params` | TEXT |  | Migration 0005. A JSON allowlist written once the request has left for the agent, never with the lease alone, so it is evidence of the send: a Swarm digest refresh's requested `digest` and its spec reference without the digest, normalized (`expected_ref`). Startup reconciliation confirms the refresh from it ([Maintenance §10.14](maintenance.md#1014-runholds-own-services-and-interrupted-runs)); an intent without it is settled and quarantined as before. Never a secret. |

Index: `CREATE UNIQUE INDEX idx_action_intents_target ON action_intents(target_type, target_id)`.

A periodic sweep (every minute) settles intents older than 15 minutes — a controller that crashed
mid-flight leaves one behind — through the *same* claim-append-delete transaction a completing
action uses, so a late completion and the sweep can never both append for one `operation_id`.

---

## action_quarantines

Targets blocked from further dispatch after an unresolved outcome. Introduced in v0.6 (migration
`030_action_lifecycle.sql`).

Created in the **same transaction** that appends an `indeterminate` audit event, so a quarantine
can never be missing for an outcome that demanded one. It blocks manual and scheduled dispatch
alike: the scheduled digest-refresh job consults it during target resolution and reports the target
as skipped-with-reason rather than dispatching a second mutation into a daemon that may still be
running the first.

It is durable rather than in-memory precisely because it must survive a controller restart and an
agent reconnect, which are among the events that produce it. Nothing automatic clears it — in
particular no inventory cycle, since inventory reporting a plausible state is not evidence that the
in-flight mutation finished. Only an admin acknowledgement clears it, and that acknowledgement is
itself audited under `quarantine.acknowledge`.

| Column | Type | Constraints | Description |
| --- | --- | --- | --- |
| `target_type` | TEXT | PK (with `target_id`) |  |
| `target_id` | TEXT | PK (with `target_type`) |  |
| `operation_id` | TEXT | NOT NULL | The operation whose unresolved outcome created the block. |
| `reason` | TEXT | NOT NULL | `indeterminate_outcome` (settled with an unknown outcome) or `orphaned_intent` (settled by the sweep). |
| `created_at` | TEXT | NOT NULL |  |

Whether an action quarantines on an indeterminate outcome is per-action policy: a Compose refresh
does, because `up` creates and recreates; actions whose repetition is harmless need not.

---

## ops_history

Durable record of maintenance runs (digest refresh, prune, scan). Separate from
`audit_events` because maintenance jobs produce multi-resource summary reports.
Introduced in v0.4a.

| Column | Type | Constraints | Description |
| --- | --- | --- | --- |
| `id` | INTEGER | PK |  |
| `run_id` | TEXT | NOT NULL UNIQUE | UUID v4. |
| `job_name` | TEXT | NOT NULL | Configured job name. |
| `job_type` | TEXT | NOT NULL | `digest_refresh`, `prune`, `scan`. |
| `trigger` | TEXT | NOT NULL | `schedule`, `manual`, `api_token`. |
| `actor` | TEXT | NOT NULL |  |
| `status` | TEXT | NOT NULL | `running`, `completed`, `failed`, `partial`, `skipped`, `interrupted` (migration 0006: a run the controller's shutdown cut short). |
| `started_at` | TEXT | NOT NULL |  |
| `ended_at` | TEXT |  |  |
| `summary_json` | TEXT |  | JSON: per-resource outcome counts, and `notes` when the run could not place one of Runhold's own processes ([Maintenance §10.14](maintenance.md#1014-runholds-own-services-and-interrupted-runs)). |
| `detail_json` | TEXT |  | JSON: per-resource detailed results. |

Index: `CREATE UNIQUE INDEX ON ops_history(run_id)`.
Index: `CREATE INDEX ON ops_history(started_at)`.
Index: `CREATE INDEX ON ops_history(job_type)`.

Migration 0007 adds the columns a resumable digest refresh needs ([Maintenance
§10.14](maintenance.md#1014-runholds-own-services-and-interrupted-runs)):

| Column | Type | Constraints | Description |
| --- | --- | --- | --- |
| `recovery` | TEXT | NOT NULL DEFAULT `none` | `none`, `eligible`, `claimed`, `done`, `expired` or `exhausted`: whether the run may still be resumed, and how its resumption ended. |
| `resumed_from` | TEXT |  | A resumed run's root: the run whose workset it continues. |
| `attempts` | INTEGER | NOT NULL DEFAULT 0 | How many times the root was resumed or reopened. |

---

## ops_run_targets

A digest refresh's workset (migration 0007): the Swarm services the run resolved, in the order it
refreshes them, recorded before anything is dispatched, and how far each got. Keyed by the root
run, so a resumed run's progress lands on the rows of the run it continues; deleted with the run.
Compose targets are not recorded: a Compose refresh pulls by tag and cannot be resumed toward a
planned digest.

| Column | Type | Constraints | Description |
| --- | --- | --- | --- |
| `run_id` | TEXT | NOT NULL, FK `ops_history(run_id)` ON DELETE CASCADE | The root run. |
| `ordinal` | INTEGER | NOT NULL | Its place in the run's order; Runhold's own services last. |
| `target_type` | TEXT | NOT NULL | As its intent names it: `service`. |
| `target_id` | TEXT | NOT NULL | The Swarm service ID. |
| `target_name` | TEXT | NOT NULL |  |
| `planned_ref` | TEXT | NOT NULL | Its spec reference when the run resolved it, normalized without a digest. |
| `planned_old_digest` | TEXT | NOT NULL | The digest its spec pinned then; empty when none. |
| `planned_new_digest` | TEXT |  | The digest its refresh asked for, written with the lease. |
| `state` | TEXT | NOT NULL | `pending` (not dispatched, or released unsent), `dispatched` (leased: its intent decides it), `done` (its action settled) or `skipped` (decided without a dispatch). |
| `result` | TEXT |  | The audit result of a `done` target, or the line of a `skipped` one. |
| `operation_id` | TEXT |  | The operation that leased it. |
| `gate_baseline` | TEXT |  | An agent service's gate baseline, JSON, recorded just before its lease. |
| `gate_state` | TEXT | NOT NULL DEFAULT `none` | `none`, `waiting` (its refresh was leased), `passed` or `failed`. |

Primary key: `(run_id, target_type, target_id)`. Index: `CREATE INDEX ON
ops_run_targets(operation_id)`.

The lease marks a target `dispatched` in the transaction that inserts its intent, the settlement
marks it `done` in the transaction that deletes it, and a release of a request never sent returns
it to `pending` in the transaction that records the release: a target's progress never disagrees
with its intent.

---

## image_tag_lists

What a repository's tag listing last returned, keyed by repository (registry host + path, no tag).
Introduced in v0.7 (migration 035) for release detection.

| Column | Type | Constraints | Description |
| --- | --- | --- | --- |
| `repository` | TEXT | PK | Registry host + path, no tag. |
| `tags_json` | TEXT |  | JSON array of tags. NULL until a fetch succeeds — a different fact from an empty list: NULL means Runhold has never seen this repository's tags, `[]` means the repository has none. |
| `fetched_at` | INTEGER | NOT NULL | Unix seconds; when the last attempt ran. |
| `last_success_at` | INTEGER |  | Unix seconds; NULL if never succeeded. |
| `failure_class` | TEXT |  | §9.9 vocabulary; NULL on success. |
| `failure_detail` | TEXT |  |  |
| `next_attempt_at` | INTEGER |  | Unix seconds; NULL when nothing is deferred. |

---

## image_release_checks

What release detection found for one running reference. Introduced in v0.7 (migration 035).

Two column groups with two writers, deliberately never conflated. The `latest_*` columns and
everything beside them are *detection* state, rewritten by the engine on every pass; they describe
what the registry publishes. `notified_major` and `notified_minor_patch` are the *delivery
watermark*, written only by the notifier and only after a route matched and every resolved channel
accepted the notification — advancing a watermark because detection ran would silently drop a
notification nobody received.

| Column | Type | Constraints | Description |
| --- | --- | --- | --- |
| `image_ref` | TEXT | PK |  |
| `repository` | TEXT | NOT NULL | Joins to `image_tag_lists.repository`. |
| `running_tag` | TEXT | NOT NULL |  |
| `status` | TEXT | NOT NULL, CHECK | `none`, `patch-available`, `minor-available`, `major-available`, `scheme-not-understood`, `check-failed`, `digest-pinned`. `disabled` is absent on purpose: it is per target, and one reference can be used by targets whose policies disagree, so it is derived when the row is projected rather than stored as one target's answer for all of them. |
| `latest_patch` | TEXT |  | Highest candidate of each kind, if any. |
| `latest_minor` | TEXT |  |  |
| `latest_major` | TEXT |  |  |
| `candidates_json` | TEXT | NOT NULL DEFAULT `[]` | `[{"tag":…,"kind":…}]`, newest first, capped. |
| `checked_at` | INTEGER | NOT NULL | Unix seconds. |
| `last_success_at` | INTEGER |  | Unix seconds; NULL if never succeeded. |
| `failure_class` | TEXT |  |  |
| `failure_detail` | TEXT |  |  |
| `notified_major` | TEXT |  | Delivery watermark; notifier-owned. |
| `notified_minor_patch` | TEXT |  | Delivery watermark; notifier-owned. |

Index: `CREATE INDEX ON image_release_checks(repository)`.

---

## registry_host_backoff

What a registry said about being asked too often (§15.6). Introduced in v0.7 (migration 035).

Keyed by `(host, class)`, not by host alone: a registry that rate-limits Runhold for listing tags
has said nothing about resolving digests, and digest resolution is the path a same-reference refresh
runs immediately before applying it. Release detection must never be able to refuse an operator
action.

| Column | Type | Constraints | Description |
| --- | --- | --- | --- |
| `host` | TEXT | PK (with `class`) | Canonical registry host. |
| `class` | TEXT | PK, CHECK | `manifests` (digest resolution) or `tags` (release-detection tag listing). |
| `attempt` | INTEGER | NOT NULL DEFAULT 0 | Consecutive 429s; drives the doubling. |
| `next_attempt_at` | INTEGER | NOT NULL | Unix **nanoseconds**. |
| `set_at` | INTEGER | NOT NULL | Unix nanoseconds; the ordering fence — a success clears only a backoff recorded before that request started. |
| `last_error` | TEXT |  | Fixed description; never a response body. |
| `updated_at` | INTEGER | NOT NULL | Unix nanoseconds. |

Timestamps here are nanoseconds, unlike the second-resolution timestamps elsewhere in this schema:
the ordering rule they exist for is decided precisely when two requests overlap inside the same
second, which is what second resolution cannot represent.

---

## docker_events

Raw Docker daemon events forwarded by agents (§16.5). Append-only history — unlike the
inventory tables, which hold current state only — feeding the combined service event
timeline. Introduced in v0.5.

Rows are pruned by a controller-side sweep after `events.retention` (default 7 days), run
every `events.prune_interval` (default 1 h). A busy daemon emits events continuously, so an
unbounded table is not an option and "keep forever" is rejected at config load.

| Column | Type | Constraints | Description |
| --- | --- | --- | --- |
| `id` | INTEGER | PK |  |
| `agent_id` | TEXT | NOT NULL | Agent that observed the event. |
| `type` | TEXT | NOT NULL | `container`, `service`, `network`, `volume`. |
| `action` | TEXT | NOT NULL | `start`, `die`, `update`, … Never an `exec_*` action: the agent drops those before forwarding, so a healthcheck's probes are not a timeline of their own. |
| `actor_id` | TEXT | NOT NULL | ID of the object the event is about. |
| `actor_name` | TEXT | NOT NULL | Daemon-reported name; `''` when absent. |
| `service_id` | TEXT |  | Correlation only — no FK; events outlive inventory rows. |
| `container_id` | TEXT |  | Correlation only — no FK. |
| `scope` | TEXT | NOT NULL | `local` or `swarm`. |
| `attributes_json` | TEXT |  | JSON: allow-listed actor attributes only. |
| `occurred_at` | TEXT | NOT NULL | Daemon-reported event time; fixed-width UTC RFC3339 with a 9-digit fraction. |
| `received_at` | TEXT | NOT NULL | Controller ingest time; same format. |

Index: `CREATE INDEX ON docker_events(occurred_at)`.
Index: `CREATE INDEX ON docker_events(service_id, occurred_at DESC)`.
Index: `CREATE INDEX ON docker_events(container_id, occurred_at DESC)`.

**Timestamps must stay fixed-width.** SQLite compares TEXT byte-wise, so a variable-width format
(RFC 3339 with the fraction's trailing zeros trimmed, as the controller still writes some stamps,
`db/stamp.rs`) sorts `…:05.1Z` *before* `…:05Z` — inverting `ORDER BY occurred_at` and making the
retention sweep delete events newer than the cutoff. The stored form always carries all nine
fraction digits.

**Attributes are allow-listed, not stored raw.** Docker copies every label of the object into
the event's actor attributes. The agent forwards only identity/outcome keys (`name`, `image`,
`exitCode`, `signal`, `driver`, `type`, `container`, `replicas.*`, `updatestate.*`, and the
Swarm/Compose correlation labels); operator-authored labels and environment values never
reach the controller or this table.

---

## Inventory completeness

v0.6 Phase 2 (migration 029). Coverage is **per evidence source**, not a blanket "every agent must
report everything": workers never collect services, tasks, configs, or secrets (the
collector's `build_full_snapshot` adds those four kinds only on a manager), so demanding
full-fleet coverage for them would make configs and secrets permanently unsafe/unknown in any
cluster that has a worker.

| Evidence needed | Coverage requirement |
| --- | --- |
| Config / secret declarations | A fresh, authoritative **leader** snapshot only |
| Swarm service network references | A fresh, authoritative **leader** snapshot only |
| Live container→network attachments | A fresh container snapshot from **every current node** |
| Local networks, volumes | The **owning agent** only |

Invariant carried forward into every later phase that consumes this data: stale, incomplete,
offline, or degraded inventory reports `unknown`. **Never `safe`.**

### Node membership is a state, not a deletion

`tasks.node_id` is `REFERENCES nodes(node_id) ON DELETE SET NULL` (`005_tasks.sql`), so deleting a
departed node's row would silently null it out of every retained task row, destroying the v0.5
forensics timeline. Membership is marked on the row instead, as a **triple**, not a boolean:

| State | Columns | Meaning |
| --- | --- | --- |
| Unconfirmed | `membership_confirmed_at IS NULL` | Some agent reported the node's facts; no confirmed leader has ever vouched for its membership. **Not** a current member |
| Current member | `membership_confirmed_at IS NOT NULL AND removed_at IS NULL` | A confirmed leader listed it, and has not since found it absent |
| Departed | `removed_at IS NOT NULL` | A confirmed leader's snapshot first found it absent at that time. Rejoining clears it back to NULL |

`is_current_member` is the single derivation; nothing infers presence from the row's mere
existence, and nothing infers it from `removed_at` alone.

**Why the third state exists.** Node rows are created by the ordinary per-node upsert, which every
manager-role agent performs — leader or not — because every manager independently lists the whole
cluster. If presence were "`removed_at IS NULL`", that upsert would mark a previously unseen node a
current member on a non-leader's word, and it would stay that way indefinitely in a cluster where no
leader agent ever reports. `membership_confirmed_at` is written **only** by
`db::repo::nodes::apply_node_membership`, so leader-only membership authority is a property of the
stored state rather than of one code path.

Applied by the hub's `apply_cluster_wide_kinds` (`hub/authority.rs`), under the exact same
confirmed-leader gate (the authority decision's prune verdict) that already governs pruning
services/configs/secrets. `InventoryKind::Node` is manager-only in the agent collector's
`build_full_snapshot` — a worker never declares it (`collect_nodes_at` returns `None` for a worker;
it has no Swarm node-list visibility at all), so it never co-occurs with a worker-only snapshot's
`kinds`, and the decision's prune verdict — which only ever activates alongside
`InventoryKind::Service`/`Config`/`Secret`, also manager-only — stays false for one regardless. This
is what makes "workers must not claim node-list authority" hold.

**Task ingestion validates against persisted nodes, not current membership.** Retaining the row is
not enough on its own: the hub used to scrub a task's `node_id` whenever the node was absent from
*that snapshot's own* node list, so a task referencing a departed-but-retained node still lost its
node identity. The check is re-pointed at the full persisted `nodes` table (which is what the FK
actually requires) — membership governs coverage only, not existence. The dangling-reference
protection itself is unchanged: a task naming a node this controller has genuinely never persisted
still has that reference scrubbed.

### agent_node_bindings

`nodes.agent_id` is derived from this table, never stamped from whichever manager happened to
report the node's Swarm facts — every manager-role agent independently lists the whole cluster's
nodes, so the reporter and the node's actual owning agent are two different things. See the
`agent_node_bindings` table above for its schema.

**The derivation happens inside the node upsert statement itself** (a subquery in
`db::repo::nodes::upsert_node_rows`, on both the insert and the conflict-update branch), and
`UpsertNode` therefore has no `agent_id` field at all — the caller cannot supply one. Reading the
binding separately and passing the result in would leave a window in which a concurrent
`apply_agent_node_binding` handoff commits between the read and the write, after which the node
upsert would silently revert `nodes.agent_id` to the previous owner: precisely the
binding-versus-column disagreement the single-transaction design below exists to rule out. NULL (no
binding for that node) is a normal outcome — the leader lists every cluster node, including ones no
Runhold agent runs on.

Populated from an authenticated `selfNodeId` the agent reports on Hello
(`HelloPayload::self_node_id`) and asserted on every heartbeat (`HeartbeatPayload::report`'s
`self_node_id`, read directly from that heartbeat's own probe snapshot — not a cached value from the
last availability transition — so a mid-session Swarm join/leave while Docker stays continuously
reachable is still picked up promptly) — the collector already tracks its own Swarm node ID for
container records, so the value exists and is simply reported alongside. `unknown` (Docker
unreachable when last reported) is never conflated with `non_swarm` (a confirmed non-Swarm host):
Hello's derivation cross-checks against the `swarmRole` field (a manager/worker role reported
alongside an empty `selfNodeId` is `unknown`, not "confirmed non-Swarm"). The row is written once
per session and then only when the claim changes: a heartbeat repeating the claim this session last
saw applied as made writes nothing. A refused or preserved claim does not count as applied, so a
refused claim is written again on every heartbeat, which the offline handoff depends on.

**A transient "unknown" self-report never releases an existing claim.** A briefly Docker-unreachable
agent still holding a `swarm_node` binding must not have that binding downgraded by its own next
heartbeat — otherwise a momentary blip would open the node to an immediate competing claim,
bypassing the conflict-quarantine window below entirely. Only this same agent's own *definitive*
`non_swarm` report (Docker reachable, genuinely confirmed out of the Swarm), or a different agent's
eligible offline-handoff claim, may release it.

**Conflicting claims are refused, not won.** "Newest session wins" would let a stale or resurrected
agent — an old VM booting from a snapshot, a duplicated config — take ownership of a node whose real
agent is healthy, and coverage would then follow the wrong one. While the existing owner is online
and fresh, a competing claim for the same `node_id` is refused and logged; the claimant is written
`unknown` rather than left as whatever it previously claimed. The lookup, eligibility decision,
incumbent release, claimant write, and `nodes.agent_id` synchronization all happen inside one
transaction (`db::repo::agent_node_bindings::apply_agent_node_binding`) — SQLite is configured
single-connection (the `db` pool's `max_connections(1)`), so this function holds the one available
connection for its entire duration, and a second concurrent call for the same `node_id` cannot
interleave with (and thereby race) it. The denormalized `nodes.agent_id` column can therefore never
disagree with the binding it was derived from.

**Handoff is explicit.** Two paths, no implicit third:

- **Admin revocation** — not a handoff path today. `revoke_agent` only stamps `revoked_at` and
  overwrites the token hash; it keeps the agent row, so the binding and the coverage rows stay and
  the node is released only by the 30-minute handoff below. No code deletes an agent row; the
  `agent_id` foreign keys with `ON DELETE CASCADE` on `agent_node_bindings` and
  `inventory_coverage` are in the schema, but nothing triggers them. Releasing a binding or
  removing an agent is planned and not implemented.
- **Conflict quarantine** — if the incumbent has been `offline` continuously for **30 minutes**
  (`hub::node_binding::OFFLINE_HANDOFF_THRESHOLD`), a competing claim binds and the old binding is
  cleared. Judged from `agents.offline_since` (migration 029) — stamped the instant a session
  actually disconnects (`Hub::become_offline_if_current`) and cleared on reconnect
  (`Hub::become_online`) — not `last_seen_at`, which is merely the last successful heartbeat and
  would conflate "recently disconnected" with "confirmed offline for the full window." Below the
  threshold the node stays bound to the incumbent and the claimant reports `unknown`.

**Startup liveness reconciliation makes the offline path reachable at all.** `agents.status` and
`offline_since` are only ever advanced by a live session transition, so a controller that stops
without running its disconnect handlers — a crash, a SIGKILL — leaves every then-connected agent
persisted as `online` with a NULL `offline_since`. For an agent whose host is permanently gone that
state would never be corrected, and the 30-minute check above would read a dead incumbent as healthy
forever. The controller therefore runs `db::repo::agents::reconcile_agent_liveness` once at startup,
synchronously, **before the HTTP listener accepts anything** (no agent session can exist yet, so
every row still claiming `online` is by definition a leftover). It marks those rows `offline` and
stamps `offline_since` only where it is missing: an agent the previous process had already observed
going offline keeps its real, earlier timestamp, while one that merely looked online at the crash is
stamped with the restart time. Stamping the restart time rather than `last_seen_at` is deliberate —
the controller was down, so it cannot claim to have observed the agent as unreachable during that
window, and a restored snapshot must not immediately hand off a live agent's node.

Signed handoff (an agent proving continuity with its predecessor) is post-v0.6.

### Wire fields

`InventorySnapshotPayload` gained two fields (`crates/runhold-protocol/src/wire/inventory.rs`):

- **`generation`** — the reporting connection's own per-session monotonic counter, reset to 0 once
  per run of the agent collector's `Collector::run` (a fresh run per WebSocket session) and
  incremented once per snapshot sent. Comparable only paired with the controller-assigned session
  identity that received it (`Session::session_id`, minted per connection in `Hub::connect`) — never
  on its own, since an agent-generated epoch cannot otherwise be told apart from a genuine rollback.
  Enforced: `Hub::handle_inventory_snapshot` tracks the highest generation accepted per session (the
  session's `last_generation`, reset to 0 by construction on every reconnect) and drops a whole
  snapshot outright — no inventory applied, no coverage recorded — whenever its generation does not
  strictly increase past that, so a same-session rollback (e.g. a stale, delayed retransmission
  racing a fresher send) can never overwrite newer data. Generation 0 is the one exempt value, and
  only while the session has never yet sent a positive generation (a pre-2.0 agent that never
  populates the field stays exempt for its whole session); once a positive generation has been
  accepted, 0 is fenced normally like anything else. A negative generation is never legitimate and
  is rejected unconditionally, regardless of session history.
- **`completeness`** — per kind this snapshot includes, whether the agent's own collection of that
  kind actually completed this cycle. Distinct from the pre-existing `kinds` field, which marks
  authority to prune, not collection success. As of v0.6 Phase 2 every snapshot the agent actually
  sends has full coverage of the kinds it declares (a failed kind-list aborts the whole send rather
  than reaching the wire partially populated — see the agent collector's `send_snapshot`), so
  `completeness` is currently always true wherever `kinds` is true from *this* agent — but the
  controller still enforces it as a real gate (the hub's per-kind completeness check,
  `hub/inventory.rs`), not merely advisory metadata: an kind that does not resolve to complete has
  its prune/tombstone/node-membership-removal decision suppressed for this snapshot (whatever
  records it did include are still upserted normally), so a future agent that adopts
  partial-kind-continue behavior is safe to introduce without a corresponding hub change.

  Resolution is exactly one rule, and only the whole map is a backward-compatibility escape: an
  absent `completeness` map (an agent, or a message, that predates this field, which never reports
  completeness for *anything*) defaults every kind to complete; in a map the sender did supply, a
  kind with **no entry is incomplete**, identically to an explicit `false`. Treating a missing entry
  in a present map as complete would let a malformed or partially-populated map re-enable the very
  destructive paths this gate exists to suppress. The hub snapshot's `complete` is the single
  implementation, used by the prune and membership gates and by `Hub::record_inventory_coverage`
  alike — persisting a kind as `complete = 0` coverage while letting that same snapshot prune with
  it would be one fact answered two different ways.

`InventoryKind` is a fixed, closed set (`InventoryKind::valid`) — `Hub::handle_inventory_snapshot`
rejects a snapshot outright if `kinds` names anything outside it, and `inventory_coverage.kind`
carries the same set as a CHECK constraint (migration 029). Without this, a buggy or compromised
agent could grow `inventory_coverage` without bound simply by reporting a fresh, never-repeating
kind string on every snapshot.

`HeartbeatPayload` gained a versioned `report` object (`AgentReport { version, self_node_id, .. }`)
rather than a bare new top-level field, since Phase 5 (5.4) adds Compose capability reporting to
this same message — both additions share one versioned payload shape, and v0.7 adds host disk
telemetry to it as well. `AGENT_REPORT_VERSION` (`runhold_protocol::wire`) is **1** since the
protocol reset (difference 9): every agent the controller accepts populates the whole envelope, so
the node binding is applied from every heartbeat and no fact is gated on the version.

### Persistence and staleness

Migration 029 stores per-`(agent_id, kind)` session, generation, completeness, and `collected_at`
in `inventory_coverage` (table above) — written by `Hub::record_inventory_coverage` after every
`inventory.snapshot` is applied. This records the raw claim only; whether a services/configs/secrets
claim was cluster-wide authoritative is a separate lookup a coverage *computation* (a later phase)
joins against the same session/authority bookkeeping at read time, not baked into the write.

`inventory.completeness_stale_after` (the controller's `config`), default **15 minutes** — three
times the collector's 5-minute `DEFAULT_RESYNC_INTERVAL`, so a single missed resync does not flap
every resource to `unknown`. Unlike some other `stale_after` settings in this codebase, `0` does not
disable the check here: an unbounded freshness window would violate the invariant above.

**Degraded agents count as not-fresh.** A `degraded` agent is reachable over the transport but
cannot reach Docker, so its inventory is stale by definition and cannot satisfy coverage.

### Coverage evaluation algorithm

This is the normative algorithm. The consumer-projection phases implement it; they do not get to
redefine it. It is evaluated **at read time** — there is no cached "coverage status" column that
could itself go stale, and no background job whose failure would silently freeze the answer at its
last value.

**Its inputs come from two places, and the split is deliberate.** Most of it is persisted state
(`inventory_coverage`, `agent_node_bindings`, `agents`, `nodes`). Two facts are not, and cannot be:

| Fact | Source | Why it is not persisted |
| --- | --- | --- |
| The agent's **current** session ID | `Hub::current_session_id(agent_id)` | A session identity is meaningful only while that connection is live. Persisting it would mean writing on every connect and, critically, reliably clearing it on every disconnect — including the disconnects that never run cleanly, which is exactly the failure `reconcile_agent_liveness` exists to repair. A stale persisted session ID would read as "current" and re-validate fenced-out coverage |
| Which session currently holds **cluster-wide authority** | `Hub::cluster_authority_agent_id()` (the authority decision in `hub/authority.rs`) | Leadership is re-decided per snapshot from live session state; the confirmed-leader gate is the hub's own, and duplicating it into a column would create a second answer that can disagree with the one the write path actually used |

So the boundary is: **a consumer evaluating coverage needs a hub handle, not only a database pool.**
`inventory::consumers::SessionSource` is that boundary, and the `Hub` implements it. A database-only
reader can compute Step 1's clauses 1, 2 and 5, and no more; it must not treat that partial
evaluation as an answer. Where the agent has no live session or nobody holds authority, the lookups
return false, which fails the corresponding clause and yields `unknown` — the fail-closed
direction, matching the invariant.

**Step 1 — is a given agent's report of a kind currently usable?**

`usable(agent, kind)` is true only when **all** of the following hold. Any one failing makes it
false; there is no partial credit and no grace period beyond the single threshold named:

1. A row exists in `inventory_coverage` for `(agent_id, kind)`.
2. `complete = 1` on that row.
3. `session_id` equals the agent's **current** hub session ID. A row from a superseded session is
   never usable, no matter how recent — see the fencing rule under Wire fields.
4. `agents.status = 'online'`. `degraded` (transport reachable, Docker not) and `offline` are both
   unusable: a degraded agent's inventory is stale by definition.
5. `0 <= now - collected_at < inventory.completeness_stale_after`. The lower bound is not
   redundant: `collected_at` is the agent's own clock, and an agent running fast would otherwise
   satisfy the window with a negative age forever, no matter how long ago it actually reported —
   turning stale evidence into `safe`. The opposite skew needs no guard, since an agent running
   slow only makes its own coverage look older than it is, and erring toward `unknown` is always
   allowed.

**Step 2 — is the evidence a given question needs covered?** Per the evidence table at the top of
this section:

| Evidence | Covered when |
| --- | --- |
| Config | `usable(leader, service)` (what references it) **and** `usable(leader, config)` (that the row itself is current) |
| Secret | `usable(leader, service)` **and** `usable(leader, secret)` |
| `swarm` / `global` network | `usable(leader, service)` for the declared half, **and** the fleet-wide live-attachment requirement below |
| `local` network | The **owning** agent satisfies `usable(agent, network)` **and** `usable(agent, container)`. A local network exists on one engine, so only that engine's containers can attach and no Swarm service declares it — fleet-wide coverage would let an unrelated node turn it `unknown`, and ignoring the owner would let a retained network from a departed owner read as `safe` |
| Volume | The **owning** agent satisfies `usable(agent, volume)` **and** `usable(agent, container)`. A volume is node-scoped and only its own node's containers can mount it |
| Live container attachments (the fleet-wide requirement) | For **every** node that `is_current_member` reports as a current member: that node has a `swarm_node` binding, and that bound agent satisfies `usable(agent, container)`. A current member with **no** binding is an uncovered node. Every agent *not* bound to a Swarm node is required too (a plain Compose host runs containers no node list mentions); an agent bound to a **departed** node is not, or any node removal would pin coverage to incomplete forever |

`leader` above is the agent whose session currently holds cluster-wide authority (the authority
decision in `hub/authority.rs`). Its evidence is tracked **per kind, never as one flag**: conflating
them would let one missing secret inventory turn every network in the deployment `unknown`, which is
the opposite of a per-evidence-source model.

**Swarm presence is three-valued, and only a definitive report grants vacuous coverage.** Docker
config and secret objects are Swarm-only and a host outside a Swarm runs no Swarm services, so
requiring a leader there would pin every network on a plain Compose host to `unknown` forever — but
"nothing has told us yet" is not "not in a Swarm", and collapsing the two is the conflation the
binding model forbids:

| State | Established by | Leader evidence |
| --- | --- | --- |
| **Present** | A node `is_current_member` still vouches for; **or** any config or secret object; **or** an agent whose binding says `swarm_node` **on its current session** | Required |
| **Absent** | Every enrolled agent has a `non_swarm` binding **on its current session** | Vacuously covered |
| **Unknown** | Anything else — an agent that is offline, predates binding reports, or last reported `unknown` | Required (fail-closed) |

Two fences matter here. A retained departed-node row never establishes presence: rows survive
departure by design, so reading them as current would demand a cluster authority that a deployment
which has left Swarm can never have again. And a binding is only current evidence **on the session
that reported it** — a binding outlives its connection, so an unfenced one would keep asserting a
Swarm long after the agent that claimed it disconnected.

**Coverage gates the verdict outright, positive evidence included.** A retained consumer row under
failed coverage says "this was attached when we last heard", not "this is attached" — it may be a
container the agent stopped reporting an hour ago, kept only because nothing could prune it:

| Found a consumer? | Covered? | Answer |
| --- | --- | --- |
| Yes | Yes | `in-use` |
| No | Yes | `safe` |
| Either | No | `unknown`, with the reason — and with `usedBy` still populated, since a stale list is worth showing beside an explicit unknown |

This is what makes the milestone's acceptance case hold: a container attached to a network and
mounting a volume makes both `in-use`, and stopping its agent flips both to `unknown`.

**Step 3 — tombstoned consumers never sustain "in use".** `027_resource_tombstones.sql` guards
service/config/secret rows against stale resurrection. A consumer whose own row is tombstoned is
dropped from the `usedBy` set before the answer is computed: a resource is not "in use by" a
service the controller has authoritatively concluded no longer exists. Dropping the last consumer
this way yields `safe` only if coverage above is otherwise satisfied; if it is not, the answer
falls to `unknown` like any other uncovered case.

**Transitions.** Every one of these follows from Steps 1–3; none is a special case in code:

| Event | Effect | Recovery |
| --- | --- | --- |
| Agent goes `offline` | Step 1.4 fails for that agent immediately. Everything depending on its evidence → `unknown` | The agent reconnects and its first fresh snapshot per kind lands |
| Agent goes `degraded` | Identical to offline — 1.4 admits `online` only | Docker becomes reachable again and a fresh snapshot lands |
| Agent reconnects (new session) | `session_id` on its existing coverage rows no longer matches the current session, so 1.3 fails for **every** kind at once. The rows are left in place, not deleted — they are simply not current | Per kind, as each fresh snapshot arrives under the new session. Kinds recover independently and in whatever order the collector sends them |
| Agent process restarts | A reconnect, plus the collector's generation counter restarting at 0 in a new session. Since generations are only ever compared within one session, this is not a rollback; the previous session's rows were already fenced out by 1.3 | As reconnect |
| Controller restarts | Every session is new by construction, so 1.3 fails for every agent and kind; `reconcile_agent_liveness` additionally makes 1.4 fail for agents that do not come back. The system starts fully `unknown` and fills in | As agents reconnect and report |
| No snapshot for longer than `completeness_stale_after` | 1.5 fails for that `(agent, kind)` only. Other kinds from the same agent are unaffected | The next snapshot of that kind |
| Agent reports a kind incomplete | 1.2 fails for that `(agent, kind)`. Records the snapshot *did* carry are still upserted; only the coverage credit and the prune authority are withheld | The next snapshot reporting that kind complete |
| Node departs the Swarm | Step 2's per-node loop stops requiring it once the leader's next authoritative snapshot marks it departed. Its retained rows keep their identity for forensics | Immediate, on the leader snapshot that removes it |
| Node joins the Swarm | Step 2 begins requiring it as soon as a leader confirms membership. Until its agent binds and reports, live-attachment evidence is uncovered → `unknown` | The new node's agent binds and its first container snapshot lands |
| Agent revoked by an admin | `revoke_agent` keeps the agent row, so its `inventory_coverage` and `agent_node_bindings` rows stay; the binding goes only by the 30-minute offline handoff, after which 1.1 fails and the node becomes an unbound member. (`ON DELETE CASCADE` would drop both rows on a delete, but no code deletes an agent.) | Another agent binds that node, or the leader stops listing it |
| Binding refused (conflict) | The claimant stays `unknown`-state and binds nothing; the node keeps its incumbent. Coverage still requires the incumbent's evidence, which an offline incumbent cannot supply → `unknown` | The 30-minute handoff |

### Reclaim candidacy

A volume is a reclaim candidate only when **every** one of these holds — this is the whole rule, and
the controller's `inventory::consumers` is its only implementation:

- its consumer answer is `safe`. `unknown` is never a candidate (that is the invariant), and
  neither is `in-use`.
- it is not protected by `runhold.prune.protect`. An operator's explicit protection outranks any
  inference Runhold makes, so a protected volume is never a candidate however idle it looks.
- Runhold has **observed** it for at least `resources.reclaim_candidate_after`
  (`now - volumes.first_seen_at >= threshold`, default 30 days). This is the clause that stops a
  long-lived, important named volume discovered on this morning's first collection cycle from being
  reclaimable by lunchtime, when "never seen in use" only means "never seen at all". A missing
  `first_seen_at` fails it, which is fail-closed.
- it has gone **unused** for at least that same threshold: `last_seen_used_at` is either older than
  the threshold, or absent because no container was ever observed mounting it.

`last_seen_used_at` is stamped at ingest, from the snapshot step that runs after the volumes step so
the row it aims at already exists. A container's mount counts whatever the container's status: a
stopped container still holds the volume, and removing it would break the container on next start.

**Implementation.** `inventory::consumers` is the read side of everything above — Steps 1–3, the
reclaim rule, and nothing else. It reads its whole input inside one transaction, because sequential
reads are not snapshot-consistent and an inventory landing mid-pass could otherwise produce a
`safe` answer assembled from two different states of the world.

**Compose declarations (v0.6 Phase 6.2).** A third evidence source feeds the same index: what an
agent's configured Compose projects declare. It closes the stopped-project case — a network or
volume a project declares stays in use with no container attached to it — and it is declared
evidence, like a Swarm service's references rather than a live attachment.

- **Transport is one whole-set envelope** (`compose.projects_snapshot`), not a message per project,
  because only a whole set can express *disappearance*: a project removed from an agent's
  configuration simply stops being enumerated, and no per-project message could ever retract what it
  last said. The envelope carries no agent and no session — the hub injects both from the
  authenticated connection, as it does everywhere else. The agent publishes it every 5 minutes (60
  seconds after an incomplete one) and re-enumerates a project's sets only when its config files,
  env files, implicit `.env` or resolved plugin change, and at least hourly.
- **Storage is migration 033**: `compose_project_declarations` (one row per agent and project) and
  `compose_declaration_coverage` (one row per agent, recording whether the set was whole). A
  *complete* envelope atomically replaces that agent's whole set, so a vanished project disappears
  by absence; an *incomplete* one writes what it carries, **deletes nothing**, and marks coverage
  unknown.
- **Fencing is by session**, exactly as inventory coverage is: a generation is monotonic within one
  connection and meaningless across connections, so a snapshot is compared only against a generation
  from the same session, and a reconnect restarts the comparison. That is also why no tombstones are
  needed, and why a project name may legitimately reappear later.
- **Coverage gates it** on the same clauses as every other reported set — complete, current session,
  agent online, fresher than `inventory.completeness_stale_after`. Every agent publishes
  declarations, so one with no usable set makes its own networks and volumes **unknown** rather than
  safe: nothing can then tell "this project declares nothing" from "we could not ask".
- **Declarations are project-level.** `config --hash` cannot yield per-service membership, and the
  only way to get exact per-service edges is to render the full config — which resolves environment
  values and file-backed secrets Runhold has no business reading. Over-reporting which consumer
  holds a resource is acceptable; a false `safe` is not.
- **Matching is by Compose's labels, never by name.** `config --networks` and `--volumes` return
  Compose *model keys*, and Compose maps a key to a real Docker name by prefixing the project —
  except for a `name:` or `external:` resource, where it does not. A declared key whose real object
  cannot be proven through `com.docker.compose.project` plus `com.docker.compose.network` /
  `.volume` attributes nothing, and turns to `unknown` exactly the resources that could be the one
  it means: **unlabelled, otherwise-unused** resources of that kind on that agent. The trigger is
  ordinary rather than exotic — `external:` resources are never labelled by Compose, a downed
  project's `default` network no longer exists, and a declared-but-unused volume is never created —
  so the penalty is scoped rather than blanket: it applies only to resources of that kind, on that
  agent, that nothing already uses, and an unresolved *volume* key says nothing about any network.
  Compose labels are deliberately **not** an exclusion. Everything a declaration matched is already
  `in-use` by the time this applies, so a labelled resource reaching it is one nothing matched — a
  leftover whose key was renamed out of a file, say — and its labels then say nothing about whether
  another project adopted it through `external:`. Excluding it would produce a confident `safe` over
  a network the fleet routes through. A swarm-scoped network is matched cluster-wide instead of per
  agent, since its `agent_id` names only the last agent to report it, and both the coverage
  requirement and the unresolved-declaration check there are fleet-wide for the same reason: any
  node's project could be the one that declared it.
- **Caps**, all of which degrade to `complete: false` rather than truncating into something that
  reads as authoritative: 64 projects per envelope, 256 services and 128 networks and 128 volumes
  per project, 256 bytes per name, and 1 MiB per encoded envelope — a quarter of the 4 MiB wire
  limit, since both ends read-limit there and an oversized envelope drops the connection rather than
  arriving short.

**Still to come.** A Compose project with no `compose_projects` entry declares nothing Runhold can
enumerate, so a stopped project the operator has not configured still reads as unused.

---

## Migration file list (v0.1)

```
001_audit_events.up.sql / 001_audit_events.down.sql
002_agents.up.sql        / 002_agents.down.sql
003_nodes.up.sql         / 003_nodes.down.sql
004_services.up.sql      / 004_services.down.sql
005_tasks.up.sql         / 005_tasks.down.sql
006_containers.up.sql    / 006_containers.down.sql
007_networks.up.sql      / 007_networks.down.sql
008_volumes.up.sql       / 008_volumes.down.sql
009_configs.up.sql       / 009_configs.down.sql
010_secrets.up.sql       / 010_secrets.down.sql
```

`ops_history` was added in a v0.4a migration (Go's `018_ops_history.sql`) and `docker_events` in a
v0.5 one (`021_docker_events.sql`); both are in the baseline now. `action_intents` and
`action_quarantines` were added in a v0.6 migration (`030_action_lifecycle.sql`), which also rebuilt
`audit_events` to widen its `target_type` and `result` CHECKs — SQLite cannot alter a CHECK in
place. Migrations go forward only now (`db-and-migrations`), so there is no rollback that could drop
audit rows the narrower CHECKs cannot represent.

This list is history: the controller ships one baseline migration that creates the schema these
migrations reach, and runs none of them (difference 11), then its own forward migrations.

---

## Notes

- **Secret values are never stored.** The `secrets` table holds metadata only. Same for
  config data values — the `configs` table holds metadata only. If in doubt, err on the
  side of not storing the data.
- **Inventory tables are caches.** All `nodes`, `services`, `tasks`, `containers`,
  `networks`, `volumes`, `configs`, `secrets` rows are re-written on each collection cycle.
  There is no "soft delete" — rows disappear when the agent stops reporting them (for
  containers) or when the Swarm API no longer lists them (for services, tasks, etc.). A
  tombstone / last-deleted-at column may be added later for UI purposes.
- **JSON blobs are forward-compatible.** Fields stored as JSON allow new Docker API
  attributes to be surfaced without schema migrations.

## Related

- [Architecture](architecture.md)
- [Technical decisions](https://github.com/leinardi/runhold/blob/main/docs/features/technical-stack/decisions.md)
- [Security model](security.md)
- [Wire protocol](wire-protocol.md)
