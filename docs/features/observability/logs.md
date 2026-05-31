# Logs

[Feature index](../README.md) / [Observability](README.md) / Logs

## 7.6 Logs

Required features:

- Full logs, not just last N lines.
- Follow mode.
- Time range filtering.
- Tail mode.
- Search/filter text.
- Per-container logs.
- Per-service aggregated logs.
- Per-task logs.
- Preserve timestamps where available.
- Download logs if practical.

Heads-up:

- Docker log availability depends on the configured logging driver.
- Full historical logs may not be available if the Docker logging driver rotated or discarded them.
- DriftLock should clearly indicate when logs are unavailable due to driver limitations.

## Related

- [Logging driver limitations](../edge-cases.md#154-logging-driver-limitations)
- [Terminal](terminal.md)
- [Security](../security.md)
