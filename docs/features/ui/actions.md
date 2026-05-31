# Action Patterns

[Feature index](../README.md) / [UI](README.md) / Action Patterns

Every resource detail page should have a fixed or sticky contextual action bar.

This solves the observable-vs-actionable problem by placing safe actions next to the runtime truth that justifies them.

## Examples

For a Swarm service:

```text
[Logs] [Terminal] [Restart] [Refresh digest] [Inspect] [Remove]
```

For a container:

```text
[Logs] [Terminal] [Restart] [Stop] [Inspect] [Remove]
```

For a volume:

```text
[Inspect] [Show consumers] [Remove]
```

For a node:

```text
[Inspect] [Prune preview] [Run prune] [View containers]
```

For a maintenance job:

```text
[Run now] [Dry run] [History] [View config]
```

## Dangerous Actions

Dangerous or rare actions may be behind confirmation menus, but common safe actions should remain visible.

Dangerous actions need preflight information:

```text
Used by
Protected labels
Last seen used
What will happen
Whether action is blocked
```

## Related

- [Runtime actions](../runtime-actions.md)
- [Tricky UI cases](tricky-cases.md)
- [Security model](../security.md)
