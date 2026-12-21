# Roadmap

[Feature index](README.md) / Roadmap

## 16. MVP Recommendation

### 16.1 Version 0.1: Swarm-First Read/Action Core ✅ **Done**

**Backend:**

- Controller binary.
- Global node agent.
- Agent heartbeat.
- Swarm nodes, services, tasks.
- Containers (Swarm tasks and standalone — no Compose grouping until v0.6).
- Container/service logs.
- Raw inspect JSON.
- Service restart.
- Service remove.
- Container restart / stop / remove.
- Basic audit log.
- Networks, volumes, configs, secrets: metadata and list/inspect endpoints.
- Auth: reverse-proxy, local admin, or API tokens (viewer + admin roles). OIDC deferred to v0.8.

**Crosscutting infrastructure:**

- YAML config loader + environment-variable overrides.
- SQLite persistence + schema migrations (migration tool: decide `goose` vs `atlas` during early
  implementation; see [Technical stack — Decisions](technical-stack/decisions.md)).
- mTLS or agent-token auth, agent enrollment.
- Reverse connection mode (agent dials controller). Direct mode (controller → agent) is explicitly
  out of scope for v0.1; reverse-only is the default.
- Integration-test harness: two-tier DinD (default, CI) + Multipass (high-fidelity local). See
  [Technical stack — Testing](technical-stack/testing.md).

**UI shell (ships with v0.1):**

- Navigation: sidebar (Dashboard / Workloads / Containers / Resources / Nodes / Maintenance /
  Activity / Settings), top bar (global search, command palette entry, user/session controls,
  optional health indicator). See [UI — Navigation](ui/navigation.md).
- Dashboard (exception-first: problems, available maintenance, recent activity). See
  [UI — Dashboard](ui/dashboard.md).
- Workloads abstraction page (Swarm service + standalone container grouping; Compose grouping
  deferred to v0.6). See [UI — Workloads](ui/workloads.md). The Workloads card renders
  placeholders for cpu, node chips (task-join), drift badges, and update-policy
  pills that become live in later milestones. The "Updates available" filter chip is wired now and
  reports 0 until v0.2.
- Containers page.
- Nodes page.
- Resources page: networks, volumes, configs, secrets, images. See [UI —
  Resources](ui/resources.md). Images table columns: Reference, Registry, Update state, Failure,
  Policy source, Running digest, Remote digest, Last checked, Used by, Actions. Platform is surfaced
  via multi-arch row expansion. Image Size column is not part of v0.1 — it requires an extra
  registry manifest round-trip per image — and shipped in v0.7 (see
  [§16.7](#167-version-07-release-detection--done)).
- Activity page (audit/event log). See [UI — Activity and settings](ui/activity-settings.md).
- Settings page (read-only at v0.1 — view config, schedules, agent registrations; no UI-side
  editing). See [UI — Activity and settings](ui/activity-settings.md).
- Panels and overlays: runtime drawer (logs, terminal, inspect tabs), full-screen workspace,
  contextual inspect (Pretty | Raw JSON | Diff). See [UI — Panels and
  overlays](ui/panels-and-overlays.md).
- Action bar + dangerous-action preflight (used-by / protected labels / last-seen-used /
  what-will-happen / blocked reason). See [UI — Actions and edge
  cases](ui/actions-and-edge-cases.md).
- Command palette (Ctrl+K / Cmd+K) and global search. See
  [UI — Command palette and search](ui/command-search.md).
- Keyboard-shortcuts overlay (`?`) + Gmail-style `g`-chord global navigation. See
  [UI — Keyboard shortcuts](ui/keyboard-shortcuts.md).
- Dark mode / theme selector (System / Light / Dark), persisted per browser (localStorage);
  per-account server-side preferences deferred until a user-preferences schema lands. See [UI —
  Theming](ui/theming-and-i18n.md).
- In-app notifications substrate: toasts, banners, inline indicators. See
  [UI — Notifications and toasts](ui/notifications-and-toasts.md).
- Error, empty, and loading states: skeletons, stale-data badges, connection-lost banner,
  agent-offline rendering. See [UI — Error states](ui/error-empty-loading-states.md).
- Mobile / tablet viewports: full-feature parity across desktop (≥1280 px), tablet (768–1279 px),
  mobile (<768 px). See [UI — Viewports](ui/viewports.md).
- WCAG 2.2 AA accessibility target. See [UI — Accessibility](ui/accessibility.md).
- i18n helper wrapping all user-visible strings, with English and Italian available. See
  [UI — Theming](ui/theming-and-i18n.md).

**Frontend detail screens (ported to Vue 3 with v0.1 data):**

- **Workload Detail** (`WorkloadDetailPage.vue`) — single-scroll page with sticky identity + action
  band, Signal banner stack, and 10-section 12-column grid. Wired: `getService`, `inspectService`,
  `listTasks`, `listAuditEvents`, `listAgents`, `listNodes`. Fields deferred at the time were badged
  `[vX.Y]`; each has since shipped:
  - Update forensics section (declared/resolved/previous digest, rollback phase, failed tasks) →
    v0.2.
  - Refresh digest action → v0.2.
  - Runtime metrics (CPU% / Mem) → v0.5.
  - Terminal action → v0.3.
  - Compose service grouping → v0.6.
- **Container Detail** (`ContainerDetailPage.vue`) — single-scroll page with sticky identity +
  action band, always-on ownership Signal (Swarm / Compose / Standalone), state-driven Signal stack,
  and 14-section 12-column grid. Wired: `getContainer`, `inspectContainer`, `listAuditEvents`,
  `listAgents`, `listNodes`, `getService` (lazy), `listContainers` (lazy), `listTasks` (lazy).
  Deferred fields:
  - Registry-update / drift markers → v0.2.
  - Terminal action → v0.3.
  - Live CPU% / Mem metrics → v0.5.
  - Compose sibling grouping → v0.6.

See [Architecture](architecture.md) and [Deployment example](deployment-example.md) for the binary /
container topology.

### 16.2 Version 0.2: Image Digest Intelligence ✅ **Done**

Features:

- Image parser.
- Current digest detection.
- Remote same-reference digest detection.
- Update eligibility status.
- Update decision explanations (policy source: inferred / label / config / default).
- Multi-architecture image handling: manifest-list + per-platform digest, node-to-platform mapping.
  See [Images](images.md).
- Full registry support: Docker Hub, GHCR, GitLab Registry, Quay, generic OCI, private registries.
  See [Images — Registry authentication](images.md).
- Registry failure diagnostics: 401 / 403 / 404 / 429 / TLS error / manifest-mismatch
  classification. See [Images](images.md) and [Edge cases](edge-cases.md).
- Manual Swarm digest refresh.
- Update operation history.
- Registry auth basics.
- Dashboard surfacing of image-refresh failures and registry auth failures.
- Workloads card update-policy pills (Current / Update available / Semver-pinned / Pinned / Monitor
  / Registry auth failed) become live; the "Force refresh against policy" overflow action becomes
  visible for Semver-pinned and Monitor states (resolves registry digest against the tag and
  dispatches, bypassing the policy gate). Digest-only pinned refs (`repo/img@sha256:…`) display as a
  read-only Pinned badge — no force refresh because there is no mutable tag to resolve. Major
  detection and its pill landed in v0.7 (§16.7). Registry failure states (auth-failed, forbidden,
  registry-error, manifest-mismatch) are not override-eligible — they display as read-only badges.
- Registry interop: generic OCI client via go-containerregistry (Docker Hub, GHCR, GitLab Registry,
  Quay, private registries); unit-tested. Live cross-registry integration tests deferred.

### 16.3 Version 0.3: Terminal and Better Logs ✅ **Done**

Features:

- Browser terminal into containers on any node.
- Keepalive.
- Resize support.
- Command selection.
- Distroless / no-shell container handling: try configured shell candidates; allow custom command;
  clear error message. See [Edge cases](edge-cases.md).
- Improved log follow/search.
- Logging-driver-limitation handling: detect unsupported drivers, surface clear errors. See
  [Edge cases](edge-cases.md) and [Observability — Logs](observability/logs.md).
- Terminal audit records.

Note: terminal in v0.3 requires admin role. Reverse-proxy or local admin auth (from v0.1) is the
minimum gate; OIDC is not required. See [Security](security.md#53-authorization).

### 16.4 Version 0.4: Scheduled Maintenance

**v0.4a — Scheduler + digest refresh:** ✅ **Done**

- Internal scheduler (cron expressions, timezone support, next-run preview).
- Config-file cron schedules.
- Scheduled image digest refresh.
- Scheduled image scan / monitor-only jobs.
- Manual job triggers (API + UI). CLI (`runhold job run <name>`) deferred to the broader admin
  CLI; the API it would call ships now.
- Job locking: no concurrent digest refresh (scheduled/manual triggers arbitrate through the same
  lock; the loser is skipped and recorded, never queued). Scan never conflicts — it is read-only.
  No-concurrent-same-node-prune and prune-blocked-while-refresh-running are deferred to v0.4b; the
  lock matrix's conflict check is already the extension seam for it. See
  [Maintenance](maintenance.md).
- Durable maintenance run reports (per-run summary + per-resource detail; separate from audit log;
  linked from Activity). See [Maintenance](maintenance.md) and [UI —
  Maintenance](ui/maintenance.md).
- Complete dynamic command-palette candidate registry: generated navigation commands, runtime
  objects, shared action-bar actions, audit/event targets, digest-refresh opportunities, and
  maintenance jobs. See [UI — Command palette and search](ui/command-search.md).

**v0.4b — Prune:** ✅ **Done**

- Scheduled node prune.
- Per-node prune results.
- Prune plan preview (dry run), both as the prune job's own dry run and a node-scoped
  `POST /api/nodes/{id}/prune/plan`. CLI (`runhold prune plan <node>`) deferred to the broader admin
  CLI; the API it would call ships now.
- `runhold.prune.protect` label enforcement — protected resources blocked from scheduled prune;
  manual override requires admin role + dangerous-action preflight; produces
  `prune.protect_override` audit event. See [Labels](labels.md).
- Volume-prune opt-in: disabled by default; requires explicit acknowledgement string. See
  [Maintenance](maintenance.md) and [Edge cases](edge-cases.md).

**v0.4c — Scoped policies + notifications:** ✅ **Done**

- Scoped maintenance policies (`runhold.scope` label) for digest refresh and prune (node-scope).
- Initial notification channels: Email, Webhook, Gotify, Apprise. See
  [Notifications](notifications.md).
- Canonical event names registered: `digest_refresh.applied/skipped/failed`, `image_scan.completed`,
  `release.major_available`, `release.minor_patch_available`,
  `prune.completed/threshold_exceeded/failed`, `service.update_failed`, `service.rolled_back`,
  `agent.offline`, `node.unhealthy`. Emitters ship only for events with an existing runtime signal
  (`digest_refresh.*`, `image_scan.completed`, `prune.*`, `agent.offline`, `node.unhealthy`);
  `service.update_failed`/`service.rolled_back` emitters landed with v0.5 drift detection,
  `release.*` with v0.7 (§16.7). See [Notifications](notifications.md).
- Notification deduplication + throttling: default 15-minute dedup window; `agent.offline`
  flap-suppression window (default 5 min). See [Notifications](notifications.md).
- Notification routing config, including explicit suppression (`send_to: []`).

### 16.5 Version 0.5: Runtime Truth and Forensics ✅ **Done**

Features:

- Update and rollback forensic panel.
- Service event timeline (combines five lanes: audit entries, task state transitions
  (started/terminal only — the `tasks` table holds current state, not a transition history, so
  intermediate assigned/preparing/ready/shutdown states are not shown), Docker events, Swarm
  rollout milestones (full sequence, backed by `service_update_transitions`), and dispatched
  notifications).
- Runtime drift badges: `image-digest-drift`, `rollback-detected`,
  `orphaned-compose-container`, `agent-offline`. `manual-runtime-action` (never implemented) and
  `unmanaged-resource` are retired per [Badges](ui/visual/badges.md). See
  [Observability — Services](observability/services.md).
- Live Docker event stream (`/api/stream/events` WebSocket).
- Prometheus metrics endpoint.
- External audit sinks (Webhook, Syslog). See [Security](security.md).
- Workloads card drift badges (image-digest-drift, rollback-detected,
  orphaned-compose-container, agent-offline) become live as the runtime drift signals arrive. The
  "Needs attention" filter chip reaches its full definition
  (`status === 'failed' || rollback-detected`). The header CPU figure stays `r/d · —` by design —
  CPU/Mem sampling is on-demand only (per-request, detail pages), not a per-service Prometheus
  gauge, so a card grid cannot fan out one sample per workload per render. See [UI —
  Workloads](ui/workloads.md).

Note: sections in `observability/services.md` covering rollback forensics, event timeline, and drift
badges are v0.5 features — do not implement before this milestone.

### 16.6 Version 0.6: Compose Runtime Support ✅ **Done**

Features:

- Compose project grouping. **Landed (Phase 4).**
- Compose service grouping. **Landed (Phase 4)** — a Compose service is `(agent, project, service)`,
  and a container carrying only the project label is standalone, since anything can set that label.
- Resource consumer inventory for networks, volumes, configs, and secrets. **Landed (Phase 2)** —
  network usage combines live
  container attachments with Swarm and Compose service references; config/secret usage comes from
  service references, including scaled-to-zero services; volume usage combines mount references
  with last-used and protection metadata. This enables the Resources table's
  **Used by** and **Safe to remove?** columns, safe-only filter, and Show consumers action. Stale,
  incomplete, or offline-agent inventory reports removal safety as **Unknown**, never safe.
- **Resource removal** for networks, volumes, configs, and secrets. **Landed (Phase 3)** —
  admin-only, audited, and re-validated server-side at execution time (the client's `safeToRemove`
  is advisory, and **Unknown** never permits removal). Removability is an explicit allowlist:
  built-in network drivers at `local`/`swarm` scope, `local`-driver volumes at `local` scope, and
  Swarm configs and secrets. Everything else — plugin drivers, `global` scope, the Swarm ingress
  network and gateway bridge, Docker's predefined `bridge`/`host`/`none` — stays observable with
  the removal action disabled and the reason shown. Dispatch is routed by Docker **scope**, not by
  the inventory row's `agent_id`, which names only the last agent to report the object:
  `local`-scope networks and volumes run on the owning node, `swarm`-scope objects on a confirmed
  manager. A volume is addressed, leased, quarantined and audited by `(node, name)`, since the same
  name routinely names different data on different nodes. Manual removal may override
  `runhold.prune.protect` with an admin confirmation, which emits a `prune.protect_override` audit
  event — the same rule that already governed scheduled prune, now enforced (and recorded) for
  container and service removal too.
- Compose container actions (restart, stop, remove). **Landed (Phase 4)** — instance-scoped by
  default, each behind the canonical dangerous-action preflight, with "all instances" as a separate
  confirmed sequential run whose rules (up-front refusal, frozen target set, continue-on-failure,
  abort on 401/403, `vanished` classification, no rollback, transient client-side lifetime) are in
  [ui/workloads.md](ui/workloads.md#instance-actions-v06).
- Compose image status and automated digest refresh. **Landed (Phases 5 and 6.)** Gated on an
  **explicit `compose_projects` entry in the agent's configuration** — the sole identity gate. The
  entry names the project, its absolute working directory, its config and env files, and its
  profiles. Compose's own `com.docker.compose.project.working_dir` and `.config_files` labels are
  not a substitute: they are self-asserted by whatever set them, so they cannot authorize a
  mutation, cannot grant the agent permission to read those paths, and record neither env files nor
  profiles. Labels corroborate during preflight: the container's `com.docker.compose.project` and
  `com.docker.compose.service` must match the configured entry, and a mismatch refuses. An
  unconfigured project stays fully observable, with image status informational-only and the refresh
  action disabled with its reason.
- Compose logs. **Landed (Phase 4)** — per instance, through the existing container log stream.
- Compose terminal. **Landed (Phase 4)** — per instance, through the existing container exec stream.
- **Registry credential resolution hardening** (see [Image Intelligence
  §9.10](images.md#910-credential-resolution-and-silent-failure-hazards)). **Landed (Phase 1).**
  Closes three silent-failure gaps in the v0.2 image-intelligence implementation:
  - Normalize registry hosts on both sides of credential lookup (scheme, case, trailing slash,
    Docker Hub aliases), and reject an unparseable `registries[].host` at config load. Today
    `CredentialStore.AuthFor` falls back to `authn.Anonymous` on any lookup miss, so a mistyped
    host silently disables authentication for that registry.
  - Distinguish *"no credential configured for `<host>`"* from a genuine 401 in the failure
    taxonomy (§9.9), and name the host in the operator-facing message.
  - Emit `image_scan.failed` when a scan run contains failures, and `image_check.stale` when an
    image exceeds a configurable no-successful-check threshold, reading the already-persisted
    `image_checks.last_success_at`. Today `classifyRunReport` maps every scan run to
    `image_scan.completed` regardless of `Summary.Failed`, so a permanently failing registry is
    reported under a success-named event and cannot be routed on.

Note: v0.1 included standalone containers and Swarm tasks only. As of Phase 4 the Workloads view is
the combined one `ui/workloads.md` describes: Swarm services, Compose services and standalone
containers in one server-side projection, addressed by an opaque workload id. As of Phase 6.2 a
Compose workload and a standalone container both carry `updateState` like a Swarm service does: the
image scan builds a check target for every distinct container image, platform and update policy, and
the projection reads the same cached checks under the same key. What a standalone container does not
get is a refresh action — knowing an image moved is not the same as having somewhere to apply it —
and where no check has run the field stays unpopulated rather than defaulting to "current", because
"no answer" and "up to date" are different facts. Stop, restart and remove remain instance actions,
living on the workload's Instances section rather than on the card, whose remaining actions dispatch
to service-scoped endpoints. Refresh digest is the exception: as of Phase 6 a Compose service's
refresh is a workload-scoped action on both the card and the detail action bar, confirmed through a
preflight that shows the exact command the owning node will run. The detail action bar gains a
second exception in v0.8 — Logs, Terminal and Inspect resolving to the sole backing container when
exactly one backs the workload, specified in `ui/workloads.md` with the wiring landing alongside it
(§16.8); on the card refresh digest stays the only one.

### 16.7 Version 0.7: Release Detection ✅ **Done**

Features:

- Semver-like tag discovery.
- New patch/minor/major visual status.
- Notification for new major releases.
- Configurable release detection policy.
- Controller diagnostics popover from the topbar health indicator: controller readiness,
  event-stream heartbeat/reconnect state, cached-data status, and retry diagnostics. See
  [UI — Navigation](ui/navigation.md#top-bar).

Release detection is informational only. Runhold surfaces that a newer version exists; it never
changes a tag, and no release candidate may become a refresh target. See
[Principles §2.4](principles.md), [Product §1.4](product.md) and
[Image Intelligence §9.2](images.md).

Note: basic "release status" badges in the UI (v0.2 onwards) were acceptable as stubs. Full release
detection (tag listing, semver parsing, configurable policy) shipped in v0.7.

Releases are discovered by **listing the repository's tags** and ranking the semver-like ones; no
other feed is consulted. Vendor release feeds and changelog sources stay unscheduled (§16.9) — see
[Open items](README.md#open-items).

**Also committed to v0.7 — all shipped** — enhancements sibling docs previously carried as future
work, promoted into this milestone:

- **Images table Size column** — the extra registry manifest round-trip per image that v0.1 declined
  (see §16.1 above and [UI — Resources](ui/resources.md)).
- **Per-node Run prune** — a real per-node trigger with its own dangerous-action preflight,
  replacing the permanently disabled action bar entry. See [UI —
  Nodes](ui/nodes.md#operational-actions). It applies the prune job's own policy to one node and
  records the run in the same history, so prune history stays one story; it takes the prune job-type
  lock cluster-wide, which a per-node key could narrow later. See [Maintenance
  §10.6.1](maintenance.md).
- **Agent ping/pong liveness + configurable `heartbeat_interval`** — the reserved `ping` surface
  gets a `pong` counterpart and a hub-side liveness loop, and the agent's 30 s heartbeat becomes
  configurable. See [Wire protocol](wire-protocol.md). The existing heartbeat already satisfies
  v0.1; this is an enhancement on top of it.
- **`agents.display_name`** — the operator-facing agent name the data model records as planned. See
  [Data model](data-model.md). No edit endpoint in v0.7 (the admin CLI stays out of scope).
- **`runhold.group` / `runhold.description` surfacing** — the two catalog labels gain read-only UI
  semantics (group tag and filter, description line). `runhold.notifications` is removed from the
  catalog instead: routing is config-owned and the label has no specified semantics. See
  [Labels](labels.md) and [UI — Workloads](ui/workloads.md).

**Carry-overs closed in v0.7** — contracts claimed complete in v0.1–v0.6 that the code did not yet
meet, all closed in this milestone:

- **Full keyboard shortcut set** — `/`, `j`/`k`/`Enter`/`Esc`, `L`/`T`/`I`/`R`/`D`/`X`, `F`, and the
  contextual group in the shortcuts overlay. See [UI — Keyboard
  shortcuts](ui/keyboard-shortcuts.md).
- **Sidebar attention badges** on Workloads and Maintenance, with the count in the accessible name.
  See [UI — Navigation](ui/navigation.md).
- **Three-state topbar health**, including `degraded`. See [UI — Navigation](ui/navigation.md).
- **`.tbl.flip` on dense tables** — Instances, run history and target results. See
  [UI — Viewports](ui/viewports.md).
- **Registry backoff and batch-by-registry** — a 429 was classified but nothing throttled. Backoff
  is now keyed by (host, operation class), and batch-by-registry is a per-host concurrency gate
  shared by both classes. See [Edge cases §15.6](edge-cases.md).
- **Service forensics rollout transitions** — `service_update_transitions` holds the intermediate
  phases the panel drops. See [Observability — Services](observability/services.md).
- **Dashboard image-failure resolution semantics**, via a controller-side current-problems
  projection — `internal/problems` behind `GET /api/problems`, which the dashboard, the sidebar
  badge and the node surfaces all read, so none of them can disagree about what is wrong. See
  [UI — Dashboard](ui/dashboard.md).
- **Dashboard telemetry** — container health and restart problems (inventory now collects both from
  a per-container inspect), disk pressure from the reading each agent takes of its own host, and
  reclaimable-space aggregation. See [UI — Dashboard](ui/dashboard.md) and
  [UI — Navigation](ui/navigation.md).
- **Mobile dense-surface rules** — fixed bottom action bar, filter bottom sheets, terminal mobile
  toolbar, replica selector sheet, and swipe/long-press gestures, against the v0.1 full-feature
  parity claim. See [UI — Viewports](ui/viewports.md).

### 16.8 Version 0.8: Authentication and Terminal Hardening

Features:

- OIDC login. See [Security](security.md).
- Resumable terminal sessions. ✅ **Done** — a session is owned by the controller and survives the
  browser socket: detach on drawer close or network loss, re-attach with a 256 KiB output replay,
  attach fencing with explicit takeover, session ownership, `max_idle` and session limits enforced,
  an End session action in the drawer and in Settings → Terminal policy, and a
  start/attach/detach/end_requested/end audit trail that never carries PTY contents. See
  [Terminal](observability/terminal.md) and [Technical decisions #11](technical-stack/decisions.md).
- Configurable terminal security policy. `terminal.require_reauth` and `terminal.record_metadata`
  are still accepted and unenforced — both default to `false`, the controller warns at startup
  about whichever of them an operator turns on — and there is no Settings policy editor.
- Sole-instance runtime actions on Workload Detail. Logs, Terminal and Inspect resolve to the one
  backing container of a single-instance Compose service or standalone container instead of being
  Swarm-only; with two or more instances they stay instance-scoped. Restart, Stop and Remove at
  workload level are specified for the same case but not built. See
  [UI — Workloads](ui/workloads.md).

### 16.9 Beyond v0.8 — Unscheduled

Items that sibling docs acknowledge as future work, with no committed version:

- **Admin CLI** — runtime/admin CLI companion (`runhold services list/restart/logs`,
  `runhold exec`, `runhold job run`, `runhold prune plan`). See
  [Technical stack — Backend](technical-stack/backend.md).
- **Postgres support** — optional Postgres backend for larger / multi-user environments. See
  [Architecture](architecture.md) and [Technical stack — Decisions](technical-stack/decisions.md).
- **Cordon / drain node actions** — would change Swarm scheduling state; deferred to keep Runhold
  IaC-safe. See [UI — Nodes](ui/nodes.md).
- **Compose project detail page** — a page for the project itself, above its services. Dropped from
  v0.7 during planning; the project is reachable today through its services' detail pages. See
  [UI — Containers](ui/containers.md).
- **YAML anchors in refreshable Compose projects** — the Compose file scan refuses anchors, aliases
  and merge keys outright, so a project that shares blocks through `x-` fragments is observable but
  not refreshable. Support means expanding them within the scan's limits and proving the result
  matches the pinned Compose plugin. See [Edge cases
  §15.8](edge-cases.md#known-limitation-yaml-anchors-aliases-and-merge-keys).
- **Custom release feeds** — release detection reads repository tag lists and nothing else. Vendor
  feeds, changelog sources and non-tag release channels have no committed version. See
  [Images §9.2](images.md) and [Open items](README.md#open-items).
- **Multi-cluster controller** — single Runhold instance managing multiple Docker clusters. See
  [Open items](README.md#open-items) and [UI — Navigation](ui/navigation.md).
- **Podman support** — Podman containers and pods. See [Environments](environments.md).
- **Optional force-mode for prune-vs-active-updates** — allow prune to proceed during an active
  service update when explicitly requested. See [Edge cases](edge-cases.md).
- **Additional notification channels**: Slack, Discord, Matrix, Telegram, ntfy. See
  [Notifications](notifications.md).
- **Post-OIDC terminal authorization model** — fine-grained terminal access policy beyond the
  v0.3 / v0.8 admin-role gate. See [Open items](README.md#open-items).
- **Service rollback as a recovery action** — re-evaluate after v0.5 forensics establishes the
  rollback-state data model. See [Open items](README.md#open-items).
- **Right-to-left languages** — every shipped language reads left to right; the layout has not been
  checked in the other direction. See [UI — Theming](ui/theming-and-i18n.md).
- **Codes for the controller's remaining messages** — problem details and the reasons an action is
  blocked are English text without a code, so the console cannot translate them. See
  [UI — Theming](ui/theming-and-i18n.md#controller-text).

## Related

- [Product scope](product.md)
- [Open items](README.md#open-items)
- [Technical stack](technical-stack/)
