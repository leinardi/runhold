# Resources

[Feature index](../README.md) / [UI](README.md) / Resources

Resources should group Docker objects that are not primary workloads:

```text
Networks
Volumes
Configs
Secrets
Images
```

Observation and actions should remain together.

## Networks

Show:

- Name.
- Driver.
- Scope.
- Attachable.
- Internal.
- Used by.
- Safe to remove?
- Actions.

Actions:

- Inspect.
- Show attached containers/services.
- Remove if unused.

## Volumes

Show:

- Name.
- Driver.
- Mountpoint, if available.
- Used by.
- Last seen used.
- Protected?
- Reclaim candidate?
- Actions.

Actions:

- Inspect.
- Show consumers.
- Remove if unused.

Volume removal should be heavily guarded. See
[Actions and edge cases](actions-and-edge-cases.md#dangerous-action-preflight) for the canonical preflight requirements that apply to volume,
network, config, and secret removal.

## Configs and Secrets

Show metadata only:

- Name.
- Created.
- Used by services.
- Labels.
- Safe to remove?
- Actions.

Never show secret values.

Actions:

- Inspect metadata.
- Show consumers.
- Remove if unused.

## Images

Images belong under Resources, but workload image/update panels should be the primary way users encounter image status.

The Images resource view should support cross-resource investigations by image reference, digest, registry failure, platform, and policy.

## Related

- [Image intelligence](../images.md)
- [Runtime resource removal actions](../runtime-actions.md)
- [Volume safety](../edge-cases.md#1510-volume-safety)
- [Actions and edge cases](actions-and-edge-cases.md)
- [Error, empty, and loading states](error-empty-loading-states.md)
- [Viewports](viewports.md)
