# Architecture

[Feature index](README.md) / Architecture

## 4. Architecture

### 4.1 Main Components

Runhold should be split into a controller and node agents.

```text
Browser
  ↓  HTTPS (reverse proxy terminates TLS)
Controller / API / UI
  ↓  WebSocket, agent token
Node agents
  ↓
Local Docker Engine socket
```

For transports, deployment topologies, and the agent API surface, see [Implementation
architecture](https://github.com/leinardi/runhold/blob/main/docs/features/technical-stack/architecture.md).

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

For standalone Docker/Compose, the agent should be runnable as a normal container or systemd
service.

### 4.4 Why Agents Are Required

A Swarm manager can inspect cluster-level Swarm state, but container terminals, local logs, image
inspection, volume details, and node-local pruning must happen against the Docker Engine that
actually owns the container or resource.

Therefore, full multi-node support requires agents.

### 4.5 Controller-to-Agent Connectivity Modes

To make Runhold useful beyond one specific homelab topology, support at least two models.

#### 4.5.1 Direct Mode

Not implemented: a future option ([decisions
§3](https://github.com/leinardi/runhold/blob/main/docs/features/technical-stack/decisions.md)).
Today every agent dials the controller (§4.5.2), and no agent listens on a port.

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

Implemented as a persistent authenticated WebSocket channel (`/api/agents/connect`, agent token
auth; no ConnectRPC, no mTLS). See [Implementation
architecture](https://github.com/leinardi/runhold/blob/main/docs/features/technical-stack/architecture.md)
for transport details.

### 4.6 Database

Initial recommendation:

- SQLite for simple deployments.
- Optional Postgres later for multi-user or larger environments.

Data to persist:

- Operation history.
- Audit log.
- Last digest check results.
- Last release check results, plus the tag lists they were computed from.
- Which release notifications were actually delivered.
- Notification history.
- Scheduled job history.
- Durable maintenance run reports.
- Resource event timelines.
- Agent registration metadata.
- Optional cached inventory snapshots.

Release detection persists two things that look like one and are not. `image_release_checks` holds
what the registry publishes, rewritten by the engine on every pass; the same row's
`notified_major` / `notified_minor_patch` hold what was delivered, written only by the notifier and
only once every channel a route named accepted the notification. Two writers, two column groups,
never conflated: a detection pass that also advanced the watermark would suppress the very
notification it was meant to trigger, and a release that reached nobody would be recorded as sent.
Both are compared numerically through the semver parser rather than as text, so `1.10.0` is newer
than `1.9.9` — see [Notifications](notifications.md) for the delivery rules and
[Image Intelligence](images.md) for what detection means.

### 4.7 Deployment Model

Runhold should be easy to deploy declaratively.

Recommended supported deployment patterns:

- Docker Compose.
- Docker Swarm stack.
- Single controller plus global Swarm agent service.
- Controller plus manually installed agents.

Configuration should be possible through:

- Mounted YAML configuration file.
- Environment variables for bootstrap settings.
- Docker secrets for sensitive values.

### 4.8 Swarm Operation Dispatch

For Swarm clusters, operation routing depends on operation kind. The controller links no Docker
SDK, so only agents reach Docker: at least one agent must run on a Swarm manager node. The
recommended layout deploys the agent globally.

| Operation kind | Owner | Dispatch path |
| --- | --- | --- |
| Swarm cluster reads / service mutate (e.g. `service update`, `node ls`) | Manager-side agent | An agent running on a manager node; the controller has no Docker client. |
| Node-local reads (logs, inspect, image list, disk usage) | Agent on the owning node | Always routed to the agent on that specific node, regardless of Swarm role. |
| Node-local mutations (terminal, prune, container restart/remove) | Agent on the owning node | Same as above; never executed remotely by a manager agent. |
| No manager reachable | — | Reads degrade — cluster-level surfaces show `Swarm unreachable`; mutations are blocked with the preflight error pattern defined in [Error, empty, and loading states](https://github.com/leinardi/runhold/blob/main/docs/features/ui/error-empty-loading-states.md). |

Required deployment constraint: at least one agent must run on a manager node (a global agent
satisfies it). See [Deployment example](deployment-example.md) for the annotated stack.

## Related

- [Security model](security.md)
- [Implementation architecture](https://github.com/leinardi/runhold/blob/main/docs/features/technical-stack/architecture.md)
- [Controller and agent deployment example](deployment-example.md)
- [Technical stack](https://github.com/leinardi/runhold/blob/main/docs/features/technical-stack/README.md)
