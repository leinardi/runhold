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

Activity is the full audit/event log for all DriftLock operations.

The page header includes an **Export** button.

A filter bar sits above the results:

```text
[ 🔍 Search…  ✕ ]  [All resources ▾]  [All nodes ▾]  [All action types ▾]  [All results ▾]  [All triggers ▾]  [Last 24h ▾]
```

Six dropdown chip filters: All resources / All nodes / All action types / All results / All triggers / Last 24h.

Results render in a single `.card` as `.act-row` rows. Each row is a 7-column CSS grid:

```text
timestamp (mono) | icon tile | actor | action (mono) | target | detail | jump icon (›)
```

Example rows:

```text
03:00  scheduler  image_digest_refresh  traefik       updated sha256:aaa -> sha256:bbb  ›
03:01  scheduler  image_digest_refresh  qbittorrent   skipped: pinned tag               ›
03:30  roberto    terminal_session      jellyfin       opened shell on castor            ›
04:00  scheduler  node_prune            pollux         reclaimed 1.4 GB                 ›
```

The jump icon navigates to the affected workload or node. The **dashboard compact variant** of ActivityRows omits the jump icon — see
[Dashboard — Recent Activity](dashboard.md#recent-activity).

At ≤ 768 px, `.act-row` drops the 7-column grid and collapses to a 2-column layout (icon | stacked text); the jump button is hidden.

### Timestamp precision rules

Different surfaces show timestamps at different granularities. Use the following rules consistently:

| Surface                          | Format         | Rationale                                                                                 |
|----------------------------------|----------------|-------------------------------------------------------------------------------------------|
| Activity log rows                | `HH:MM`        | Minute precision is enough for audit browsing; seconds add noise at scale.                |
| Dashboard — Recent activity feed | `HH:MM`        | Same data source as Activity; must agree.                                                 |
| Workload timeline tab            | `HH:MM:SS`     | Sub-minute ordering matters when a rollback spans multiple events within the same minute. |
| Logs drawer lines                | `HH:MM:SS.mmm` | Log lines need millisecond precision for debugging performance and race conditions.       |

All times are displayed in the user's local timezone unless the user is explicitly viewing a UTC-sourced field (e.g., a scheduled job's cron
expression). Relative times (`14m ago`, `3h ago`) may be shown alongside absolute timestamps in read-only summary contexts (node heartbeat, last
prune) but absolute format must be available on hover.

This page matters because DriftLock has privileged access to Docker.

Every in-app result toast persists into this log — see
[Notifications and toasts](notifications-and-toasts.md#toast-results) for the toast → activity-row linkage.

## Settings

Settings should be boring and not used daily.

The Settings page uses a two-column `.settings-grid` layout: a **232px** left nav (vertical list of section buttons) and a right pane (a single
`.card`).

Left-nav sections (in order): Authentication, RBAC, Agents, Registries, Notifications, Maintenance config source, Terminal policy, Audit sinks,
Appearance.

Only the **Appearance** section is wired up in the kit; all other sections render a placeholder empty state — see
[Error, empty, and loading states](error-empty-loading-states.md).

At ≤ 1024 px the `.settings-grid` collapses to single column; the settings left nav becomes a horizontally wrapping row of buttons.

### Appearance

The Appearance section renders `.set-row` rows. Each row has a label + help text on the left and a control on the right:

- **Theme** — segmented button group: System / Light / Dark. See [Theming and i18n](theming-and-i18n.md#dark-mode).
- **Reduce motion** — toggle switch. See [Accessibility — Motion and Reduced Motion](accessibility.md#motion-and-reduced-motion).
- **Density** — segmented button group: Comfortable / Compact. See [Theming and i18n — Density](theming-and-i18n.md#density).

## Related

- [Security model](../security.md)
- [Configuration](../configuration.md)
- [Notifications](../notifications.md)
- [Notifications and toasts](notifications-and-toasts.md)
- [Theming and i18n](theming-and-i18n.md)
- [Accessibility](accessibility.md)
