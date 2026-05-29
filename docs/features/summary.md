# Summary — TL;DR

[Feature index](README.md) / Summary

DriftLock is built around three pillars:

```text
Observe:   Services, containers, nodes, logs, terminals, resources, events, image state.
Intervene: Restart, remove, inspect, terminal, same-reference image digest refresh.
Maintain:  Scheduled digest refresh, scheduled node prune, audit, notifications.
```

The defining constraint: **DriftLock may change runtime state, but must not change declared deployment intent.** See [Product identity](product.md)
for the full invariant.

## Related

- [Product identity](product.md)
- [Guiding principles](principles.md)
- [Roadmap](roadmap.md)
