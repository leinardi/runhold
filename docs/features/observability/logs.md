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
- Per-service aggregated logs, each line prefixed with the task and node that wrote it.
- Per-task logs. A service's Logs tab can stream one task instead of the aggregate: the task's lines
  come through its container's stream (`POST /api/containers/{id}/logs`), so they carry no prefix.
- Preserve timestamps where available.
- Download logs if practical.
- Show the lines oldest first or newest first. The order is display-only and never restarts the
  stream; the toggle, the live edge it moves and the header suffix are specified in
  [Panels and overlays — Logs Tab](https://github.com/leinardi/runhold/blob/main/docs/features/ui/panels-and-overlays.md#logs-tab).

Current browser streaming flow:

- The UI creates a stream with `POST /api/containers/{id}/logs` or `POST /api/services/{id}/logs`,
  with an optional JSON body `{tail?, since?, until?, follow?, timestamps?}` (v0.3): `tail` is a
  line count or `"all"` (default `100`); `since`/`until` are RFC3339 timestamps bounding the
  window; `follow` and `timestamps` default to `true`. The Logs tab sends no `until` for a live
  relative range (a preset with Live tail on): an `until` of the moment the stream started would
  have the stream end as soon as it caught up, for a service and a container alike. It sends
  `since` alone, and resolves the preset again on every stream start.
- The controller returns a `streamId`.
- The UI receives `logs.chunk` and `logs.end` messages for that stream ID on `/api/stream/events`.
- The agent checks the container's logging driver before streaming. `json-file`, `local` and
  `journald` read back from their own files. Every other driver (`fluentd`, `syslog`, `gelf`, a
  plugin, …) reads back from the Engine's dual-logging cache (Engine 20.10 and later), unless its
  `cache-disabled` option is true; a plugin may read its own logs back whatever the cache, so the
  agent leaves it to the read. A driver that cannot be read back (`none`, or a disabled cache)
  ends the stream immediately with `logs.end` `reason: "unsupported"` and
  `code: "log_driver_unsupported"` instead of attempting to read. A refusal the options cannot
  show (a cache disabled daemon-wide, an older Engine) comes from the daemon when the read starts,
  and ends the stream the same way, in the daemon's own words.
- A service's logs are read from a manager, the only engine that serves them: the leader claimant,
  the connected agent currently claiming Swarm leadership. The claim need not be confirmed yet,
  because this is a read and the worst a stale claim does is an error from that node; a removal
  waits for a confirmed manager. A service's logs aggregate every task of the service. Each line
  carries the `task`, replica `slot` and `node` hostname that wrote it. The Logs tab prefixes it the
  way `docker service logs` does: `<service>.<slot>@<node> |` (the first 12 characters of the task
  ID stand in for a slot that a global service's task does not have). Container, task and agent
  lines have no prefix.
- `until` is honored for a service too. The Engine ignores it for service logs, so the agent drops
  every line stamped after it, and a followed stream ends by itself shortly after `until` passes.
- Two unsupported states end a stream with `reason: "unsupported"`, and the tab shows both the same
  way. With no lines, the reason replaces the empty viewer. After lines have arrived, it appears
  at the live edge (below them, or above them when the tab shows newest first), and the received
  lines are never hidden.
  - `log_driver_unsupported`: the logging driver cannot be read back. For a service with no
      explicit driver this can arrive mid-stream, once the stream reaches a task on a node whose
      default driver cannot be read. The daemon's own text is shown.
  - `service_logs_unsupported`: the service has no container (a plugin or network-attachment
      runtime), so it has no logs to read.
- ANSI escape sequences in a line are interpreted by the Logs tab, never passed through. Log output
  is untrusted, and the agent forwards it unchanged.
  - SGR renders: the 16 colours, bold, dim, italic, underline, strikethrough, overline and
      reverse. 256-colour and truecolour show as the nearest of the 16. An empty or `0` parameter
      resets. A malformed extended colour is ignored.
  - Every other escape or control sequence is removed whole, in 7-bit or 8-bit (C1) form, and so
      is its payload.
  - Hidden text is shown.
  - Colour state does not carry from one line to the next.
  - Search and download see the line without its escapes.
- Text search/filter and log download are client-side, over the buffered lines already delivered,
  and both see a line exactly as it is shown, prefix included.
- Closing the runtime panel or log viewer calls `DELETE /api/streams/{streamId}` and unsubscribes
  local stream handlers. Resizing the panel or switching it to full screen does not touch the
  stream.

The controller still routes log collection through the responsible agent and local Docker Engine.
Log lines share the browser event WebSocket; terminal sessions use their own WebSocket stream.

Heads-up:

- Docker log availability depends on the configured logging driver.
- Full historical logs may not be available if the Docker logging driver rotated or discarded them.
- Runhold should clearly indicate when logs are unavailable due to driver limitations.

## Related

- [Logging driver limitations](../edge-cases.md#154-logging-driver-limitations)
- [Terminal](terminal.md)
- [Security](../security.md)
