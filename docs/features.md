# Driftlock Feature Specification

**Driftlock** is an IaC-safe Docker Swarm and Docker Compose runtime console for environments where deployments are managed outside the UI, for
example with Ansible, Terraform, GitOps, shell scripts, or another declarative workflow.

Driftlock is not a deployment platform. It does not create, edit, or author services, stacks, Compose files, secrets, configs, networks, or volumes as
part of normal operation. Its purpose is to observe runtime state, support safe interventions, refresh image digests without changing declared image
references, expose logs and terminals, and run scheduled maintenance tasks such as digest refreshes and node-local pruning.

## 1. Product Identity

### 1.1 Name

Driftlock

### 1.2 Tagline

> An IaC-safe runtime console for Docker Swarm and Compose.

### 1.3 Longer Description

Driftlock is a node-aware Docker runtime console for IaC-managed environments. It provides runtime truth, container terminals, full logs, safe runtime
actions, same-reference image digest refreshes, scheduled maintenance, pruning, notifications, update forensics, maintenance reporting, and
auditability while deliberately avoiding deployment-authoring features.

### 1.4 Core Promise

Driftlock may change runtime state, but it must not change the declared deployment intent.

In practical terms:

- It may restart a service.
- It may remove a service.
- It may refresh a floating image tag to the newest digest behind the same image reference.
- It may show that newer major releases exist.
- It must not change `traefik:3` to `traefik:3.1`.
- It must not change `traefik:3` to `traefik:4`.
- It must not scale services.
- It must not edit service specs, Compose files, environment variables, mounts, labels, networks, secrets, or configs.

## 2. Guiding Principles

### 2.1 IaC Is the Source of Truth

Driftlock assumes services and containers are deployed by external IaC. The UI must not become a second source of truth.

The tool should therefore avoid any feature that would cause long-term divergence between the running Docker state and the declarative deployment
source.

### 2.2 Runtime Interventions Are Allowed

Runtime interventions are allowed when they are operational in nature and do not redefine the application configuration.

Examples:

- Restarting a container.
- Restarting a Swarm service by recreating its tasks.
- Removing a failed/stopped container.
- Removing a service entirely, knowing IaC can recreate it later.
- Removing unused resources.
- Refreshing the digest behind the same image reference.

### 2.3 Same-Reference Image Refresh Only

Image updates are allowed only when the declared image reference remains unchanged.

Examples:

| Declared image reference      | Allowed automated action                                 | Forbidden automated action     |
|-------------------------------|----------------------------------------------------------|--------------------------------|
| `openspeedtest/latest:latest` | Refresh to newer digest behind `latest`                  | Change to another tag          |
| `dhi.io/traefik:3`            | Refresh to newer digest behind `3`                       | Change to `3.1`, `3.2`, or `4` |
| `myapp:v1.2.3`                | Refresh only if `v1.2.3` itself points to a newer digest | Change to `v1.2.4` or `v2.0.0` |
| `myapp:v1.2.3@sha256:abc...`  | Monitor only                                             | Replace digest automatically   |
| `myapp@sha256:abc...`         | Monitor only                                             | Replace digest automatically   |

### 2.4 New Release Detection Is Informational Only

Driftlock may show that newer minor, patch, or major releases exist. This is a visual or notification feature only.

It must not automatically upgrade to a different tag.

For example, if the running service uses:

```text
myapp:v1.2.3
```

Driftlock may show:

```text
v1.2.4 available
v1.3.0 available
v2.0.0 available
```

But it must not perform those upgrades.

### 2.5 Safe by Default

Dangerous operations must be explicit, visible, audited, and preferably disabled unless configured.

Examples:

- Volume pruning should be disabled by default.
- Digest-pinned images should be monitor-only by default.
- Unknown image policies should default to monitor-only or require explicit opt-in.
- Mutating actions should be logged.
- Terminal sessions should be treated as privileged actions.

### 2.6 No Deployment Authoring

Driftlock must not become a Portainer-like or Komodo-like deployment platform.

Forbidden by design:

- Create Swarm services.
- Create Compose stacks.
- Edit Compose YAML.
- Edit Swarm service specs.
- Change replicas.
- Change image tags.
- Change environment variables.
- Change labels.
- Change mounts.
- Change networks.
- Attach or detach secrets/configs.
- Create secrets/configs from the UI.
- Build images.
- Provide app templates.
- Manage Git deployment workflows as a first-class feature.

## 3. Supported Environments

### 3.1 Docker Swarm

Swarm should be the primary first-class target.

Required support:

- Swarm nodes.
- Swarm services.
- Swarm tasks.
- Task history.
- Service update status.
- Service rollback status.
- Service image digest status.
- Node-local task containers through agents.
- Swarm networks.
- Swarm configs.
- Swarm secrets metadata.
- Swarm volumes where visible from node-local Docker Engines.

### 3.2 Docker Compose

Compose should be supported as a runtime-observability target.

Required support:

- Detect Compose projects from Docker labels.
- Group containers by Compose project.
- Group containers by Compose service.
- Show Compose-created networks and volumes.
- Show logs and inspect data.
- Allow container-level runtime actions.

Compose digest-refresh support should be added carefully because safe update semantics depend on whether Driftlock can reliably identify the Compose
project, service, working directory, and configuration files.

Initial recommendation:

- Swarm digest refresh first.
- Compose digest status and release visibility early.
- Compose automated refresh later, only when safe.

### 3.3 Single-Node Docker

Driftlock should also work for users who run Docker without Swarm.

Supported features:

- Containers.
- Images.
- Networks.
- Volumes.
- Logs.
- Terminal.
- Prune.
- Image digest status.

### 3.4 Non-Goals

- Kubernetes.
- Nomad.
- Podman, at least initially.
- Full CI/CD.
- Image building.
- GitOps orchestration.
- Secret authoring.
- App marketplace/templates.

## 4. Architecture

### 4.1 Main Components

Driftlock should be split into a controller and node agents.

```text
Browser
  ↓
Controller / API / UI
  ↓
Node agents
  ↓
Local Docker Engine socket
```

### 4.2 Controller

The controller is responsible for:

- Web UI.
- Public API.
- Authentication and authorization integration.
- Cluster inventory aggregation.
- Scheduler / maintenance engine.
- Registry digest checks.
- Release detection.
- Notification dispatch.
- Audit log.
- Operation history.
- Event timeline aggregation.
- Prometheus metrics.
- Coordination of node agents.

### 4.3 Agent

An agent runs on each Docker node and talks to the local Docker Engine.

The agent is responsible for:

- Local container inspection.
- Local image inspection.
- Local logs.
- Local exec / terminal sessions.
- Local prune operations.
- Local Docker events.
- Local network/volume/container actions.

For Swarm, the agent should be deployable as a global service.

For standalone Docker/Compose, the agent should be runnable as a normal container or systemd service.

### 4.4 Why Agents Are Required

A Swarm manager can inspect cluster-level Swarm state, but container terminals, local logs, image inspection, volume details, and node-local pruning
must happen against the Docker Engine that actually owns the container or resource.

Therefore, full multi-node support requires agents.

### 4.5 Controller-to-Agent Connectivity Modes

To make Driftlock useful beyond one specific homelab topology, support at least two models.

#### 4.5.1 Direct Mode

The controller connects directly to agents over a private network.

Good for:

- Single VLAN clusters.
- Homelabs.
- Flat internal server networks.
- Private Docker networks.

#### 4.5.2 Reverse Connection Mode

Agents dial out to the controller and keep a persistent connection.

Good for:

- Firewall-restricted environments.
- Remote nodes.
- Environments where inbound connections to agents are undesirable.

This could be implemented with mTLS over gRPC, WebSocket, or another persistent secure channel.

### 4.6 Database

Initial recommendation:

- SQLite for simple deployments.
- Optional Postgres later for multi-user or larger environments.

Data to persist:

- Operation history.
- Audit log.
- Last digest check results.
- Last release check results.
- Notification history.
- Scheduled job history.
- Durable maintenance run reports.
- Resource event timelines.
- Agent registration metadata.
- Optional cached inventory snapshots.

### 4.7 Deployment Model

Driftlock should be easy to deploy declaratively.

Recommended supported deployment patterns:

- Docker Compose.
- Docker Swarm stack.
- Single controller plus global Swarm agent service.
- Controller plus manually installed agents.

Configuration should be possible through:

- Mounted YAML/TOML configuration file.
- Environment variables for bootstrap settings.
- Docker secrets for sensitive values.

## 5. Security Model

### 5.1 Docker Socket Is Highly Privileged

Any component with access to the Docker socket should be treated as highly privileged. In many practical deployments, Docker socket access is
equivalent to host-root-level power.

Security expectations:

- Agents must not expose unauthenticated APIs.
- Agents must not be reachable from untrusted networks.
- Browser clients must not talk directly to agents.
- The controller should mediate all actions.
- Mutating actions must be audited.
- Terminal sessions must be explicitly treated as privileged.

### 5.2 Authentication

Recommended options:

- Reverse proxy authentication.
- OIDC.
- Local admin user as a bootstrap/simple mode.
- API tokens for automation.

OIDC should be supported as the preferred multi-user authentication integration after the bootstrap/simple mode.

Recommended OIDC configuration shape:

```yaml
auth:
  local_admin: true
  oidc:
    enabled: true
    issuer: https://auth.example.com/realms/homelab
    client_id: driftlock
    client_secret_file: /run/secrets/driftlock_oidc_client_secret
```

OIDC requirements:

- Validate issuer, audience, expiry, and signature.
- Support standard authorization code flow.
- Support logout where practical.
- Allow local admin fallback only when explicitly configured.
- Never log tokens, ID token claims containing sensitive data, or client secrets.

### 5.3 Authorization

Initial MVP can use a simple admin-only model.

Future per-action authorization can be evaluated separately if Driftlock grows beyond a small-admin deployment model.

Sensitive permission areas:

- View inventory.
- View logs.
- Open terminal.
- Restart containers/services.
- Remove containers/services.
- Run digest refresh.
- Run prune.
- Configure notifications.
- View secrets metadata.

### 5.4 Agent Authentication

Controller-agent communication should be authenticated.

Recommended:

- mTLS where practical.
- Agent tokens for simpler setups.
- Optional certificate pinning.
- Explicit agent enrollment.

### 5.5 Network Exposure

Driftlock should be documented as an internal administrative tool.

Default recommendation:

- Do not expose to WAN.
- Place behind an internal reverse proxy.
- Restrict to trusted admin networks or VPN users.
- Keep agents reachable only by the controller or connected outbound to the controller.

### 5.6 Auditability

Every mutating action should create an audit record.

Audit record fields:

- Operation ID.
- Trigger type: manual, schedule, API.
- User or system actor.
- Target type.
- Target identifier.
- Node.
- Previous relevant state.
- Requested action.
- Start time.
- End time.
- Result.
- Error details.

### 5.7 External Audit Sinks

Audit events should be exportable to external systems because Docker socket access is highly privileged.

Recommended sinks:

- Webhook.
- Syslog.

Example:

```yaml
audit:
  sinks:
    - type: webhook
      url: https://example.local/audit
      token_file: /run/secrets/driftlock_audit_webhook_token
    - type: syslog
      address: udp://syslog.local:514
```

Requirements:

- Failed sink delivery must not block the original runtime operation.
- Delivery failures should be visible in health/status pages.
- Secrets and terminal contents must never be exported.
- Exported events should include operation IDs so external logs can be correlated with Driftlock UI history.

## 6. Core Object Model

### 6.1 Swarm Objects

Required:

- Node.
- Service.
- Task.
- Container.
- Network.
- Volume.
- Config.
- Secret metadata.

### 6.2 Compose Objects

Required:

- Project.
- Service.
- Container.
- Network.
- Volume.

Compose grouping should use standard Compose labels where available.

### 6.3 Image Objects

Required:

- Declared/effective image reference.
- Registry.
- Repository.
- Tag.
- Digest.
- Local image ID.
- Repo digests.
- Platform / architecture.
- Remote digest for same reference.
- Available semver-like tags.
- Release status.

### 6.4 Operation Objects

Operations should be unified across manual and scheduled actions.

Example operation types:

- `container_restart`.
- `container_stop`.
- `container_remove`.
- `service_restart`.
- `service_remove`.
- `image_digest_refresh`.
- `node_prune`.
- `terminal_session`.

Each operation should have:

- Trigger: manual, schedule, API.
- Actor: user, scheduler, token.
- Target.
- Result.
- Logs.
- Timing.

## 7. Observability Features

### 7.1 Dashboard

The dashboard should show:

- Cluster/node health.
- Number of services.
- Number of running/failed tasks.
- Number of containers.
- Services with failed updates.
- Services with rollback state.
- Services with same-reference digest updates available.
- Services with newer major/minor releases available.
- Recent operations.
- Recent Docker events.
- Recent failed scheduled jobs.
- Disk space / reclaimable space if available.

### 7.2 Node View

Show:

- Node name.
- Node ID.
- Swarm role.
- Availability.
- Status.
- Engine version.
- Labels.
- Resources.
- Containers on node.
- Images on node.
- Networks visible on node.
- Volumes visible on node.
- Last agent heartbeat.
- Last prune result.

Actions:

- Run prune on node.
- Inspect node.
- View node events.

Avoid initially:

- Changing node availability.
- Promoting/demoting managers.
- Editing node labels.

Those actions modify cluster scheduling behavior and are better left to IaC or explicit Docker administration.

### 7.3 Swarm Service View

Show:

- Service name.
- Service ID.
- Stack/project label if present.
- Image reference.
- Current digest.
- Remote same-reference digest.
- Update availability.
- Release availability.
- Replicas desired/running.
- Mode: replicated, global, job if detected.
- Networks.
- Mounts.
- Published ports.
- Environment variable names, with sensitive values redacted where possible.
- Configs attached.
- Secrets attached by name/ID metadata only.
- Placement constraints.
- Update configuration.
- Rollback configuration.
- Recent tasks.
- Failed tasks.
- Last update time.
- Update/rollback state.
- Runtime drift badges.
- Event timeline.

Actions:

- Restart service.
- Refresh same-reference digest.
- Remove service.
- Inspect raw JSON.
- View logs aggregated from tasks.
- Open terminal into a specific task container.

Do not support:

- Stop service.
- Scale service.
- Edit image tag.
- Edit any service spec field.

Heads-up:

- Restarting a Swarm service is usually implemented as a forced service update that recreates tasks.
- This does not change the service configuration, but Docker will still represent it as an update event.
- Removing a service is destructive but IaC can recreate it.
- Removing a service may remove the active runtime instance even if the IaC source still exists.

#### 7.3.1 Update and Rollback Forensics

Each Swarm service should have a dedicated update state panel that turns Docker service inspection data into an operator-friendly forensic view.

Required fields:

| Field                           | Purpose                                                            |
|---------------------------------|--------------------------------------------------------------------|
| Current service image reference | Shows what IaC requested.                                          |
| Resolved image digest           | Shows what is actually running.                                    |
| Previous service spec image     | Helps explain failed updates and rollbacks.                        |
| Update status state/message     | Shows updating, paused, rollback started, rollback completed, etc. |
| Last update start/end           | Makes stuck or failed updates visible.                             |
| Task failure timeline           | Shows exactly which task and node failed.                          |
| Rollback detected badge         | Makes rollback state obvious instead of buried in raw JSON.        |

This panel is observability, not deployment authoring. It should not expose arbitrary service update controls beyond the runtime actions already
allowed by Driftlock.

#### 7.3.2 Event Timeline

Each service should show a timeline that combines Docker events, task state changes, Driftlock operations, notifications, and audit entries.

Example timeline entries:

```text
service update started
task rejected on node pollux
task failed healthcheck
rollback started
rollback completed
notification sent
manual restart by Roberto
```

The timeline should answer what happened, when, where, and why.

#### 7.3.3 Runtime Drift Badges

Services and containers should expose concise runtime drift badges.

Recommended badges:

| Badge                        | Meaning                                                          |
|------------------------------|------------------------------------------------------------------|
| `image-digest-drift`         | The declared tag now resolves to a newer digest.                 |
| `rollback-detected`          | Swarm rolled back from a newer service spec.                     |
| `unmanaged-resource`         | Resource exists without expected management labels.              |
| `orphaned-compose-container` | Compose metadata exists, but the project is no longer active.    |
| `manual-runtime-action`      | Restart/remove/update was performed through Driftlock.           |
| `agent-offline`              | Node-local state may be stale because the agent is disconnected. |

### 7.4 Swarm Task View

Show:

- Task ID.
- Service.
- Slot.
- Node.
- Desired state.
- Current state.
- Error.
- Exit code if available.
- Image used.
- Container ID if available.
- Created/started/finished timestamps.

Actions:

- Inspect task.
- Open container logs if container exists.
- Open terminal if task container is running.

### 7.5 Container View

Show:

- Container name.
- Container ID.
- Node.
- Image reference.
- Image ID.
- Repo digests.
- Status.
- Health status.
- Restart count.
- Created time.
- Started time.
- Compose project/service labels if present.
- Swarm service/task labels if present.
- Ports.
- Networks.
- Mounts.
- Environment variable names, with values redacted by default.
- Entrypoint and command.
- Resource limits.
- Raw inspect JSON.

Actions:

- Restart container.
- Stop container.
- Remove container.
- View logs.
- Follow logs.
- Open terminal.
- Inspect raw JSON.

Heads-up:

- For Swarm-managed containers, direct container stop/remove may conflict with Swarm reconciliation, because Swarm may recreate the task.
- The UI should warn when a container belongs to a Swarm service.
- For Swarm services, prefer service-level restart/remove actions.
- For Compose containers, direct container actions are usually acceptable runtime interventions.

### 7.6 Logs

Required features:

- Full logs, not just last N lines.
- Follow mode.
- Time range filtering.
- Tail mode.
- Search/filter text.
- Per-container logs.
- Per-service aggregated logs.
- Per-task logs.
- Preserve timestamps where available.
- Download logs if practical.

Heads-up:

- Docker log availability depends on the configured logging driver.
- Full historical logs may not be available if the Docker logging driver rotated or discarded them.
- Driftlock should clearly indicate when logs are unavailable due to driver limitations.

### 7.7 Terminal / Exec

Required features:

- Open shell into a running container.
- Choose container/task when multiple replicas exist.
- Resize terminal.
- Keepalive to avoid short idle disconnects.
- Optional command selection, for example `/bin/sh`, `/bin/bash`, `/busybox/sh`.
- Clear error if shell does not exist.
- Audit terminal session start/end.
- Reconnect to resumable sessions where configured.
- Explicitly kill orphaned sessions.

Heads-up:

- Terminal access is highly privileged.
- Some distroless/static images have no shell.
- Some containers run as non-root and may not allow all commands.
- Terminal sessions should not bypass authorization.
- Browser-to-agent direct terminal connections should be avoided; route through the controller.

#### 7.7.1 Resumable Terminal Sessions

Terminal sessions should support controlled reconnection so a transient browser/network disconnect does not immediately kill useful work.

Expected behavior:

| Feature                   | Behavior                                              |
|---------------------------|-------------------------------------------------------|
| Configurable idle timeout | For example 5 minutes, 30 minutes, or disabled.       |
| Reconnect support         | Browser reconnects to an existing PTY if permitted.   |
| Session ownership         | Users cannot attach to another user's active session. |
| Explicit kill button      | Operators can close orphaned sessions.                |
| Audit record              | Start, attach, detach, close, and timeout.            |
| Shell detection           | Try configured shells and show clear errors.          |

Do not record terminal contents by default because command output can contain secrets.

### 7.8 Prometheus Metrics

Driftlock should expose a Prometheus metrics endpoint for runtime health, maintenance outcomes, and agent state.

Suggested metrics:

```text
driftlock_image_scans_total
driftlock_image_updates_total
driftlock_image_update_failures_total
driftlock_prune_runs_total
driftlock_prune_reclaimed_bytes_total
driftlock_services_rollback_detected_total
driftlock_agent_connected
driftlock_agent_last_seen_timestamp_seconds
driftlock_terminal_sessions_active
```

Requirements:

- Metrics endpoint should be disabled or protected unless explicitly configured.
- Labels should be bounded-cardinality.
- Do not expose secrets, full image credentials, terminal commands, or raw log contents.

## 8. Runtime Action Features

### 8.1 Swarm Service Restart

Purpose:

- Recreate service tasks without changing service configuration.

Expected behavior:

- Trigger a rolling restart.
- Respect service update configuration where possible.
- Show progress.
- Show failed tasks if restart fails.
- Record audit operation.

Heads-up:

- Docker may expose this as a service update operation.
- The UI should make clear that the service definition is not being semantically changed.

### 8.2 Swarm Service Remove

Purpose:

- Remove an existing Swarm service from runtime.

Expected behavior:

- Require confirmation.
- Show service name and image.
- Show dependent resources if known.
- Record audit operation.

Heads-up:

- This is destructive runtime state removal.
- IaC may recreate the service on the next deployment run.
- Removing a service does not remove external volumes/data unless Docker or the app does so separately.

### 8.3 Container Restart

Purpose:

- Restart a standalone/Compose container or a specific container runtime instance.

Heads-up:

- For Swarm-managed containers, prefer service restart.
- Restarting a Swarm task container directly may cause confusing task state.

### 8.4 Container Stop

Purpose:

- Stop a container runtime instance.

Allowed for:

- Standalone containers.
- Compose containers.

Warn for:

- Swarm-managed containers.

Do not provide as a service-level action.

### 8.5 Container Remove

Purpose:

- Remove a container runtime instance.

Heads-up:

- Removing a Swarm-managed container may result in Swarm recreating it.
- Removing a Compose container may require Compose/IaC to recreate it later.

### 8.6 Network Remove

Purpose:

- Remove unused Docker networks.

Rules:

- Allow only if unused.
- Show attached containers/services before allowing removal.
- Require confirmation.

Heads-up:

- Overlay networks may be cluster-scoped.
- Local networks are node-scoped.
- Removing networks created by IaC may be undone by the next deployment.

### 8.7 Volume Remove

Purpose:

- Remove unused Docker volumes.

Rules:

- Allow only if unused.
- Require strong confirmation.
- Show mount history if known.
- Prefer manual removal, not automated, for named volumes.

Heads-up:

- Volumes may contain important persistent data.
- Volume deletion is often irreversible.
- Scheduled volume pruning should be disabled by default.

### 8.8 Config and Secret Remove

Purpose:

- Remove unused Swarm configs/secrets.

Rules:

- Allow only if unused.
- Do not display secret values.
- Show which services reference the config/secret.
- Require confirmation.

Do not support:

- Creating secrets/configs.
- Editing secrets/configs.
- Reading secret values.

## 9. Image Digest Intelligence

### 9.1 Goals

Driftlock should answer:

- What image reference was declared/effective?
- What image digest is currently running?
- What digest does the same reference resolve to now?
- Is a same-reference digest refresh available?
- Are newer semver-like tags available?
- Is a newer major release available?
- Is the image digest-pinned?
- Is the update policy clear or ambiguous?
- Why is an update allowed, blocked, skipped, informational, or unknown?

### 9.2 Same-Reference Digest Refresh

Allowed automated refresh:

```text
repo/image:tag old digest → repo/image:tag new digest
```

Forbidden automated refresh:

```text
repo/image:1.2.3 → repo/image:1.2.4
repo/image:1 → repo/image:2
repo/image:latest → repo/image:stable
repo/image@sha256:old → repo/image@sha256:new
```

### 9.3 Digest-Pinned Images

Images declared with an explicit digest should be monitor-only by default.

Examples:

```text
repo/image@sha256:abc...
repo/image:tag@sha256:abc...
```

Heads-up:

- Docker Swarm often resolves tags internally to `tag@sha256:digest`.
- A tool may not always know whether the digest was intentionally declared by the user or resolved by Swarm.
- Optional labels can make the intended policy explicit.

### 9.4 Image Policy Labels

Recommended labels:

```yaml
labels:
  driftlock.managed: "true"
  driftlock.update: "digest-refresh"
  driftlock.scope: "core"
```

Possible values:

```text
driftlock.update=digest-refresh
  Eligible for same-reference digest refresh.

driftlock.update=monitor-only
  Show status and release info, but never update.

driftlock.update=disabled
  Ignore for update checks.
```

Optional labels:

```yaml
labels:
  driftlock.declared-image: "dhi.io/traefik:3"
  driftlock.release-check: "semver"
  driftlock.notifications: "true"
```

Heads-up:

- Labels are optional but strongly recommended for explicit policy.
- Without labels, Driftlock can infer behavior but should show confidence/warnings.

### 9.5 Release Detection

Release detection is visual-only.

Possible statuses:

- Same-reference digest refresh available.
- Newer patch version available.
- Newer minor version available.
- Newer major version available.
- Tag scheme not understood.
- Registry check failed.
- Image appears digest-pinned.
- Image appears abandoned/stale.

Heads-up:

- Many images do not use clean semantic versioning.
- Some tags are date-based.
- Some tags are distro-based.
- Some tags are moving aliases.
- Some registries rate-limit tag listing.
- Some private registries require credentials.

### 9.6 Update Decision Explanation

Every image check should produce a deterministic operator-facing decision, not just a status color.

Examples:

| Result               | Example explanation                                  |
|----------------------|------------------------------------------------------|
| Auto-refresh allowed | `traefik:3` is a floating tag; remote digest differs |
| Auto-refresh blocked | `app:v1.2.3` is semver-pinned by policy              |
| Informational only   | New major release `v2` exists, but service uses `v1` |
| Unknown              | Registry auth failed                                 |
| Skipped              | Label disabled update checks                         |
| Unsafe               | Image is digest-pinned with an immutable reference   |

The explanation should include the policy source where possible: inferred, label, config, or default.

### 9.7 Multi-Architecture Images

Digest checks must account for platform.

Required:

- Detect target platform, for example `linux/amd64`.
- Compare the correct platform-specific manifest digest where applicable.
- Show manifest-list digest and platform digest if both are relevant.
- Show node-to-platform mapping for mixed-architecture clusters.

Example UI summary:

```text
Image: ghcr.io/example/app:latest
Index digest: sha256:index...
linux/amd64 digest: sha256:amd64...
linux/arm64 digest: sha256:arm64...

Node castor: linux/amd64 -> sha256:amd64...
Node pi-worker-1: linux/arm64 -> sha256:arm64...
```

Heads-up:

- A multi-arch tag may have a top-level index digest and per-platform image digests.
- Comparing the wrong digest can show false positives or false negatives.

### 9.8 Registry Authentication

Support credentials for:

- Docker Hub.
- GHCR.
- GitLab Registry.
- Quay.
- Generic OCI registries.
- Private registries.

Sensitive registry credentials should be provided through secrets or environment variables, not stored casually in the UI.

Credential source abstraction should support file-backed secrets.

Example:

```yaml
registries:
  - host: ghcr.io
    auth:
      type: file
      username_file: /run/secrets/ghcr_user
      password_file: /run/secrets/ghcr_token
```

Credentials must never be shown in the UI, logs, traces, metrics, or audit output.

### 9.9 Registry Failure Diagnostics

Registry failures should be classified so operators can fix the right problem.

Recommended user-facing diagnostics:

| Failure class     | User-facing message              |
|-------------------|----------------------------------|
| 401               | Registry auth failed             |
| 403               | Token lacks pull permission      |
| 404               | Repository or tag not found      |
| 429               | Registry rate limit reached      |
| TLS error         | Registry certificate not trusted |
| Manifest mismatch | No image for this node platform  |

Unknown should be reserved for failures that cannot be classified after inspecting registry response details.

## 10. Scheduled Maintenance

### 10.1 Maintenance Engine

Driftlock should include a maintenance engine with three first-class scheduled job types:

- Image digest refresh.
- Image scan / monitor-only dry run.
- Docker prune.

This should be configured declaratively, ideally through a mounted config file managed by IaC.

The UI should show schedules and results, but should not initially be the source of truth for schedule definitions.

Maintenance jobs should be predefined in IaC-managed Driftlock configuration. The UI and API may trigger configured jobs, but must not become an
arbitrary command runner.

### 10.2 Scheduler Requirements

Required:

- Cron expression support.
- Timezone support.
- Next run preview.
- Last run result.
- Manual run-now button.
- Authenticated API trigger for predefined jobs.
- Operation history.
- Durable run reports.
- Locking to avoid overlapping jobs.
- Per-job enable/disable from config.
- Notifications on change/failure.

Recommended:

- Optional jitter.
- Dry-run mode.
- Label-based scopes.
- Per-target concurrency limits.
- Maintenance window support.

### 10.3 Digest Refresh Job

Purpose:

- Periodically refresh eligible services/containers to the newest digest behind the same image reference.

Recommended config example:

```yaml
maintenance:
  timezone: Europe/Berlin

  digest_refresh:
    enabled: true
    schedule: "0 4 * * *"
    targets:
      swarm_services:
        enabled: true
        include_labels:
          driftlock.update: "digest-refresh"
        exclude_labels:
          driftlock.update: "disabled"
      compose_containers:
        enabled: false
    concurrency: 1
    dry_run: false
    notify:
      on_success: false
      on_change: true
      on_failure: true
```

Required behavior:

1. Discover eligible targets.
2. Resolve remote digest for the same declared/effective reference.
3. Compare with current digest.
4. Skip if no change.
5. Refresh only if same-reference digest changed.
6. Wait for Swarm convergence where applicable.
7. Record operation.
8. Notify if configured.

Heads-up:

- A digest refresh is still a runtime mutation.
- It is IaC-compatible only because the image reference remains the same.
- Registry failures should produce check failures, not restarts or forced updates.
- Pinned digest images should be skipped.

### 10.4 Image Scan / Monitor-Only Job

Purpose:

- Check image state, update eligibility, registry failures, and release availability without changing runtime state.

Recommended config example:

```yaml
maintenance:
  jobs:
    - name: scan-images
      type: image-scan
      schedule: "0 30 8 * * *"
      mode: monitor-only
```

Example output:

| Resource    | Current digest | Remote digest | Action                 |
|-------------|----------------|---------------|------------------------|
| `traefik`   | `sha256:aaa`   | `sha256:bbb`  | Would refresh          |
| `postgres`  | `sha256:ccc`   | `sha256:ddd`  | Skipped: pinned semver |
| `nextcloud` | unknown        | unknown       | Registry auth failed   |

This mode should be available manually and on a schedule.

### 10.5 Prune Job

Purpose:

- Run safe Docker cleanup periodically on one or more nodes.

This is equivalent in spirit to:

```yaml
- docker
- system
- prune
- --force
- --filter
- "until=168h"
```

But Driftlock should model it as a policy, not just arbitrary shell execution.

Recommended config example:

```yaml
maintenance:
  timezone: Europe/Berlin

  prune:
    enabled: true
    schedule: "30 4 * * 0"
    targets:
      nodes: all
    policy:
      until: 168h
      containers: true
      networks: true
      images: true
      build_cache: true
      all_images: false
      volumes: false
    concurrency_per_node: 1
    jitter: 5m
    dry_run: false
    notify:
      on_success: false
      on_reclaimed_space_over: 5GB
      on_failure: true
```

Required behavior:

- Run prune per node via the node agent.
- Support plan/preview mode before deleting anything.
- Report results per node.
- Show reclaimed space per node.
- Show what categories were pruned.
- Record operation.

Heads-up:

- Docker prune is node-local.
- Cluster-level success is not enough; results must be per node.
- Prune may delete stopped containers.
- Prune may delete unused networks.
- Image prune behavior depends on whether all unused images are included.
- Volume pruning is dangerous and should be disabled by default.

### 10.6 Prune Plan Preview

Before scheduled or manual prune runs, Driftlock should be able to calculate and display what would be removed.

Example:

```text
Would remove:
- 12 stopped containers
- 8 dangling images
- 3 unused networks
- 0 volumes

Estimated reclaimed space: 4.7 GB
```

Requirements:

- Volumes are opt-in and protected by default.
- Label filters and age filters should be shown in the preview.
- A real prune run should reference the preview or regenerate one immediately before execution.

### 10.7 Maintenance Run Reports

Every scheduled update, scan, and prune run should produce a durable report.

Example summary:

```text
Run: image-refresh-nightly
Started: 2026-05-29 03:00
Finished: 2026-05-29 03:02

Scanned: 42
Updated: 4
Skipped: 36
Failed: 2
```

Example per-resource detail:

```text
service: proxy_traefik
image: dhi.io/traefik:3
old digest: sha256:...
new digest: sha256:...
result: updated
duration: 37s
```

Reports should be visible in the UI, available through the API, and linked from related audit entries.

### 10.8 Scoped Maintenance Policies

Maintenance jobs should support label-based scopes so different resource classes can run on different schedules.

Recommended config:

```yaml
maintenance:
  jobs:
    - name: nightly-core-refresh
      type: image-refresh
      scope: core
```

Recommended labels:

```yaml
labels:
  driftlock.enable: "true"
  driftlock.scope: "core"
  driftlock.update: "digest-refresh"
  driftlock.prune.protect: "true"
```

Scopes should only filter configured maintenance behavior. They must not imply that Driftlock owns deployment intent.

### 10.9 HTTP and CLI Job Triggers

Driftlock should expose authenticated triggers for predefined maintenance jobs.

Example API endpoints:

```text
POST /api/jobs/nightly-image-refresh/run
POST /api/jobs/weekly-prune/run
```

Example CLI commands:

```bash
driftlock job run nightly-image-refresh
driftlock prune plan node-1
```

Rules:

- Only configured jobs can be triggered.
- Arbitrary shell commands are forbidden.
- Manual triggers use the same operation engine as scheduled triggers.
- Every trigger must be authenticated and audited.

### 10.10 Volume Prune Safety

Volume pruning must be opt-in only.

Recommended config:

```yaml
maintenance:
  prune:
    policy:
      volumes: false
```

If enabled, require an explicit acknowledgement:

```yaml
maintenance:
  prune:
    policy:
      volumes: true
      volume_prune_acknowledgement: "I_UNDERSTAND_THIS_CAN_DELETE_DATA"
```

Heads-up:

- Volumes may contain persistent application data.
- A volume can be unused from Docker's perspective but still important.
- Scheduled volume pruning can be catastrophic.

### 10.11 Maintenance Locking

Rules:

- Never run two digest refresh jobs concurrently.
- Never run two prune jobs on the same node concurrently.
- Avoid running prune while digest refresh is actively updating services.
- Avoid pruning during active service updates unless forced.
- Record skipped runs and reasons.

### 10.12 Manual and Scheduled Operations Share the Same Engine

Manual and scheduled actions should use the same operation engine.

Example:

```text
Operation:
  type: image_digest_refresh
  trigger: schedule
  actor: scheduler
  target: service/traefik
  result: changed
```

```text
Operation:
  type: node_prune
  trigger: manual
  actor: roberto
  target: node/castor
  result: success
```

This keeps audit, notifications, and UI history consistent.

## 11. Notifications

### 11.1 Notification Events

Useful notification events:

- Digest refresh available.
- Digest refresh applied.
- Digest refresh failed.
- New major release available.
- New minor/patch release available.
- Scheduled prune failed.
- Scheduled prune reclaimed more than threshold.
- Service update failed.
- Service rolled back.
- Agent offline.
- Node unhealthy.

### 11.2 Notification Channels

Initial recommendations:

- Email.
- Webhook.
- Gotify.
- Apprise-compatible integration.

Future:

- Slack.
- Discord.
- Matrix.
- Telegram.
- ntfy.

### 11.3 Notification Philosophy

Do not spam.

Recommended defaults:

- Notify on failures.
- Notify when digest refresh changed something.
- Notify on major release availability if enabled.
- Do not notify on every successful no-op check.
- Batch scheduled job summaries where possible.

### 11.4 Notification Routing

Notifications should support routing and noise control so different event classes can use different channels.

Example:

```yaml
notifications:
  routes:
    - match:
        event: update_failed
      send_to: ["email-admin", "gotify"]
    - match:
        event: new_major_release
      send_to: ["ui-only"]
    - match:
        event: update_success
      send_to: []
```

Routing requirements:

- Match by event type.
- Match by severity.
- Match by resource type where practical.
- Support explicit suppression for noisy success/no-op events.
- Include maintenance report links for scheduled job notifications.

## 12. UI Structure

### 12.1 Main Navigation

Recommended sections:

- Overview.
- Nodes.
- Services.
- Containers.
- Compose.
- Images.
- Networks.
- Volumes.
- Configs.
- Secrets.
- Maintenance.
- Operations.
- Events.
- Settings.

### 12.2 Service Detail Page

Tabs:

- Overview.
- Update state.
- Tasks.
- Logs.
- Image.
- Configuration.
- Timeline.
- Operations.
- Raw JSON.

### 12.3 Container Detail Page

Tabs:

- Overview.
- Logs.
- Terminal.
- Image.
- Networks.
- Mounts.
- Configuration.
- Events.
- Raw JSON.

### 12.4 Maintenance Page

Sections:

- Digest refresh schedule.
- Image scan schedule.
- Prune schedule.
- Last runs.
- Run reports.
- Next runs.
- Run now.
- Dry-run preview.
- Prune plan preview.
- Per-node prune history.
- Changed services.
- Failed checks.
- Scoped policies.

### 12.5 Image Page

Show:

- Image reference.
- Current digest.
- Remote same-reference digest.
- Update eligibility.
- Update decision explanation.
- Policy source: inferred, label, config.
- Available tags.
- Semver-like release status.
- Registry check status.
- Registry failure diagnostics.
- Platform information.

### 12.6 Per-Node Disk Pressure View

The UI should show Docker disk usage per node because prune is node-local.

Example:

| Node   | Images | Containers | Volumes | Build cache | Reclaimable |
|--------|-------:|-----------:|--------:|------------:|------------:|
| castor |  18 GB |       2 GB |   40 GB |        7 GB |        9 GB |
| pollux |   6 GB |       1 GB |    2 GB |        3 GB |        4 GB |

This view should link to prune plans and last prune reports for each node.

## 13. Configuration

### 13.1 Config File First

Driftlock should be configurable via a mounted file so IaC remains authoritative.

Example:

```yaml
server:
  public_url: "https://driftlock.example.internal"
  timezone: Europe/Berlin

auth:
  mode: reverse_proxy
  trusted_header_user: X-Forwarded-User
  oidc:
    enabled: false
    issuer: https://auth.example.com/realms/homelab
    client_id: driftlock
    client_secret_file: /run/secrets/driftlock_oidc_client_secret

agents:
  mode: direct
  auth: mtls

maintenance:
  digest_refresh:
    enabled: true
    schedule: "0 4 * * *"
  prune:
    enabled: true
    schedule: "30 4 * * 0"
    policy:
      until: 168h
      volumes: false
      all_images: false

metrics:
  prometheus:
    enabled: true
    path: /metrics

audit:
  sinks: []

notifications:
  routes: []
  email:
    enabled: false
  webhook:
    enabled: false

terminal:
  enabled: true
  default_shells: ["/bin/bash", "/bin/sh"]
  max_idle: 30m
  max_session_lifetime: 4h
  require_reauth: true
  record_metadata: true
```

### 13.2 Environment Variables

Use env vars for bootstrap and container deployment convenience.

Examples:

```text
DRIFTLOCK_CONFIG=/config/driftlock.yaml
DRIFTLOCK_LOG_LEVEL=info
DRIFTLOCK_DB_PATH=/data/driftlock.db
```

### 13.3 Secrets

Use Docker secrets or mounted secret files for:

- Registry credentials.
- OIDC client secrets.
- SMTP passwords.
- Webhook tokens.
- Agent tokens.

## 14. Labels

### 14.1 Recommended Labels

```yaml
labels:
  driftlock.managed: "true"
  driftlock.update: "digest-refresh"
```

### 14.2 Optional Labels

```yaml
labels:
  driftlock.declared-image: "dhi.io/traefik:3"
  driftlock.release-check: "semver"
  driftlock.group: "edge"
  driftlock.prune.protect: "true"
  driftlock.description: "Internal reverse proxy"
```

### 14.3 Label Policy

Labels should be optional but useful.

Without labels:

- Driftlock can still observe resources.
- Driftlock can infer update eligibility.
- Scheduled digest refresh should probably require explicit opt-in, at least by default.

With labels:

- Scheduled behavior is deterministic.
- The UI can explain why a service is eligible or skipped.
- Users can define policy from IaC.

Scope labels should be used for maintenance selection only. Protection labels such as `driftlock.prune.protect=true` should block prune/remove actions
unless explicitly overridden by a stronger, audited policy.

## 15. Edge Cases and Heads-Up List

### 15.1 Swarm Resolved Image Strings

Swarm may show an image as `repo:tag@sha256:digest` even when the user originally declared only `repo:tag`.

This makes it difficult to know whether the user intentionally digest-pinned the image.

Recommendation:

- Use robust image parsing.
- Preserve same-reference refresh semantics.
- Support explicit labels for policy.
- Show whether the policy was inferred or explicit.

### 15.2 Swarm Jobs

Swarm has replicated-job and global-job modes in newer Docker versions.

Jobs are not long-running services and should be treated differently.

Recommendation:

- Detect job mode.
- Avoid automatic restart/update behavior unless explicitly enabled.
- Show job history clearly.

### 15.3 Failed Updates and Rollbacks

Driftlock should explicitly surface:

- Updating.
- Paused update.
- Completed update.
- Rollback started.
- Rollback completed.
- Rollback paused.
- Failed tasks.

This is one of the key gaps in many generic Docker UIs.

### 15.4 Logging Driver Limitations

If Docker is configured with a logging driver that does not support reading logs through the Docker API, Driftlock may not be able to show full logs.

Recommendation:

- Detect and report unsupported drivers where possible.
- Show clear errors instead of empty logs.

### 15.5 Distroless Images and Terminal Access

Many hardened/distroless images have no shell.

Recommendation:

- Try configured shell candidates.
- Allow custom command.
- Show helpful error if no shell exists.
- Do not treat this as a Driftlock failure.

### 15.6 Registry Rate Limits

Registry checks can hit rate limits.

Recommendation:

- Cache results.
- Avoid overly frequent checks.
- Support credentials.
- Back off on failures.
- Batch checks by registry.

### 15.7 Private Registries

Private registries may require credentials and may behave differently.

Recommendation:

- Support generic OCI registry auth.
- Store credentials securely.
- Clearly distinguish auth failure from image-not-found.

### 15.8 Compose Update Safety

Compose automated refresh is tricky because Driftlock may not know the correct Compose working directory, env files, profiles, or project options.

Recommendation:

- Start with Compose observability and manual container actions.
- Add Compose refresh only when project metadata is explicitly configured.
- Prefer showing the command/IaC hook rather than guessing.

### 15.9 Prune vs Active Updates

Prune and image refresh can overlap badly.

Recommendation:

- Do not prune while digest refresh is running.
- Do not prune during active service updates by default.
- Add optional force mode only later.

### 15.10 Volume Safety

Volumes may be unused from Docker's perspective but still important.

Recommendation:

- Disable scheduled volume prune by default.
- Require explicit acknowledgement to enable.
- Prefer manual named-volume deletion with confirmation.

### 15.11 Swarm Reconciliation

Directly stopping/removing containers that belong to Swarm services may cause Swarm to recreate them.

Recommendation:

- Detect Swarm-managed containers.
- Warn users.
- Prefer service-level restart/remove actions.

### 15.12 Agent Offline

If an agent is offline, the controller may still know Swarm service state but cannot access node-local logs, terminal, images, or prune.

Recommendation:

- Show degraded state clearly.
- Avoid pretending actions succeeded when agent is unreachable.

### 15.13 Clock and Timezone

Schedulers and logs need consistent time handling.

Recommendation:

- Store timestamps in UTC.
- Display in configured/user timezone.
- Support timezone-aware cron schedules.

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

## 17. Suggested Technical Stack

### 17.1 Backend

Recommended:

- Go.
- Docker Go SDK.
- OCI registry libraries such as `go-containerregistry` or `oras-go`.
- SQLite.
- Optional Postgres later.

### 17.2 Frontend

Recommended:

- React.
- TypeScript.
- TanStack Router.
- TanStack Query.
- TanStack Table.
- xterm.js for terminal.

### 17.3 API

Options:

- REST for normal UI operations.
- WebSocket for logs/terminal/events.
- gRPC for controller-agent communication.

### 17.4 CLI Companion

Driftlock should eventually include a small runtime/admin CLI, not a deployment CLI.

Example commands:

```bash
driftlock services list
driftlock service inspect proxy_traefik
driftlock service restart proxy_traefik
driftlock service logs proxy_traefik --since 2h
driftlock exec proxy_traefik.1 sh
driftlock job run nightly-image-refresh
driftlock prune plan node-1
```

The CLI should use the same API, authentication model, authorization checks, and audit path as the web UI.

### 17.5 Packaging

Recommended:

- Container image for controller.
- Container image for agent.
- Docker Compose example.
- Docker Swarm stack example.
- Helm not needed initially.

## 18. Example Swarm Deployment Shape

```yaml
services:
  driftlock-controller:
    image: ghcr.io/example/driftlock-controller:latest
    volumes:
      - driftlock-data:/data
      - ./driftlock.yaml:/config/driftlock.yaml:ro
    networks:
      - driftlock

  driftlock-agent:
    image: ghcr.io/example/driftlock-agent:latest
    mode: global
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock
    networks:
      - driftlock

networks:
  driftlock:
    driver: overlay
    attachable: false

volumes:
  driftlock-data:
```

Heads-up:

- The agent has Docker socket access and is highly privileged.
- Controller and agent traffic should be authenticated.
- This example is illustrative, not a final secure production config.

## 19. Open Questions

These should be decided during implementation planning:

1. Should scheduled digest refresh require explicit labels, or should it default to inferred eligibility?
2. Should Compose digest refresh be supported in v1, or only status/visibility?
3. Should terminal access be admin-only forever, or should another authorization model be added later?
4. Should the controller support multi-cluster environments?
5. Should agents connect outbound by default, or should direct mode be default?
6. Should release detection use registry tag listing only, or allow custom release feeds?
7. Should failed service updates trigger notifications by default?
8. Should prune require a dry-run preview before first real run?
9. Should service rollback be supported as a recovery action?
10. Should OIDC be available before or after the local admin bootstrap flow is considered stable?

## 20. Summary

Driftlock should be built around three pillars:

```text
Observe:
  Services, containers, nodes, logs, terminals, resources, events, image state.

Intervene:
  Restart, remove, inspect, terminal, same-reference digest refresh.

Maintain:
  Scheduled digest refresh, scheduled node prune, audit, notifications.
```

The defining constraint is that Driftlock must never become a deployment-authoring platform. It should help operators understand and safely manage
runtime state while keeping IaC as the authoritative source of deployment intent.
