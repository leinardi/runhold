# Implementation Architecture

[Feature index](../README.md) / [Technical Stack](README.md) / Implementation Architecture

This page covers **how** Runhold is built. For controller / agent **responsibilities** and
**connectivity modes** (direct vs reverse), see the canonical [Product
architecture](../architecture.md).

## Transport Diagram

```text
Browser UI
  |
  | HTTPS (reverse-proxy terminates TLS)
  v
Runhold Controller
  |
  | mTLS or authenticated token over HTTP
  v
Runhold Agent on each Docker node
  |
  v
Local Docker Engine socket
```

Browser log streams use REST-created streams with chunks delivered over the event WebSocket.
Terminal sessions and live event streams use WebSocket over the same authenticated channel.

## Deployment Modes

These are the supported *deployment topologies* — orthogonal to the *connectivity modes* documented
in [`architecture.md`](../architecture.md):

1. **Single-node Docker mode** — Controller and agent run together. Useful for standalone Docker or
   small Compose installations.
2. **Docker Compose mode** — Controller plus one local agent. Compose metadata is read from Docker
   labels. Runhold does not deploy Compose projects.
3. **Docker Swarm mode** — Controller runs as one replicated service, preferably constrained to
   manager nodes. Agent runs as a global service on all nodes. For the operation ownership and
   routing matrix (which component handles which operation, and what happens when no manager is
   reachable), see [Swarm operation dispatch](../architecture.md#48-swarm-operation-dispatch).

## Agent API Surface

The agent exposes a narrow, purpose-built API. It must not provide a generic remote shell to the
host.

Allowed: container inspection, logs, exec/terminal sessions, prune execution, Docker events, disk
usage reporting, node heartbeat.

Forbidden: arbitrary command execution, host filesystem access outside Docker socket, mutating host
configuration.

## Related

- [Product architecture (canonical)](../architecture.md)
- [Security model](../security.md)
- [Deployment example](../deployment-example.md)
