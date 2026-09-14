# Activity and Settings

[Feature index](../README.md) / [UI](README.md) / Activity and Settings

> **Canonical UI:** [`ui_kits/console/index.html`](../../design_system/ui_kits/console/index.html) → Activity / Settings.
> Activity implemented in [`ui_kits/console/MiscViews.jsx`](../../design_system/ui_kits/console/MiscViews.jsx) — `<Activity>`.
> Settings implemented in [`ui_kits/console/Settings.jsx`](../../design_system/ui_kits/console/Settings.jsx).
>
> **Visual contracts:**
> layout → [`components/layout.md`](../../design_system/components/layout.md),
> states → [`components/states.md`](../../design_system/components/states.md).

---

## Activity

Activity is the full audit/event log for all Runhold operations.

The page header includes an **Export** button.

A filter bar sits above the results — the same bar every list view uses (see the **Filter bar**
spec card). The audit log has no single exclusive axis, so it uses the search and six facet menus
rather than a quick-filter group:

```text
[ 🔍 Search… ✕ ]  │  [All resources ▾] [All nodes ▾] [All action types ▾] [All results ▾] [All triggers ▾] [Any time ▾]     ✕ Clear filters   40 of 312 events
```

Six single-select facet menus: All resources / All nodes / All action types / All results / All
triggers / Any time. Each shows the chosen value once set and turns selected, so an active filter
is never invisible. They are **applied server-side** — the audit log is unbounded and paginated, and
a filter that only narrowed the page already fetched would answer a different question than the one
asked. Every menu except the time range shows a per-value count, taken server-side (`facets=true`
on `GET /api/audit`) over the whole matching log with every other filter applied but its own; a
value with no matching events is left out. The free-text search narrows the loaded page only, so
the counts do not reflect it. **Clear filters** appears the moment any control leaves its default, followed by the
"X of Y events" tally. On a phone the facets collapse into the filter bottom sheet
([Viewports](viewports.md)).

Results render in a single `.card` as `.act-row` rows. Each row is a 7-column CSS grid:

```text
date/time (mono) | icon tile | actor | action (mono) | target | detail | jump icon (›)
```

Example rows:

```text
2026-06-02 03:00:00  scheduler  image_digest_refresh  traefik       updated sha256:aaa -> sha256:bbb  ›
2026-06-02 03:01:00  scheduler  image_digest_refresh  qbittorrent   skipped: pinned tag               ›
2026-06-02 03:30:00  roberto    terminal.start        jellyfin      started /bin/sh on castor         ›
2026-06-02 04:00:00  scheduler  node_prune            pollux         reclaimed 1.4 GB                 ›
```

The jump icon opens the row's **subject**: a workload, a container, or a node goes to its detail
page, and a job-targeted event carrying a `runId` goes to that run report. When the target has no
detail route — a registry, a maintenance job with no run — the cell is left empty rather than
rendering a control that goes nowhere. The **dashboard compact variant** of ActivityRows omits the
jump icon — see [Dashboard — Recent Activity](dashboard.md#recent-activity).

At ≤ 768 px, `.act-row` drops the 7-column grid and collapses to a 2-column layout (icon | stacked text); the jump button is hidden.

### Action Icons

Audit `action` is an open string in the API, so the UI owns a known-action icon mapping and falls back to a neutral dot for unknown actions.
Known actions may use either dotted API names or legacy snake_case aliases while the backend/frontend contract settles.

| Action(s) | Icon | Notes |
| --- | --- | --- |
| `inspect.container`, `container_inspect` | `file-json` | Same glyph as the Inspect action button. |
| `inspect.node`, `node_inspect` | `file-json` | Same glyph as the Inspect action button. |
| `image.digest.refresh`, `image_digest_refresh` | `refresh-cw` | Same-reference digest refresh. |
| `service.restart`, `service_restart` | `rotate-cw` | Service rolling restart. |
| `container.restart` | `rotate-cw` | Container restart. |
| `container.remove`, `container_remove` | `trash-2` | Container removal. |
| `node.prune`, `node_prune` | `trash-2` | Node prune. |
| `terminal.start`, `terminal.attach`, `terminal.detach`, `terminal.end_requested`, `terminal.end` | `terminal-square` | The five records one terminal session produces: it starts, an attachment comes and goes as the browser reconnects, an operator asks for it to end, and it ends. |
| `image.scan`, `image_scan` | `scan-search` | Image scan / monitor-only run. |
| unknown action | `dot` | Preserve the row even when the action type is newer than the UI. |

### Timestamp precision rules

Different surfaces show timestamps at different granularities. Use the following rules consistently:

| Surface | Format | Rationale |
| --- | --- | --- |
| Activity log rows | local date/time | Matches Maintenance recent runs and keeps audit entries unambiguous across days. |
| Dashboard — Recent activity feed | local date/time | Same data source as Activity; must agree. |
| Workload timeline tab | `HH:MM:SS` | Sub-minute ordering matters when a rollback spans multiple events within the same minute. |
| Logs drawer lines | `HH:MM:SS.mmm` | Log lines need millisecond precision for debugging performance and race conditions. |

All times are displayed in the user's local timezone unless the user is explicitly viewing a UTC-sourced field (e.g., a scheduled job's cron
expression). Relative times (`14m ago`, `3h ago`) may be shown alongside absolute timestamps in read-only summary contexts (node heartbeat, last
prune) but absolute format must be available on hover.

This page matters because Runhold has privileged access to Docker.

Every in-app result toast persists into this log — see
[Notifications and toasts](notifications-and-toasts.md#toast-results) for the toast → activity-row linkage.

## Settings

Settings should be boring and not used daily.

The Settings page uses a two-column `.settings-grid` layout: a **232px** left nav (vertical list of section buttons) and a right pane (a single
`.card`).

Left-nav sections (in order): Authentication, RBAC, Agents, Registries, Notifications, Maintenance config source, Terminal policy, Audit sinks,
Appearance.

Only the **Appearance** section is wired up in the kit. In the product, Appearance and **Terminal policy** (below) are live; the remaining
sections render a placeholder empty state — see [Error, empty, and loading states](error-empty-loading-states.md).

At ≤ 1024 px the `.settings-grid` collapses to single column; the settings left nav becomes a horizontally wrapping row of buttons.

### Appearance

The Appearance section renders `.set-row` rows. Each row has a label + help text on the left and a control on the right:

- **Theme** — segmented button group: System / Light / Dark. See [Theming and i18n](theming-and-i18n.md#dark-mode).
- **Reduce motion** — toggle switch. See [Accessibility — Motion and Reduced Motion](accessibility.md#motion-and-reduced-motion).
- **Density** — segmented button group: Comfortable / Compact. See [Theming and i18n — Density](theming-and-i18n.md#density).

### Terminal policy

Terminal policy itself is file-defined and read at startup, so this section has nothing to edit. What it shows instead is the live sessions
that policy produced: one `.tbl.flip` row per session with container (linking to Container Detail), node, owner, shell, a state pill
(`starting` / `attached` / `detached` / `ending`), started, and last input. `detached` is neutral, not a warning — a session nobody is
attached to is the resting state of a resumable session.

Each row carries one action, **End session**, behind the same danger confirm as the terminal drawer's: it stops Runhold managing the session
and asks the node agent to detach, which is not the same as terminating the container process. Any admin may see and end a session; only the
identity that started one may attach to it. The list refreshes from the `terminal.session_changed` event, and shows an empty state when
nothing is running.

## Related

- [Security model](../security.md)
- [Configuration](../configuration.md)
- [Notifications](../notifications.md)
- [Notifications and toasts](notifications-and-toasts.md)
- [Theming and i18n](theming-and-i18n.md)
- [Accessibility](accessibility.md)
