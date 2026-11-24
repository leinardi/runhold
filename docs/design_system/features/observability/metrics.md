# Prometheus Metrics

[Feature index](../README.md) / [Observability](README.md) / Prometheus Metrics

## 7.8 Prometheus Metrics

Runhold should expose a Prometheus metrics endpoint for runtime health, maintenance outcomes, and
agent state.

Canonical metrics:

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

> **Rust implementation (from the cutover):** the endpoint is written in the OpenMetrics text
> format, with the `process_*` families from service-kit's process collector and no Go runtime
> families (`go_*`) or `promhttp_metric_handler_*` families, and is not compressed whatever the
> scrape accepts. The families above keep their names, types, labels and buckets (difference 6 in
> the [port record](../../rust-port.md#intended-differences-from-go)).

Requirements:

- Metrics endpoint should be disabled or protected unless explicitly configured.
- Labels should be bounded-cardinality.
- Do not expose secrets, full image credentials, terminal commands, or raw log contents.

## Related

- [Maintenance](../maintenance.md)
- [Agent state](../architecture.md)
- [Notifications](../notifications.md)
