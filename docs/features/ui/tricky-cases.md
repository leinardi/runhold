# Tricky UI Cases

[Feature index](../README.md) / [UI](README.md) / Tricky UI Cases

## Swarm Service Restart Is Technically an Update

The button should say:

```text
Restart
```

The confirmation text should say:

```text
This will force a rolling task recreation using the existing service definition.
It does not change the declared image, replicas, mounts, labels, or networks.
```

## Container Actions Differ by Ownership

For a Swarm task container:

```text
Restart/remove container is usually not the right action.
Use service restart instead.
```

For a Compose container:

```text
Stop/restart/remove is acceptable, but Compose/IaC may recreate it later.
```

For a standalone container:

```text
Actions apply directly to this container.
```

## Update Availability Must Explain Policy

Never show only:

```text
Update available
```

Show:

```text
Digest refresh available
Action allowed: same reference, new digest
```

Or:

```text
New major available
Informational only: automatic major upgrades are disabled
```

## Dangerous Actions Need Preflight

Remove network, volume, config, and secret actions should show:

```text
Used by
Protected labels
Last seen used
What will happen
Whether action is blocked
```

## Logs and Terminal Should Stay Contextual

Logs and terminal should be available from everywhere the resource appears. They should not require navigating to unrelated pages.

## Related

- [Swarm reconciliation](../edge-cases.md#1511-swarm-reconciliation)
- [Image update decision explanations](../images.md#96-update-decision-explanation)
- [Action patterns](actions.md)
