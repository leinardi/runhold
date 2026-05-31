# Navigation and Layout

[Feature index](../README.md) / [UI](README.md) / Navigation and Layout

## Main Navigation

Keep the primary navigation small:

```text
Dashboard
Workloads
Containers
Resources
Nodes
Maintenance
Activity
Settings
```

The most important page should be **Workloads**, not Containers, because users normally think in terms of applications like `traefik`, `prometheus`,
`qbittorrent`, `jellyfin`, and `grafana`, not individual task container IDs.

## Global Layout

Recommended layout:

```text
┌───────────────────────────────────────────────────────────────┐
│ Top bar: cluster selector | search | command palette | user    │
├───────────────┬───────────────────────────────────────────────┤
│ Sidebar       │ Main content                                   │
│               │                                               │
│ Dashboard     │ Resource list / detail / workbench             │
│ Workloads     │                                               │
│ Containers    │                                               │
│ Resources     │                                               │
│ Nodes         │                                               │
│ Maintenance   │                                               │
│ Activity      │                                               │
│ Settings      │                                               │
└───────────────┴───────────────────────────────────────────────┘
```

Inside pages, avoid excessive tabs. Prefer cards, sections, drawers, and split panes.

## Viewports

The layout described above is the desktop default. On smaller screens the sidebar collapses to icons (tablet) or hides behind a hamburger button
(mobile), and panels and tables reflow accordingly. See [Viewports and responsive design](viewports.md) for the full breakpoint table and the
degradation rules.

## Top Bar

The top bar should contain:

- Cluster selector (if multi-cluster support is added — see [Roadmap §16.9](../roadmap.md#169-beyond-v08--unscheduled)).
- Global search.
- Command palette entry.
- User/session controls.
- Optional health indicator for controller or agent connectivity.

## Related

- [Command palette and search](command-search.md)
- [Keyboard shortcuts](keyboard-shortcuts.md)
- [Viewports and responsive design](viewports.md)
- [Dashboard](dashboard.md)
- [Workloads](workloads.md)
