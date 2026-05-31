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
- Containers.
- Container/service logs.
- Raw inspect JSON.
- Service restart.
- Service remove.
- Container restart/stop/remove.
- Basic audit log.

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

### 16.4 Version 0.4: Scheduled Maintenance

Features:

- Internal scheduler.
- Config-file cron schedules.
- Scheduled digest refresh.
- Scheduled image scan / monitor-only jobs.
- Scheduled node prune.
- Per-node prune results.
- Maintenance run reports.
- Prune plan preview.
- Scoped maintenance policies.
- Job locking.
- Dry run.
- Notifications on change/failure.

### 16.5 Version 0.5: Runtime Truth and Forensics

Features:

- Update and rollback forensic panel.
- Service event timeline.
- Runtime drift badges.
- Prometheus metrics endpoint.
- Notification routing.
- External audit sinks.

### 16.6 Version 0.6: Compose Runtime Support

Features:

- Compose project grouping.
- Compose service grouping.
- Compose container actions.
- Compose image status.
- Compose logs.
- Compose terminal.

### 16.7 Version 0.7: Release Visibility

Features:

- Semver-like tag discovery.
- New patch/minor/major visual status.
- Notification for new major releases.
- Configurable release-check policy.

### 16.8 Version 0.8: Authentication and Terminal Hardening

Features:

- OIDC login.
- Resumable terminal sessions.
- Configurable terminal security policy.

## Related

- [Product scope](product.md)
- [Open questions](open-questions.md)
- [Technical stack](technical-stack/)
