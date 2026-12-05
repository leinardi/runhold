# Workload Detail — component map

[Engineering notes](../history/engineering-README.md) / Workload Detail component map

What renders the Workload Detail page, and how that lines up with the console prototype the page was
drawn from, `ui_kits/console/WorkloadDetail.jsx` in the Claude Design export at `90085d42`
([Design export](../design-export.md#design-export)); its names and line numbers are those at that
commit. The design now comes from the restored prototype, whose board for this page is
`docs/design_system/prototype/WorkloadDetail.dc.html`. The
map came first when the page was split, so the split would follow the design's seams rather than
the file's, and it is kept so the next reader can tell a deliberate divergence from a drift.

The behaviour contract is [`features/ui/workloads.md`](../../features/ui/workloads.md);
this file is only about which file holds which part.

## The prototype's parts, and what implements each

| Prototype part | Implemented by |
| --- | --- |
| `WorkloadDetail` (the whole view) | `pages/WorkloadDetailPage.vue` — wiring only: the composables, and which per-kind grid renders |
| `detail-band` (back link, `dh-main`, `DetailActionBar`, overflow menu) | `components/detail/WorkloadDetailHeader.vue` |
| `signal-stack` | `components/detail/SwarmWorkloadDetail.vue` |
| Spec sections grid | `components/detail/SwarmWorkloadDetail.vue` |
| `ImagePanel` (local to the prototype) | `components/detail/ImageUpdateSection.vue` |
| `ForensicsPanel` (local to the prototype) | `components/ForensicsPanel.vue` |
| `Section` / `KV` / `Signal` / `ActionBtn` / `DetailActionBar` | the same names under `components/detail/` |
| The reason matrix behind every disabled action (`refreshTip` and its siblings) | `composables/useWorkloadActionReasons.ts` |
| The `onRefresh` / `onRestart` / `onOpenLogs` … callbacks the prototype takes as props | `composables/useWorkloadDetailActions.ts` |
| The `data` object the prototype is handed | `composables/useWorkloadDetailQueries.ts` |

### Section grid, in the prototype's order

| Section | Column | Vue component |
| --- | --- | --- |
| Image & update | 8 | `ImageUpdateSection.vue` |
| Identity & ownership | 4 | `Section` + `KV`, rows built in `SwarmWorkloadDetail.vue` |
| Update & rollback forensics | 12 | `Section` + `ForensicsPanel.vue` |
| Digest refresh history | 12 | `Section` + `RefreshHistoryTable.vue` — **not in the prototype**, see below |
| Placement | 4 | `PlacementSection.vue` |
| Runtime resources | 8 | `RuntimeResourcesSection.vue` |
| Configuration metadata | 6 | `ConfigurationSection.vue` |
| Logs support | 6 | `Section` + `LogsSupport.vue` |
| Instances | 12 | `TaskInstancesSection.vue` |
| Recent activity | 6 | `ActivitySection.vue` |
| Event timeline | 6 | `TimelineSection.vue` |

Every column width matches the prototype.

## Where the implementation diverges, and why

**One prototype view, two Vue grids.** The prototype renders Swarm, Compose and standalone
workloads through one component, because its data is a fixture. A Compose or standalone id resolves
on none of the `/api/services` routes, so the real page splits: `SwarmWorkloadDetail.vue` for a
service, `ContainerWorkloadDetail.vue` for the container-backed kinds. The band above them is
shared, and reads the workload projection, which answers for all three.

**Digest refresh history is ours.** The section landed with same-reference digest refresh, after
the kit was drawn. It sits between forensics and placement because both of those are about the last
rollout and this is the list of them.

**Stop is not on the band.** The prototype's overflow menu carries Stop for the standalone and
Compose kinds. Stop is a container action here (`actions/actionDefs.ts` lists it under
`containerActions`, not `workloadActions`), so it is offered on the instance rows in
`InstancesSection.vue`, where the container it stops is named, rather than on a band above a list
of them.

**Four signals, not eight.** The prototype lists reachability, failed, updating, rollback,
registry-auth, job-complete, distroless and unsupported-log-driver. Four are implemented as signals
(reachability, failed, updating, unsupported log driver). Rollback is shown by the forensics panel
and registry-auth by the update badge, both with more detail than a signal line carries. Job
completion and distroless have no signal yet.

**Condition badges sit in the status row.** The prototype puts them in a `badge-row` of their own
under the substatus line. They are in the substatus line itself here, which wraps — the row is
already flex-wrap, and a second row for what is usually zero or one badge left a gap on most
workloads.

**Recent activity has no "view all" link.** The prototype's section header carries one; the section
component takes no `right` slot. The activity page is one click away in the sidebar, and the link
would be the only per-section navigation on the page.

## The seams the split follows

Three composables rather than two, because the page's script would otherwise be one file over the
400-line ceiling in `max-lines` (`web/eslint.config.ts`):

- `useWorkloadDetailQueries` — what this workload *is*: the id's kind, the projections that answer
  for it, and the single reachability answer every gated action reads.
- `useWorkloadActionReasons` — whether each action *may* be taken, and the sentence that says why
  not. One place, because six actions share the reachability reason and four share the admin one.
- `useWorkloadDetailActions` — what each action *does*: the confirmation it opens, the mutation it
  dispatches, and the two triggers that are not clicks (the `?confirm=` and `?runtime=` deep links,
  and the letter shortcuts), each reading the states above so no trigger can dispatch something the
  bar reports as blocked.

Section components fetch the reads they render, through the same query keys, so nothing is handed
down a level purely to be displayed. `tasks` and `nodes` are read both by the page (for
reachability) and by the Swarm grid (for placement and instances); that is one cache entry, not two
requests.
