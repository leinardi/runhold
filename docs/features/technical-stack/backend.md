# Backend Design

[Feature index](../README.md) / [Technical Stack](README.md) / Backend Design

## Suggested Go Modules

A possible internal package layout:

```text
cmd/
  controller/
  agent/

internal/
  api/
  auth/
  audit/
  config/
  docker/
  registry/
  scheduler/
  maintenance/
  services/
  containers/
  swarm/
  compose/
  agents/
  terminal/
  logs/
  metrics/
  notifications/
  db/
  ui/
```

## API Design

Recommended API split:

- Request/response API for normal resources.
- WebSocket API for streaming operations.
- Internal agent API for controller-agent communication.

Resource APIs:

```text
GET    /api/nodes
GET    /api/services
GET    /api/services/{id}
POST   /api/services/{id}/restart
POST   /api/services/{id}/remove
POST   /api/services/{id}/refresh-digest
GET    /api/containers
GET    /api/containers/{id}
POST   /api/containers/{id}/restart
POST   /api/containers/{id}/stop
POST   /api/containers/{id}/remove
GET    /api/networks
GET    /api/volumes
GET    /api/configs
GET    /api/secrets
GET    /api/jobs
POST   /api/jobs/{name}/run
GET    /api/audit
```

Streaming APIs:

```text
POST /api/containers/{id}/logs
POST /api/services/{id}/logs
DELETE /api/streams/{streamId}
WS /api/stream/events
WS /api/stream/terminal
```

Browser log viewers create and stop streams with REST. Log chunks are delivered as `logs.chunk` / `logs.end` events on `/api/stream/events`.
Terminal sessions use WebSockets.

## CLI Companion

DriftLock should eventually include a small runtime/admin CLI, not a deployment CLI.

Example commands:

```bash
driftlock services list
driftlock service inspect proxy_traefik
driftlock service restart proxy_traefik
driftlock service logs proxy_traefik --since 2h
driftlock exec proxy_traefik.1 sh
driftlock job run nightly-image-refresh
driftlock prune plan node-1
```

The CLI should use the same API, authentication model, authorization checks, and audit path as the web UI.

## Persistence

Use SQLite first.

Store:

- Audit events.
- Operation history.
- Scheduled job runs.
- Image scan results.
- Prune reports.
- Agent registrations.
- User/session data if local auth is implemented.
- Notification delivery history.

Avoid storing:

- Secret values.
- Registry tokens in plaintext.
- Terminal session contents by default.
- Full raw logs indefinitely.

## Registry Integration

Registry logic should support Docker Hub, GHCR, Quay, GitLab Registry, private registries, and Docker-compatible OCI registries.

Core features:

- Resolve tag to digest.
- Handle multi-arch manifests.
- Select digest by node platform.
- Detect registry auth errors.
- Detect rate limits.
- Detect missing tags.
- Compare currently running digest with remote digest for the same image reference.

Recommended rule:

```text
DriftLock may refresh only the digest behind the same declared image reference.
It must never switch to a different tag automatically.
```

## Scheduler

The scheduler should be part of the controller, not Unix cron inside the container.

Reasons:

- Easier to configure declaratively.
- Easier to show next/last run in UI.
- Easier to audit.
- Easier to lock and avoid concurrent jobs.
- Easier to expose manual run buttons.

The scheduler uses robfig/cron (5-field standard cron) and runs inside the controller process.

See [Maintenance](../maintenance.md) for the canonical scheduler configuration schema, job types, and YAML examples. The backend wires
`maintenance.digest_refresh`, `maintenance.prune`, and the generic `maintenance.jobs` list into this runner.

## Metrics

Expose Prometheus metrics from the controller.

See [Prometheus Metrics](../observability/metrics.md) for the canonical metric list. Key controller-side metrics:

```text
driftlock_agent_connected
driftlock_agent_last_seen_timestamp_seconds
driftlock_image_scans_total
driftlock_image_digest_refreshes_total
driftlock_image_digest_refresh_failures_total
driftlock_prune_runs_total
driftlock_prune_failures_total
driftlock_prune_reclaimed_bytes_total
driftlock_terminal_sessions_active
driftlock_service_restarts_total
driftlock_service_removals_total
driftlock_rollback_detected_total
```

## Related

- [Image intelligence](../images.md)
- [Maintenance](../maintenance.md)
- [Prometheus metrics](../observability/metrics.md)
