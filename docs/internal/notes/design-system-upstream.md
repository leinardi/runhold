# Design system changes to send upstream

The design lives in two claude.ai artifacts, pinned unedited in `docs/design_system/`
([Design export](../design-export.md#design-export)). A change the repository needs from the design
is never made in the snapshot: it is listed here, then worked off by publishing it to the artifacts
and syncing (`design-sync`). Remove an entry in the sync commit that brings it.

Paths are relative to `docs/design_system/`, the snapshot the notes were last checked against
(2026-12-04); a `features/` path is the spec page under `docs/features/`. The fixture,
`prototype/assets/8b6f14c5….js`, is `web/src/demo/data.js` as of the batch (a) sync.

The notes are worked off in batches, one sync commit each, in this order. A note that touches more
than one batch sits in the one that carries most of it, and names the others under "Also in".

## (a) Fixture

Done in the batch (a) sync (2026-12-04): the prototype loads `web/src/demo/data.js` as
`prototype/assets/8b6f14c5….js`. The notes it fixed only in part moved to (c), and an (a) still
named under "Also in" is a fixture part `data.js` does not carry yet.

## (b) Copy and wording

Done in the batch (b) sync (2026-12-04). Its two parts in design-system component files moved to
(d), which rebuilds `components/bundle.js`.

## (c) States and behavior

Done in the batch (c) to (e) syncs (2026-12-04 and 2026-12-05). The last three rows contradicted
the console; the user had them settled on what serves the operator best, not by precedence: a
Compose or standalone card acts on its sole container and refuses with several (the console and
`workloads.md` now say so for Terminal, Inspect and Remove too); run times read in the viewer's
zone, and a cadence names the schedule's zone (`maintenance.md`); and an exited container's badge
reads its exit code, so exit 0 is Complete (`containers.md` § Attention tiers).

## (d) Components and CSS

This section's rows are done in the batch (d1) and (d2a) syncs (2026-12-04); the component and CSS
parts of the (c) and (e) rows shipped with those rows: `components/bundle.js` is rebuilt from
`components/src/`, and `bundle.css` repeats each style edit.

## (e) Tokens

Done in the batch (e) sync (2026-12-05): `--modal-w`, `--modal-icon` and the shell's `--topbar-h`
are in `tokens.json`, `tokens.md` and the generated `tokens.css`, and `dialog.css` reads the
modal two.

## (f) Looks the spec still states

Visual rules the spec pages keep because the console draws them and the snapshot does not say the
same (2026-12-05). Once a row lands upstream, its rule leaves the spec page for a pointer.

| Note | Spec page | Console |
| --- | --- | --- |
| The operational aliases `--agent-*`, `--badge-*` and `--stale*` | [tokens.md § Operational tokens](../../features/ui/visual/tokens.md#operational-tokens) | `web/src/styles/tokens.css` |
| Status badges Stopped and Scaled to 0 (`square`) and Replaced (`arrow-left-right`), neutral | [badges.md § Status badge](../../features/ui/visual/badges.md#status-badge) | `StatusBadge.vue` |
| Update badges Unknown and Local image, neutral | [badges.md § Update badge](../../features/ui/visual/badges.md#update-badge) | `UpdateBadge.vue` |
| The offline-greyed update badge; the snapshot contradicts itself on it | [badges.md § Update badge](../../features/ui/visual/badges.md#update-badge) | `UpdateBadge.vue` |
| Empty-state body in `--fg-muted`, not `--fg-subtle` | [states.md § Empty states](../../features/ui/visual/states.md#empty-states) | `EmptyState.vue` |
| A toast without a severity has a `--border-default` border; its actions are `--primary` links, not buttons | [states.md § Toasts](../../features/ui/visual/states.md#toasts) | `web/src/styles/main.css` |
| The workload Release badge (`.relbadge`, violet, `arrow-up-circle`, the kind) and its Images-tab pill; never amber. The snapshot's Release badge is Runhold's own release | [badges.md § Release badge](../../features/ui/visual/badges.md#release-badge) | `ReleaseBadge.vue` |
| A refusal's reason in a detail page's action bar wraps at 320 px; below 1024 px it opens from the bar's left edge. The snapshot's `.has-tip` never wraps | [states.md § Disabled with a reason](../../features/ui/visual/states.md#disabled-with-a-reason-blockedbtn) | `web/src/styles/overflow.css` |
| Token usages: the phone navigation scrim starts below `--topbar-h`; a maintenance row's job icon tile mirrors `--modal-icon` | [tokens.md § Shell tokens](../../features/ui/visual/tokens.md#shell-tokens), [§ Modal tokens](../../features/ui/visual/tokens.md#modal-tokens) | `web/src/styles/` |

The snapshot also disagrees with the spec on behaviour, where the spec wins; the design should be
brought in line:

- Its Agent status pill lets a `Degraded` agent keep live actions; the spec blocks logs, terminal,
  restart, prune and remove on that node
  ([badges.md § Agent status pill](../../features/ui/visual/badges.md#agent-status-pill)).
- It makes every toast polite; the spec makes a failure toast assertive
  ([states.md § Toasts](../../features/ui/visual/states.md#toasts)).
- It contradicts itself on a disabled control: its README says it shows no pointer, its `states.md`
  that hover is neutralised rather than pointer events removed.

## (g) Demo parity, the prototype behind the console

The first full parity run on the restored prototype (2026-12-05) found these differences where the
console is right and the prototype is behind or wrong. Each is accepted into `.parity-baseline`
until the prototype is fixed and the sync brings it; then `make demo-parity-update` drops it. The
only other accepted difference is the Vue demo's own Demo state control, which the prototype's
props replace.

| Note | Where | The console, and why |
| --- | --- | --- |
| Resources tabs are plain buttons; make them a `tablist` named "Resource types" of `tab`s | `Resources.dc.html` | Tab semantics, so a screen reader announces the selected kind |
| Table rows have no row header: the first cell of the RBAC, Registries, terminal sessions and refresh history tables is a `th scope="row"` | `Settings.dc.html`, `WorkloadDetail.dc.html` | Accessibility |
| The dashboard inventory tiles are buttons; they are links in a group "Inventory" | `Dashboard.dc.html` | They navigate |
| "Available maintenance" repeats one line; it lists each item with its action (Refresh digest, How to adopt, Preview & run prune) | `Dashboard.dc.html` | Each opportunity is actionable where it is read |
| The account chip's name ends "Open account details." | `Main.dc.html` | It says what the button does |
| No sort chip on Workloads, Containers and Nodes ("Sort …: Attention first"), nor Activity's time direction ("Time direction: Newest first") | list boards, `Activity.dc.html` | [badges.md § Filter-bar controls](../../features/ui/visual/badges.md#filter-bar-controls) |
| Maintenance lacks the disabled "New job" (configured by file), the section count, and says "2 refreshed next" for "2 would refresh next" | `Maintenance.dc.html` | Jobs are file-defined; a next run has not happened |
| Recent activity prints the audit action key (`terminal.start`) | detail boards | In the words Activity uses (QA-100) |
| A workload card omits its health word and says "Node(s)"; its quick actions are named "Logs" and "Restart" | `Workloads.dc.html` | Health is read first; "Node" agrees with the count; "Logs for traefik" is unique on the page |
| A node card at a count of 1 says "1 services" | `Nodes.dc.html` | "1 service": a counted noun agrees with its count |
| A Swarm job reads "0/1 replicas" | `Workloads.dc.html` | "0/1 (1/1 completed)", as `docker service ls` |
| Restart on a Swarm service shows the Compose scope line | `Main.dc.html` confirm | [layout.md § Alert dialogs](../../features/ui/visual/layout.md#alert-dialogs) |
| An offline workload's Restart all, Stop all and Remove all use `disabled` | `WorkloadDetail.dc.html` | `aria-disabled` ([states.md](../../features/ui/visual/states.md#disabled-with-a-reason-blockedbtn)) |
| Curly apostrophes in some strings | several boards | Straight ([content.md § Punctuation](../../features/ui/content.md#punctuation)) |
| A creation time is a date only | `WorkloadDetail.dc.html` | The absolute time contract: date and time, viewer's zone |
| Node actions are loose buttons | `NodeDetail.dc.html` | A toolbar "Actions for <node>", as on workloads |
| Container detail lacks the Image section and "Show the last probes" | `ContainerDetail.dc.html` | [containers.md](../../features/ui/containers.md) |
| Compact density does not reach the workload, container and dashboard cards | `components/styles/` | List surfaces follow the density tokens ([foundations.md § Spacing](../../features/ui/visual/foundations.md#spacing)) |
| Activity has no Export | `Activity.dc.html` | The console exports the filtered audit log ([activity-settings.md](../../features/ui/activity-settings.md)) |
| A dry run's Activity row offers "View run report" | `Activity.dc.html` | A dry run is never saved, so there is no report to open (QA-164) |
| An "Outcome unknown" icon is named only that | `Activity.dc.html`, `Dashboard.dc.html` | Its name says what it means: the action may or may not have taken effect, and the target is blocked until acknowledged |
| Wording the spec does not fix differs: the Agents revocation note, the notifications source line, the terminal policy text, two blocked Digest refresh tooltips ("Agent offline — runtime actions disabled", "Unavailable — nothing declares a standalone container") | `Settings.dc.html`, `WorkloadDetail.dc.html` | The console's catalogue wording, which names the cause in the words its other controls use |
| A terminal session's node is a button | `Settings.dc.html` | The console names the node with its node chip, as every other table does |
| The command palette opens on recent workloads | `CommandPalette.dc.html` | It opens on the attention shortcuts first ([command-search.md](../../features/ui/command-search.md)) |
| An exited Swarm job task shows an uptime | `Containers.dc.html` | "—": an exited container has no uptime |
| A job's failed run is one inline sentence with a `time` element, and the outcome line prints the counts | `MaintenanceDetail.dc.html` | The outcome line says the result; the run line below gives its trigger, duration and counts |
| Node detail lists no recent node events with their outcome icons, and calls the reclaimable disk node-wide | `NodeDetail.dc.html` | The node's recent events, each with its result; reclaimable space is engine-wide |
| A Compose workload is named without its project in a node's workload table | `NodeDetail.dc.html` | "messaging/rabbitmq", as the workloads list names it |
| An image whose registry check failed reads "auth"; a secret's labels read "—" | `Resources.dc.html` | "Auth failed"; the secret's own labels |
| A workload header omits its health word; the Image & update section omits its update badge | `WorkloadDetail.dc.html` | Health first, as on the cards; the badge the list shows |
| A stale instance row prints a blank cell where the console prints the stale marker; instance ages are plain text; the instances heading has no hint | `WorkloadDetail.dc.html` | The stale marker ([badges.md § Stale marker](../../features/ui/visual/badges.md#stale-marker)); ages are `time` elements; the hint says an instance opens its runtime detail |
| Table column widths differ (most of the width and height differences) | every table board | A consequence of the content differences above and of the console's own column sizing; they go when those do |
| Navigation to another page is a text link in a few places the console draws a button or a row header ("Go to Activity", a container's owner, a session's container) | several boards | The console's own patterns for the same controls; settle which one wins in the design system |
