# Resources

[Feature index](../README.md) / [UI](README.md) / Resources

> **Visual contracts:**
> layout → [`visual/layout.md`](visual/layout.md),
> states → [`visual/states.md`](visual/states.md).

---

Resources groups Docker objects that are not primary workloads: Networks, Volumes, Configs, Secrets,
and Images. Observation and actions remain together on the same surface.

## Layout

A tab strip across the top shows each resource type with an item count (e.g. "Networks 12"). Tabs:
**Networks / Volumes / Configs / Secrets / Images**. A path naming no tab (`/resources/widgets`)
opens Networks and replaces the path with `/resources/networks`; the bare `/resources` opens
Networks as it is.

Below the tab strip, a filter bar appears (see [Filter Bar](#filter-bar) below). Below the filter
bar, the data renders inside a single `.card` as a `.tbl` table. Every `<td>` carries a `data-label`
attribute for the mobile `.tbl.flip` behaviour — see [Viewports — Tables →
Cards](viewports.md#tables--cards).

The shared **Actions** column for each row contains: Inspect + Show consumers icon buttons, and a
Remove button gated by the safe-to-remove status. The Remove button is disabled with an explanatory
tooltip when the resource is still in use.

> **Implementation availability:** Show consumers and Remove are both live as of v0.6 Phase 3.
> A decided "in use" disables Remove, and the tooltip names the consumers. Otherwise Remove opens
> the dangerous-action preflight: when the consumers are unknown, or the driver or scope is one
> Runhold does not support removing, its Blocked? verdict states the reason and no override is
> offered (see [Alert dialogs](visual/layout.md#alert-dialogs)).

A resource carrying `runhold.prune.protect=true` still offers the Remove action: the label blocks
*inside* the preflight, where an admin can read what they would be overriding and turn on an
explicit switch. Hiding the action instead would leave the operator with no way to learn why, and
the override is audited (`prune.protect_override`) precisely so that it can be offered.

The preflight also states the removal's scope, because a name does not reveal it: a Swarm-scoped
network, config or secret is removed for the whole cluster, while a local network or a volume is
removed on one node — and another node may hold a different resource of the same name.

## Filter Bar

Each resource tab has its own filter bar, built from the same four control roles every list view
uses (see [Filter-bar controls](visual/badges.md#filter-bar-controls)). Resources needs only two of
them — a search and
independent boolean toggles — because its tabs already carry the axis a quick-filter group would.
The search, the toggles and the column sort live in the URL, the tab in its path
([List state in the URL](navigation.md#list-state-in-the-url)); a toggle the tab never shows is
dropped from a URL that names it:

```text
[ 🔍 Search name… ✕ ]  [✓ Safe to remove 6]  [🔒 Check failed 1]     ✕ Clear filters   3 of 12
```

- **Search** — live substring match against resource name. The `✕` button clears the input.
- **Safe to remove** (role 4) — toggle chip that, when active, shows only resources with no current
  consumers that Runhold may also remove (unused networks, volumes, configs, secrets, or dangling
  images). A resource the server reports as not removable — Docker's predefined `bridge`, `host`
  and `none`, the Swarm ingress network and gateway bridge `docker_gwbridge`, a plugin driver — is
  left out however unused it is. Hidden on the **Images** tab. Live count reflects the filtered
  result.
- **Check failed** (role 4) — **Images** tab only, and only when some reference has one or a link
  turned it on (`?failed=1`), so it can be switched off again: shows the
  references whose last update check failed. The failure is a state of the Update badge and its own
  **Failure** column, never a third verdict; this chip is how an operator finds those rows across a
  long list. These two stay loose toggles rather than a segmented group precisely because they are
  independent narrowings, not one axis.
- **No facet menus** — so the rule the other list views follow, that a selected value the menu no
  longer offers is shown as itself, has nothing to apply to here.
- **Clear filters** — appears the moment any control leaves its default.
- **Tally** — "X of Y" count updates as filters change.
- **Empty state** — when a filter narrows the tab to nothing, show a "Clear filters" link; with no
  filter set, show the tab's unfiltered empty state with no CTA. See [Error, empty, and loading
  states](error-empty-loading-states.md).

> **Implementation availability:** live as of v0.6. The **Safe to remove** chip shows only
> resources whose consumer answer is `safe` and whose `removalEligible` is true; `unknown` is
> excluded, since it means the evidence needed to prove nothing is using the resource was missing.
> The **Safe to remove?** column reads **Not removable** (lock icon, the server's
> `removalBlockedReason` as its tooltip) whenever `removalEligible` is false, whatever the consumer
> answer, and Remove is disabled with the same reason.

## Shared actions

Every tab's Actions column offers the same read-only pair, plus removal where the tab supports it:

- **Inspect** and **Show consumers** open the **same bottom runtime panel** in resource mode, as two
  tabs (**Consumers | Inspect**). Both are read-only, so neither is confirmed and neither is
  audited.
  - **Consumers** answers "what breaks if I remove this" *before* Remove is reached: one row per
      consumer (a service, a container or a Compose project) that uses the object, under a heading
      counting them ("2 consumers use this network"), saying how it declares it (attached / mounted
      at a path / config source / secret source / declared reference) and on which node, each row
      opening that workload. It is the same projection behind the **Used by** count and the **Safe
      to remove?** verdict, so the panel and the row that opened it cannot disagree. When the answer
      is `unknown` the list is still shown, marked as possibly incomplete — a stale list beside an
      explicit warning is more use than no list.
  - **Inspect** prints the object's raw `docker <kind> inspect` JSON. Secrets stay
      metadata-only: Docker never returns a secret's value, so there is nothing there to leak.
- **Remove** is gated on the consumer verdict and routes through the dangerous-action preflight. A
  blocked Remove names *which* refusal it is: "in use" is a decided answer, while an `unknown`
  consumer inventory is Runhold saying it cannot tell — never the same message.

> **Implementation availability:** the panel is live as of v0.6 Phase 3, backed by four read-only
> endpoints (`GET /api/{networks,volumes,configs,secrets}/{id}/inspect`) that return the daemon's
> own document. Two gaps remain. Consumer rows name the workload and its kind but not *how* it
> declares the object or which node it runs on: `ResourceConsumer` carries neither field, so adding
> those columns is an API change first. And the Images tab's Inspect shows Runhold's own record for
> the reference, labelled as such, because Docker has no cluster-wide `image inspect` — an image
> exists separately on each node.

## Networks

Columns: Name, Driver, Scope, Attachable, Internal, Used by, Safe to remove?, Actions.

> **Implementation availability:** live as of v0.6. **Used by** and **Safe to remove?** combine
> container attachments with Swarm service references. A Swarm task's container counts as its
> service, so a service and its tasks are one consumer; a task container whose service is gone stays
> a container consumer. Missing, stale, or offline-agent inventory renders safety as **Unknown**,
> never as safe. A configured Compose project's declared networks count too, under a **Compose
> project** consumer that links to the Workloads list filtered to that project. It is listed only
> when no container of the project lists the network — a project whose containers are gone still
> holds it — so a running project is counted once, as its containers. Volumes follow the same rule.

Actions: Inspect · Show consumers (attached containers and services) · Remove if unused — see
[Shared actions](#shared-actions).

## Volumes

Columns: Name, Driver, Mountpoint, Used by, Last seen used, Protected?, Reclaim candidate?, Actions.

> **Implementation availability:** live as of v0.6. Scope is retained because volumes are
> node-scoped; identity is (name, agent). **Used by**, **Last seen used**, **Protected?**, and
> **Reclaim candidate?** are backed by mount references, the protect label, and the observation
> and idle thresholds in `resources.reclaim_candidate_after`.

Actions: Inspect · Show consumers · Remove if unused — see [Shared actions](#shared-actions).

Volume removal should be heavily guarded. See [Actions and edge
cases](actions-and-edge-cases.md#dangerous-action-preflight) for the canonical preflight
requirements that apply to volume, network, config, and secret removal.

## Configs and Secrets

Columns: Name, Created, Used by services, Labels, Safe to remove?, Actions.

> **Implementation availability:** live as of v0.6. **Used by services** and **Safe to remove?**
> come from Swarm service references, including scaled-to-zero services, which still hold what
> they declare. Config and secret objects are Swarm-only, so that reference set is the complete
> answer. Missing or stale reference data renders safety as **Unknown**, never as safe.
>
> **Metadata only** — secret values are never shown or stored by Runhold. See
> [Security](../security.md).

Actions: Inspect (metadata only) · Show consumers · Remove if unused — see
[Shared actions](#shared-actions).

## Images

Columns: Reference, Registry, Update state, Release, Size, Failure, Policy source, Running / remote
digest, Last checked, Used by, Actions. Every column sorts except the digests and Actions: a digest
is a hash, and its order means nothing. Release sorts on its status, Used by on its count.
**Used by** counts one consumer per workload: a Swarm task's container is not counted beside its
own service. **Show consumers** names each one; its footer says the list is informational, because
an image has no Remove for its consumers to block.

The eleven columns fit beside the sidebar at 1440 px, so the pinned Actions column covers no other
column (QA-134). They fit by saying less, never by wrapping a pill: a pill broken over two lines
stops reading as one status. The update badge leaves out the version range of Major available,
which the Release pill beside it names and its tooltip keeps; it shortens Registry auth failed to
Auth failed, which the Failure column beside it explains. The Release pill names only the kind
(Major · 17.0), since its header already says Release. The two digests share one column. Only text
wraps: the reference, the registry and the last-check age. Narrower, the table scrolls inside its
wrapper.

**Failure** names the class of the last check's failure in words (No credential, Rate limited, …),
with the registry's own detail on hover; a class newer than the console reads verbatim (QA-186). A
reference with more than one node entry offers an expander, which names what its entries differ by:
distinct platforms first, then digests, then nodes. One platform pulled at two digests reads
"+ 2 digests", never "+ 2 platforms" (QA-182). Expanded, it lists each entry's platform, its node
by name and its digest.

**Release** and **Update state** answer different questions and are deliberately separate columns:
the update state says whether the tag this reference already runs has moved, the release state
whether a newer version exists behind a different tag. Only the first is something Runhold can act
on, so the release pill is violet (`--release`) when it names a newer version and neutral when it
explains why there is none.

**Size** is the download size the registry declares for the platform behind the reported digest —
the config blob plus every layer, compressed as the registry stores them. It is not the space the
image occupies on a node, where layers are decompressed and shared between images. An unsized
reference shows `—` rather than `0 B`: nothing has measured it, which is not the same as an empty
image.

**Running / remote digest** holds the running digest above the registry's answer, each in the
head…tail short form every digest surface uses, without its `sha256:` prefix, which keeps it on one
line; the full digest is in its title. The running digest is read from the node. An image the
engine keeps no `RepoDigests` for (built or loaded locally) has none: the field reads `—`, and
the update state reads **Unknown** with the reason that nothing was compared, never Update
available (Q-1, QA-172). The remote digest is the registry's answer to the same reference, and it
has three renderings, because "the same digest", "a different digest" and "no answer" are three
different facts: a running digest equal to the remote digest or its index digest reads as a quiet
`same`, as the verdict reads it; a differing digest carries the warn tone the forensics diff uses
(a refresh would move to it), and an absent one — policy skipped the check, or the check failed —
reads as `—` with the reason on hover, never as `same`.

**Last checked** qualifies the verdict above it: a verdict without its freshness is unqualified. It
is the age of the last check (`lastCheckAt`), absolute on hover as every row time is. A failed last
check reads "failed 6m ago" in the danger tone, so a fresh time never vouches for a check that did
not answer; an image no check has reached reads "not checked".

**Re-check** is a per-row action in the Actions column. A check is monitor-only — it reads the
registry and mutates nothing — so it is not confirmed and not audited, and its progress is **inline
on the button** (idle → checking… → done ✓), never a modal. A failed check returns the button to
idle so it can be retried and reports why in a toast that links to registry settings. A note above
the table states the guarantee: re-checking never changes what is running.

Platform is surfaced via multi-arch row expansion (click any multi-arch reference to see per-node
platform and digest).

A row is one image: its base reference, meaning the normalized registry, repository and tag without
a digest. `nginx:1.27`, `docker.io/library/nginx:1.27` and the `nginx:1.27@sha256:…` that
`docker stack deploy` writes into a spec are one row, and the row's detail, Re-check and refresh
history all use that identity. Every workload on the row contributes a state: services, Compose
services and standalone containers alike. Each state is derived from that workload's own running
digest against the check's platform and index digests, and the most actionable one is the row's.
One stale workload therefore makes the row stale. The running digest the row shows is the digest
of the workload whose state won, so the digest and the verdict beside it describe the same
workload.

Images belong under Resources, but workload image/update panels should be the primary way users
encounter image status. The Images tab supports cross-resource investigations by image reference,
digest, registry failure, platform, and policy.

The **Safe to remove** chip is hidden on the Images tab; use the Used by column and Policy column to
assess removability.

Actions: Re-check · Inspect · Show consumers — see [Shared actions](#shared-actions). Images have no
Remove action. Their Inspect tab shows Runhold's own image record rather than a `docker image
inspect` from one node: an image reference is cluster-wide, and the per-node object it resolves to
is what the multi-arch expansion already reports.

## Related

- [Image intelligence](../images.md)
- [Runtime resource removal actions](../runtime-actions.md)
- [Volume safety](../edge-cases.md#1510-volume-safety)
- [Actions and edge cases](actions-and-edge-cases.md)
- [Error, empty, and loading states](error-empty-loading-states.md)
- [Viewports](viewports.md)
