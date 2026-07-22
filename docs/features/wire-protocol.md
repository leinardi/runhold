# Wire Protocol — Controller ↔ Agent

[Feature index](README.md) / Wire Protocol

This document describes the internal communication protocol between the Runhold controller
and its agents. This is distinct from the public REST API that the browser frontend uses.

---

## Transport

Agents dial the controller (reverse connectivity, v0.1 default). Each agent opens a single
persistent WebSocket connection to the controller:

```
wss://<controller-host>/api/agents/connect
```

The controller never initiates connections to agents.

**TLS:** The controller must present a valid TLS certificate. Agents must validate it.
Self-signed or internal CA certs can be configured in the agent config (`tls.ca_file`).

---

## Authentication

### Enrollment

Before an agent can connect, it must be enrolled. Enrollment is a one-time HTTP call using
a **bootstrap token** (a pre-shared secret set by the operator in the controller config):

```
POST /api/agents/enroll
Authorization: Bearer <bootstrap-token>
Content-Type: application/json

{
  "display_name": "node-01",
  "hostname": "node-01.example.com",
  "os": "linux",
  "arch": "amd64",
  "engine_version": "27.4.0"
}
```

Response `201 Created`:

```json
{
  "agent_id": "550e8400-e29b-41d4-a716-446655440000",
  "agent_token": "<persistent-token>"
}
```

The `agent_token` is a long random token (≥ 32 bytes of entropy, base64url-encoded). It is
returned exactly once. The agent stores it in its config directory. The controller stores
only a bcrypt hash. Lost tokens require re-enrollment.

### Connection authentication

Every WebSocket connection sends the persistent agent token as a bearer token in the HTTP
`Authorization` header during the WebSocket upgrade handshake:

```
GET /api/agents/connect HTTP/1.1
Upgrade: websocket
Authorization: Bearer <agent-token>
```

The controller validates the token against the hash in `agents.token_hash`. A rejected
upgrade returns HTTP `401`. Agents must not retry immediately; apply exponential backoff.

---

## Message envelope

All messages are JSON-encoded WebSocket text frames. Every message follows this envelope:

```json
{
  "type": "<message-type>",
  "id": "<uuid-v4>",
  "ts": "<rfc3339-utc>",
  "payload": {
    ...
  }
}
```

| Field | Required | Description |
| --- | --- | --- |
| `type` | yes | Dotted namespace: `<domain>.<verb>` (see message catalog below). |
| `id` | yes | UUID v4, unique per message. Used for request/response correlation. |
| `ts` | yes | Sender-side timestamp at message creation (RFC 3339, UTC). |
| `payload` | yes | Message-specific object (may be `{}` for messages with no body). |

Unknown `type` values MUST be silently ignored (forward compatibility). Unknown fields within
`payload` MUST be silently ignored.

---

## Message catalog

### Controller → Agent (requests)

#### `action.request`

Sent by controller to ask the agent to perform a runtime action.

```json
{
  "type": "action.request",
  "id": "req-uuid",
  "ts": "...",
  "payload": {
    "action": "container.restart",
    "target_id": "abc123def456",
    "params": {}
  }
}
```

`action` values: `container.restart`, `container.stop`, `container.remove`,
`service.restart`, `service.remove`, `service.image_digest_refresh`, `logs.start`,
`logs.stop`, `terminal.start`, `terminal.stop`, `inventory.refresh`.

The agent MUST reply with `action.result` using the same `id`.

#### `ping`

Controller sends a WebSocket-level ping. Agents must respond with a `pong` frame (standard
WebSocket protocol). Controllers may also send `{"type":"ping","id":"...","ts":"...","payload":{}}` as
an application-level keepalive; agents reply with `pong` (application message).

---

### Agent → Controller (pushes)

#### `hello`

First message sent by the agent immediately after the WebSocket connection is established
(after the upgrade handshake is accepted).

```json
{
  "type": "hello",
  "id": "...",
  "ts": "...",
  "payload": {
    "agent_id": "550e8400-...",
    "hostname": "node-01.example.com",
    "os": "linux",
    "arch": "amd64",
    "engine_version": "27.4.0",
    "swarm_node_id": "xyz789",
    "swarm_role": "manager"
  }
}
```

The controller uses `hello` to associate the WebSocket connection with the correct `agents`
row and to update `last_seen_at`.

#### `heartbeat`

Sent by the agent every 30 seconds (configurable: `agent.heartbeat_interval`).

```json
{
  "type": "heartbeat",
  "id": "...",
  "ts": "...",
  "payload": {
    "agent_id": "550e8400-...",
    "status": "online"
  }
}
```

The controller updates `agents.last_seen_at` on receipt. If no heartbeat is received within
`3 × heartbeat_interval` (default: 90 s), the agent is marked `degraded`. After
`10 × heartbeat_interval` (default: 300 s), it is marked `offline`.

#### `inventory.snapshot`

Full inventory push. Sent by the agent on connect (after `hello`) and on any explicit
`action.request` with `action: inventory.refresh`. Contains the complete current state of
all resources visible to this agent.

```json
{
  "type": "inventory.snapshot",
  "id": "...",
  "ts": "...",
  "payload": {
    "agent_id": "550e8400-...",
    "nodes": [
      <node-object>,
      ...
    ],
    "containers": [
      <container-object>,
      ...
    ],
    "networks": [
      <network-object>,
      ...
    ],
    "volumes": [
      <volume-object>,
      ...
    ],
    "services": [
      <service-object>,
      ...
    ],
    "tasks": [
      <task-object>,
      ...
    ],
    "configs": [
      <config-object>,
      ...
    ],
    "secrets": [
      <secret-object>,
      ...
    ]
  }
}
```

Fields named `services`, `tasks`, `configs`, `secrets` are populated only by manager nodes
(agents running on a Swarm manager). Worker agents omit these fields or send them as `[]`.

Object schemas mirror the columns in the corresponding [data model](data-model.md) tables.
Additional fields not yet in the schema are accepted and ignored (forward compatibility).

#### `inventory.delta`

Incremental inventory update. Sent when the agent detects a change (Docker event listener).
Contains only the changed or removed resources.

```json
{
  "type": "inventory.delta",
  "id": "...",
  "ts": "...",
  "payload": {
    "agent_id": "550e8400-...",
    "upsert": {
      "containers": [
        ...
      ],
      "services": [
        ...
      ]
    },
    "remove": {
      "containers": [
        "container-id-1",
        "container-id-2"
      ],
      "services": [
        "service-id-1"
      ]
    }
  }
}
```

The controller applies upserts first, then removes.

#### `docker.event`

A single raw Docker daemon event, forwarded alongside — not instead of — the `inventory.delta`
the same daemon event triggers. The delta reports *current state*; this message preserves the
individual *transition*, which is what the persisted service event timeline is built from.

```json
{
  "type": "docker.event",
  "id": "...",
  "ts": "...",
  "payload": {
    "type": "container",
    "action": "die",
    "actorId": "9f3c...",
    "actorName": "web.1.abc123",
    "serviceId": "svc-abc",
    "containerId": "9f3c...",
    "scope": "local",
    "attributes": {
      "image": "nginx:1.27",
      "exitCode": "137"
    },
    "occurredAt": "2026-01-01T12:00:00Z"
  }
}
```

`type` is one of `container`, `service`, `network`, `volume` — the same set the agent's event
subscription filters on. `serviceId` is populated for service events and for Swarm task
containers; `containerId` only for container events.

`attributes` is **not** the daemon's full actor attribute map: Docker puts every label of the
object in there, so the agent forwards only an allow-list of identity and outcome keys
(`name`, `image`, `exitCode`, `signal`, `driver`, `type`, `container`, `replicas.*`,
`updatestate.*`, and the Swarm/Compose correlation labels). Operator-authored labels and
environment values are never forwarded or persisted.

The controller persists each event to `docker_events` (pruned per `events.retention`) and
republishes it to browsers on `/api/stream/events` as `docker.event`, with the observing
`agentId` added.

#### `action.result`

Reply to a controller `action.request`. Uses the same `id` as the request.

```json
{
  "type": "action.result",
  "id": "req-uuid",
  "ts": "...",
  "payload": {
    "status": "success",
    "error": null,
    "output_ref": null
  }
}
```

`status`: `"success"`, `"failure"`, `"partial"`.
`error`: error string if `status != success`.
`output_ref`: opaque ID for streaming output (e.g. used with `logs.stream`); null otherwise.

`logs.start` action params: `stream_id` (required), `tail` (line count, or `"all"`; default
`"100"`), `follow` (default `"true"`), `timestamps` (default `"true"`), `since` / `until`
(optional RFC3339 timestamps bounding the range). Server-side validation of these fields
happens once, in the public REST endpoint (`POST /api/containers/{id}/logs`,
`POST /api/services/{id}/logs`) before the `action.request` is dispatched.

`terminal.start` action params: `session_id` (required), `start` — a JSON-encoded
`TerminalStartParams` object (`cmd`, `candidates`, `cols`, `rows`); `target_id` is the
container ID. `candidates` is the configured `terminal.default_shells` list, tried in order,
unless `cmd` is set (a literal command run with no shell, for shell-less/distroless
containers). `terminal.stop` action params: `session_id` (required).

#### `logs.chunk`

Streamed log data. Sent after a `logs.start` action is acknowledged. Continues until the
agent sends `logs.end` or the controller sends a `logs.stop` action.

```json
{
  "type": "logs.chunk",
  "id": "...",
  "ts": "...",
  "payload": {
    "stream_id": "<output_ref from action.result>",
    "lines": [
      "2026-01-02T15:04:05Z stdout F log line text",
      "..."
    ]
  }
}
```

Line format follows Docker's multiplexed stream (8-byte header stripped; raw log line text).

#### `logs.end`

Signals that the log stream is complete. `reason` is one of `eof` (container/stream ended
naturally), `stopped` (controller sent `logs.stop`), or `unsupported` (the container's logging
driver cannot be read back via the Engine API — e.g. `none`, `syslog`, `fluentd`; only
`json-file`, `local`, and `journald` are readable). When `reason` is `unsupported`, `code`
carries `log_driver_unsupported` and `message` describes the driver.

```json
{
  "type": "logs.end",
  "id": "...",
  "ts": "...",
  "payload": {
    "stream_id": "...",
    "reason": "unsupported",
    "code": "log_driver_unsupported",
    "message": "logging driver \"none\" does not support reading logs back"
  }
}
```

#### `terminal.started`

Sent once the agent has an exec session running for a `terminal.start` action. `shell` is the
candidate (or custom command) that succeeded.

```json
{
  "type": "terminal.started",
  "id": "...",
  "ts": "...",
  "payload": {
    "sessionId": "...",
    "shell": "/bin/bash"
  }
}
```

#### `terminal.output`

A raw chunk of exec output, chunked at 32 KiB. TTY-mode exec combines stdout/stderr into a
single stream, so unlike `logs.chunk` there is no stream field. `data` is base64-encoded (the
JSON encoding of a Go `[]byte`).

```json
{
  "type": "terminal.output",
  "id": "...",
  "ts": "...",
  "payload": {
    "sessionId": "...",
    "data": "bHMgLWxhCg=="
  }
}
```

#### `terminal.input`

Controller → agent: raw stdin bytes typed by the browser user. `data` is base64-encoded, same
convention as `terminal.output`.

```json
{
  "type": "terminal.input",
  "id": "...",
  "ts": "...",
  "payload": {
    "sessionId": "...",
    "data": "bHMK"
  }
}
```

#### `terminal.resize`

Controller → agent: requests a TTY size change for an active session.

```json
{
  "type": "terminal.resize",
  "id": "...",
  "ts": "...",
  "payload": {
    "sessionId": "...",
    "cols": 100,
    "rows": 40
  }
}
```

#### `terminal.end`

Sent by the agent when a terminal session has terminated. `reason` is one of `eof` (the exec
process exited), `stopped` (controller sent `terminal.stop`), or `shell_not_found` (every
candidate in `terminal.start`'s `candidates` failed to start — or the custom `cmd` failed).
When `reason` is `shell_not_found`, `code` carries `shell_not_found` and `message` lists the
candidates tried. `exitCode` is present only when the exec process actually started and has
exited (absent for `shell_not_found`).

```json
{
  "type": "terminal.end",
  "id": "...",
  "ts": "...",
  "payload": {
    "sessionId": "...",
    "reason": "eof",
    "exitCode": 0
  }
}
```

The controller also synthesizes `terminal.end`-shaped frames toward the *browser* (not over
this agent wire) for `agent_disconnected` (the owning agent's WebSocket session ended),
`lifetime_exceeded` (`terminal.max_session_lifetime` reached), and `start_timeout` (the agent
never replied to `terminal.start`). See `/api/stream/terminal` in `api/openapi.yaml` for the
browser-facing frame protocol.

#### `error`

Non-fatal error notification from the agent (e.g. Docker API temporarily unreachable).

```json
{
  "type": "error",
  "id": "...",
  "ts": "...",
  "payload": {
    "code": "docker_unavailable",
    "message": "dial unix /var/run/docker.sock: connection refused"
  }
}
```

---

## Connection lifecycle

```
Agent                                 Controller
  |                                       |
  |-- WebSocket upgrade (Bearer token) -->|
  |<-- 101 Switching Protocols -----------|
  |-- hello --------------------------->  |
  |-- inventory.snapshot -------------->  |
  |                                       |
  |-- heartbeat (every 30 s) ---------->  |
  |<-- action.request --------------------|  (e.g. container.restart)
  |-- action.result ------------------->  |
  |                                       |
  |-- docker.event (on Docker event) --> |
  |-- inventory.delta (on Docker event)-> |
  |                                       |
  |   (network partition)                 |
  |   [controller marks agent degraded]   |
  |   [controller marks agent offline]    |
  |                                       |
  |-- reconnect (backoff) ------------>   |
  |-- hello --------------------------->  |
  |-- inventory.snapshot -------------->  |
```

### Reconnect policy (agent side)

| Attempt | Wait before retry |
| --- | --- |
| 1 | 1 s |
| 2 | 2 s |
| 3 | 4 s |
| 4 | 8 s |
| 5+ | 60 s (cap) |

Jitter: add ±10% of the wait interval to avoid thundering herd.

---

## Object schemas (summary)

These are the Go-compatible JSON shapes used inside `inventory.snapshot` and
`inventory.delta`. They are the serialisation of what the Docker SDK returns, filtered and
normalised. Full Go struct definitions live in `internal/transport/wire/`.

### Node object

```json
{
  "node_id": "xyz789abc",
  "hostname": "node-01",
  "role": "manager",
  "availability": "active",
  "status": "ready",
  "manager_status": "leader",
  "engine_version": "27.4.0",
  "os": "linux",
  "arch": "amd64",
  "addr": "192.168.1.10",
  "labels": {
    "key": "value"
  },
  "cpu_count": 4,
  "mem_bytes": 8589934592
}
```

### Container object

```json
{
  "container_id": "abc123def456...",
  "name": "my-container",
  "image_ref": "nginx:1.27",
  "image_id": "sha256:...",
  "status": "running",
  "health_status": "healthy",
  "restart_count": 0,
  "task_id": null,
  "service_id": null,
  "compose_project": null,
  "compose_service": null,
  "labels": {},
  "ports": [],
  "created_at": "2026-01-02T10:00:00Z",
  "started_at": "2026-01-02T10:00:01Z"
}
```

### Service object (manager only)

```json
{
  "service_id": "svc123",
  "name": "myapp_web",
  "image_ref": "myapp:latest",
  "mode": "replicated",
  "replicas_desired": 3,
  "replicas_running": 3,
  "update_state": null,
  "stack_name": "myapp",
  "labels": {},
  "spec_json": "{ ... }"
}
```

---

## Versioning

The wire protocol does not have an explicit version field in v0.1. Forward compatibility is
maintained by ignoring unknown `type` values and unknown `payload` fields. A version
negotiation handshake will be added if breaking changes are needed in a future release.

## Related

- [Architecture](architecture.md)
- [Security model](security.md)
- [Data model](data-model.md)
- [Technical decisions](technical-stack/decisions.md)
