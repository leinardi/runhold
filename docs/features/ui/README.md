# UI

[Feature index](../README.md) / UI

**Scope:** `ui/` documents **surfaces, navigation, and actions** — what the user sees and can do. Each `ui/<entity>.md` page ends with a "Data fields"
reference that points to the corresponding `observability/<entity>.md` for the data model. Layout, interaction patterns, and action triggers live
here, not in `observability/`.

DriftLock should use an object-centric, context-preserving UI. It should not separate monitoring from operations into unrelated feature pages.

Core principle:

> Wherever a resource is observed, the safe actions for that resource are immediately available.

## Sections

- [UX philosophy](philosophy.md)
- [Navigation and layout](navigation.md)
- [Dashboard](dashboard.md)
- [Workloads](workloads.md)
- [Containers](containers.md)
- [Nodes](nodes.md)
- [Resources](resources.md)
- [Maintenance](maintenance.md)
- [Activity and settings](activity-settings.md)
- [Contextual panels](contextual-panels.md)
- [Action patterns](actions.md)
- [Command palette and search](command-search.md)
- [Tricky UI cases](tricky-cases.md)

## Screen Hierarchy

```text
Dashboard
  - problems
  - updates available
  - recent maintenance
  - recent activity

Workloads
  - list Swarm services, Compose services, standalone containers
  - workload detail
  - contextual logs/terminal/inspect/actions

Containers
  - instance-level list
  - container detail
  - logs/terminal/inspect/actions

Nodes
  - node list
  - node detail
  - prune/disk usage/agent status

Resources
  - networks
  - volumes
  - configs
  - secrets
  - images

Maintenance
  - image digest refresh jobs
  - image scan jobs
  - prune jobs
  - schedules
  - run reports

Activity
  - audit log
  - Docker events
  - operation history

Settings
  - auth
  - agents
  - registries
  - notifications
  - policies
```

## Related

- [Observability views](../observability/)
- [Runtime actions](../runtime-actions.md)
- [Image intelligence](../images.md)
- [Maintenance](../maintenance.md)
- [Technical stack frontend design](../technical-stack/frontend.md)
