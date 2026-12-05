# Node Detail — component map

[Engineering notes](../history/engineering-README.md) / Node Detail component map

What renders the Node Detail page, and how that lines up with the console prototype the page was
drawn from, `ui_kits/console/NodeDetail.jsx` in the Claude Design export at `90085d42`
([Design export](../design-export.md#design-export)); its names and line numbers are those at that
commit. The design now comes from the restored prototype, whose board for this page is
`docs/design_system/prototype/NodeDetail.dc.html`. The map came
first when the page was split, so the split would follow the design's seams rather than the file's,
and it is kept so the next reader can tell a deliberate divergence from a drift.

The behaviour contract is [`features/ui/nodes.md`](../../features/ui/nodes.md). This file is only about
which file holds which part. Its siblings are
[`workload-detail-component-map.md`](workload-detail-component-map.md) and
[`container-detail-component-map.md`](container-detail-component-map.md), which the same split
produced for the other two detail pages.

`NodeDetail.jsx` also carries the prototype's `Containers` view and its `ContainerCard`. Those
belong to the Containers page, not to this one, and are out of this map's scope.

## The prototype's parts, and what implements each

| Prototype part | Implemented by |
| --- | --- |
| `NodeDetail` (the whole view) | `pages/NodeDetailPage.vue` — wiring only: the two composables, the back link, and the grid the cards sit in |
| `nd-head` (title, `AgentPill`, leader tag, disk-pressure badge, meta line), the offline `block`, and the `actions` bar | `components/detail/NodeDetailHeader.vue` |
| `nd-grid` (the five `sumcard` tiles) | `components/detail/NodeSummaryTiles.vue` |
| "Workloads on this node" card | `components/detail/NodeWorkloadsCard.vue` |
| `PrunePreview` and `PruneNotRun` (both local to the prototype) | `components/detail/NodePrunePreviewCard.vue` |
| "Recent node events" card | `components/detail/NodeEventsCard.vue` |
| `DisabledAction` (local to the prototype) | `components/detail/ActionBtn.vue`, which carries the reason as a tooltip |
| The `onRunPrune` / `onViewContainers` / `onOpenAgentLogs` / `onOpenWorkload` / `onInspect` callbacks the prototype takes as props | `composables/useNodeDetailActions.ts` |
| The `node` object the prototype is handed | `composables/useNodeDetailQueries.ts` |
| The prune categories and their reclaimable foot | `components/maintenance/PrunePlanCategories.vue` and `RunOutcome.vue`, shared with the maintenance run views |

## Where the implementation diverges, and why

**The prune preview is admin-only.** The prototype has no roles, so its preview button is gated on
reachability alone. The plan dispatches to `POST /nodes/{id}/prune/plan`, which is in the admin
router group, so both the action bar's button and the card's own are disabled for a viewer with the
reason named — including when the request arrives as a `?preview=prune` deep link, which is gated on
the same check rather than on the link being well-formed.

**The meta line does not repeat the reclaimable figure.** The prototype's meta line is role, engine,
reclaimable, heartbeat (line 138). Ours drops the reclaimable entry: the Disk reclaimable tile sits
two rows below it with the same number, what it is a share of, and the colour that says whether it
matters.

**Recent node events are the audit log.** The prototype's timeline is three hardcoded rows.
`NodeEventsCard.vue` reads this node's last ten audit events and renders each one's result as the
dot's colour and its accessible name, so the card reports what Runhold actually did to this node.

**The workloads table shows the image's platform, and no stale marker.** The prototype adds a
`Stale` badge beside the state of every row while the agent is offline (line 242). The offline
banner above already says the whole page may be stale, so the per-row repeat was dropped; the page
still has `StaleMarker.vue` for surfaces that carry no banner. In its place each image reference
carries the architecture *this node* reported for it, read from the per-node image inventory — the
one fact in that row that differs between nodes running the same workload.

**Availability is read, not assumed.** The Swarm role tile's sub-line is hardcoded to "availability
active" in the prototype (line 190); it reports the node's own `availability` here, which is how a
drained node is visible at all.

## The seams the split follows

The page was 1,055 lines, and the ceiling in `max-lines` (`web/eslint.config.ts`) is 400:

- `useNodeDetailQueries` — what this node *is*: the projection, the one reachability answer every
  gated action reads, and the host readings the tiles show. Disk pressure is the verdict the
  problems projection already published for this node, not a percentage compared against a threshold
  here, so the badge cannot disagree with the dashboard row.
- `useNodeDetailActions` — what each action does and whether it may be taken. The preview and the
  run share one `usePrunePreflight`, because the confirmation's blast radius *is* the dry-run plan
  the card renders: asking the agent twice would cost a second audited dispatch and let the two
  answers differ.

The three cards below the tiles fetch the reads they render — tasks, services and images for the
workloads table, the audit page for the events card — through the same query keys the rest of the
app uses, so nothing is handed down a level purely to be displayed.
