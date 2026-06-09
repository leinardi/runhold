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

Current browser streaming flow:

- The UI creates a stream with `POST /api/containers/{id}/logs` or `POST /api/services/{id}/logs`.
- The controller returns a `streamId`.
- The UI receives `logs.chunk` and `logs.end` messages for that stream ID on `/api/stream/events`.
- Closing the drawer or log viewer calls `DELETE /api/streams/{streamId}` and unsubscribes local stream handlers.

The controller still routes log collection through the responsible agent and local Docker Engine. Log lines share the browser event WebSocket;
terminal
sessions use their own WebSocket stream.

Heads-up:

- Docker log availability depends on the configured logging driver.
- Full historical logs may not be available if the Docker logging driver rotated or discarded them.
- DriftLock should clearly indicate when logs are unavailable due to driver limitations.

## Related

- [Logging driver limitations](../edge-cases.md#154-logging-driver-limitations)
- [Terminal](terminal.md)
- [Security](../security.md)
