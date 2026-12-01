# Navigation and Layout

[Feature index](../README.md) / [UI](README.md) / Navigation and Layout

> **Canonical UI:** [`ui_kits/console/index.html`](../../design_system/ui_kits/console/index.html) —
> open the prototype, navigate the sidebar.
>
> **Visual contracts:** app shell →
> [`visual/layout.md`](visual/layout.md), badges →
> [`visual/badges.md`](visual/badges.md).

---

## Main Navigation

Keep the primary navigation small:

```text
Dashboard
Workloads
Containers
Resources
Nodes
Maintenance
Activity
Settings
```

Documentation is never a navigation item; an empty state's link may lead to it.

The most important page should be **Workloads**, not Containers, because users normally think in
terms of applications like `traefik`, `prometheus`, `qbittorrent`, `jellyfin`, and `grafana`, not
individual task container IDs.

### Attention-count badges

Sidebar items may carry a small numeric badge that surfaces the number of items on that page that
currently need operator attention. The badge is exception-first, not inventory: it counts problems
and opportunities, never totals.

Eligible items and what each badge counts:

| Sidebar item | Counts |
| --- | --- |
| Dashboard | The `total` from `GET /api/problems` — the same projection the dashboard's **Problems** section renders, so the badge and the list can never disagree (services short of replicas, with failed tasks or rolling back, unhealthy or restarting containers, agents offline, image-refresh failures, registry auth/check failures, prune failures, nodes with disk pressure). |
| Workloads | Workloads whose status would land them in the **Needs attention** filter on the Workloads list. |
| Maintenance | Scheduled jobs whose last run failed or was skipped due to an error condition. |
| Activity | Never. Activity is a log, not an exception surface. |
| Containers / Resources / Nodes / Settings | Never. These are inventories or configuration surfaces. |

Rules:

- The badge is hidden when the count is zero. Do not render a `0` badge.
- The badge uses the `status.warning` token by default. Promote to `status.error` if any counted
  item is itself at error severity (for example, a failed task on the Dashboard).
- The badge is purely informational; clicking the sidebar item navigates to the page as normal,
  where the operator sees the underlying rows.
- The number reflects live state, refreshed on the same cadence as the page it represents. It must
  agree with the count rendered inside that page when the user lands there.
- The accessible name of the sidebar link includes the count (for example,
  `Dashboard, 4 items need attention`) so screen readers do not read the badge as a bare number. The
  badge element itself is `aria-hidden`, or the number would be announced twice.

Implemented in `web/src/layouts/Sidebar.vue`. Where each count comes from:

| Badge | Source |
| --- | --- |
| Dashboard | `useProblems()` — the same projection the dashboard's Problems section renders, so the two cannot disagree. Error severity when any problem is one. |
| Workloads | `counts.needsAttention` from `GET /api/workloads`, the server's count over the whole matching set. The list is paginated, so a count taken from a loaded page would understate the chip the operator lands on. Any count above zero is error severity: the chip counts failed workloads and active rollbacks, both of which the console treats as errors everywhere else. |
| Maintenance | `useMaintenanceAttention()` — jobs whose last run failed or was partial. Error severity when a counted run failed. A skipped run is never counted: the only run-level skip the controller writes is a lock conflict, the scheduler declining to start a job that is already running, and nothing in the jobs list distinguishes any other kind. |

## Global Layout

The shell is a two-column CSS grid: a **236px fixed sidebar** and the main content column. Layout
and responsive reflow:
[`docs/features/ui/visual/layout.md`](visual/layout.md).

Prototype implementation:
[`ui_kits/console/Shell.jsx`](../../design_system/ui_kits/console/Shell.jsx).

Sidebar contents (top to bottom):

- Logo and wordmark.
- Vertical nav list (8 items: Dashboard through Settings).
- Keyboard shortcut hint pinned at the bottom.

The topbar spans the full content column. Page content scrolls inside `.content` with **24px
padding** on all sides.

Inside pages, avoid excessive tabs. Prefer cards, sections, drawers, and split panes.

## List State in the URL

The list pages — Workloads, Containers, Nodes, Resources and Activity — keep their search, filters
and sort in the URL query, with every control at its default omitted. Browser Back, a reload and a
shared link therefore restore the list as it was. A filter edit replaces the current history entry
rather than adding one, so Back leaves the list instead of stepping through its edits. On Resources
the tab stays part of the path, and switching tabs starts the new tab unfiltered. A value a control
cannot take — a sort key no column has, a role no node can have — is dropped from the URL as the
page opens, and the control shows its default, so a mistyped link is not passed on as it was.

A link to a list — the sidebar, a keyboard shortcut, the inventory strip, the command palette, a
toast's action — opens it as the link names it, even when it is the page already showing: the
sidebar link resets the list to its defaults, and a toast's **View in activity** re-scopes an
Activity page that is already open. A link to the page already showing keeps the scroll position,
and when it names exactly the URL already showing it adds no history entry, so the next Back leaves
the list.

A detail page's **Back** — on Workload, Container and Node Detail — and the redirect after removing
the workload or container it showed return to the list as it was left, search, filters, sort and
scroll position included, also after the detail page was reloaded. When the detail page was not
opened from that list (a shared link, another detail page), Back opens the list as it was last left
in this session, or the bare list when it was not visited. **View containers on this node** is a
link that names its list, not a Back: it opens Containers scoped to the node.

**Stated exception.** Browsers rate-limit history writes. A search typed in the last ~0.4 s before
leaving with the **browser's** Back button, or edits made past ~40 in 30 s, may be missing from the
URL the list is restored from. Leaving through a link or a card is not affected.

## Tab Title

The browser tab reads `<Page> — Runhold`, where the page is its sidebar label (Not found reads its
own heading). A detail page adds the object it shows once its name has loaded:
`<object> · <Page> — Runhold`, such as `api · Workloads — Runhold`. A detail page whose object is
gone, or still loading, keeps the page title alone. The format is translated with the rest of the
console.

## Viewports

The layout described above is the desktop default. On smaller screens the sidebar collapses to an
icon rail (≤ 1024 px) or hides behind a hamburger button (≤ 768 px), and panels and tables reflow
accordingly. See [Viewports and responsive design](viewports.md) for the full breakpoint table and
the degradation rules.

## Top Bar

The topbar holds exactly five elements:

- **Controller health indicator** — the only connectivity signal in the topbar. Reflects controller
  status (connected / degraded / sign-in required / unreachable), with `degraded` and
  `sign-in required` on warn tokens: the controller is answering while something behind it is not,
  or answering and asking who the console is, and neither is an outage nor must be painted like
  one. As of v0.7 it is a dialog trigger (`aria-haspopup="dialog"`, `aria-expanded`,
  Esc closes and returns focus) opening the controller diagnostics popover, which states the facts
  the indicator is derived from: **Controller readiness** (database, version, uptime, audit sinks),
  **Event stream** (state, last heartbeat, retry countdown while backing off), **Cached data** (the
  same freshness the refresh tooltip shows, from one computation), **Agents** (counts only, plus a
  separate line for revoked agents when there are any — they have left the fleet the other numbers
  describe, and without that line the total would simply shrink on a revocation with nothing saying
  where the host went) and **Last image scan** (its run status in the console's words, and how long
  ago it finished). An empty audit sink list reads "database only (no external sinks)": the audit
  log is always in the database, and only the external copies are optional. The popover renders
  the controller probe's last answer (polled every 60 s while healthy, 10 s while suspect). Opening
  the popover, a manual refresh and an `agent.status_changed` or `agent.revoked` stream event each
  re-probe immediately, so its counts never trail the Dashboard by a poll interval. It never
  restates which agent is offline: that is the Nodes page's answer, and a second list here would go
  stale on its own and disagree with it.

  A failed request moves the indicator by what the response says about the controller, decided in
  one place for every request:

  - **No response at all** (a refused socket, DNS, a probe timeout): unreachable.
  - **A 401, or a redirect to a sign-in page:** the controller answered and the console needs a
    sign-in; not degraded, and the console enters the sign-in required state below.
  - **Any other 4xx** (a missing workload, a conflict, a role that may not act): the controller
    answered; not degraded.
  - **A 5xx whose error envelope says `internal_error`:** the controller's own failure; degraded.
  - **A 5xx with any other envelope code**, including codes this console does not know: trouble
    beyond the controller (no agent, an agent that refused, a dispatch that timed out), which the
    agent banner and the failing action report; not degraded.
  - **A 5xx with no envelope** (a reverse proxy's 502/503/504, a plain-text error): degraded, and
    not proof that the controller answered, so it never ends an unreachable verdict.

  The health probe adds its own rules: a probe that got no status answer because of a 4xx
  other than 401, or of a 5xx with an envelope code other than `internal_error`, leaves the console
  degraded, and one that got a 5xx with no envelope marks the controller unreachable.

  **First load.** A page that has not opened its event stream yet has lost nothing, so the stream
  does not degrade the indicator, or raise the "live updates paused" banner, until its first
  connect attempt fails or 3 s pass without a connect. Once the stream has connected, any later
  drop degrades at once.

  **Sign-in required.** It ranks below unreachable and above degraded. While it holds, the page
  area shows a sign-in state instead of the page, the sidebar hides its attention badges, and the
  copy follows the scheme that challenged: HTTP Basic offers **Sign in**, which brings the
  browser's own prompt back; a reverse proxy says to sign in through the proxy and that the page
  reconnects by itself; an `api_tokens` controller says the console cannot sign in at all (D-4).
  Entering it closes the runtime panel (which detaches a terminal without ending its shell and stops
  a log stream), closes the command palette and suspends the event stream, and none of them can be
  reopened until it ends. No ordinary success ends it, because a 200 says the controller answered,
  not who for: any success — the health probe's included, which keeps polling every 10 s — asks
  `/api/me` instead. Once `/api/me` answers, the console takes that identity and role, drops every
  cached query fetched under the old one, and only then leaves the state and reconnects the event
  stream; nothing that was open is reopened. A 401 there keeps the state, and any other failure is
  read by the rules above, never as signed out. While the state holds the console is signed in as
  nobody: the account chip and its popover say **Not signed in**, with no name, role or mode, and
  no admin action is offered. The sign-in state's title is the page's heading, and its copy never
  speaks of a session, since a first visit has none.

  **Changed identity.** A `403` with code `forbidden` may mean the identity changed underneath the
  console — a proxy now forwarding another user, a role taken away — so it asks `/api/me` once
  (concurrent refusals share the request). When the subject, the role or the auth source differs,
  the console takes the new identity and drops every cached query; when none does, nothing
  changes. The refused action's toast says why in the console's words, "Admin role required: your
  role cannot make this change.", never the API's message. A `403 csrf_header_required` is the
  console's own request at fault and asks nothing, and neither kind of 403 enters or leaves the
  sign-in state. There is no re-check on focus or on
  a timer, so a swap to another identity with the same role and source and nothing refused goes
  unnoticed until a refusal or a reload.
- **Search / command palette trigger** — a combined input that opens both global search and the
  command palette. See [Command palette and search](command-search.md).
- **Manual refresh** — `refresh-cw` icon button placed before the theme toggle. Triggers an
  operator-initiated read-only re-sync of the cached controller state — never mutates declared or
  IaC intent. Disabled when the controller is unreachable or a refresh is already in flight. The
  tooltip shows the freshness of the last successful pull (`updated just now / Nm ago / Nh ago`).
  Hidden on the Settings screen (nothing to re-sync there) and while the logs / terminal / inspect
  panel is open (that panel owns its own streaming refresh).
- **Quick theme cycle** — icon button before the user chip. Cycles `System → Light → Dark → System`
  over the same persisted preference controlled by `Settings → Appearance`; the full labelled
  selector remains in Settings.
- **User chip** — current user name and role. It opens an account popover with the name, the role
  and the authentication mode that produced the identity (`source` from `GET /api/me`), plus a link
  to **Settings → Authentication** for admins. There is no sign-out: the session belongs to the
  authentication mode (a reverse proxy, the browser's credentials), not to the console, so a button
  here could only pretend to end it. At ≤ 768 px the chip shows the avatar alone.

### Operator-initiated refresh

The refresh button triggers a global re-fetch of all cached controller data (TanStack Query
`invalidateQueries()`). It is read-only: it pulls the latest controller state into the UI without
modifying any declared service spec, Compose file, image tag, or runtime configuration. Operators
use it when they suspect that the displayed state is stale due to a delayed event-stream update or a
recent action taken outside the console.

It re-reads the controller, not the Docker engines behind it. Most changes reach the controller as
they happen, but configs and secrets created outside Runhold produce no engine event: they appear
on the agent's next resync, within about 5 minutes, and a refresh before then shows the list the
controller already held. The button's tooltip says so in short.

The button is not shown on Settings, which has nothing to re-read, nor while the runtime panel is
open, whose tabs stream their own data.

The button is disabled (and shows a tooltip) in two situations:

- **Controller unreachable** — there is nothing to pull.
- **Refresh in flight** — a previous click has not resolved yet; the icon spins while waiting.

On success a toast notifies the operator that data is in sync. The freshness label in the tooltip
resets to "just now" and then ages in 20 s increments without triggering a full re-render of the
shell. A refresh with any read that failed is not a success: an error toast says how many of the
page's reads failed and why the first one did, and the freshness keeps the age of the data on
screen. The freshness starts at the first read that succeeds, so a console that has loaded nothing
says so instead of "just now".

### Agent-offline banner

Agent connectivity state is **not** surfaced inside the topbar. When one or more agents are offline,
a full-width informational banner renders **below** the topbar — spanning the content column — until
all agents are back online. See [Notifications and toasts](notifications-and-toasts.md#banners) for
the banner spec and
[`docs/features/ui/visual/states.md`](visual/states.md#agent-offline)
for the visual contract.

> A cluster selector slot is reserved for future multi-cluster support; see
> [Roadmap §16.9](../roadmap.md#169-beyond-v08--unscheduled). It is not part of the current shell.

## Related

- [Command palette and search](command-search.md)
- [Keyboard shortcuts](keyboard-shortcuts.md)
- [Viewports and responsive design](viewports.md)
- [Dashboard](dashboard.md)
- [Workloads](workloads.md)
- [Layout visual contracts](visual/layout.md)
