# Panels and Overlays

[Feature index](../README.md) / [UI](README.md) / Panels and Overlays

> **Visual contracts:** preflight modal →
> [`visual/layout.md`](visual/layout.md#alert-dialogs), states →
> [`visual/states.md`](visual/states.md), layout →
> [`visual/layout.md`](visual/layout.md).

---

Logs, terminal, and inspect should not feel like separate products. They should open from workload
or container context as panels and overlays that preserve the surrounding view.

## Contextual Availability

Logs and terminal must be available from every place a resource appears — list rows, detail headers,
and the command palette. They must never require navigating to an unrelated page. This is the rule
that justifies the panel/overlay surfaces below.

When the controller is unreachable or an agent is offline, panels must render the relevant error
state rather than silently failing. See [Error, empty, and loading states — Connection lost and
Agent offline](error-empty-loading-states.md#error) for the canonical rendering requirements.

## Progressive Panel States

The panel escalates by size, and the operator chooses how much room they want without losing
context:

```text
docked panel (default height)  →  dragged taller  →  full screen
```

`F` toggles between the docked panel and full screen; `Esc` steps back down the same ladder — see
[Keyboard shortcuts](keyboard-shortcuts.md#pane-control).

The user should never lose the originating context when opening logs or terminal — the originating
workload/container is still represented in a breadcrumb or header at the top of the panel, and with
the panel docked the originating page is still on screen above it.

## Runtime Panel (bottom dock)

One surface, docked at the bottom, shared by logs, terminal, inspect and resource consumers:

```text
[Logs] opens the runtime panel on the Logs tab
[Terminal] opens the runtime panel on the Terminal tab
[Inspect] opens the runtime panel on the Inspect tab
```

The open action chooses the initial tab; switching tabs must not lose the current workload/container
context shown in the header.

### Placement and push semantics

- The panel docks to the **bottom of the workspace** — inside the content column, **below the top
  bar and any banners**, never over them.
- It **pushes** the page rather than covering it: the page above shrinks vertically, keeps its
  **full width**, and stays **interactive and scrollable**. An operator can read a log line and
  click a row on the same screen.
- Therefore **no scrim and no blur**, and the panel is not `aria-modal`. It is a non-modal
  `complementary` region (see [Accessibility](accessibility.md#aria-roles)); the page keeps its own
  scroll position.
- The page scrolls above the panel just as it does with the panel closed: the top bar sticks to the
  top, a detail page's sticky band covers it, and banners scroll away with the page. Opening or
  closing the panel keeps the page where it was scrolled, and a page scrolled to its end stays at its
  end. When closing returns focus to a control that is off screen or under a sticky bar, the page
  scrolls to it. While a top bar control has
  keyboard focus, or its popover open, the top bar shows above the band. The top bar's **Refresh**
  button is hidden while a panel is open — logs, terminal and inspect own their own streaming refresh
  (see [Navigation](navigation.md#top-bar)).

### Resize

| Rule | Value |
| --- | --- |
| Default height | **380 px** |
| Minimum panel height | **200 px** |
| Minimum page height above the panel | **240 px** |
| Maximum panel height | workspace height − 240 px |
| Reset | double-click the top edge (or `Home` with the edge focused) → back to 380 px |
| Memory | the last height is remembered for the session and reused on the next open |

- The top edge is a drag handle (`row-resize`), and a focusable `separator`: `↑` / `↓` resize in 24
  px steps, `Home` resets. The height is never printed in the header — the drag is direct
  manipulation and the panel itself is the read-out.
- The workspace height is the window's height below the top bar. Clamping is continuous: a window
  resize re-clamps the panel immediately.

### Automatic full screen

A split only exists when the workspace can seat the 200 px minimum panel **and** 240 px of usable
page — **440 px** of workspace height. Below that there is nothing to split, so:

- the panel goes **full screen automatically** (fixed to the viewport),
- the full-screen toggle is **disabled with a reason** ("Not enough height to show the page and the
  panel together — a split needs 440px"),
- the header carries the same reason inline (`full screen · window too short to split`),
- `Esc` closes the panel outright, because there is no docked state to return to.

On a **smartphone (≤ 768 px)** the panel is **always** full screen, with the reason
`full screen · small screen`. Both rules are evaluated live, so rotating a tablet or dragging a
window shorter switches the panel without reopening it.

### Header contract

- Leading icon reflects the active tab (dropped below a 440 px panel width).
- Title shows the workload, container, node or resource name — truncates with an ellipsis, full
  value in `title`.
- Sub-line shows the image ref or the resource kind/driver — truncates, then hides below a 560 px
  panel width.
- Tabs sit on the right and are always visible; the controls cluster (full-screen toggle, close) is
  never pushed off the edge. Under pressure the auto-full-screen reason shortens to its icon (< 680
  px) before anything else gives, and drops out below a 440 px panel width, where it remains the
  toggle's accessible description. The header is one row at every width, a phone's included:
  nothing wraps Close onto a row of its own.
- `Esc` exits full screen first, then closes the panel on the next press. `F` toggles full screen.
- Opening the panel moves focus to it; closing returns focus to the originating control.

### Screens that use it

Every drawer-style surface in the product is this one component, with the same placement, resize and
full-screen rules:

| Screen | Tabs |
| --- | --- |
| Workload Detail / Workloads rows | `Logs` · `Terminal` · `Inspect` |
| Container Detail / Containers rows | `Logs` · `Terminal` · `Inspect`, scoped to the one container |
| Resources (all five tabs) | `Consumers` · `Inspect` |
| Node Detail / Nodes cards | `Agent logs` · `Inspect` (a node has no container to attach to, so there is no Terminal tab) |

### Current Implementation Note

All three tabs of the unified runtime panel are live.

- **Logs** is fully implemented: live tail, range picker, line cap, timestamps, wrap.
- **Inspect** is fully implemented for workloads, containers, nodes, and tasks.
- **Terminal** shipped in v0.3 (`web/src/components/TerminalSession.vue`,
  `crates/runhold-controller/src/terminal/`): a real xterm.js session over `/api/stream/terminal`,
  admin-gated, with shell-candidate probing and a custom-command fallback for shell-less and
  distroless images. v0.8 made the session outlive the socket: closing the panel detaches, reopening
  offers Resume, idle timeout and session ownership are enforced, and the session bar carries an End
  session action — see [Terminal observability](../observability/terminal.md). Reopening a service's
  terminal with several running tasks returns to the task holding the operator's resumable session,
  so Resume is offered without picking it again; with none, the operator picks one.

## Runtime Panel Tabs

### Logs Tab

The Logs tab is the shared surface for service-aggregated, task-scoped, and container-scoped log
viewing.

Toolbar contents:

- **Source selector** — when multiple replicas/tasks exist, choose the task or container whose
  stream should be shown. For single-instance targets, omit the selector. The first option, and the
  default, is "All tasks", which streams the service aggregate; picking a task streams that task's
  container. The aggregate interleaves the chunks of every task, so the lines are merged into one
  timeline by their timestamps as they arrive: lines with the same timestamp keep the order they
  arrived in, a line without one stays where it arrived, and the line cap keeps the newest lines by
  time. The list is the service's containers in inventory, exited ones included, running ones
  first — a task whose container was pruned has no logs to read and is not listed. While the list
  loads the selector holds only "All tasks", disabled; when it cannot be loaded, the selector's slot
  says "Task list unavailable" with a Retry, and the aggregated stream keeps running. A task is
  named by its container name with the task ID cut to 12 characters, and a global task's node ID
  replaced by the host's name.
- **Search / filter input** — client-side text filter over the currently loaded lines.
- **Live tail toggle** — when enabled, add incoming lines at the live edge and keep the viewport
  pinned to that edge unless the operator intentionally scrolls away. The live edge is the bottom
  when the lines run oldest first, and the top when they run newest first. Scrolling back to the
  edge pins it again. Under a relative preset the stream keeps following past the moment it started:
  it reads from that long ago and has no end. A bounded window — a custom range with a fixed end, or
  any range with Live tail off — ends by itself once it has delivered that window.
- **Sort order toggle** — directly after Live tail, a ghost icon button that flips the lines between
  oldest first (the default) and newest first. Its icon and label name the current order and the one
  a click switches to. The order is display-only: flipping it reverses the lines already loaded and
  does not restart the stream, so the line cap still keeps the newest N lines whichever way they are
  shown. Flipping the order jumps the viewport to the new live edge. The order is kept for the
  browser session and survives closing and reopening the panel.
- **Time range selector** — the Runhold `RangePicker` component with presets `15m`, `1h`, `6h`,
  `24h`, and `7d`. It owns draft / apply / cancel validation, custom ranges, and the committed label
  shown in the stream header. A preset stays relative: every stream start (a restart from the line
  cap, the Live tail toggle or the source selector included) resolves it again against the current
  time, so it never asks for a window that ended in the past. A custom window keeps its two fixed
  ends, even while live.
- **Timezone badge** — `UTC`, beside the time range selector: stream timestamps are the engine's, in
  UTC. An agent's own logs have no range selector and no badge.
- **Line cap selector** — retrieval cap such as `100`, `500`, `1000`, `5000`, or `all available`.
- **Display options menu** — timestamp visibility toggle, wrap-lines toggle, and download action.

Function contract:

- Opening the tab creates a stream with `POST /api/containers/{id}/logs` or
  `POST /api/services/{id}/logs`.
- The UI subscribes to `logs.chunk` and `logs.end` events on the browser event stream.
- Closing the panel or leaving the tab should stop the stream with `DELETE /api/streams/{streamId}`.
- Timestamps must be preserved when available from the backend.
- A line reads `<timestamp> [<stream>] <text>`, with the timestamp shown only while timestamps are
  on. For a service target each line starts with the task that wrote it, as `docker service logs`
  shows it: `<service>.<slot>@<node> | <timestamp> [<stream>] <text>`. A task with no slot (a global
  service's) is named by the first 12 characters of its task ID instead. Search and download use
  exactly this text, and a search match is marked wherever it falls, the prefix included.
- `<text>` is the line with its escape sequences removed. Its ANSI colour and style are shown (see
  [Logs](../observability/logs.md)), and search and download use that text.
- The stream header names the target as the operator knows it, the container or service name (or
  the picked task), never its ID, and ends with the order the lines are shown in: `· oldest first`
  or `· newest first`.
- A retrieval that may have stopped short says how many lines it kept: "Showing the last 1000 lines
  retrieved from the engine — choose “All available” or a wider time range to see more."
- When the Docker logging driver does not support readable logs, or a service has no container to
  read, the tab must render a clear unsupported state instead of an empty viewer. When lines arrived
  before the stream was refused, they stay, and the reason appears at the live edge: below them when
  oldest first, above them when newest first. The line that says a stream has ended sits at the live
  edge in the same way. A stream that ends before any line arrived says that it ended without any
  lines, never that it is still waiting for them.
- Download writes the lines in the order they are shown, to a file named after the same name the
  header shows, made safe for a filename (`media-web-1-logs.txt`).
- Historical retrieval controls must not imply the backend can always return the full history;
  rotation and driver limits still apply.

### Terminal Tab

The Terminal tab is the privileged runtime shell surface for containers and task-backed workloads.

Toolbar contents:

- **Target selector** — choose the task/container when more than one instance exists. A task reads
  `<service>.<slot> on <host>`, and a global service's task, which has no slot, `<service> on
  <host>`. The host falls back to the short node ID only while the node is not yet known, and a task
  with no node at all to `<service>.<slot>`, or the short task ID in place of a missing slot.
- **Attached shell** — a read-out, not a picker: the agent probes the terminal policy's candidates
  in order and attaches the first one that exists, and the bar says which and how. A custom command
  is an explicit override that starts a **new** session; it never swaps the command under a live
  one.
- **Session status** — a pill in the session bar reading live, reconnecting, detached or closed,
  beside the idle-timeout line ("idle timeout 30m · resumable", or "no idle timeout") and the audit
  disclosure. The timeout is remembered with the session, so a resumed one states it before the
  server re-attaches. While it is unknown (a session that never started, or a failed start), and
  once the session is gone (ended, or forgotten by the server), the line is left out rather than
  reading "no idle timeout" or offering a resume there is no session for.
- **End session action** — a danger action in the session bar, behind a confirm that states what it
  does: Runhold ends the session and its shell. The node agent sends end-of-input, then a hangup to
  whatever the session still runs. An image with no `sh` cannot be sent the hangup, so a program
  there may keep running; the audit record says which happened. Declared configuration is
  untouched.
- **Resume prompts** — reopening the panel on a container with a remembered session offers "Resume"
  or "New session"; a session attached in another tab offers "Resume here", which takes the
  attachment over and leaves the other tab told why it lost it.
- **Full-screen toggle** — same panel-level expansion behavior used by the other tabs.

Function contract:

- Terminal is an admin-gated feature. Shipped in v0.3.
- It must support resize, keepalive, and clear no-shell / distroless error handling.
- Browser-to-agent direct terminal access is not allowed; the controller remains in the path.
- Session start/end must create audit records — `terminal.start`, `terminal.attach`,
  `terminal.detach`, `terminal.end_requested` and `terminal.end`, none of which carry PTY contents.
- Closing the panel detaches; it does not end the session. Live sessions are listed in Settings →
  Terminal policy, where any admin can end one.
- Terminal contents must not be logged, stored, or exported by default.

### Inspect Tab

Toolbar contents:

- **Inspect target label** — identifies whether the JSON represents the workload/service or
  container object.
- **Pretty / Raw toggle** — switches between formatted and compact JSON rendering.
- **Copy JSON** — copies the currently visible payload.

Function contract:

- The tab loads JSON via the existing inspect endpoints for workloads/services and containers.
- The document is the daemon's, redacted by the controller before it leaves: every `Env` entry
  reads `NAME=[redacted]`, and every log-driver option keeps its key but reads `[redacted]` unless
  the key is a known setting (`max-size`, `max-file`, `compress`, `mode`, `max-buffer-size`, `tag`,
  `labels`, `env` and their `-regex` forms), so an unknown driver's options are hidden by default.
  The marker is a fixed string, never a hash, and the panel shows it as it comes. Redacting
  rebuilds the document, so its keys arrive sorted rather than in the daemon's order. Volume and
  mount driver options are not redacted.
- Loading, error, and empty states must render inline inside the tab body.
- Pretty mode should use syntax-aware token colouring when practical.

## Full-Screen Workspace

Best for serious log or terminal work:

```text
Open logs -> docked panel
Expand -> full screen logs view
```

Full screen covers the viewport, including the sidebar. It still preserves the originating
breadcrumb in the panel header, and `Esc` returns the user to the docked panel and then to the
source detail with their focus restored — see [Accessibility](accessibility.md#focus-management).
When full screen was entered automatically (workspace too short, or a phone) there is no docked
state to return to and `Esc` closes the panel in one press.

## Related

- [Logs observability](../observability/logs.md)
- [Terminal observability](../observability/terminal.md)
- [Actions and edge cases](actions-and-edge-cases.md)
- [Error, empty, and loading states](error-empty-loading-states.md)
- [Keyboard shortcuts](keyboard-shortcuts.md)
- [Viewports](viewports.md)
- [Accessibility](accessibility.md)
- [Layout visual contracts](visual/layout.md)
