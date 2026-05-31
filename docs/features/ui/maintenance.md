# Maintenance

[Feature index](../README.md) / [UI](README.md) / Maintenance

Maintenance is one of the few places where a feature-category page makes sense because jobs are their own objects.

Structure the page around jobs and their runs:

```text
Maintenance
  Image refresh jobs
  Prune jobs
  Recent runs
  Schedules
```

## Job Detail

Each job should have a detail page like a resource.

Image refresh example:

```text
Nightly image refresh
Enabled
Next run: tomorrow 04:00
Last run: success, 4 updated, 1 failed

[Run now] [Dry run] [View config] [View history]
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

## Related

- [Scheduled maintenance](../maintenance.md)
- [Notifications](../notifications.md)
- [Activity and settings](activity-settings.md)
