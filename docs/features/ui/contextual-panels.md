# Contextual Panels

[Feature index](../README.md) / [UI](README.md) / Contextual Panels

Logs, terminal, and inspect should not feel like separate products. They should open from workload/container context.

## Progressive Panel States

Support progressive states:

```text
inline panel -> expanded panel -> full screen
```

The user should not lose context when opening logs or terminal.

## Side Drawer

Good for quick inspection:

```text
[Logs] opens a right-side drawer
[Terminal] opens a right-side drawer
```

## Bottom Panel

Good for an operations-console feel:

```text
┌─────────────────────────────┐
│ workload detail             │
├─────────────────────────────┤
│ bottom panel: logs/terminal │
└─────────────────────────────┘
```

## Full-Screen Workspace

Best for serious log or terminal work:

```text
Open logs -> embedded panel
Expand -> full screen logs view
```

## Related

- [Logs observability](../observability/logs.md)
- [Terminal observability](../observability/terminal.md)
- [Action patterns](actions.md)
