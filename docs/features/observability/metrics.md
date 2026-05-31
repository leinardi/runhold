# Prometheus Metrics

[Feature index](../README.md) / [Observability](README.md) / Prometheus Metrics

## 7.8 Prometheus Metrics

DriftLock should expose a Prometheus metrics endpoint for runtime health, maintenance outcomes, and agent state.

Suggested metrics:

```text
driftlock_image_scans_total
driftlock_image_updates_total
driftlock_image_update_failures_total
driftlock_prune_runs_total
driftlock_prune_reclaimed_bytes_total
driftlock_services_rollback_detected_total
driftlock_agent_connected
driftlock_agent_last_seen_timestamp_seconds
driftlock_terminal_sessions_active
```

Requirements:

- Metrics endpoint should be disabled or protected unless explicitly configured.
- Labels should be bounded-cardinality.
- Do not expose secrets, full image credentials, terminal commands, or raw log contents.

## Related

- [Maintenance](../maintenance.md)
- [Agent state](../architecture.md)
- [Notifications](../notifications.md)
