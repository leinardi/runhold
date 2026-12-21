# Frontend Design

[Feature index](../README.md) / [Technical Stack](README.md) / Frontend Design

## Vue Structure

The source layout is `api/`, `components/` (with the vendored `components/ui/`), `composables/`,
`layouts/`, `pages/`, `router/`, `i18n/`, `lib/`, `demo/` and `styles/` under `web/src/`. The
routes are defined in [`web/src/router/routes.ts`](../../../web/src/router/routes.ts).

Routes mirror the sidebar nav in [`ui/navigation.md`](../ui/navigation.md). Resources
(`/resources/:type?`) are grouped under a shared prefix matching the Resources nav entry.

## Visual Source of Truth

The design comes from two claude.ai artifacts, the Runhold prototype and the Runhold Design System,
pinned unedited in `docs/design_system/` ([Design
export](../../internal/design-export.md#design-export)). The design wins on how the console looks:
the prototype's boards under `docs/design_system/prototype/` and the design system's component
contracts. The pages under [`docs/features/ui/`](../ui/README.md) win on behavior and copy, and
[`decisions.md`](decisions.md) over both. Visual contracts (badge anatomy, skeleton, layout grids,
iconography) live in [`docs/features/ui/visual/`](../ui/visual/foundations.md).

Components must consume tokens from [`docs/features/ui/visual/tokens.md`](../ui/visual/tokens.md).
`web/src/styles/tokens.css` defines every design token with the design system's value; the
`design snapshot` hook (`scripts/design-import.mjs --check`) compares the two per theme and
density, and allows only the app-only tokens the script names.

Production UI components use shadcn-vue with Reka UI primitives and Tailwind utility classes.
Generated shadcn-vue components live under `web/src/components/ui/`; product-specific components
compose those primitives rather than forking generated component internals. Runhold semantic tokens
remain the source of truth, and `web/src/styles/tokens.css` maps them to the CSS variables expected
by shadcn-vue.

Use `@lucide/vue` for icons, with the stroke and sizing rules in
[`docs/features/ui/visual/iconography.md`](../ui/visual/iconography.md). Use `vue-sonner` for toast
notifications.

## Languages

The catalogs are JSON files under `web/src/i18n/locales/<tag>/`, compiled at build time. English is
bundled; every other language is a chunk that `web/src/i18n/localeSwitch.ts` downloads when it is
used. To add one: write its catalog, list its tag in `SUPPORTED_LOCALES` and its import in
`CATALOGS`, and add its units, punctuation and first day of the week where they differ. The
`locales` test then holds it to the English keys, placeholders and the plural forms of the language,
and `make locale-screenshots LOCALE=<tag>` takes the whole console in it for a review, and reports
text that is cut off. The rules for the strings are in [Theming and
internationalisation](../ui/theming-and-i18n.md#internationalisation).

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
- Explicit end-session action, which ends the session's shell ([Terminal
  Tab](../ui/panels-and-overlays.md#terminal-tab)).
- Shell fallback from `/bin/bash` to `/bin/sh`.
- Clear message for distroless images.
- Audit metadata for terminal open/close.
- Do not record terminal contents by default.

## Related

- [UI structure](../ui/)
- [Navigation and layout](../ui/navigation.md)
- [Logs](../observability/logs.md)
- [Terminal and exec](../observability/terminal.md)
