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
/workloads
/workloads/:workloadId
/workloads/:workloadId/instances
/workloads/:workloadId/logs
/containers
/containers/:containerId
/nodes
/nodes/:nodeId
/resources/networks
/resources/volumes
/resources/configs
/resources/secrets
/resources/images
/maintenance
/maintenance/:jobId
/activity
/settings
```

Routes mirror the sidebar nav in [`ui/navigation.md`](../ui/navigation.md). Resources
(`/resources/*`) are grouped under a shared prefix matching the Resources nav entry.

## Visual Source of Truth

Components must consume tokens from [`docs/design_system/tokens.md`](../../design_system/tokens.md)
and visually match the prototype at
[`ui_kits/console/`](../../design_system/ui_kits/console/index.html). Visual contracts (badge
anatomy, skeleton, layout grids, iconography) live in
[`docs/design_system/components/`](../../design_system/components/).

Production UI components use shadcn-vue with Reka UI primitives and Tailwind utility classes.
Generated shadcn-vue components live under `web/src/components/ui/`; product-specific components
compose those primitives rather than forking generated component internals. Runhold semantic tokens
remain the source of truth, and `web/src/styles/tokens.css` maps them to the CSS variables expected
by shadcn-vue.

Use `lucide-vue-next` for icons, with the stroke and sizing rules in
[`docs/design_system/components/iconography.md`](../../design_system/components/iconography.md). Use
`vue-sonner` for toast notifications.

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
confirm/ConfirmDialog.vue
RawInspectJsonViewer.vue
```

Keep business logic in composables and API modules rather than large page components.

Page and component implementation conventions:

- Pages orchestrate data fetching, route state, filter state, and layout.
- Reusable components render UI and receive explicit props for runtime state, disabled reasons, and
  ownership metadata.
- Generated `components/ui/*` files provide low-level primitives; Runhold components own
  product-specific behavior and copy.
- Overlays, drawers, dialogs, tooltips, buttons, inputs, badges, skeletons, and toast mounting use
  shadcn-vue/vue-sonner primitives.
- Do not introduce a full Nuxt application, Nuxt routing, SSR, GraphQL, or class-based Vue
  components.

## TanStack Query Usage

Use query keys consistently.

Examples:

```ts
['workloads']
['workload', workloadId]
['workload-instances', workloadId]
['workload-logs', workloadId]
['nodes']
['node', nodeId]
['containers']
['container', containerId]
['maintenance-jobs']
['maintenance-job', jobId]
['activity', filters]
```

After mutations:

- Restart workload -> invalidate workload, workload-instances, activity.
- Refresh image -> invalidate workload, workload-instances, resources/images, maintenance-job
  history.
- Prune node -> invalidate node disk usage, resources/images, containers, maintenance-job history.
- Remove resource -> invalidate corresponding resource list and activity, and remove (not
  invalidate) the removed object's cached inspect.

### Agent round-trip queries

Inspects and on-demand stats dispatch to a node and wait for its answer, so a refetch costs an agent
round trip rather than a controller read. Their keys live under their own root, `['agent-read']`
(`agentReadKeys` in `web/src/api/agentReads.ts`), never nested under a list root such as
`serviceKeys.all`: TanStack matches invalidations by prefix, and `inventory.updated` invalidates the
list roots on every inventory change — many times a second during a rollout.

The rule for what may invalidate them: **an inspect document changes when the spec changes, not
when a task moves.**

- Only a spec change refetches an inspect: `digest_refresh.applied` and the digest-refresh mutation
  invalidate the service's inspect. Restart and remove do not — a restart does not change a spec.
- No other stream event touches `['agent-read']` — not `inventory.updated`, the status and rollout
  events, `docker.event`, `audit.event` or `agent.status_changed`. Container inspects get no event
  invalidation at all; refetch-on-mount and `staleTime` bound their staleness.
- Stats never refetch on an event: they poll, and that is their contract.
- Removing a resource evicts its inspect with `removeQueries`, since the list invalidation no
  longer reaches it.
- The Topbar Refresh button's bare `invalidateQueries()` still reaches them, deliberately: an
  explicit refresh is the operator asking the agents.

## UI Principles

The UI should be dense enough for operators, polished enough to feel modern, explicit about
dangerous actions, transparent about why updates are allowed or blocked, focused on runtime truth,
and not optimized for creating deployments.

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
- Explicit end-session action (Runhold stops managing the session; it does not terminate the
  process).
- Shell fallback from `/bin/bash` to `/bin/sh`.
- Clear message for distroless images.
- Audit metadata for terminal open/close.
- Do not record terminal contents by default.

## Related

- [UI structure](../ui/)
- [Navigation and layout](../ui/navigation.md)
- [Logs](../observability/logs.md)
- [Terminal and exec](../observability/terminal.md)
