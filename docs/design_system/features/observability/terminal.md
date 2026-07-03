# Terminal and Exec

[Feature index](../README.md) / [Observability](README.md) / Terminal and Exec

## 7.7 Terminal / Exec

Required features:

- Open shell into a running container.
- Choose container/task when multiple replicas exist.
- Resize terminal.
- Keepalive to avoid short idle disconnects.
- Optional command selection, for example `/bin/sh`, `/bin/bash`, `/busybox/sh`.
- Clear error if shell does not exist.
- Audit terminal session start/end.
- Reconnect to resumable sessions where configured.
- Explicitly kill orphaned sessions.

Heads-up:

- Terminal access is highly privileged.
- Some distroless/static images have no shell.
- Some containers run as non-root and may not allow all commands.
- Terminal sessions should not bypass authorization.
- Browser-to-agent direct terminal connections should be avoided; route through the controller.

### Current v0.3 implementation

- The UI opens `GET /api/stream/terminal?containerId=...&cols=...&rows=...&cmd=...` directly (a
  dedicated WebSocket, not the shared browser event stream logs use). Admin role required
  (`rbac.RequireRole(identity.RoleAdmin)`); `terminal.enabled: false` also returns 403.
- Shell selection: with no `cmd`, the agent tries `terminal.default_shells` candidates in order
  over `ContainerExecCreate`/attach (TTY); the first that starts wins. Every candidate failing
  (missing binary, exit 126/127) ends the session with `shell_not_found` and the tried list — this
  is the shell-less/distroless case. Passing `cmd` runs a literal command (split on whitespace, no
  shell wrapping) as a single attempt, recovering a session in a container with no shell at all.
- Config keys enforced in v0.3: `enabled`, `default_shells`, `max_session_lifetime` (hard session
  deadline). `max_idle`, `require_reauth`, and `record_metadata` are accepted and validated but not
  yet enforced — idle timeout, re-authentication, and session metadata recording are deferred to
  v0.8 (see [Configuration §13.1](../configuration.md#131-config-file-first)).
- Audit: `terminal.start` on session start, `terminal.end` on every exit path (EOF, client
  disconnect, agent disconnect, lifetime deadline, stop). Details never include PTY input/output
  (see [Technical decisions #10](../technical-stack/decisions.md)).
- Reconnecting after a disconnect starts an entirely new session (new shell probe, new audit
  pair) — the 7.7.1 table below describes the v0.8 target, not v0.3 behavior.

### 7.7.1 Resumable Terminal Sessions

Terminal sessions should support controlled reconnection so a transient browser/network disconnect does not immediately kill useful work.

Expected behavior:

| Feature | Behavior |
| --- | --- |
| Configurable idle timeout | For example 5 minutes, 30 minutes, or disabled. |
| Reconnect support | Browser reconnects to an existing PTY if permitted. |
| Session ownership | Users cannot attach to another user's active session. |
| Explicit kill button | Operators can close orphaned sessions. |
| Audit record | Start, attach, detach, close, and timeout. |
| Shell detection | Try configured shells and show clear errors. |

Do not record terminal contents by default because command output can contain secrets.

## Related

- [Security model](../security.md)
- [Auditability](../security.md#56-auditability)
- [Distroless images](../edge-cases.md#155-distroless-images-and-terminal-access)
