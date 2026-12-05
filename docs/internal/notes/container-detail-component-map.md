# Container Detail — component map

[Engineering notes](../history/engineering-README.md) / Container Detail component map

What renders the Container Detail page, and how that lines up with the console prototype the page
was drawn from, `ui_kits/console/ContainerDetail.jsx` in the Claude Design export at `90085d42`
([Design export](../design-export.md#design-export)); its names and line numbers are those at that
commit. The design now comes from the restored prototype, whose board for this page is
`docs/design_system/prototype/ContainerDetail.dc.html`. The map came first when the page was
split, so the split would follow the design's seams rather than the file's, and it is kept so the
next reader can tell a deliberate divergence from a drift.

The behaviour contract is [`features/ui/containers.md`](../../features/ui/containers.md). This file
is only about which file holds which part. Its sibling is
[`workload-detail-component-map.md`](workload-detail-component-map.md), which the same split
produced for Workload Detail.

## The prototype's parts, and what implements each

| Prototype part | Implemented by |
| --- | --- |
| `ContainerDetail` (the whole view) | `pages/ContainerDetailPage.vue` — wiring only: the two composables, the header and the grid |
| `detail-band` (crumbs, `dh-main`, `DetailActionBar`, overflow menu) | `components/detail/ContainerDetailHeader.vue` |
| `signal-stack` (the ownership note plus the state signals) | `components/detail/ContainerSignals.vue` |
| Section grid | `components/detail/ContainerDetailSections.vue` |
| `ownerType` | `components/detail/ownerType.ts` — the same name |
| `Section` / `KV` / `Signal` / `ActionBtn` / `DetailActionBar` / `CopyableId` / `SiblingList` | the same names under `components/detail/` |
| The `onLogs` / `onRestart` / `onStop` / `onRemove` … callbacks the prototype takes as props | `composables/useContainerDetailActions.ts` |
| The `data` object the prototype is handed | `composables/useContainerDetailQueries.ts` |
| The five sections that are nothing but a `KV` table (Identity, Ownership, Node context, Process, Resource limits) | their rows come from `composables/useContainerDetailRows.ts` |
| The fields the prototype reads straight off its fixture (`c.entrypoint`, `c.mounts`, `c.logDriver`, …) | `composables/useContainerInspectFacts.ts`, which reads them out of the real inspect document |

### Section grid, in the prototype's order

| Section | Column | Vue component |
| --- | --- | --- |
| Identity | 4 | `Section` + `KV` |
| Ownership / source | 4 | `Section` + `KV` |
| Node context | 4 | `Section` + `KV` |
| Runtime status | 6 | `ContainerRuntimeSection.vue` |
| Timing | 6 | `ContainerTimingSection.vue` |
| Image | 6 | `ContainerImageSection.vue` |
| Network | 6 | `ContainerNetworkSection.vue` |
| Storage | 6 | `Section` + `MountsTable.vue` |
| Process | 6 | `Section` + `KV` |
| Resource limits | 4 | `Section` + `KV` |
| Logs support | 4 | `Section` + `LogsSupport.vue` |
| Sibling instances | 4 | `Section` + `SiblingList.vue` |
| Metadata | 6 | `ContainerMetadataSection.vue` |
| Recent activity | 6 | `ActivitySection.vue` |

Every section, every column width and the section order match the prototype: unlike Workload Detail,
no section has been added to this grid and none is missing from it. That claim is about sections,
not about their contents — where individual rows differ, the next section records it.

## Where the implementation diverges, and why

**No distroless signal.** The prototype shows "Distroless image — no interactive shell" when the
image ships no shell. Nothing detects that yet, so the signal is not implemented. The other six —
agent offline, agent degraded, failed, exited, starting, desired-state mismatch, unsupported log
driver — are all present, with failed and exited as two signals where the prototype writes one with
a conditional word.

**No stale marker in the status line.** The prototype adds one when the agent is offline or the
health is stale. The `AgentPill` next to it already carries the agent state, and the reachability
signal below says when contact was last made, so a third statement of the same fact was dropped.

**Runtime status adds a CPU and a memory row.** The prototype's Runtime status section (lines
250-262) is State, Health, Restart count, Desired state, Current state, Exit code and Task error —
it reads no CPU or memory figure anywhere. `ContainerRuntimeSection.vue` appends two rows for them,
because a live reading is the first thing asked of a container that is misbehaving. They are an
on-demand agent sample that exists only while the page is open, so that component owns the query and
the em dash that stands in for a sample the agent could not take.

**Three rows the prototype has and we do not.** Resource limits has four rows in the prototype
(`CPU limit`, `Memory limit`, `CPU reservation`, `Mem reservation`, lines 322-327) and two in
`limitRows`: no reservation copy exists in the message catalogue, and a reservation is a Swarm
service spec field rather than a container-level one. Runtime status carries a Swarm-only
`Current state` row (line 257) that `ContainerRuntimeSection.vue` drops, the state badge in the
header already being the container's current state. Identity carries a `Name` row (line 210) that
`identityRows` drops, the name being the page's own title.

## The seams the split follows

The page was 1,087 lines, and the ceiling in `max-lines` (`web/eslint.config.ts`) is 400:

- `useContainerDetailQueries` — what this container *is*: itself, the agent that answers for it, and
  the workload that owns it. The agent's reachability is derived once here, because the bar, the
  letter shortcuts, the deep links and the signal stack must not disagree about it.
- `useContainerDetailActions` — whether each action may be taken (every gate sourced from the shared
  `actions/actionDefs.ts`, so this page, the container card and the command palette cannot drift)
  and what it does.
- `useContainerInspectFacts` — the inspect document read as the facts the sections display. A
  composable rather than a block of computeds in whichever component needed it first, because both
  the grid and the signal stack read from it.
- `useContainerDetailRows` — the label/value rows of the five sections that have no component of
  their own. Pure over its inputs, so the grid component stays a grid rather than half a page of row
  literals, and each row's source stays visible in one place.

Section components fetch the reads they render, through the same query keys, so nothing is handed
down a level purely to be displayed.
