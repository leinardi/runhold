# Command Palette and Search

[Feature index](../README.md) / [UI](README.md) / Command Palette and Search

## Command Palette

Add a command palette early.

Example:

```text
Ctrl+K

> traefik logs
> restart jellyfin
> terminal qbittorrent
> prune preview castor
> refresh images
> show failed services
```

For an operations tool, this can be faster than clicking through pages.

The command palette must respect permissions and show warnings before dangerous actions.

### Palette Safety

Destructive palette commands (`restart`, `remove`, `prune`, `refresh digest`) must open the same review and confirmation surfaces as the
action-bar buttons — they never execute directly on Enter. The palette navigates the user to the relevant preflight panel; see
[Actions and edge cases — Dangerous-action preflight](actions-and-edge-cases.md#dangerous-action-preflight). Bypassing the preflight from the
palette is not allowed.

See [Keyboard shortcuts](keyboard-shortcuts.md) for the full set of keyboard bindings, including the chord-style global navigation and row-action
keys.

## Global Search

Search should find:

- Services.
- Containers.
- Nodes.
- Networks.
- Volumes.
- Configs.
- Secrets.
- Images.
- Digests.
- Labels.
- Recent events.
- Maintenance jobs.

Example searches:

```text
sha256:abc
traefik
node:pollux
status:failed
update:available
rollback:true
label:com.docker.compose.project=arr
```

This should make DriftLock feel more powerful than a basic Docker UI.

## Related

- [Navigation and layout](navigation.md)
- [Keyboard shortcuts](keyboard-shortcuts.md)
- [Activity and settings](activity-settings.md)
