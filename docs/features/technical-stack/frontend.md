# Frontend Design

[Feature index](../README.md) / [Technical Stack](README.md) / Frontend Design

## Vue Structure

Suggested frontend layout:

```text
web/
  src/
    app/
    components/
    composables/
    layouts/
    pages/
    router/
    api/
    types/
    stores/
    utils/
    styles/
```

Suggested route structure:

```text
/
/nodes
/nodes/:nodeId
/services
/services/:serviceId
/services/:serviceId/tasks
/services/:serviceId/logs
/containers
/containers/:containerId
/images
/networks
/volumes
/configs
/secrets
/jobs
/jobs/:jobId
/audit
/settings
```

## Component Strategy

Use small, focused Vue components.

Examples:

```text
ServiceStatusBadge.vue
DigestStatusBadge.vue
RollbackDetectedBadge.vue
AgentStatusBadge.vue
ResourceRiskBadge.vue
ServiceTaskTimeline.vue
ImageDigestPanel.vue
PruneReportPanel.vue
TerminalSession.vue
LogViewer.vue
ConfirmDangerDialog.vue
RawInspectJsonViewer.vue
```

Keep business logic in composables and API modules rather than large page components.

## TanStack Query Usage

Use query keys consistently.

Examples:

```ts
['nodes']
['node', nodeId]
['services']
['service', serviceId]
['service-tasks', serviceId]
['containers']
['container', containerId]
['jobs']
['job', jobId]
['audit', filters]
```

After mutations:

- Restart service -> invalidate service, tasks, events, audit.
- Refresh image -> invalidate service, tasks, images, job history.
- Prune node -> invalidate node disk usage, images, containers, prune reports.
- Remove resource -> invalidate corresponding resource list and audit.

## UI Principles

The UI should be dense enough for operators, polished enough to feel modern, explicit about dangerous actions, transparent about why updates are
allowed or blocked, focused on runtime truth, and not optimized for creating deployments.

Important UI concepts:

- Drift badges.
- Image digest comparison panels.
- Task failure timelines.
- Update/rollback forensic panel.
- Per-node agent status.
- Per-node prune reports.
- Maintenance job history.
- Full logs with filtering and follow mode.
- Terminal sessions with clear privilege warnings.

## Terminal UI

Use xterm.js.

Features:

- Configurable idle timeout.
- Reconnect support if feasible.
- Explicit close/kill session.
- Shell fallback from `/bin/bash` to `/bin/sh`.
- Clear message for distroless images.
- Audit metadata for terminal open/close.
- Do not record terminal contents by default.

## Related

- [UI structure](../ui/)
- [Logs](../observability/logs.md)
- [Terminal and exec](../observability/terminal.md)
