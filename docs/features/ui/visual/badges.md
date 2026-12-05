# Runhold Badges — Visual Contracts

How each badge and pill looks — its colours, glyphs, size, radius and type — is the design
snapshot's [badges.md](../../../design_system/docs/components/badges.md)
([foundations.md](foundations.md)). This page keeps what the spec owns: when each badge appears,
what it says and what it blocks, the accessibility rules, and the few looks the snapshot states
otherwise (each with a row in
[design-system-upstream.md](../../../internal/notes/design-system-upstream.md)).

Implementation: `web/src/styles/badges.css` and the components `StatusBadge`, `UpdateBadge`,
`ReleaseBadge`, `AgentPill`, `ConditionBadge`, `TypeChip` and `StaleMarker` in
`web/src/components/`.

> **Colour is never the only signal.** Every badge pairs a colour token with a text label and,
> where space allows, an icon glyph. This is mandatory for WCAG AA accessibility. See
> [accessibility.md](../accessibility.md).

---

## Status badge

The **headline runtime state** of a workload or container. Always icon + text; never colour alone.
Its look is the snapshot's [Status
badge](../../../design_system/docs/components/badges.md#status-badge). Three states it does not
list yet:

| State | Icon | Token |
| --- | --- | --- |
| `Stopped` | `square` | neutral (`--fg-muted` on `--surface-3`) |
| `Scaled to 0` | `square` | neutral (`--fg-muted` on `--surface-3`) |
| `Replaced` | `arrow-left-right` | neutral (`--fg-muted` on `--surface-3`) |

> **Two kinds of "paused".** `Paused` is an intentional state (docker pause) — neutral, no failure
> implied. `Update paused` is a Swarm update/rollback that stopped mid-flight after the failure
> ratio was hit — warn, it needs operator attention. Never collapse the two into one badge.
>
> **Ended is not failed.** `Stopped` is a container that ended the way `docker stop` ends one
> (SIGTERM or SIGKILL, with no OOM kill and no Engine error). `Replaced` is a Swarm task the
> scheduler shut down to put a newer one in its place. Both are neutral; an OOM kill, a failed or
> rejected task, or any other exit code is `Failed`. `Scaled to 0` is a replicated Swarm service an
> operator scaled to zero: nothing exited, so it is neither `Exited` nor `Failed`.

The running dot's pulse is removed under `prefers-reduced-motion`.

## Update badge

Discloses the **image/update policy outcome** — never a bare "update available". Each label carries
a tooltip stating exactly what Runhold will or won't do. Its look is the snapshot's [Update
badge](../../../design_system/docs/components/badges.md#update-badge); `Unknown` and `Local image`,
which the snapshot does not list yet, are neutral (`--surface-3` + `--fg-muted`).

| Label | Tooltip hint |
| --- | --- |
| `Current` | Running digest matches the declared reference. |
| `Update available` | Same reference, new digest — Runhold can apply it. |
| `Major available` | Newer major exists — informational; adopt via IaC. |
| `Pinned` | Semver-pinned tag; automatic refresh disabled by policy. |
| `Monitor only` | Policy: observe but never refresh. |
| `Unknown` | Running digest could not be read, so nothing was compared; no refresh is offered. |
| `Local image` | Built or loaded locally; no registry holds it, so nothing is checked or refreshed. |
| `Registry auth failed` | Cannot authenticate to registry; digest check skipped. |

When the owning agent is offline, the badge is greyed (no fill, `--border-default` border,
`--fg-faint` text) with a tooltip: *"Agent offline — this is registry data and may be stale."*

## Condition badges

A fixed vocabulary of **operational tags** describing a current runtime condition. They appear
alongside (never instead of) the status badge. Their look is the snapshot's [Condition
badges](../../../design_system/docs/components/badges.md#condition-badges); the console colours them
with the operational aliases in [tokens.md](tokens.md#operational-tokens).

> **Retired:** `manual-runtime-action`. A past operator action (restart / remove / refresh) is an
> Activity-log event, not a current runtime condition. The `--badge-manual` token has been removed.
>
> **Retired:** `unmanaged-resource` and Runhold's own reading of the `runhold.managed` label.
> Runhold manages no workload's declaration, so "unmanaged" was true of every one and told none
> apart. The `--badge-unmanaged` token has been removed. A maintenance job whose
> `include_labels` or `exclude_labels` names `runhold.managed` keeps matching it like any other
> label, so remove the label from a resource only after that job's selector stops naming it.

| Key | Readable label | Token |
| --- | --- | --- |
| `image-digest-drift` | Digest drift | `--badge-drift` |
| `rollback-detected` | Rollback detected | `--badge-rollback` |
| `orphaned-compose-container` | Orphaned container | `--badge-orphaned` |
| `agent-offline` | Agent offline | `--badge-agent` |

> `orphaned-compose-container` is emitted from the declared Compose project model only: the
> container's project must be configured on the node it runs on (`compose_projects`), that node's
> declarations must be current, and the project must no longer declare the container's service.
> Every other case — an unconfigured project, a stale or partial declaration set, an offline agent —
> shows no badge, because none of them can tell a deliberately stopped project from an orphaned one,
> and a badge that says "safe to delete" must not be guessed.

## Agent status pill

Surfaces node-agent connectivity as one of three states. `Degraded` means the agent is connected but
cannot reach its local Docker daemon. Appears in the node card header, node detail header, and
node-scoped summary tiles. Its look is the snapshot's [Agent status
pill](../../../design_system/docs/components/badges.md#agent-status-pill).

| State | Blocks |
| --- | --- |
| `Online` | Nothing |
| `Degraded` | Logs, terminal, restart, prune, remove on this node |
| `Offline` | Logs, terminal, restart, prune, remove on this node |

Offline is distinguished from Degraded by the hollow ring dot and its label, never by hue alone. See
[nodes.md — Agent Status](../nodes.md#agent-status) for the behavioral matrix. The Online dot's
pulse is removed under `prefers-reduced-motion`.

## Release badge

The repository publishes a newer version **tag** than the one running. Purely informational
(`principles.md` § 2.4): adopting a release means editing a declared reference, which is the
deployment's change to make, so this badge offers nothing to click.

The snapshot's [Release badge](../../../design_system/docs/components/badges.md#release-badge) is a
different component, Runhold's own new release, so this badge's look stays here until the snapshot
draws it: `.relbadge`, violet `--release-bg` / `--release-border` / `--release-fg`, `--radius-xs`,
20px high, an `arrow-up-circle` glyph, the kind (`Patch` · `Minor` · `Major`) and the version in
mono at 85% opacity.

It sits **beside** the update badge, never replacing it: `update` is what Runhold may do to the
declared reference, `release` is only what upstream published. The one exception is a `Major
available` update badge, which already names the newer version — saying it twice adds nothing.

**Never amber.** A newly published tag is awareness, not a warning. On the Images tab the same
information is a `.pill`, and there it must answer for every status, not only the three that name a
version: violet `.pill.release` when something newer exists, neutral for every explanatory answer
(nothing newer, a tag scheme not read, a failed check, a digest-pinned reference, detection off).
The colour means "there is something newer", never "something is wrong".

## Filter-bar controls

The filter bar has **four control roles in a fixed order**, and a page uses only the ones it needs —
never a fifth. How the controls look is the snapshot's (`FilterBar`, `QuickFilters`,
`FilterChip` and `SortChip` under [components](../../../design_system/components/)).

1. **Search** — free text over the row's identifying fields. Always leftmost.
2. **Quick filters** — the page's **one exclusive axis**, segmented in a single track with live
   counts. The enclosing track is what says "pick exactly one of these", which loose chips could
   not once facet menus joined the same bar. The track never breaks internally — the bar wraps and
   the group moves down whole.
3. **Facet chip** — single-select menu for an axis with many values (Type, Project, Node, Role,
   Time range), AND-ed with the quick filter. The chip shows the facet name while unset and the
   **chosen value** once set, and turns selected, so an active filter is never invisible. Counts are
   computed against the other active filters, and a value with no rows is omitted: a menu never
   offers a filter that returns nothing.
4. **Toggle chip** — independent boolean narrowing ("Safe to remove", "Check failed"). Stays a
   loose chip precisely because it is *not* part of an axis.

**Tail** — the sort chip, then `Clear filters` the moment any control leaves its default, then the
`X of Y` tally. The sort chip is presentation order, not a fifth role: it carries no selected
treatment, since a sort is always set, and `Clear filters` does not reset it
([workloads.md § Sort](../workloads.md#sort-v08)).

## Type chip

One canonical type label per workload: `Swarm` · `Compose` · `Standalone`. The label is identical
everywhere the workload appears: list, detail header, Containers owner column. Its look is the
snapshot's [Type chip](../../../design_system/docs/components/badges.md#type-chip).

## Stale marker

When the controller hasn't heard from an agent within its heartbeat window, affected rows get a
small `stale` marker, with a tooltip naming how long ago the last contact was. Its look is the
snapshot's [Stale marker](../../../design_system/docs/components/badges.md#stale-marker); the
console colours it with `--stale` / `--stale-bg` / `--stale-border`
([tokens.md](tokens.md#operational-tokens)).

**Never silently hide stale rows.** Operators must know when data is lagging. See
[states.md — Stale data](states.md#stale-data) for the rendering context.

---

## Related

- [Token reference](tokens.md)
- [Foundations](foundations.md)
- [Nodes — Agent status](../nodes.md#agent-status)
- [Accessibility](../accessibility.md#status-colours-and-badges)
