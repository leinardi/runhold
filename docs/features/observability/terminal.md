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

### 7.7.1 Resumable Terminal Sessions

Terminal sessions should support controlled reconnection so a transient browser/network disconnect does not immediately kill useful work.

Expected behavior:

| Feature                   | Behavior                                              |
|---------------------------|-------------------------------------------------------|
| Configurable idle timeout | For example 5 minutes, 30 minutes, or disabled.       |
| Reconnect support         | Browser reconnects to an existing PTY if permitted.   |
| Session ownership         | Users cannot attach to another user's active session. |
| Explicit kill button      | Operators can close orphaned sessions.                |
| Audit record              | Start, attach, detach, close, and timeout.            |
| Shell detection           | Try configured shells and show clear errors.          |

Do not record terminal contents by default because command output can contain secrets.

## Related

- [Security model](../security.md)
- [Auditability](../security.md#56-auditability)
- [Distroless images](../edge-cases.md#155-distroless-images-and-terminal-access)
