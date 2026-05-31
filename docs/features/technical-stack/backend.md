# Backend Design

[Feature index](../README.md) / [Technical Stack](README.md) / Backend Design

## Suggested Go Modules

A possible internal package layout:

```text
cmd/
  driftlock-controller/
  driftlock-agent/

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
POST   /api/services/{id}/refresh-image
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
POST   /api/jobs/{id}/run
GET    /api/audit
```

Streaming APIs:

```text
WS /api/stream/logs
WS /api/stream/terminal
WS /api/stream/events
```

If using ConnectRPC, keep WebSockets separate for terminal/log streaming.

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

Example config:

```yaml
maintenance:
  timezone: Europe/Berlin

  jobs:
    - name: nightly-image-refresh
      type: image-refresh
      schedule: "0 3 * * *"
      enabled: true
      scope: default

    - name: weekly-prune
      type: prune
      schedule: "0 4 * * 0"
      enabled: true
      policy:
        until: 168h
        containers: true
        networks: true
        images: true
        build_cache: true
        all_images: false
        volumes: false
```

## Metrics

Expose Prometheus metrics from the controller.

Suggested metrics:

```text
driftlock_agent_connected
driftlock_agent_last_seen_timestamp_seconds
driftlock_image_scans_total
driftlock_image_refreshes_total
driftlock_image_refresh_failures_total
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
