# Panels and Overlays

[Feature index](../README.md) / [UI](README.md) / Panels and Overlays

> **Canonical UI:** [`ui_kits/console/index.html`](../../design_system/ui_kits/console/index.html) → open Logs or Terminal from any workload; press
`Ctrl+K` for the command palette.
> Implemented in [`ui_kits/console/Overlays.jsx`](../../design_system/ui_kits/console/Overlays.jsx) —
> `<LogsDrawer>`, `<ConfirmModal>`, `<CommandPalette>`, `<Toasts>`.
>
> **Visual contracts:**
> preflight modal → [`components/layout.md`](../../design_system/components/layout.md#dangerous-action-preflight),
> states → [`components/states.md`](../../design_system/components/states.md),
> layout → [`components/layout.md`](../../design_system/components/layout.md).

---

Logs, terminal, and inspect should not feel like separate products. They should open from workload or container context as panels and overlays
that preserve the surrounding view.

## Contextual Availability

Logs and terminal must be available from every place a resource appears — list rows, detail headers, and the command palette. They must never
require navigating to an unrelated page. This is the rule that justifies the panel/overlay surfaces below.

When the controller is unreachable or an agent is offline, panels must render the relevant error state rather than silently failing. See
[Error, empty, and loading states — Connection lost and Agent offline](error-empty-loading-states.md#error) for the canonical rendering requirements.

## Progressive Panel States

Panels should escalate from inline to expanded to full-screen so the user can choose how much room they want without losing context.

```text
inline panel  →  expanded panel  →  full screen
```

`F` toggles between expanded and full-screen — see
[Keyboard shortcuts](keyboard-shortcuts.md#pane-control).

The user should never lose the originating context when opening logs or terminal — the originating workload/container is still represented in a
breadcrumb or header at the top of the panel.

## Side Drawer

Good for quick inspection:

```text
[Logs] opens the runtime drawer on the Logs tab
[Terminal] opens the runtime drawer on the Terminal tab
[Inspect] opens the runtime drawer on the Inspect tab
```

The runtime drawer is a single right-side surface shared by logs, terminal, and inspect. The open action chooses the initial tab; switching tabs
must not lose the current workload/container context shown in the header.

Header contract:

- Leading icon reflects the active tab.
- Title shows the workload or container name.
- Subtitle shows the current image ref or equivalent runtime identifier when available.
- Tabs are always visible: `Logs`, `Terminal`, `Inspect`.
- A full-screen toggle expands the drawer to the full viewport width.
- `Esc` exits full-screen first, then closes the drawer on the next press.

On tablet (< 1024 px) the drawer becomes a full-height sheet that slides over the detail; on mobile (< 768 px) it is a full-screen sheet — see
[Viewports](viewports.md#workbench).

### Current Implementation Note

All three tabs of the unified runtime drawer are live.

- **Logs** is fully implemented: live tail, range picker, line cap, timestamps, wrap.
- **Inspect** is fully implemented for workloads, containers, nodes, and tasks.
- **Terminal** shipped in v0.3 (`web/src/components/TerminalSession.vue`, `internal/terminal/`): a real xterm.js session over
  `/api/stream/terminal`, admin-gated, with shell-candidate probing and a custom-command fallback for shell-less and distroless images. v0.8 made
  the session outlive the socket: closing the drawer detaches, reopening offers Resume, idle timeout and session ownership are enforced, and the
  session bar carries an End session action — see [Terminal observability](../observability/terminal.md).

## Runtime Drawer Tabs

### Logs Tab

The Logs tab is the shared surface for service-aggregated, task-scoped, and container-scoped log viewing.

Toolbar contents:

- **Source selector** — when multiple replicas/tasks exist, choose the task or container whose stream should be shown. For single-instance targets,
  omit the selector.
- **Search / filter input** — client-side text filter over the currently loaded lines.
- **Live tail toggle** — when enabled, append incoming lines and keep the viewport pinned to the bottom unless the operator intentionally scrolls
  away.
- **Time range selector** — the Runhold `RangePicker` component with presets `15m`, `1h`, `6h`, `24h`, and `7d`. It owns draft / apply / cancel
  validation, custom ranges, and the committed label shown in the stream header.
- **Line cap selector** — retrieval cap such as `100`, `500`, `1000`, `5000`, or `all available`.
- **Display options menu** — timestamp visibility toggle, wrap-lines toggle, and download action.

Function contract:

- Opening the tab creates a stream with `POST /api/containers/{id}/logs` or `POST /api/services/{id}/logs`.
- The UI subscribes to `logs.chunk` and `logs.end` events on the browser event stream.
- Closing the drawer or leaving the tab should stop the stream with `DELETE /api/streams/{streamId}`.
- Timestamps must be preserved when available from the backend.
- When the Docker logging driver does not support readable logs, the tab must render a clear unsupported-driver state instead of an empty viewer.
- Historical retrieval controls must not imply the backend can always return the full history; rotation and driver limits still apply.

### Terminal Tab

The Terminal tab is the privileged runtime shell surface for containers and task-backed workloads.

Toolbar contents:

- **Target selector** — choose the task/container when more than one instance exists.
- **Shell / command selector** — preferred shell candidates such as `/bin/sh`, `/bin/bash`, `/busybox/sh`, plus a custom command entry point.
- **Session status** — a pill in the session bar reading live, reconnecting, detached or closed, beside the idle-timeout line ("idle timeout 30m ·
  resumable", or "no idle timeout") and the audit disclosure.
- **End session action** — a danger action in the session bar, behind a confirm that states what it does: Runhold stops managing the session and
  asks the node agent to detach. It is not process termination — a shell exits on end-of-input, a foreground program may keep running — and
  declared configuration is untouched.
- **Resume prompts** — reopening the drawer on a container with a remembered session offers "Resume" or "New session"; a session attached in
  another tab offers "Resume here", which takes the attachment over and leaves the other tab told why it lost it.
- **Full-screen toggle** — same drawer-level expansion behavior used by the other tabs.

Function contract:

- Terminal is an admin-gated feature. Shipped in v0.3.
- It must support resize, keepalive, and clear no-shell / distroless error handling.
- Browser-to-agent direct terminal access is not allowed; the controller remains in the path.
- Session start/end must create audit records — `terminal.start`, `terminal.attach`, `terminal.detach`, `terminal.end_requested` and
  `terminal.end`, none of which carry PTY contents.
- Closing the drawer detaches; it does not end the session. Live sessions are listed in Settings → Terminal policy, where any admin can end one.
- Terminal contents must not be logged, stored, or exported by default.

### Inspect Tab

Toolbar contents:

- **Inspect target label** — identifies whether the JSON represents the workload/service or container object.
- **Pretty / Raw toggle** — switches between formatted and compact JSON rendering.
- **Copy JSON** — copies the currently visible payload.

Function contract:

- The tab loads JSON via the existing inspect endpoints for workloads/services and containers.
- Loading, error, and empty states must render inline inside the tab body.
- Pretty mode should use syntax-aware token colouring when practical.

## Full-Screen Workspace

Best for serious log or terminal work:

```text
Open logs -> embedded panel
Expand -> full screen logs view
```

Full-screen workspaces still preserve the originating breadcrumb, so `Esc` returns the user to the source detail with their focus restored — see
[Accessibility](accessibility.md#focus-management).

## Related

- [Logs observability](../observability/logs.md)
- [Terminal observability](../observability/terminal.md)
- [Actions and edge cases](actions-and-edge-cases.md)
- [Error, empty, and loading states](error-empty-loading-states.md)
- [Keyboard shortcuts](keyboard-shortcuts.md)
- [Viewports](viewports.md)
- [Accessibility](accessibility.md)
- [Layout visual contracts](../../design_system/components/layout.md)
