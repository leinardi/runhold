# Data Model

[Feature index](README.md) / Data Model

SQLite (WAL mode) for v0.1. All tables use `INTEGER PRIMARY KEY` (SQLite rowid alias). UUIDs
stored as `TEXT`. Timestamps stored as `TEXT` in RFC 3339 UTC (`2006-01-02T15:04:05Z`).
JSON blobs stored as `TEXT` (SQLite has no native JSON column type but `json_*` functions
work fine).

Goose manages all schema migrations. Migration files live under
`internal/db/migrations/`. Naming convention: `NNN_description.{up,down}.sql` (zero-padded
to 3 digits).

---

## agents

Registered DriftLock agents. One row per agent process / Docker node. The `node_id` column
links to the Swarm node ID reported by the Docker Engine; it is `NULL` for a standalone
(non-Swarm) host.

| Column           | Type    | Constraints               | Description                                        |
|------------------|---------|---------------------------|----------------------------------------------------|
| `id`             | INTEGER | PK                        | Rowid alias.                                       |
| `agent_id`       | TEXT    | NOT NULL UNIQUE           | Stable opaque ID assigned at enrollment (UUID v4). |
| `display_name`   | TEXT    | NOT NULL                  | Human label (defaults to hostname).                |
| `token_hash`     | TEXT    | NOT NULL                  | bcrypt hash of the persistent agent token.         |
| `node_id`        | TEXT    |                           | Docker Swarm node ID; NULL on standalone hosts.    |
| `hostname`       | TEXT    | NOT NULL                  | As reported by Docker `Info.Name`.                 |
| `os`             | TEXT    | NOT NULL                  | e.g. `linux`.                                      |
| `arch`           | TEXT    | NOT NULL                  | e.g. `amd64`.                                      |
| `engine_version` | TEXT    | NOT NULL                  | Docker engine version string.                      |
| `swarm_role`     | TEXT    |                           | `manager`, `worker`, or NULL (not in Swarm).       |
| `status`         | TEXT    | NOT NULL DEFAULT 'online' | `online`, `degraded`, `offline`.                   |
| `enrolled_at`    | TEXT    | NOT NULL                  | Enrollment timestamp (RFC 3339).                   |
| `last_seen_at`   | TEXT    |                           | Timestamp of last successful heartbeat.            |
| `last_error`     | TEXT    |                           | Most recent transport-level error, if any.         |

Index: `CREATE UNIQUE INDEX ON agents(agent_id)`.

---

## nodes

Swarm node inventory. Updated by the controller from agent heartbeats + Swarm API.
For non-Swarm deployments this table is empty (standalone containers have no Swarm node
record; they are linked to an agent row instead).

| Column              | Type    | Constraints     | Description                                       |
|---------------------|---------|-----------------|---------------------------------------------------|
| `id`                | INTEGER | PK              |                                                   |
| `node_id`           | TEXT    | NOT NULL UNIQUE | Docker Swarm node ID.                             |
| `agent_id`          | TEXT    |                 | FK → `agents.agent_id`; NULL if no agent on node. |
| `hostname`          | TEXT    | NOT NULL        |                                                   |
| `role`              | TEXT    | NOT NULL        | `manager` or `worker`.                            |
| `availability`      | TEXT    | NOT NULL        | `active`, `pause`, `drain`.                       |
| `status`            | TEXT    | NOT NULL        | `ready`, `down`, `disconnected`, `unknown`.       |
| `manager_status`    | TEXT    |                 | `leader`, `reachable`, `unavailable`, or NULL.    |
| `engine_version`    | TEXT    | NOT NULL        |                                                   |
| `os`                | TEXT    | NOT NULL        |                                                   |
| `arch`              | TEXT    | NOT NULL        |                                                   |
| `addr`              | TEXT    |                 | Node address as reported by Swarm.                |
| `labels`            | TEXT    |                 | JSON object of Docker node labels.                |
| `cpu_count`         | INTEGER |                 | Logical CPU count.                                |
| `mem_bytes`         | INTEGER |                 | Total memory in bytes.                            |
| `last_seen_at`      | TEXT    |                 | Timestamp of last inventory update.               |
| `last_prune_at`     | TEXT    |                 | Timestamp of last successful prune run.           |
| `last_prune_result` | TEXT    |                 | JSON summary of last prune result (v0.4b).        |

Index: `CREATE UNIQUE INDEX ON nodes(node_id)`.
Index: `CREATE INDEX ON nodes(agent_id)`.

---

## services

Swarm service inventory snapshot. The controller refreshes this from the Docker Swarm API
on each connected manager agent. This is a cache of Docker's authoritative data; the
controller never edits service specs.

| Column             | Type    | Constraints     | Description                                                          |
|--------------------|---------|-----------------|----------------------------------------------------------------------|
| `id`               | INTEGER | PK              |                                                                      |
| `service_id`       | TEXT    | NOT NULL UNIQUE | Docker service ID.                                                   |
| `name`             | TEXT    | NOT NULL        | Service name.                                                        |
| `image_ref`        | TEXT    | NOT NULL        | Declared image reference (tag or digest).                            |
| `image_digest`     | TEXT    |                 | Resolved current digest (populated by v0.2 image intelligence).      |
| `mode`             | TEXT    | NOT NULL        | `replicated`, `global`, `replicated-job`, `global-job`.              |
| `replicas_desired` | INTEGER |                 | Desired replica count; NULL for global services.                     |
| `replicas_running` | INTEGER |                 | Currently running tasks.                                             |
| `update_state`     | TEXT    |                 | `updating`, `paused`, `rollback_started`, `rollback_completed`, etc. |
| `stack_name`       | TEXT    |                 | Value of `com.docker.stack.namespace` label, if present.             |
| `labels`           | TEXT    |                 | JSON object of all service labels.                                   |
| `spec_json`        | TEXT    |                 | Full service spec as returned by Docker inspect (JSON).              |
| `collected_at`     | TEXT    | NOT NULL        | When this snapshot was taken.                                        |

Index: `CREATE UNIQUE INDEX ON services(service_id)`.
Index: `CREATE INDEX ON services(name)`.
Index: `CREATE INDEX ON services(stack_name)`.

---

## tasks

Swarm task (service instance) inventory. Tasks are ephemeral; historical tasks are retained
for the forensic panel (§7.3.1) but pruned after a configurable retention window (default: 7
days for completed/failed tasks).

| Column          | Type    | Constraints     | Description                                       |
|-----------------|---------|-----------------|---------------------------------------------------|
| `id`            | INTEGER | PK              |                                                   |
| `task_id`       | TEXT    | NOT NULL UNIQUE | Docker task ID.                                   |
| `service_id`    | TEXT    | NOT NULL        | FK → `services.service_id`.                       |
| `slot`          | INTEGER |                 | Replica slot number; NULL for global tasks.       |
| `node_id`       | TEXT    |                 | FK → `nodes.node_id`.                             |
| `desired_state` | TEXT    | NOT NULL        | `running`, `shutdown`, etc.                       |
| `current_state` | TEXT    | NOT NULL        | `running`, `failed`, `complete`, `rejected`, etc. |
| `error`         | TEXT    |                 | Error message if state is failed/rejected.        |
| `exit_code`     | INTEGER |                 | Container exit code if available.                 |
| `image`         | TEXT    | NOT NULL        | Image used by this task.                          |
| `container_id`  | TEXT    |                 | Docker container ID, if started.                  |
| `created_at`    | TEXT    |                 |                                                   |
| `started_at`    | TEXT    |                 |                                                   |
| `finished_at`   | TEXT    |                 |                                                   |
| `collected_at`  | TEXT    | NOT NULL        | When this snapshot was taken.                     |

Index: `CREATE INDEX ON tasks(service_id)`.
Index: `CREATE INDEX ON tasks(node_id)`.
Index: `CREATE INDEX ON tasks(current_state)`.

---

## containers

Standalone and Swarm-task container inventory. Agent-reported; one row per container per
collection. Swarm tasks have a matching row in `tasks`; the link is via `task_id`.

| Column            | Type    | Constraints        | Description                                                      |
|-------------------|---------|--------------------|------------------------------------------------------------------|
| `id`              | INTEGER | PK                 |                                                                  |
| `container_id`    | TEXT    | NOT NULL UNIQUE    | Docker container ID (short or full; store full).                 |
| `name`            | TEXT    | NOT NULL           | Container name (strip leading `/`).                              |
| `agent_id`        | TEXT    | NOT NULL           | FK → `agents.agent_id` (which node reported this).               |
| `node_id`         | TEXT    |                    | FK → `nodes.node_id` (NULL for non-Swarm).                       |
| `image_ref`       | TEXT    | NOT NULL           | Image reference string.                                          |
| `image_id`        | TEXT    |                    | Image ID (sha256 hash).                                          |
| `status`          | TEXT    | NOT NULL           | Docker status string (e.g. `running`, `exited`).                 |
| `health_status`   | TEXT    |                    | `healthy`, `unhealthy`, `starting`, or NULL.                     |
| `restart_count`   | INTEGER | NOT NULL DEFAULT 0 |                                                                  |
| `task_id`         | TEXT    |                    | Docker task ID if container is a Swarm task.                     |
| `service_id`      | TEXT    |                    | FK → `services.service_id` (denormalized for query performance). |
| `compose_project` | TEXT    |                    | `com.docker.compose.project` label value, if present.            |
| `compose_service` | TEXT    |                    | `com.docker.compose.service` label value, if present.            |
| `labels`          | TEXT    |                    | JSON object of all container labels.                             |
| `ports`           | TEXT    |                    | JSON array of port binding objects.                              |
| `created_at`      | TEXT    |                    |                                                                  |
| `started_at`      | TEXT    |                    |                                                                  |
| `collected_at`    | TEXT    | NOT NULL           | When this snapshot was taken.                                    |

Index: `CREATE UNIQUE INDEX ON containers(container_id)`.
Index: `CREATE INDEX ON containers(agent_id)`.
Index: `CREATE INDEX ON containers(service_id)`.
Index: `CREATE INDEX ON containers(node_id)`.

---

## networks

Docker network inventory. Agent-reported; refreshed on each collection cycle.

| Column         | Type    | Constraints        | Description                                  |
|----------------|---------|--------------------|----------------------------------------------|
| `id`           | INTEGER | PK                 |                                              |
| `network_id`   | TEXT    | NOT NULL UNIQUE    | Docker network ID.                           |
| `name`         | TEXT    | NOT NULL           |                                              |
| `driver`       | TEXT    | NOT NULL           | `overlay`, `bridge`, `host`, `macvlan`, etc. |
| `scope`        | TEXT    | NOT NULL           | `swarm`, `local`, `global`.                  |
| `internal`     | INTEGER | NOT NULL DEFAULT 0 | Boolean (0/1).                               |
| `labels`       | TEXT    |                    | JSON object of labels.                       |
| `ipam_json`    | TEXT    |                    | IPAM config JSON blob.                       |
| `collected_at` | TEXT    | NOT NULL           |                                              |

---

## volumes

Docker volume inventory. Agent-reported per node; a named volume may appear on multiple
nodes (each row is node-scoped).

| Column         | Type    | Constraints | Description                                  |
|----------------|---------|-------------|----------------------------------------------|
| `id`           | INTEGER | PK          |                                              |
| `volume_name`  | TEXT    | NOT NULL    | Volume name.                                 |
| `agent_id`     | TEXT    | NOT NULL    | FK → `agents.agent_id`.                      |
| `driver`       | TEXT    | NOT NULL    |                                              |
| `scope`        | TEXT    | NOT NULL    | `local` or `global`.                         |
| `labels`       | TEXT    |             | JSON object.                                 |
| `mount_point`  | TEXT    |             | Host path (may be empty for plugin volumes). |
| `collected_at` | TEXT    | NOT NULL    |                                              |

Index: `CREATE UNIQUE INDEX ON volumes(volume_name, agent_id)`.

---

## configs

Docker Swarm config inventory. Controller-reported (manager node API).

| Column         | Type    | Constraints     | Description       |
|----------------|---------|-----------------|-------------------|
| `id`           | INTEGER | PK              |                   |
| `config_id`    | TEXT    | NOT NULL UNIQUE | Docker config ID. |
| `name`         | TEXT    | NOT NULL        |                   |
| `labels`       | TEXT    |                 | JSON object.      |
| `created_at`   | TEXT    |                 |                   |
| `updated_at`   | TEXT    |                 |                   |
| `collected_at` | TEXT    | NOT NULL        |                   |

---

## secrets

Docker Swarm secret inventory. Metadata only — secret values are never stored by DriftLock.

| Column         | Type    | Constraints     | Description       |
|----------------|---------|-----------------|-------------------|
| `id`           | INTEGER | PK              |                   |
| `secret_id`    | TEXT    | NOT NULL UNIQUE | Docker secret ID. |
| `name`         | TEXT    | NOT NULL        |                   |
| `labels`       | TEXT    |                 | JSON object.      |
| `created_at`   | TEXT    |                 |                   |
| `updated_at`   | TEXT    |                 |                   |
| `collected_at` | TEXT    | NOT NULL        |                   |

---

## audit_events

Immutable append-only log. Every mutating action creates a row. Reads are not audited.
External sink delivery (v0.5: webhook, syslog) reads from this table.

| Column          | Type    | Constraints     | Description                                                        |
|-----------------|---------|-----------------|--------------------------------------------------------------------|
| `id`            | INTEGER | PK              |                                                                    |
| `operation_id`  | TEXT    | NOT NULL UNIQUE | UUID v4. Stable external reference; included in API responses.     |
| `trigger`       | TEXT    | NOT NULL        | `manual`, `schedule`, `api_token`.                                 |
| `actor`         | TEXT    | NOT NULL        | Username, token name, or `system`.                                 |
| `target_type`   | TEXT    | NOT NULL        | `service`, `container`, `node`, `agent`, `job`, `agent_token`.     |
| `target_id`     | TEXT    | NOT NULL        | Docker ID of the target resource.                                  |
| `target_name`   | TEXT    |                 | Human-readable name at time of action.                             |
| `node_id`       | TEXT    |                 | Node where the action executed (if applicable).                    |
| `action`        | TEXT    | NOT NULL        | Canonical action name, e.g. `service.restart`, `container.remove`. |
| `prev_state`    | TEXT    |                 | JSON snapshot of relevant before-state.                            |
| `result`        | TEXT    | NOT NULL        | `success`, `failure`, `partial`.                                   |
| `error_details` | TEXT    |                 | Error message or stack trace excerpt if `result = failure`.        |
| `started_at`    | TEXT    | NOT NULL        |                                                                    |
| `ended_at`      | TEXT    |                 |                                                                    |

Index: `CREATE UNIQUE INDEX ON audit_events(operation_id)`.
Index: `CREATE INDEX ON audit_events(started_at)`.
Index: `CREATE INDEX ON audit_events(target_type, target_id)`.
Index: `CREATE INDEX ON audit_events(actor)`.

---

## ops_history

Durable record of maintenance runs (digest refresh, prune, scan). Separate from
`audit_events` because maintenance jobs produce multi-resource summary reports.
Introduced in v0.4a.

| Column         | Type    | Constraints     | Description                                  |
|----------------|---------|-----------------|----------------------------------------------|
| `id`           | INTEGER | PK              |                                              |
| `run_id`       | TEXT    | NOT NULL UNIQUE | UUID v4.                                     |
| `job_name`     | TEXT    | NOT NULL        | Configured job name.                         |
| `job_type`     | TEXT    | NOT NULL        | `digest_refresh`, `prune`, `scan`.           |
| `trigger`      | TEXT    | NOT NULL        | `schedule`, `manual`, `api`.                 |
| `actor`        | TEXT    | NOT NULL        |                                              |
| `status`       | TEXT    | NOT NULL        | `running`, `completed`, `failed`, `partial`. |
| `started_at`   | TEXT    | NOT NULL        |                                              |
| `ended_at`     | TEXT    |                 |                                              |
| `summary_json` | TEXT    |                 | JSON: per-resource outcome counts.           |
| `detail_json`  | TEXT    |                 | JSON: per-resource detailed results.         |

Index: `CREATE UNIQUE INDEX ON ops_history(run_id)`.
Index: `CREATE INDEX ON ops_history(started_at)`.
Index: `CREATE INDEX ON ops_history(job_type)`.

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

`ops_history` is added in a v0.4 migration (`011_ops_history.{up,down}.sql`).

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
- [Technical decisions](technical-stack/decisions.md)
- [Security model](security.md)
- [Wire protocol](wire-protocol.md)
