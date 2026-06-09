# Prometheus Metrics

[Feature index](../README.md) / [Observability](README.md) / Prometheus Metrics

## 7.8 Prometheus Metrics

DriftLock should expose a Prometheus metrics endpoint for runtime health, maintenance outcomes, and agent state.

Canonical metrics:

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

Requirements:

- Metrics endpoint should be disabled or protected unless explicitly configured.
- Labels should be bounded-cardinality.
- Do not expose secrets, full image credentials, terminal commands, or raw log contents.

## Related

- [Maintenance](../maintenance.md)
- [Agent state](../architecture.md)
- [Notifications](../notifications.md)
