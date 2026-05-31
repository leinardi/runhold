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
03:00  scheduler  image-refresh  traefik       updated sha256:aaa -> sha256:bbb
03:01  scheduler  image-refresh  qbittorrent   skipped: pinned tag
03:30  roberto    terminal       jellyfin       opened shell on castor
04:00  scheduler  prune          pollux         reclaimed 1.4 GB
```

This page matters because Driftlock has privileged access to Docker.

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
```

Most users should not live here.

## Related

- [Security model](../security.md)
- [Configuration](../configuration.md)
- [Notifications](../notifications.md)
