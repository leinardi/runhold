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
- Explicitly end orphaned sessions.

Heads-up:

- Terminal access is highly privileged.
- Some distroless/static images have no shell.
- Some containers run as non-root and may not allow all commands.
- Terminal sessions should not bypass authorization.
- Browser-to-agent direct terminal connections should be avoided; route through the controller.

### Current behaviour

#### Opening a session

- The UI opens `GET /api/stream/terminal?containerId=...&cols=...&rows=...&cmd=...` directly (a
  dedicated WebSocket, not the shared browser event stream logs use). Admin role required
  (`rbac::require_role` with `Role::Admin`); `terminal.enabled: false` also returns 403.
- Shell selection: with no `cmd`, the agent tries `terminal.default_shells` candidates in order over
  `ContainerExecCreate`/attach (TTY); the first that starts wins. Every candidate failing (missing
  binary, exit 126/127) ends the session with `shell_not_found` and the tried list — this is the
  shell-less/distroless case. Passing `cmd` runs a literal command (split on whitespace, no shell
  wrapping) as a single attempt, recovering a session in a container with no shell at all.
- The probe trace reaches the browser as `tried`, a list of `{path, found}` in probe order, on the
  `started` and `attached` frames and on the `shell_not_found` error frame. Every candidate that
  failed to start is `found: false`; on success the last entry is the winner with `found: true`,
  and candidates after it were never probed, so they are not listed. A custom `cmd` is not probed
  and carries no `tried`. `custom` (true when the session was started with `cmd`) rides on
  `started` and `attached`, so a resumed session can still say whether its shell was auto-detected.
  The agent sends the same trace as `tried` on `terminal.started` and `terminal.end`; an older
  agent omits it. The trace is display metadata only: the `terminal.start` audit record is
  unchanged.
- A session is accepted before it is dispatched: the controller reserves it against the session
  limits and writes `terminal.start` **before** asking the agent to start anything, so a start that
  the node then refuses still has a record of who asked.

#### The session outlives the socket (v0.8)

A session is no longer welded to one browser WebSocket. Closing the runtime panel, switching tabs,
reloading the page or losing the network **detaches**; the PTY on the node keeps running.

- **States**: `starting` → `attached` ⇄ `detached` → `ending` → ended. One session actor task owns
  every transition, so ordering between input, attachment replacement and end is decided at a single
  point.
- **Replay**: each session keeps a **256 KiB in-memory ring** of recent output. On attach the buffer
  is replayed, followed by a resize nudge, after which full-screen programs usually redraw (the ring
  tail cannot restore terminal mode or scrollback). The buffer is memory-only: it is never
  persisted, logged, audited, exported, served over REST, or published on the event bus, and it
  reaches a browser only through an authenticated owner attachment. When output overran the ring,
  the attach frame carries `replayTruncated` and the UI says so.
- **Attach fencing**: exactly one attachment at a time. An attach that names the live attachment as
  `previousAttachmentId` is the same client reconnecting and replaces it silently; any other attach
  needs `takeover=true` ("Resume here"), and the displaced socket is told `superseded`. The session
  remembers the last aborted attachment ID and why, so a retry that names it gets that reason
  (`superseded`, `slow_client`) instead of an attachment — which is what makes takeover loops
  impossible.
- **Ownership** is `(identity source, identity actor)`. Only the owner may attach; any admin may
  see a session and end it. **Caveat**: every local-admin login shares the identity
  `(local_admin, admin)`, so with local-admin auth ownership does not separate two humans. API
  tokens and reverse-proxy identities do.
- **Idle** is measured from the last admitted browser input or attach — output and resize do not
  reset it — and detached time counts. `max_idle: 0` disables it. `max_session_lifetime` is a hard
  deadline regardless of activity.
- **Slow reader**: the controller tracks what a browser has actually acknowledged. A reader that
  falls behind the ring is detached with `slow_client` rather than being served output with a
  silent gap; the session survives and can be resumed.
- **Controller overrun**: if the controller's own routing buffer for a session fills, the frame is
  dropped and the session ends with `controller_overrun` rather than continuing with a gap. The
  agent's socket is never blocked by a terminal session — heartbeats, inventory and other actions
  on the same agent keep flowing while a terminal reader is stuck.
- **Reconnect UX**: a tab that loses its socket while running retries three times (1 s, 2 s, 4 s)
  carrying its session and previous attachment ID, after revalidating `/api/me`; a panel reopen or
  page reload offers a "Session still running — Resume / New session" prompt from `sessionStorage`.
  There is no cross-tab auto-takeover and no list-based auto-discovery.
- **Background tabs**: the server drops an attachment whose socket has sent nothing for 120 s
  (`read_deadline`). A throttled background tab can trip this; the consequence is a detach, not a
  dead PTY, and the tab resumes when it comes back.

#### Ending a session

- **"End session" ends the shell.** Docker does not terminate an exec process when the attachment
  goes away ([moby#9098](https://github.com/moby/moby/issues/9098)), so the agent does it. Its stop
  only records the request and returns; the session's own task tears down at whichever point it has
  reached. Before an exec exists there is nothing to end. Once one exists — a stop that arrived
  while it was being created included — the agent writes end-of-transmission, which a shell at its
  prompt exits on, and inspects the exec after a one-second grace. Whether or not the shell exited,
  a second exec then runs `sh -c` to find every process carrying the session's
  `RUNHOLD_TERM_SESSION` marker in its environment and sends it `SIGHUP`, which reaches a background
  job the shell left behind. If the shell had not exited, it inspects once more. The marker is how
  the processes are found because the PID an exec inspect reports is the host's. The teardown has a
  four-second budget, and the agent's end can take five seconds with the final inspect, inside the
  controller's ten-second wait for `terminal.end`; a stop that lands while the exec is still being
  negotiated waits for that first, so its end can arrive after the controller has recorded
  `unknown`. An agent
  that is shutting down waits up to six seconds for its sessions' teardowns before it exits.
- `terminal.end` says what became of the process, and the `terminal.end` audit record keeps it as
  `processOutcome`: `exited` (an inspect saw it stop, with the exit code when one was reported),
  `running` (still running at the final inspect), `not_started` (no shell was found, or the stop
  came before one started) or `unknown` (an inspect failed, the budget ran out, the agent never
  answered, or the agent predates the field). A missing exit code alone proves nothing. An image
  with no `sh` — a distroless one — cannot be signaled: the agent logs it, and a program still
  running in the foreground is then recorded as `running`.
- `terminal.end` records `agentReportedStopped: true` only when the agent's own
  `terminal.end{reason: stopped}` was observed. Enqueueing the stop proves it was sent, not that it
  arrived, so the two facts are recorded separately.
- Ends the controller decides — `ended_by_operator`, `idle_timeout`, `lifetime_exceeded`,
  `start_timeout`, `controller_overrun`, `controller_shutdown` — all go through `ending`, so the
  agent is always asked to detach before the controller forgets the session.
- **Agent drop** ends the session (`agent_disconnected`): the PTY lives on the node, and a
  reconnecting agent has no way to hand it back. **Controller shutdown** ends every live session
  the same way, within a bounded shutdown budget, and drains the audit records before exiting.
- `DELETE /api/terminal/sessions/{id}` is the operator action; `GET /api/terminal/sessions` lists
  the live ones (Settings → Terminal policy). Both are admin-only.

#### Audit contract

Every record is `TargetType: container` and carries session metadata only — never PTY contents.

| Action | When | Written |
| --- | --- | --- |
| `terminal.start` | the controller accepted a session, before dispatch | synchronously, fail-closed |
| `terminal.attach` | a browser attached or replaced an attachment | synchronously, fail-closed |
| `terminal.detach` | an attachment went away (`client_disconnected`, `read_deadline`, `slow_client`) | audit worker, retried |
| `terminal.end_requested` | `DELETE` accepted, actor is the caller (not the owner) | synchronously, fail-closed |
| `terminal.end` | every end, with reason and `agentReportedStopped` | audit worker, retried, drained at shutdown |

The split is deliberate: a user-driven record is written before the state change becomes final and
its failure fails the operation, while an automatic record must never block the session actor —
so it goes through a bounded, retrying worker that drops nothing and is drained at shutdown.

#### Configuration

- Enforced: `enabled`, `default_shells`, `max_idle`, `max_session_lifetime`, `max_sessions`,
  `max_sessions_per_owner`, `max_sessions_per_agent`.
- Still accepted but **not** enforced: `require_reauth` and `record_metadata`, which belong to the
  separate configurable-terminal-security-policy work (roadmap §16.8, third bullet). Both default
  to `false`; a controller with terminals enabled warns at startup and names whichever an
  operator turned on: the settings load and validate like any other, and the warning is what
  keeps a deployment from assuming a re-authentication step or a metadata record that nothing
  performs. See [Configuration §13.1](../configuration.md#131-config-file-first).

### 7.7.1 Resumable Terminal Sessions

A transient browser or network disconnect does not kill useful work: the session detaches and can
be resumed.

| Feature | Behaviour |
| --- | --- |
| Configurable idle timeout | `terminal.max_idle`, measured from the last input or attach; `0` disables it. |
| Reconnect support | The browser re-attaches to the running PTY and is replayed the last 256 KiB of output. |
| Session ownership | Only the identity that started a session may attach to it; any admin may see and end one. |
| Explicit end button | In the terminal session bar and per row in Settings → Terminal policy; ends the Runhold session and its shell. |
| Audit record | `terminal.start`, `terminal.attach`, `terminal.detach`, `terminal.end_requested`, `terminal.end`. |
| Shell detection | Configured candidates are tried in order, with a clear `shell_not_found` error and a custom-command fallback. |

Terminal contents are not recorded: command output can contain secrets, so the replay buffer stays
in memory and the audit trail carries metadata only.

## Related

- [Security model](../security.md)
- [Auditability](../security.md#56-auditability)
- [Distroless images](../edge-cases.md#155-distroless-images-and-terminal-access)
