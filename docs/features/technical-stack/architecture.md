# High-Level Architecture

[Feature index](../README.md) / [Technical Stack](README.md) / High-Level Architecture

## Components

```text
Browser UI
  |
  | HTTPS
  v
DriftLock Controller
  |
  | mTLS / authenticated internal agent protocol
  v
DriftLock Agent on each Docker node
  |
  v
Local Docker Engine socket
```

## Controller Responsibilities

The controller owns:

- Web UI serving.
- Public API.
- Authentication and authorization.
- Audit log.
- Scheduled maintenance jobs.
- Cluster-wide inventory.
- Swarm service operations.
- Image digest intelligence.
- Registry credential handling.
- Notification routing.
- Prometheus metrics endpoint.
- Persistence.

## Agent Responsibilities

The agent owns node-local operations:

- Local container inspection.
- Container logs.
- Container exec / terminal.
- Local image inspection.
- Node-local Docker events.
- Node-local prune execution.
- Local Docker disk usage reporting.
- Node heartbeat.

The agent should expose a narrow API. It should not provide a generic remote shell to the host.

## Deployment Modes

DriftLock should support:

1. **Single-node Docker mode**
   Controller and agent may run together. This is useful for standalone Docker or small Compose installations.
2. **Docker Compose mode**
   Controller plus one local agent. Compose metadata is read from Docker labels. DriftLock does not deploy Compose projects.
3. **Docker Swarm mode**
   Controller runs as one replicated service, preferably constrained to manager nodes. Agent runs as a global service on all nodes. Swarm service
   operations go through a manager-capable controller/agent path.

## Related

- [Product architecture](../architecture.md)
- [Security model](../security.md)
- [Deployment example](../deployment-example.md)
