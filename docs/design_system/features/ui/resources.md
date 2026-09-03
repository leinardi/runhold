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

> **Implementation availability:** Show consumers and Remove are both live as of v0.6 Phase 3.
> Remove opens the dangerous-action preflight; when it is disabled the tooltip names the real
> reason — in use, consumers unknown, or a driver/scope Runhold does not support removing.

A resource carrying `runhold.prune.protect=true` still offers the Remove action: the label blocks
*inside* the preflight, where an admin can read what they would be overriding and turn on an
explicit switch. Hiding the action instead would leave the operator with no way to learn why, and
the override is audited (`prune.protect_override`) precisely so that it can be offered.

The preflight also states the removal's scope, because a name does not reveal it: a Swarm-scoped
network, config or secret is removed for the whole cluster, while a local network or a volume is
removed on one node — and another node may hold a different resource of the same name.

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

> **Implementation availability:** live as of v0.6. The **Safe to remove** chip shows only
> resources whose consumer answer is `safe`; `unknown` is excluded, since it means the evidence
> needed to prove nothing is using the resource was missing.

## Networks

Columns: Name, Driver, Scope, Attachable, Internal, Used by, Safe to remove?, Actions.

> **Implementation availability:** live as of v0.6. **Used by** and **Safe to remove?** combine
> container attachments with Swarm service references. Missing, stale, or offline-agent inventory
> renders safety as **Unknown**, never as safe. Compose project-level declarations arrive in
> v0.6 Phase 6.2, so a network declared only by a fully-stopped Compose project still reads as
> unused until then.

Actions:

- Inspect.
- Show attached containers/services.
- Remove if unused.

## Volumes

Columns: Name, Driver, Mountpoint, Used by, Last seen used, Protected?, Reclaim candidate?, Actions.

> **Implementation availability:** live as of v0.6. Scope is retained because volumes are
> node-scoped; identity is (name, agent). **Used by**, **Last seen used**, **Protected?**, and
> **Reclaim candidate?** are backed by mount references, the protect label, and the observation
> and idle thresholds in `resources.reclaim_candidate_after`.

Actions:

- Inspect.
- Show consumers.
- Remove if unused.

Volume removal should be heavily guarded. See
[Actions and edge cases](actions-and-edge-cases.md#dangerous-action-preflight) for the canonical preflight requirements that apply to volume,
network, config, and secret removal.

## Configs and Secrets

Columns: Name, Created, Used by services, Labels, Safe to remove?, Actions.

> **Implementation availability:** live as of v0.6. **Used by services** and **Safe to remove?**
> come from Swarm service references, including scaled-to-zero services, which still hold what
> they declare. Config and secret objects are Swarm-only, so that reference set is the complete
> answer. Missing or stale reference data renders safety as **Unknown**, never as safe.
>
> **Metadata only** — secret values are never shown or stored by Runhold. See [Security](../security.md).

Actions:

- Inspect metadata.
- Show consumers.
- Remove if unused.

## Images

Columns: Reference, Registry, Update state, Release, Size, Failure, Policy source, Running digest, Remote digest, Last checked, Used by, Actions.

**Release** and **Update state** answer different questions and are deliberately separate columns: the update state says whether the tag this
reference already runs has moved, the release state whether a newer version exists behind a different tag. Only the first is something Runhold can
act on, so the release pill is violet (`--release`) when it names a newer version and neutral when it explains why there is none.

**Size** is the download size the registry declares for the platform behind the reported digest — the config blob plus every layer, compressed as the
registry stores them. It is not the space the image occupies on a node, where layers are decompressed and shared between images. An unsized
reference shows `—` rather than `0 B`: nothing has measured it, which is not the same as an empty image.

Platform is surfaced via multi-arch row expansion (click any multi-arch reference to see per-node platform and digest).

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
