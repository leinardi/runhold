# Activity and Settings

[Feature index](../README.md) / [UI](README.md) / Activity and Settings

> **Canonical UI:** [`ui_kits/console/index.html`](../../design_system/ui_kits/console/index.html) →
> Activity / Settings. Activity implemented in
> [`ui_kits/console/MiscViews.jsx`](../../design_system/ui_kits/console/MiscViews.jsx) —
> `<Activity>`. Settings implemented in
> [`ui_kits/console/Settings.jsx`](../../design_system/ui_kits/console/Settings.jsx).
>
> **Visual contracts:**
> layout → [`visual/layout.md`](visual/layout.md),
> states → [`visual/states.md`](visual/states.md).

---

## Activity

Activity is the full audit/event log for all Runhold operations.

The page header includes an **Export** menu. **Export as CSV** and **Export as NDJSON** download
every event the current filters and search match, through `GET /api/audit/export` — the whole
filtered log, not the pages loaded so far. CSV is one row per event with the structured outcome as
a JSON cell; NDJSON is one audit event object per line, the shape `GET /api/audit` returns.

A filter bar sits above the results — the same bar every list view uses (see [Filter-bar
controls](visual/badges.md#filter-bar-controls)). The audit log has no single exclusive axis, so it
uses the search and six facet menus rather than a quick-filter group. The search, the facets, the
run scope and the order live in the URL ([List state in the
URL](navigation.md#list-state-in-the-url)):

```text
[ 🔍 Search… ✕ ]  │  [All resources ▾] [All nodes ▾] [All action types ▾] [All results ▾] [All triggers ▾] [Any time ▾]     ✕ Clear filters   40 of 312 events
```

Six single-select facet menus: All resources / All nodes / All action types / All results / All
triggers / Any time. Each shows the chosen value once set and turns selected, so an active filter is
never invisible. They are **applied server-side** — the audit log is unbounded and paginated, and a
filter that only narrowed the page already fetched would answer a different question than the one
asked. Every menu except the time range shows a per-value count, taken server-side (`facets=true` on
`GET /api/audit`) over the whole matching log with every other filter applied but its own; a value
with no matching events is left out. A selected value the menu no longer offers is shown as itself,
and the chip stays selected. The search is applied server-side too (`q`), as the operator stops
typing: an event matches when the text is a case-insensitive substring of a **stored** field —
actor, action, target type, ID and name, node, operation ID, run ID, or the error text as the API
returns it — so a container ID typed in part finds its events however old they are. It matches
stored fields, not the rendered detail phrases ("reclaimed 1.8 GB"), and `%` and `_` are plain
characters. The facet counts and the total include it. **Clear filters** appears the moment any
control leaves its default, followed by the "X of Y events" tally: the events loaded against every
event the filters and the search match, as a paged list counts. On a phone the facets collapse
into the filter bottom sheet ([Viewports](viewports.md)).

Results render in a single `.card` as `.act-row` rows. Each row is a 7-column CSS grid:

```text
date/time (mono) | icon tile | actor | action (mono) | target | detail | jump icon (›)
```

Example rows:

```text
2026-06-02 03:00:00  scheduler  service.image_digest_refresh  traefik      updated sha256:8be4d1b1a…bbaa → sha256:e2109b0d3…3d4e  ›
2026-06-02 03:01:00  scheduler  refresh.skipped               qbittorrent  Skipped by policy: semver-pinned                         ›
2026-06-02 03:30:00  roberto    terminal.start                jellyfin.1   session accepted on pollux                               ›
2026-06-02 04:00:00  scheduler  node.prune                    pollux       reclaimed 1.8 GB · 12 removed · 2 protected              ›
```

### What the detail cell is backed by

The cell is rendered client-side from the event's structured `outcome` — enums, counts, bytes,
digests and hostnames, never a stored sentence. Two reasons, both load-bearing: the console is
localized and `@intlify/vue-i18n/no-dynamic-keys` is an error, so every phrase is assembled by an
explicit switch in the frontend and English stored in the column could not be translated; and with
no free text in the column there is nothing in it to redact.

When an event carries no outcome — an action whose own name is the whole phrase
(`inventory.refresh`, and the historical `inspect.*` rows written while inspects were still
audited), a row written before outcomes existed, or a stored value that failed validation on read —
the cell falls back to the error the action reported, and then to the target type and trigger. The
search reads the stored fields behind the cell — the error text included — rather than the phrase it
renders, which is assembled in the browser in the operator's language and so cannot be searched by
the server.

`terminal.start` records that the controller **accepted** a session, not that a shell was opened:
the row is written before anything is dispatched, so an agent that refuses the start would still
have produced it. A phrase naming a shell — "started /bin/sh on castor" — is therefore not
producible, and the controller does not know the resolved shell in any case; it stores the
candidate list. The session's own record says `session accepted on <node>`.

The jump icon opens the row's **subject**: a workload, a container, or a node goes to its detail
page, and a job-targeted event carrying a `runId` goes to that run report. When the target has no
detail route — a registry, a maintenance job with no run, a preview, whose run is never saved and
whose event therefore names none (QA-164) — the cell is left empty rather than rendering a control
that goes nowhere. The **dashboard compact variant** of ActivityRows omits the jump icon — see
[Dashboard — Recent Activity](dashboard.md#recent-activity).

At ≤ 768 px, `.act-row` drops the 7-column grid and collapses to a 2-column layout (icon | stacked
text); the jump button is hidden.

### Action Icons

Audit `action` is an open string in the API, so a log written by a newer controller still renders.
The names the controller records — historical ones included — are the API's `AuditAction` enum, held
equal to the controller's `audit::ACTIONS` by a parity test, and the console's icon map is typed by
that enum: an action without an icon fails the build rather than rendering as a dot. Only an action
newer than the console falls back to the neutral dot.

The icon takes its result's colour, and the result's name is its accessible name. An `indeterminate`
result is neutral, never amber: it is an absence of knowledge, not a degraded outcome.

| Action(s) | Icon | Notes |
| --- | --- | --- |
| `container.restart`, `service.restart` | `rotate-cw` | Container restart; service rolling restart. |
| `container.stop` | `circle-stop` | Container stop. |
| `container.remove`, `service.remove` | `trash-2` | Container and service removal. |
| `network.remove`, `volume.remove`, `config.remove`, `secret.remove` | `trash-2` | Resource removal. |
| `node.prune` | `trash-2` | Node prune, and the node's prune preview. |
| `prune.protect_override` | `shield-off` | A manual removal or prune that set `runhold.prune.protect` aside. |
| `service.image_digest_refresh`, `compose.image_digest_refresh` | `refresh-cw` | Same-reference digest refresh. |
| `refresh.skipped`, `job.skip` | `skip-forward` | A refresh skipped by policy; a job run that never started. |
| `job.run` | `play` | A maintenance job run. |
| `job.dry_run` | `scan-search` | A dry run: prune preview or image scan, which change nothing. |
| `terminal.start`, `terminal.attach`, `terminal.detach`, `terminal.end_requested`, `terminal.end` | `terminal-square` | The five records one terminal session produces: it starts, an attachment comes and goes as the browser reconnects, an operator asks for it to end, and it ends. |
| `agent.revoke` | `ban` | An agent's credential withdrawn. |
| `quarantine.acknowledge` | `shield-check` | An operator cleared a quarantined target. |
| `inspect.container`, `inspect.service`, `inspect.node`, `inspect.network`, `inspect.volume`, `inspect.config`, `inspect.secret` | `file-json` | Historical rows only: inspects are no longer audited. |
| `inventory.refresh` | `refresh-cw` | Historical rows only. |
| unknown action | `dot` | Preserve the row even when the action type is newer than the UI. |

### Timestamp precision rules

Different surfaces show timestamps at different granularities. Use the following rules consistently:

| Surface | Format | Rationale |
| --- | --- | --- |
| Activity log rows | relative age (`14m ago`), local date/time on hover | A feed is read by recency; the hover keeps an entry unambiguous across days (Q-2). |
| Dashboard — Recent activity feed | relative age, local date/time on hover | Same data source as Activity; must agree. |
| Maintenance run records (job rows, Last run, Run history, Recent runs) | local `YYYY-MM-DD HH:MM`, full form on hover | Compared down a column. A run is an instant, not a UTC-sourced field (QA-136). |
| Workload timeline tab | `HH:MM:SS` | Sub-minute ordering matters when a rollback spans multiple events within the same minute. |
| Runtime panel log lines | `HH:MM:SS.mmm` | Log lines need millisecond precision for debugging performance and race conditions. |

All times are displayed in the user's local timezone unless the user is explicitly viewing a
UTC-sourced field (e.g., a scheduled job's cron expression and the next run it yields, marked
`UTC`). Relative times (`14m ago`, `3h ago`) may stand in for absolute timestamps in read-only
summary contexts (activity feeds, node heartbeat, last prune), but the absolute local form must be
available on hover.

This page matters because Runhold has privileged access to Docker.

Every in-app result toast persists into this log — see [Notifications and
toasts](notifications-and-toasts.md#toast-results) for the toast → activity-row linkage.

### Ordering — time only, no column sorting

The tail carries one ordering control: **Newest first** (default) / **Oldest first**. Oldest-first
is what you want when reconstructing an incident — you read forward through a cascade rather than
backward out of it. The "load" button and end-of-list state follow the direction ("Load older" /
"Beginning of log" vs "Load newer" / "End of log"), because a pager that says *older* while showing
oldest-first is lying about which way the window grows.

The log loads 20 events at a time. The tail reads "1–N of M" — the events loaded against the whole
matching log — beside a **Load older** (or **Load newer**) button with the history icon. Once the
last page is in, the button gives way to a flag and "Beginning of log · first entry <time>" ("End of
log · latest entry <time>" oldest-first), the time of the last row loaded in the browser's local
date and time.

Activity deliberately does **not** get the per-column sorting that [Resources](resources.md) has.
Three reasons, and they are about the kind of surface this is:

- **Chronology is itself data here.** Resources is an inventory — it has no inherent order, so a
  column sort is the only way to impose one. An audit log is an event stream: the sequence is the
  record. Sorting it by Actor or Action destroys the ability to see what followed what, which is the
  question an audit log exists to answer.
- **Every sortable column is already a facet.** Actor, Action type, Target/Resource, Result, Trigger
  and Node all have facet menus. Sorting by actor is strictly *worse* than filtering by actor: the
  sort clumps that actor's rows together but keeps all the surrounding noise, while the filter shows
  exactly their rows **and keeps them in time order**. A column sort here would duplicate filtering
  and damage the one axis filtering cannot replace.
- **Pagination is time-directional.** The log is unbounded and grows by loading further along the
  time axis. A non-time ordering would make that window meaningless — there is no "older" page of an
  actor-alphabetical list.

Mechanically the log is also a `.act-list`, not a `.tbl`, so the canonical `SortTh` header does not
apply to it — but the reason it is not a table is the reason above, not the other way round.

## Settings

Settings should be boring and not used daily.

The Settings page uses a two-column `.settings-grid` layout: a **232px** left nav (vertical list of
section buttons) and a right pane (a single `.card`).

Left-nav sections (in order): Authentication, RBAC, Agents, Registries, Notifications, Maintenance
config source, Terminal policy, Audit sinks, Appearance.

Settings is admin-only ([Security](../security.md#53-authorization)), with one exception: Appearance
is the reader's own preference, kept in the browser, so a viewer's left nav lists Appearance alone.
The page asks for none of the admin sections' data for a viewer, and a `?section=` naming an admin
section opens Appearance. The sidebar entry and `g s` stay for every role. A `?section=` naming no
section at all is a stale or mistyped link: the page opens its default section and replaces the
query with that section's name, so the address bar never shows a section the page is not on.

### Authentication

Read-only: one `.set-row` with the configured **Auth mode** (`ServerInfo.authMode`) — reverse proxy
(trusted header), local admin (bcrypt password file), API tokens (bearer token files) or none
(development only). API tokens is API-only for the first release: the console has no way to
present a bearer token, so in practice this section shows that mode only in the demo or behind
something in front of the controller that supplies the token. In reverse-proxy mode a second row
names the trusted header that carries the username. The mode is set in the controller's config file
([Configuration § Authentication Mode](../configuration.md#1311-authentication-mode-authmode));
there is no in-console editor.

### RBAC

Read-only: the role each actor holds, derived from the auth mode — one row per API token name in
`api_tokens` mode, one per role-map actor in `reverse_proxy` mode, each with an Admin or Viewer
role. The token rows are seen in practice only in the demo or behind something that supplies the
token, since `api_tokens` is API-only. A mode with no role assignments shows an empty state instead
of an empty table.

### Maintenance config source

Maintenance jobs are file-defined configuration (`maintenance:` in the controller's config file,
[Configuration § Config File First](../configuration.md#131-config-file-first)), so the section is
an empty state saying so; there is no in-console job editor.

### Agents

The enrolment and fleet surface — **not** a second agent-health page. Agent health is read on
[Nodes](nodes.md#agent-status); this section is keyed by *enrolled agent*, which is what lets it
show things the Nodes page structurally cannot:

- **An agent bound to no node.** An agent can be enrolled before it joins the Swarm, or outlive the
  node it ran on — either way it still holds a credential, so it is listed and counted rather than
  hidden. The Nodes page is keyed by node and drops that row entirely. The topbar diagnostics
  roll-up counts this same list, so the two can never disagree.
- **Build skew** against the controller's target agent build. Skew is only visible on a fleet view.
  It is rendered as a quiet neutral marker, never the warn family: an out-of-date agent is an
  upgrade Runhold has not been told to make, not a fault.

- **A revoked agent.** Revocation withdraws a credential without deleting the row, so the history
  attached to it stays readable. It is a fact of its own, never a status: the row keeps reporting
  the connection state it had (offline, since revoking ends the session) and carries a separate
  `revoked` marker beside it. The fleet counts in the topbar diagnostics exclude revoked agents and
  report them as their own number, so a retired host never reads as a permanent outage.

Columns: Hostname, Node (or a `not bound` pill — absent, not blank), Status (the same `AgentPill`
vocabulary as Nodes, plus the `revoked` marker where it applies), Build, Enrolled, Last seen, Last
error, and — for an admin only — Actions. Being an inventory rather than an event stream, this table
is a candidate for per-column sorting — see the ordering note under [Activity](#activity) for why
that distinction matters.

**Last error** is a verbatim daemon or transport message of arbitrary length (e.g.
`docker info: Cannot connect to the Docker daemon at unix:///var/run/docker.sock. Is the docker
daemon running?`).
The cell shows one truncated line as a disclosure button; activating it expands a row beneath with
the full message in a monospace block plus a copy control. It is deliberately **not** a `.has-tip`
tooltip: that pattern is `white-space: nowrap` and would run the message off the viewport, it is
unreachable for a value an operator wants to paste into a terminal, and a hover-only affordance
would hide the diagnostic from keyboard users. Messages are reported **verbatim, never rewritten** —
the exact text is the diagnostic.

The section has no control for the heartbeat threshold that turns an agent Offline. The controller
decides the status, so this section and Nodes render the same verdict.

**Revoke** is the one action this section carries, admin-only and behind the [dangerous-action
preflight](actions-and-edge-cases.md#dangerous-action-preflight). The confirmation names the host,
scopes the action to that node, and states the consequences in the order an operator needs them: the
session ends and the token stops working, so logs, terminals and node-local actions on that host
become unavailable; what the agent last reported stays listed but stops being updated; **nothing on
the host is changed** — its containers and services keep running exactly as declared, and only the
controller's trust in what it reports is withdrawn; enrolling the same hostname again reuses this
agent and issues a new token, so its history stays attached; and the revocation is recorded in the
audit log. An already-revoked agent shows when it was revoked in place of the action: there is
nothing left to withdraw. The outcome is a toast with a link to Activity, never a dialog left
hanging over the table, and the list is refetched either way — a revocation refused because someone
else got there first is answered by the list, not by this client's guess.

**Enrolment is not built yet, and no button offers it.** The flow is: mint a one-time join token
with a TTL, show the copy-ready `docker run … -v /var/run/docker.sock … --token <JOIN_TOKEN>`
install command once, and add the row immediately. Two things must land with it — it is admin-only,
because enrolling an agent grants privileged access to a host's Docker daemon; and it needs a
**`pending`** value in the shared agent-status vocabulary, since a freshly enrolled agent is
*enrolled, not bound, never seen* and is none of online / degraded / offline. Rendering it as
`offline` would be a lie: nothing is wrong with it, it simply has not called home. A pending agent
has no node, so Nodes is unaffected — which is again why this surface exists separately. Until that
ships the section offers no enrolment affordance rather than carrying a button that does nothing;
revoke, which needs no new flow, is live.

Every section renders its real content; none is a placeholder.
Empty states follow [Error, empty, and loading states](error-empty-loading-states.md).

At ≤ 1024 px the `.settings-grid` collapses to single column; the settings left nav becomes a
horizontally wrapping row of buttons.

### Appearance

The Appearance section renders `.set-row` rows. Each row has a label + help text on the left and a
control on the right:

- **Theme** — segmented button group: System / Light / Dark. See [Theming and
  i18n](theming-and-i18n.md#dark-mode).
- **Reduce motion** — toggle switch, starting from the operating system's preference. A choice
  made here is stored in the browser and read back, so it holds when Settings is opened again
  (see [Theming and i18n — Reduced motion](theming-and-i18n.md#reduced-motion) and [Accessibility
  — Motion and Reduced Motion](accessibility.md#motion-and-reduced-motion)).
- **Density** — segmented button group: Comfortable / Compact. See [Theming and i18n —
  Density](theming-and-i18n.md#density).

### Registries

A read-only list of the configured private registry hosts (`ServerInfo.registryHosts`), one **Host**
column in monospace. Hostnames only: the credentials behind them are never shown, and the API
reports no auth kind, scope, image count or status per registry. Registries are edited in the
controller's config file (`registries:`, [Configuration § Registry
Credentials](../configuration.md)); there is no in-console editor. A registry that is failing shows
where it matters — on the images it blocks and on the jobs that refresh them — not here.

### Audit sinks

Every mutating action is written to the audit log, and the section says so with a link to Activity,
where the log is read. External sinks — `audit.sinks[]`, each a webhook or a syslog target — are
file configuration ([Configuration § Config File First](../configuration.md#131-config-file-first));
there is no in-console editor and the section does not list them.

### Terminal policy

Terminal policy itself is file-defined and read at startup, so this section has nothing to edit.
What it shows instead is the live sessions that policy produced: one `.tbl.flip` row per session
with container (linking to Container Detail), node, owner, shell, a state pill (`starting` /
`attached` / `detached` / `ending`), started, and last input. `detached` is neutral, not a warning —
a session nobody is attached to is the resting state of a resumable session.

Each row carries one action, **End session**, behind the same danger confirm as the terminal
panel's: it ends the session and its shell — the node agent sends end-of-input, then a hangup to
whatever the session still runs — while the container itself keeps running. An image with no `sh`
cannot be sent the hangup, so a program there may keep running; the `terminal.end` audit record
says which happened. Any admin may see and end a session; only the identity that started one may
attach to it. The list refreshes from the `terminal.session_changed` event, and
shows an empty state when nothing is running.

The API lists only running sessions, so a session ended here would vanish on the refetch that
follows. Instead its row stays, as it looked when End was pressed, with a danger `ended` pill and
"Session ended" where the button was. The snapshot replaces any live row with the same session, so a
refetch that still reports it as `ending` never shows it twice, and the table stays while only ended
rows remain. Snapshots last while the section is open; they are the browser's own record, not
something the controller remembers.

## Related

- [Security model](../security.md)
- [Configuration](../configuration.md)
- [Notifications](../notifications.md)
- [Notifications and toasts](notifications-and-toasts.md)
- [Theming and i18n](theming-and-i18n.md)
- [Accessibility](accessibility.md)
