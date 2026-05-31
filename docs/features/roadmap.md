# Roadmap

[Feature index](README.md) / Roadmap

## 16. MVP Recommendation

### 16.1 Version 0.1: Swarm-First Read/Action Core

Features:

- Controller.
- Global node agent.
- Agent heartbeat.
- Swarm nodes.
- Swarm services.
- Swarm tasks.
- Containers (Swarm tasks and standalone — no Compose grouping until v0.6).
- Container/service logs.
- Raw inspect JSON.
- Service restart.
- Service remove.
- Container restart/stop/remove.
- Basic audit log.
- Auth: reverse-proxy or local admin (viewer + admin roles). OIDC deferred to v0.8.

### 16.2 Version 0.2: Image Digest Intelligence

Features:

- Image parser.
- Current digest detection.
- Remote same-reference digest detection.
- Update eligibility status.
- Update decision explanations.
- Registry failure diagnostics.
- Manual Swarm digest refresh.
- Update operation history.
- Registry auth basics.

### 16.3 Version 0.3: Terminal and Better Logs

Features:

- Browser terminal into containers on any node.
- Keepalive.
- Resize support.
- Command selection.
- Improved log follow/search.
- Terminal audit records.

Note: terminal in v0.3 requires admin role. Reverse-proxy or local admin auth (from v0.1) is the minimum gate; OIDC is not required.
See [Security](security.md#authorization).

### 16.4 Version 0.4: Scheduled Maintenance

**v0.4a — Scheduler + digest refresh:**

- Internal scheduler (robfig/cron).
- Config-file cron schedules.
- Scheduled image digest refresh.
- Scheduled image scan / monitor-only jobs.
- Manual job triggers (API + UI).
- Job locking.
- Maintenance run reports.

**v0.4b — Prune:**

- Scheduled node prune.
- Per-node prune results.
- Prune plan preview (dry run).

**v0.4c — Scoped policies + notifications:**

- Scoped maintenance policies (`driftlock.scope` label).
- Notifications on change/failure.
- Notification routing config.

### 16.5 Version 0.5: Runtime Truth and Forensics

Features:

- Update and rollback forensic panel.
- Service event timeline.
- Runtime drift badges.
- Prometheus metrics endpoint.
- External audit sinks.

Note: sections in `observability/services.md` covering rollback forensics, event timeline, and drift badges are v0.5 features — do not implement
before this milestone.

### 16.6 Version 0.6: Compose Runtime Support

Features:

- Compose project grouping.
- Compose service grouping.
- Compose container actions (restart, stop, remove).
- Compose image status and automated digest refresh (gated on reliable Compose project/service identification).
- Compose logs.
- Compose terminal.

Note: v0.1 includes standalone containers and Swarm tasks. Compose project grouping and Compose-specific actions require v0.6. `ui/workloads.md` shows
the combined workload view as a future target state.

### 16.7 Version 0.7: Release Detection

Features:

- Semver-like tag discovery.
- New patch/minor/major visual status.
- Notification for new major releases.
- Configurable release detection policy.

Note: basic "release status" badges in the UI (v0.2 onwards) are acceptable as stubs. Full release detection (tag listing, semver parsing,
configurable policy) lands in v0.7.

### 16.8 Version 0.8: Authentication and Terminal Hardening

Features:

- OIDC login.
- Resumable terminal sessions.
- Configurable terminal security policy.

## Related

- [Product scope](product.md)
- [Open questions](open-questions.md)
- [Technical stack](technical-stack/)
