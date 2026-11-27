# Backend Design

[Feature index](../README.md) / [Technical Stack](README.md) / Backend Design

## Runtime

The controller and the agent are Rust binaries on tokio, in one Cargo workspace. The crates and the
reasons behind each choice are in [the port record](../../rust-port.md#crates).

| Concern | Crate or module |
| --- | --- |
| HTTP server | rust-common service-kit on hyper, the route table in `http::router` (axum only for the router's service and body types) |
| WebSockets | tokio-tungstenite, behind `http::upgrade`'s Origin check and per-route read limit |
| Persistence | sqlx on one SQLite connection, compile-checked queries and one baseline migration (`db-and-migrations`) |
| Docker | `runhold-docker` over bollard and rust-common docker-client, the only product crate that talks to the Engine |
| Configuration | rust-common config-layer: defaults, then the YAML file given with `--config`, then `RUNHOLD_*` |
| Logging | tracing through rust-common tracing-setup, every line redacted (`runhold_protocol::redact`) |
| Metrics | prometheus-client through service-kit, OpenMetrics text |
| Scheduler | croner, in the maintenance zone |
| Outbound TLS | rustls on ring with the system's roots |

The wall clock is read only through an injected clock, product crates write no files (the agent's
state file aside) and spawn no processes (the agent's Compose CLI aside); each crate's
`clippy.toml` enforces it ([lint boundary](../../rust-port.md#lint-boundary)).

## API

The REST API is specified in [`api/openapi.yaml`](../../../api/openapi.yaml). Browser log viewers
create and stop streams with REST; log chunks arrive as `logs.chunk` / `logs.end` events on
`/api/stream/events`, and terminal sessions use their own WebSocket. The controller-agent protocol
is in [wire protocol](../wire-protocol.md).

## CLI Companion

Unscheduled ([roadmap §16.9](../roadmap.md#169-beyond-v08--unscheduled)): a small runtime/admin
CLI, not a deployment CLI.

Example commands:

```bash
runhold services list
runhold service inspect proxy_traefik
runhold service restart proxy_traefik
runhold service logs proxy_traefik --since 2h
runhold exec proxy_traefik.1 sh
runhold job run nightly-image-refresh
runhold prune plan node-1
```

The CLI should use the same API, authentication model, authorization checks, and audit path as the
web UI.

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

Registry logic should support Docker Hub, GHCR, Quay, GitLab Registry, private registries, and
Docker-compatible OCI registries.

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
Runhold may refresh only the digest behind the same declared image reference.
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

The scheduler runs inside the controller process and parses schedules with `croner`: the standard
5 fields and the `@` aliases. `@every` and a `CRON_TZ=` or `TZ=` prefix are refused as config
problems, because the zone is `maintenance.timezone`, and so are croner's own extensions (a seconds
field, `L`, `W`, `#`). A table of next-fire times across DST transitions gates the parser, with
the refused forms in it as expected refusals (difference 4).

See [Maintenance](../maintenance.md) for the canonical scheduler configuration schema, job types,
and YAML examples. The backend wires `maintenance.digest_refresh`, `maintenance.prune`, and the
generic `maintenance.jobs` list into this runner.

## Metrics

Expose Prometheus metrics from the controller.

See [Prometheus Metrics](../observability/metrics.md) for the canonical metric list. Key
controller-side metrics:

```text
runhold_agent_connected
runhold_agent_last_seen_timestamp_seconds
runhold_image_scans_total
runhold_image_digest_refreshes_total
runhold_image_digest_refresh_failures_total
runhold_prune_runs_total
runhold_prune_failures_total
runhold_prune_reclaimed_bytes_total
runhold_terminal_sessions_active
runhold_service_restarts_total
runhold_service_removals_total
runhold_rollback_detected_total
```

`/metrics` is written in the OpenMetrics text format by `prometheus-client`, with the `process_*`
families from service-kit's process collector, and the answer is never compressed. Runhold's own
families keep their names, types, labels and buckets (difference 6).

## Related

- [Image intelligence](../images.md)
- [Maintenance](../maintenance.md)
- [Prometheus metrics](../observability/metrics.md)
