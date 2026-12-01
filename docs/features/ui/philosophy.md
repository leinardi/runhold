# UX Philosophy

[Feature index](../README.md) / [UI](README.md) / UX Philosophy

Runhold is an object-centric runtime workbench.

The UI should not be structured around disconnected feature categories such as Observability,
Actions, Maintenance, Logs, Terminal, and Resources. That model forces operators to notice a problem
in one place and navigate elsewhere to act on it.

Instead, users should select an object and see the full operational context for that object:

```text
Current state
Relevant warnings
Image/update status
Relationships
Recent events
Common actions
Deep actions: logs, terminal, inspect, history
```

## Object Workbench Model

The main UI should be a runtime workbench. A resource detail view should combine observation and
action in one contextual surface.

For example, a workload page should expose logs, terminal, image status, restart, digest refresh,
inspect, events, and related resources without forcing navigation across unrelated pages.

## Resource Detail Pattern

For almost every object, use the same structure:

```text
Header
  name, type, status, important badges

Action bar
  common safe actions visible
  dangerous actions behind confirmation menu

Summary cards
  status, image, placement, health, update state

Primary body
  object-specific data

Timeline
  recent events and actions

Related resources
  links to connected objects
```

### Reference grid

The canonical layout for detail views is a single scrollable page: a sticky identity and action
band, the state signals that apply, then titled sections on `.wd-grid`, a 12-column grid in which
each section spans some columns, activity and timeline last. The cards of one row share the height
of the tallest.

At ≤ 1024 px the grid collapses to a single column. See [Viewports — Detail and Settings
Grids](viewports.md#detail-and-settings-grids).

Used by [Workload Detail](workloads.md#workload-detail), [Container
Detail](containers.md#container-detail) and the [job detail](maintenance.md#job-detail). [Node
Detail](nodes.md#node-detail) keeps `.detail-grid` (`1fr 320px`): a main column and a 320px
sidebar.

This consistency makes the UI easy to learn.

## Avoid Too Many Tabs

Tabs are acceptable only for deep views of the same object. Avoid turning workload detail into a tab
maze like:

```text
Overview | Logs | Terminal | Inspect | Events | Resources | Update | Metrics
```

Prefer a single overview with status, image/update, tasks or containers, recent events, related
resources, and action buttons.

Logs, terminal, and inspect should open as contextual panels, drawers, or full-screen workspaces
from the action bar.

Maybe use tabs only for technical subviews inside inspect:

```text
Pretty | Raw JSON | Diff
```

## Principle

Runhold is object-centric and context-preserving. It does not separate monitoring from operations;
it shows the current runtime truth of each Docker object and places the allowed actions directly
beside that truth.
