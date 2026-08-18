# Resources

[Feature index](../README.md) / [UI](README.md) / Resources

> **Canonical UI:** [`ui_kits/console/index.html`](../../design_system/ui_kits/console/index.html) → Resources.
> Implemented in [`ui_kits/console/Resources.jsx`](../../design_system/ui_kits/console/Resources.jsx).
>
> **Visual contracts:**
> layout → [`components/layout.md`](../../design_system/components/layout.md),
> states → [`components/states.md`](../../design_system/components/states.md).

---

Resources groups Docker objects that are not primary workloads: Networks, Volumes, Configs, Secrets, and Images. Observation and actions remain
together on the same surface.

## Layout

A tab strip across the top shows each resource type with an item count (e.g. "Networks 12"). Tabs: **Networks / Volumes / Configs / Secrets / Images
**.

Below the tab strip, a filter bar appears (see [Filter Bar](#filter-bar) below). Below the filter bar, the data renders inside a single `.card` as
a `.tbl` table. Every `<td>` carries a `data-label` attribute for the mobile `.tbl.flip` behaviour — see
[Viewports — Tables → Cards](viewports.md#tables--cards).

The shared **Actions** column for each row contains: Inspect + Show consumers icon buttons, and a Remove button gated by the safe-to-remove
status. The Remove button is disabled with an explanatory tooltip when the resource is still in use.

> **Implementation availability:** v0.5 renders Inspect and a blocked Remove affordance; consumer
> inventory is not yet available, so Show consumers and safety-gated removal become live in v0.6.

## Filter Bar

Each resource tab has its own filter bar with a consistent structure:

```text
[ 🔍 Search name…  ✕ ]  [Safe to remove ✓]        3 of 12
```

- **Search** — live substring match against resource name. The `✕` button clears the input.
- **Safe to remove** — toggle chip that, when active, shows only resources with no current consumers (unused networks, volumes, configs, secrets, or
  dangling images). Hidden on the **Images** tab. Live count reflects the filtered result.
- **Tally** — "X of Y" count updates as filters change.
- **Empty state** — when no rows match, show a "Clear filters" link. See [Error, empty, and loading states](error-empty-loading-states.md).

> **Implementation availability:** v0.5 provides Search and Tally. The **Safe to remove** chip
> becomes live in v0.6 with consumer inventory; it must not appear from incomplete safety data.

## Networks

Columns: Name, Driver, Scope, Attachable, Internal, Used by, Safe to remove?, Actions.

> **Implementation availability:** v0.5 exposes the metadata-backed Name, Driver, Scope,
> Attachable, and Internal columns. **Used by** and **Safe to remove?** become live in v0.6, after
> consumer inventory combines container attachments with Swarm and Compose service references.
> Missing, stale, or offline-agent inventory renders safety as **Unknown**, never as safe.

Actions:

- Inspect.
- Show attached containers/services.
- Remove if unused.

## Volumes

Columns: Name, Driver, Mountpoint, Used by, Last seen used, Protected?, Reclaim candidate?, Actions.

> **Implementation availability:** v0.5 exposes Name, Driver, Scope, and Mountpoint metadata. Scope
> is retained because volumes are node-scoped in current inventory. **Used by**, **Last seen used**,
> **Protected?**, and **Reclaim candidate?** become live in v0.6 with volume consumer and usage
> inventory.

Actions:

- Inspect.
- Show consumers.
- Remove if unused.

Volume removal should be heavily guarded. See
[Actions and edge cases](actions-and-edge-cases.md#dangerous-action-preflight) for the canonical preflight requirements that apply to volume,
network, config, and secret removal.

## Configs and Secrets

Columns: Name, Created, Used by services, Labels, Safe to remove?, Actions.

> **Implementation availability:** v0.5 exposes metadata-backed columns only. **Used by services**
> and **Safe to remove?** become live in v0.6, when service-reference inventory includes Swarm and
> Compose services, including scaled-to-zero services. Missing or stale reference data renders
> safety as **Unknown**, never as safe.
>
> **Metadata only** — secret values are never shown or stored by Runhold. See [Security](../security.md).

Actions:

- Inspect metadata.
- Show consumers.
- Remove if unused.

## Images

Columns: Reference, Registry, Update state, Failure, Policy source, Running digest, Remote digest, Last checked, Used by, Actions.

Platform is surfaced via multi-arch row expansion (click any multi-arch reference to see per-node platform and digest). Size is not yet available (requires registry manifest size fetching — deferred).

Images belong under Resources, but workload image/update panels should be the primary way users encounter image status. The Images tab supports
cross-resource investigations by image reference, digest, registry failure, platform, and policy.

The **Safe to remove** chip is hidden on the Images tab; use the Used by column and Policy column to assess removability.

## Related

- [Image intelligence](../images.md)
- [Runtime resource removal actions](../runtime-actions.md)
- [Volume safety](../edge-cases.md#1510-volume-safety)
- [Actions and edge cases](actions-and-edge-cases.md)
- [Error, empty, and loading states](error-empty-loading-states.md)
- [Viewports](viewports.md)
