# Implementation Status

Per-feature-area implementation status with code pointers. Version-level milestones live in
[`features/roadmap.md`](features/roadmap.md) (v0.1 is complete).

> **Keep this honest:** update the table in the same PR that changes a feature's status.
> Stale status claims in instruction files are worse than no claims.

| Feature area | Status | Code pointers |
| --- | --- | --- |
| Cluster inventory (nodes, services, tasks, containers, networks, volumes, configs, secrets — secrets/configs metadata-only) | Done (v0.1) | `internal/api/*`, `internal/agent/collector/`, routes in `internal/server/server.go` |
| Raw inspect endpoints | Done (v0.1) | `internal/api/{containers,services,nodes}` `Inspect` handlers |
| Agent enrollment + reverse WebSocket transport | Done (v0.1) | `internal/transport/{wire,hub,agent}`, `internal/agentstate/`, `/api/agents/enroll` + `/api/agents/connect` |
| Container/service log streaming | Done (v0.1); range/tail/driver options (v0.3) | `internal/api/logs/`, `internal/agent/logstream/`, `internal/dockerclient/logs.go`, `/api/streams/*`. `since`/`until`/`tail=all` params and logging-driver-unsupported detection (`log_driver_unsupported`) added in v0.3; text search/filter and download are client-side over the buffered stream. |
| Runtime actions (service restart/remove; container restart/stop/remove) | Done (v0.1) | `internal/api/{services,containers}`, `internal/dispatcher/`, `internal/agent/executor/` |
| Audit log (record + list API) | Done (v0.1) | `internal/audit/`, `internal/api/audit/` |
| Auth: reverse-proxy, local admin, API tokens, viewer/admin RBAC | Done (v0.1) | `internal/auth/*`, `internal/server/server.go` middleware |
| Browser event stream (WebSocket) | Done (v0.1) | `internal/api/stream/` (`/api/stream/events`) |
| Web console (Dashboard, Workloads, Containers, Resources, Nodes, Maintenance, Activity, Settings + detail pages, demo mode) | Done (v0.1 shell) | `web/src/pages/`, `web/src/demo/` |
| Integration-test harness (DinD + Multipass) | Done (v0.1) | `internal/testenv/`, `test/integration/` |
| Image digest intelligence (registry digest checks, same-reference refresh, multi-platform, declared-image override, per-image recheck) | Done (v0.2) | `internal/imagecheck/`, `internal/image/`, `internal/registry/`, `internal/labels/`, `web/src/pages/ResourcesPage.vue` (Images tab). Decision-class taxonomy (§9.6) with all 7 classes (applied/allowed/blocked/informational/unknown/skipped/unsafe). Force-refresh override resolves registry digest and dispatches for semver-pinned and monitor policy gates; digest-only pinned refs are read-only (no mutable tag to resolve); registry-failure states (auth-failed, forbidden, registry-error, manifest-mismatch) are not override-eligible. `major-available` state and release detection deferred to v0.7. Registry interop: generic OCI client via go-containerregistry, unit-tested; local `distribution:2` registry round-trip covered by `test/integration/e2e_v0_2_test.go` (happy path, semver-pinned 409, semver-pinned override); live cross-registry integration tests (Docker Hub/GHCR/GitLab/Quay/private) deferred. |
| Terminal / exec (xterm.js) | Done (v0.3) | `internal/terminal/`, `internal/api/terminal/`, `internal/agent/termsession/`, `internal/dockerclient/exec.go`, `web/src/components/TerminalSession.vue`, `/api/stream/terminal`. Shell-candidate probing with custom-command fallback for shell-less/distroless containers, admin-role gate, session-lifetime cap, keepalive, audit (`terminal.start`/`terminal.end`, no PTY contents). Resumable sessions, idle-timeout enforcement, session ownership, and a kill-session button are deferred to v0.8. |
| Scheduled maintenance: scheduler, digest refresh + monitor-only scan jobs, manual triggers, durable run reports, job locking, dynamic command-palette registry | Done (v0.4a) | `internal/scheduler/`, `internal/maintenance/`, `internal/api/jobs/`, `internal/db/migrations/018_ops_history.sql`, `web/src/pages/Maintenance{,JobDetail}Page.vue`, `web/src/composables/useCommandRegistry.ts`. File-defined jobs only (no jobs DB table, no UI job editor); CLI (`runhold job run`) deferred with the broader admin CLI — the API it would call ships now. Scoped policies/notifications (v0.4c) — see next row — remain spec'd only. |
| Scheduled prune (per-node prune, plan preview, protect-label enforcement, protect-override) | Done (v0.4b) | `internal/dockerclient/prune.go` (sole Docker SDK touchpoint), `internal/maintenance/prune.go`, `internal/api/jobs/handler.go` (prune fields on job/run DTOs), `internal/api/nodes/handler.go` (`POST /api/nodes/{id}/prune/plan`), `web/src/pages/Maintenance{,JobDetail}Page.vue` (prune group card, dry-run plan preview, protect-override confirm). Job-type locking vs. `digest_refresh` in `internal/maintenance/lock.go`. File-defined config only; volume pruning requires the exact `volume_prune_acknowledgement` string (`internal/config/config.go`). CLI (`runhold prune plan`) deferred with the broader admin CLI. Covered end-to-end by `test/integration/e2e_v0_4b_test.go` (dry-run/real-run/protect-label/audit, and the prune↔digest_refresh lock conflict). |
| Scoped maintenance policies + notifications | Spec'd (v0.4c) | `docs/features/notifications.md`, `docs/features/roadmap.md` §16.4 |
| Runtime drift / forensics | Spec'd (v0.5) | `docs/features/roadmap.md` §16.5 |
| Compose runtime grouping | Spec'd (v0.6) | `docs/features/roadmap.md` §16.6 |
| Release detection (informational) | Spec'd (v0.7) | `docs/features/roadmap.md` §16.7 |
| OIDC auth, mTLS agent transport | Spec'd (v0.8) | `docs/features/security.md`, `technical-stack/decisions.md` §4 |
