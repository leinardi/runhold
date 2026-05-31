# Activity and Settings

[Feature index](../README.md) / [UI](README.md) / Activity and Settings

## Activity

Activity should be the audit/event log.

Filters:

- Resource.
- User.
- Node.
- Action type.
- Result.
- Time range.
- Manual, scheduled, or API trigger.

Example rows:

```text
03:00  scheduler  image_digest_refresh  traefik       updated sha256:aaa -> sha256:bbb
03:01  scheduler  image_digest_refresh  qbittorrent   skipped: pinned tag
03:30  roberto    terminal_session      jellyfin       opened shell on castor
04:00  scheduler  node_prune            pollux         reclaimed 1.4 GB
```

This page matters because DriftLock has privileged access to Docker.

Every in-app result toast persists into this log — see
[Notifications and toasts](notifications-and-toasts.md#toast-results) for the toast → activity-row linkage.

## Settings

Settings should be boring and not used daily:

```text
Authentication
RBAC
Agents
Registries
Notifications
Maintenance config source
Terminal policy
Audit sinks
Appearance
```

The `Appearance` section is where the theme selector lives — see
[Theming and i18n](theming-and-i18n.md#dark-mode).

Most users should not live here.

## Related

- [Security model](../security.md)
- [Configuration](../configuration.md)
- [Notifications](../notifications.md)
- [Notifications and toasts](notifications-and-toasts.md)
- [Theming and i18n](theming-and-i18n.md)
- [Accessibility](accessibility.md)
