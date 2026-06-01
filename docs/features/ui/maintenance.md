# Maintenance

[Feature index](../README.md) / [UI](README.md) / Maintenance

> **Canonical UI:** [`ui_kits/console/index.html`](../../design_system/ui_kits/console/index.html) → Maintenance.
> Implemented in [`ui_kits/console/MiscViews.jsx`](../../design_system/ui_kits/console/MiscViews.jsx) — `<Maintenance>`.
>
> **Visual contracts:**
> layout → [`components/layout.md`](../../design_system/components/layout.md),
> states → [`components/states.md`](../../design_system/components/states.md).

---

Maintenance is one of the few places where a feature-category page makes sense because jobs are their own objects.

## Page Layout

There are no filters on the Maintenance page. The page header includes a secondary **"New job"** button.

Jobs are grouped into three separate `.card` blocks, each with a card header (icon + title):

- **Image digest refresh jobs**
- **Image scan jobs**
- **Prune jobs**

Within each card, jobs render as `.maint-row` horizontal rows containing:

- An icon tile.
- Name + schedule/scope sub-line.
- An "Enabled" pill.
- A last-run outcome line (monospace, with ok/warn/fail colouring).
- A next-run timestamp.
- An action toolbar: **Run now** primary button + Dry run / History / View config icon buttons.

Below the three job cards, a fourth card shows **Recent runs** as a `.tbl.flip` table with columns: When, Job, Result, Detail, Duration.

The `.tbl.flip` pattern activates on mobile — see [Viewports — Tables → Cards](viewports.md#tables--cards). At ≤ 768 px, maintenance job rows
wrap; the result line and action toolbar each go full-width on their own lines.

## Job Detail

Each job should have a detail page like a resource. The detail view follows the `.detail-grid` (`1fr 320px` two-column layout) from the
[Resource Detail Pattern](philosophy.md#resource-detail-pattern).

Image digest refresh example:

```text
Nightly image digest refresh
Enabled
Next run: tomorrow 04:00
Last run: 2026-05-29 04:02 | Scanned: 42 | Updated: 4 | Skipped: 36 | Failed: 1

[Run now] [Dry run] [View config] [View history]
```

Image scan / monitor-only example:

```text
Scan images (monitor-only)
Enabled
Next run: today 08:30
Last run: 2026-05-29 08:31 | Scanned: 42 | Updated: 0 (dry run) | Skipped: 36 | Failed: 0

[Run now] [View last report]
```

Prune example:

```text
Weekly prune
Targets: all nodes
Policy: until=168h, volumes=false, all_images=false
Next run: Sunday 04:30

[Preview] [Run now] [View last report]
```

The UI should make clear whether job config is read-only from IaC:

```text
Configured by file: /config/driftlock.yaml
UI editing disabled
```

Run reports use the loading, empty, and error patterns defined in
[Error, empty, and loading states](error-empty-loading-states.md). Result toasts for `Run now` and `Dry run` follow
[Notifications and toasts](notifications-and-toasts.md#toast-results).

## Related

- [Scheduled maintenance](../maintenance.md)
- [Notifications](../notifications.md)
- [Activity and settings](activity-settings.md)
- [Error, empty, and loading states](error-empty-loading-states.md)
- [Notifications and toasts](notifications-and-toasts.md)
