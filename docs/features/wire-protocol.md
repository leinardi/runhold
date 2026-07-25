# Wire Protocol — Controller ↔ Agent

[Feature index](README.md) / Wire Protocol

This document describes the internal communication protocol between the Runhold controller
and its agents. This is distinct from the public REST API that the browser frontend uses.

---

## Transport

Agents dial the controller (reverse connectivity, v0.1 default). Each agent opens a single
persistent WebSocket connection to the controller, at whatever scheme `controller.url` in the
agent config specifies:

```
wss://<controller-host>/api/agents/connect
```

The controller never initiates connections to agents.

**TLS:** recommended for any non-local deployment, but not enforced by the code — it is simply
whatever `controller.url`'s scheme is (`ws://` connects in plaintext; `wss://` dials TLS). The
bundled dev stack (`make run`) defaults to plaintext `ws://localhost:8080`. When using `wss://`,
self-signed or internal CA certs can be configured in the agent config (`controller.tls.ca_file`),
and certificate validation can be disabled with `controller.tls.skip_verify` (`ca_file` takes
precedence if both are set). mTLS (mutual — the controller also validating the agent's client
cert) is deferred to v0.8 (`technical-stack/decisions.md`).

---

## Authentication

### Enrollment

Before an agent can connect, it must be enrolled. Enrollment is a one-time HTTP call using
a **bootstrap token** (a pre-shared secret set by the operator in the controller config).
`POST /api/agents/enroll` is a public, unauthenticated route (`internal/server/server.go`) — the
bootstrap token travels in the JSON body, not an `Authorization` header, and is checked with a
constant-time comparison (`internal/api/agents/handler.go`):

```
POST /api/agents/enroll
Content-Type: application/json

{
  "bootstrapToken": "<bootstrap-token>",
  "hostname": "node-01.example.com",
  "os": "linux",
  "arch": "amd64",
  "engineVersion": "27.4.0",
  "swarmRole": "manager"
}
```

Response `201 Created`:

```json
{
  "agentId": "550e8400-e29b-41d4-a716-446655440000",
  "token": "<persistent-token>"
}
```

`token` is a randomly generated UUID v4 (`google/uuid`, `internal/auth/agenttoken.Generate`),
returned exactly once. The agent stores it in its config directory. The controller stores
only a bcrypt hash. Lost tokens require re-enrollment.

### Connection authentication

Every WebSocket connection sends `<agentId>:<token>` (both from the enrollment response) as a
single bearer token in the HTTP `Authorization` header during the WebSocket upgrade handshake —
not the token alone, since this is also how the controller identifies *which* agent is connecting
(`internal/transport/hub/hub.go`'s `parseBearerToken`; there is no separate `agent_id` field on
`hello` or anywhere else on the wire — see `hello` below):

```
GET /api/agents/connect HTTP/1.1
Upgrade: websocket
Authorization: Bearer 550e8400-e29b-41d4-a716-446655440000:<token>
```

The controller looks up the agent row by the `agentId` half and validates the `token` half
against the hash in `agents.token_hash`. A rejected upgrade returns HTTP `401`. Agents must not
retry immediately; apply exponential backoff.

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
    "operationId": "audit-row-uuid",
    "action": "container.restart",
    "targetId": "abc123def456",
    "params": {}
  }
}
```

`operationId` is the audit row UUID the controller generated before dispatch; it is echoed back
unchanged in the agent's `action.result` (distinct from the envelope's own `id`, which correlates
this specific request/reply pair — see `action.result` below).

`action` values: `container.restart`, `container.stop`, `container.remove`,
`service.restart`, `service.remove`, `service.image_digest_refresh`, `logs.start`,
`logs.stop`, `terminal.start`, `terminal.stop`, `inventory.refresh`, `inspect.container`,
`inspect.service`, `inspect.node`, `stats.containers`, `node.prune`.

The agent MUST reply with `action.result` using the same `id`.

#### `ping`

Reserved, forward-compatible surface — not implemented today. `wire.TypePing` exists as a message
type constant, and the hub's dispatch switch has a case for it (`internal/transport/hub/hub.go`),
but nothing in the controller ever sends one, and there is no `pong` message type or handler on
either side. There is also no WebSocket-frame-level (RFC 6455 control-frame) ping/pong configured
on this connection — neither side calls the underlying library's `Ping`. Connection liveness is
inferred entirely from the agent's own 30 s `heartbeat` push (see above) and the normal
TCP/WebSocket-level disconnect the read loop observes when the socket actually drops.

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
    "hostname": "node-01.example.com",
    "os": "linux",
    "arch": "amd64",
    "engineVersion": "27.4.0",
    "swarmRole": "manager",
    "dockerAvailable": true,
    "dockerError": ""
  }
}
```

There is no `agent_id`/`swarm_node_id` field: agent identity is established by the bearer token
on the WebSocket upgrade handshake, not by anything in this payload. The controller uses `hello`'s
already-known session identity to update `agents.hostname`/`os`/`arch`/`engine_version`/
`swarm_role` and the agent's Docker-health status (`dockerAvailable`/`dockerError`, same fields and
handling as `heartbeat` below).

#### `heartbeat`

Sent by the agent every 30 seconds (`heartbeatInterval` in `internal/transport/agent/client.go`
— currently a fixed constant, not yet exposed as a config key).

```json
{
  "type": "heartbeat",
  "id": "...",
  "ts": "...",
  "payload": {
    "dockerAvailable": true,
    "dockerError": ""
  }
}
```

Like `hello`, there is no `agent_id`/`status` field — identity comes from the authenticated
session. `dockerAvailable`/`dockerError` report the agent's local Docker engine reachability; the
controller flips the agent between `online` and `degraded` accordingly (`dockerError` is only
present, and only meaningful, when `dockerAvailable` is `false`) and updates `agents.last_seen_at`
on every heartbeat, purely for display (`lastSeenAt` on `GET /api/agents`/`/api/nodes`) — it does
not itself drive any status transition. There is currently no heartbeat-staleness sweep: `offline`
is set only when the WebSocket session actually closes (see Connection lifecycle below and
`becomeOfflineIfCurrent` in `internal/transport/hub/hub.go`), not from missed heartbeats on an
otherwise-open connection.

#### `inventory.snapshot`

Sent by the agent: on connect (after `hello`, all kinds); on any explicit `action.request` with
`action: inventory.refresh` (all kinds); on a periodic resync ticker, default every 5 minutes, all
kinds (`internal/agent/collector/collector.go`'s `resyncInterval`); and kind-scoped — carrying only
the affected kind — whenever a Docker event reports a non-removal change to that kind (a container
started, a service updated, etc.; removals go through `inventory.delta` instead, see below).

`kinds` lists which resource kinds this particular snapshot is authoritative for: the receiver
replaces its view of exactly those kinds with what's carried here (pruning anything of that kind
not present) and leaves every other kind untouched. A full snapshot lists every kind; a kind-scoped
one lists just the kind it carries, e.g. `["container"]`.

```json
{
  "type": "inventory.snapshot",
  "id": "...",
  "ts": "...",
  "payload": {
    "kinds": ["node", "container", "network", "volume", "service", "task", "config", "secret"],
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

There is no `agent_id` field: like `hello`/`heartbeat`, identity comes from the authenticated
session, not the payload.

Fields named `services`, `tasks`, `configs`, `secrets` are populated only by manager nodes
(agents running on a Swarm manager). Worker agents omit these fields or send them as `[]`, and
never list `service`/`task`/`config`/`secret` in `kinds`.

Object schemas mirror the columns in the corresponding [data model](data-model.md) tables.
Additional fields not yet in the schema are accepted and ignored (forward compatibility).

#### `inventory.delta`

Incremental inventory update, sent when the agent's Docker event listener reports a *removal*.
Today this is the only thing `inventory.delta` carries — a non-removal change (a container's
status changing, a service being updated, etc.) is sent as a kind-scoped `inventory.snapshot`
instead (see above), not as a delta upsert.

```json
{
  "type": "inventory.delta",
  "id": "...",
  "ts": "...",
  "payload": {
    "upsert": [],
    "remove": [
      { "kind": "container", "id": "container-id-1" },
      { "kind": "service", "id": "service-id-1" }
    ]
  }
}
```

`remove` is a flat list of `{kind, id}` pairs; `kind` is one of `container`, `service`,
`network`, `volume` — the controller evicts the named row and, for `container`/`service` only,
republishes the resource's own `*.status_changed` event (status `"removed"`) alongside
`inventory.updated`. `network`/`volume` removal evicts the row and publishes `inventory.updated`
with no resource-specific status event — there is no `network.status_changed` or
`volume.status_changed` today. `node`, `task`, `config`, `secret` are not sent via delta today
(the agent always re-snapshots those kinds).

`upsert` is reserved for a future delta-collector path: the current agent never populates it —
every resource *change* (as opposed to removal) goes through a full `inventory.snapshot` for the
affected kind — and the controller does not consume it. Treat it as forward-compatible surface,
not a currently working upsert path.

#### `docker.event`

A single raw Docker daemon event, forwarded alongside — not instead of — whichever inventory
update the same daemon event triggers: a removal sends `docker.event` plus an `inventory.delta`
(`remove`); any other change sends `docker.event` plus a kind-scoped `inventory.snapshot`. Either
way the accompanying message reports *current state*; this message preserves the individual
*transition*, which is what the persisted service event timeline is built from.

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

Reply to a controller `action.request`. For mutating/inspect/stats actions this holds: the
envelope `id` matches the request's, and `operationId` echoes the request payload's `operationId`
(the audit row UUID) — the hub correlates the reply to a waiting caller via the envelope `id`
(`internal/transport/hub/hub.go`'s `pending` map).

`logs.start`/`logs.stop`/`terminal.start`/`terminal.stop` are the exception: the agent
(`internal/transport/agent/client.go`) replies to these through the same general-purpose send path
used for `logs.chunk`/inventory pushes, which stamps a *new* random envelope `id` rather than
reusing the request's — `operationId` is still empty on these requests (see `action.request`
above) and so echoes back empty too. This is harmless in practice: the controller never registers
a pending-result wait for these four (`SendAndRegisterStream`/`SendAndRegisterTerminalSink` fire
the request and return immediately), so the mismatched `id` just means the hub's `completePending`
lookup silently misses — the browser's actual confirmation for these comes from `logs.chunk`/
`logs.end`/`terminal.started`/`terminal.end`, correlated by `streamId`/`sessionId`, not by this
envelope.

```json
{
  "type": "action.result",
  "id": "req-uuid",
  "ts": "...",
  "payload": {
    "operationId": "audit-row-uuid",
    "status": "success",
    "error": null,
    "outputRef": null
  }
}
```

`status`: `"success"`, `"failure"`, `"partial"`.
`error`: `null` when `status == "success"`, otherwise a structured object — `{"code": "...",
"message": "..."}` (see `ErrorCode` in `internal/transport/wire/wire.go`, e.g.
`docker_unavailable`, `not_found`, `conflict`, `timeout`).
`outputRef`: `{"inline": <base64 bytes>}` or `{"url": "..."}` for larger payloads cached
server-side (v0.5+); `null` when there is no output to return (e.g. a plain restart/remove).
It is not used for `logs.start`/`terminal.start` — those stream their output over
`logs.chunk`/`terminal.output` on `streamId`/`sessionId` instead, not via `outputRef`.

`logs.start` action params: `stream_id` (required), `tail` (line count, or `"all"`; default
`"100"`), `follow` (default `"true"`), `timestamps` (default `"true"`), `since` / `until`
(optional RFC3339 timestamps bounding the range). Server-side validation of these fields
happens once, in the public REST endpoint (`POST /api/containers/{id}/logs`,
`POST /api/services/{id}/logs`) before the `action.request` is dispatched.

`terminal.start` action params: `session_id` (required), `start` — a JSON-encoded
`TerminalStartParams` object (`cmd`, `candidates`, `cols`, `rows`); the envelope's own `targetId`
(not a params entry) is the container ID. `candidates` is the configured `terminal.default_shells`
list, tried in order, unless `cmd` is set (a literal command run with no shell, for
shell-less/distroless containers). `terminal.stop` action params: `session_id` (required).

#### `logs.chunk`

Streamed log data. Sent after a `logs.start` action is acknowledged. Continues until the
agent sends `logs.end` or the controller sends a `logs.stop` action.

```json
{
  "type": "logs.chunk",
  "id": "...",
  "ts": "...",
  "payload": {
    "streamId": "<stream_id from the logs.start action params>",
    "lines": [
      { "stream": "stdout", "line": "log line text" },
      "..."
    ]
  }
}
```

`lines` is an array of `{stream, line}` objects — `stream` is `"stdout"` or `"stderr"` (Docker's
multiplexed stream, 8-byte header stripped and demultiplexed by the agent), `line` the raw log
text; not the array of pre-formatted strings shown in earlier drafts of this doc.

#### `logs.end`

Signals that the log stream is complete. `reason` is one of `eof` (container/stream ended
naturally), `stopped` (controller sent `logs.stop`), `unsupported` (the container's logging
driver cannot be read back via the Engine API — e.g. `none`, `syslog`, `fluentd`; only
`json-file`, `local`, and `journald` are readable), or `error` (the underlying stream read
failed — daemon connection dropped, I/O error, etc. — distinct from `eof` precisely so a genuine
failure is never presented as normal completion). When `reason` is `unsupported`, `code` carries
`log_driver_unsupported` and `message` describes the driver; when `reason` is `error`, `code`
carries `internal` and `message` is the underlying error text.

```json
{
  "type": "logs.end",
  "id": "...",
  "ts": "...",
  "payload": {
    "streamId": "...",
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
  |-- inventory.delta (on removal) ---->  |  (non-removal changes send a kind-scoped
  |-- inventory.snapshot (on change) -->  |   inventory.snapshot instead)
  |                                       |
  |   (network partition — socket read    |
  |    eventually errors or the peer      |
  |    TCP-resets)                        |
  |   [controller marks agent offline]    |  (no intermediate "degraded" step: degraded is a
  |                                       |   separate signal — local Docker daemon unreachable
  |                                       |   while the WebSocket is still up, see heartbeat/hello
  |                                       |   above — not connectivity staleness)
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

These are the Go-compatible JSON shapes carried inside `inventory.snapshot` (`upsert` in
`inventory.delta` is reserved and currently unpopulated — see `inventory.delta` above). Field
names are camelCase, matching the Go struct tags verbatim — there is no snake_case on the wire.
They are the serialisation of what the Docker SDK returns, filtered and normalised. Full Go
struct definitions live in `internal/transport/wire/wire.go` (`NodeRecord`) and
`internal/transport/wire/wire_inventory.go` (`ContainerRecord`, `ServiceRecord`, and the rest).

### Node object

```json
{
  "nodeId": "xyz789abc",
  "hostname": "node-01",
  "role": "manager",
  "availability": "active",
  "status": "ready",
  "managerStatus": "leader",
  "engineVersion": "27.4.0",
  "os": "linux",
  "arch": "amd64",
  "addr": "192.168.1.10",
  "labels": {
    "key": "value"
  },
  "cpuCount": 4,
  "memBytes": 8589934592
}
```

### Container object

```json
{
  "containerId": "abc123def456...",
  "name": "my-container",
  "imageRef": "nginx:1.27",
  "imageId": "sha256:...",
  "imageDigest": "sha256:...",
  "repoDigests": ["nginx@sha256:..."],
  "status": "running",
  "healthStatus": "healthy",
  "restartCount": 0,
  "ports": [],
  "labels": {},
  "nodeId": "xyz789abc",
  "composeProject": "",
  "composeService": "",
  "swarmTaskId": "",
  "swarmServiceId": "",
  "createdAt": "2026-01-02T10:00:00Z",
  "startedAt": "2026-01-02T10:00:01Z",
  "finishedAt": "",
  "collectedAt": "2026-01-02T10:00:02Z"
}
```

### Service object (manager only)

```json
{
  "serviceId": "svc123",
  "name": "myapp_web",
  "mode": "replicated",
  "replicasDesired": 3,
  "replicasRunning": 3,
  "imageRef": "myapp:latest",
  "imageDigest": "sha256:...",
  "stack": "myapp",
  "ports": [],
  "labels": {},
  "collectedAt": "2026-01-02T10:00:02Z",
  "declaredImageRef": "myapp:latest@sha256:...",
  "updateState": null,
  "updateMessage": "",
  "updateStartedAt": "",
  "updateCompletedAt": "",
  "previousImageRef": ""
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
