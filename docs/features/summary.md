# Summary

[Feature index](README.md) / Summary

## 20. Summary

DriftLock should be built around three pillars:

```text
Observe:
  Services, containers, nodes, logs, terminals, resources, events, image state.

Intervene:
  Restart, remove, inspect, terminal, same-reference digest refresh.

Maintain:
  Scheduled digest refresh, scheduled node prune, audit, notifications.
```

The defining constraint is that DriftLock must never become a deployment-authoring platform. It should help operators understand and safely manage
runtime state while keeping IaC as the authoritative source of deployment intent.

## Related

- [Product](product.md)
- [Principles](principles.md)
- [Roadmap](roadmap.md)
