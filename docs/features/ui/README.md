# UI

[Feature index](../README.md) / UI

**Canonical UI source of truth:**
[`ui_kits/console/`](../../design_system/ui_kits/console/index.html) — the working prototype for
current visual appearance and interaction flows. The prototype defines the current interaction
behavior; these markdown specs define the durable product contract. When they disagree, reconcile
the mismatch before implementation rather than letting either source drift silently.

**Visual rules:** [`visual/`](visual/foundations.md) — foundations, tokens and component contracts.
**Copy:** [Content](content.md).

**Screenshots:** the committed screenshots under `docs/design_system/screenshots/` are not kept in
sync with every change to tokens, component contracts, preview cards, UI-kit screens or copy before
the first public release. Regenerate them with `make docs-screenshots` only when explicitly asked.

**Scope:** `ui/` documents **surfaces, navigation, and actions** — what the user sees and can do.
Each `ui/<entity>.md` page ends with a "Data fields" reference that points to the corresponding
`observability/<entity>.md` for the data model. Layout, interaction patterns, and action triggers
live here, not in `observability/`. Visual rules (colours, tokens, badge anatomy, skeleton patterns)
live in `visual/`.

Runhold should use an object-centric, context-preserving UI. It should not separate monitoring from
operations into unrelated feature pages.

Core principle:

> Wherever a resource is observed, the safe actions for that resource are immediately available.

## Sections

Foundations:

- [UX philosophy](philosophy.md)
- [Navigation and layout](navigation.md)
- [Viewports and responsive design](viewports.md)
- [Content](content.md)

Visual rules:

- [Foundations](visual/foundations.md)
- [Tokens](visual/tokens.md)
- [Badges](visual/badges.md)
- [Iconography](visual/iconography.md)
- [Layout](visual/layout.md)
- [States](visual/states.md)

Surfaces:

- [Dashboard](dashboard.md)
- [Workloads](workloads.md)
- [Containers](containers.md)
- [Nodes](nodes.md)
- [Resources](resources.md)
- [Maintenance](maintenance.md)
- [Activity and settings](activity-settings.md)

Interaction patterns:

- [Panels and overlays](panels-and-overlays.md)
- [Actions and edge cases](actions-and-edge-cases.md)
- [Command palette and search](command-search.md)
- [Keyboard shortcuts](keyboard-shortcuts.md)

System UI:

- [Notifications and toasts](notifications-and-toasts.md)
- [Error, empty, and loading states](error-empty-loading-states.md)
- [Accessibility](accessibility.md)
- [Theming and i18n](theming-and-i18n.md)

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
  - appearance (theme)
```

## Related

- [Observability views](../observability/)
- [Runtime actions](../runtime-actions.md)
- [Image intelligence](../images.md)
- [Maintenance](../maintenance.md)
- [Technical stack frontend design](../technical-stack/frontend.md)
- [Design export audit](../../engineering/design-export-audit.md)
