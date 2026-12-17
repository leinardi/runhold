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

The controller ends a connection, on the agent hub or the event stream, on a text frame that is not
UTF-8. It cuts a `hello` version over 128 bytes at the last character boundary at or below 128
bytes, and the event stream subscribes before the upgrade answers, so no event published during the
upgrade is lost (difference 24).

---

## Authentication

### Enrollment

Before an agent can connect, it must be enrolled. Enrollment is a one-time HTTP call using
a **bootstrap token** (a pre-shared secret set by the operator in the controller config).
`POST /api/agents/enroll` sits outside the console's auth middleware in every auth mode; the
bootstrap token travels as the bearer token in the `Authorization` header and is checked with a
constant-time comparison (the controller's `api/agents.rs`):

```
POST /api/agents/enroll
Content-Type: application/json
Authorization: Bearer <bootstrap-token>

{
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
  "agentToken": "<persistent-token>"
}
```

`agentToken` is a randomly generated secret of 256 bits, returned exactly once. The agent stores it
in its state file (`agent-state.json` in its `data_dir`). The controller stores only its SHA-256
hex digest, compared in constant time. Lost tokens require re-enrollment. A token not issued under
this scheme does not verify: such an agent is refused with `401` and backs off, and enrolls again
only once its stored token is removed (difference 10).

An agent with no stored token enrolls at start, so the order in which the controller and its
agents come up does not matter: while the controller cannot be reached the agent retries, backing
off from one second to sixty, until it can or it is stopped. It retries only failures that prove
the controller never processed the request — a connection that could not be established, and
`429 rate_limited`, which is answered before the token is checked or anything is written. Every
other outcome ends the agent, because enrollment is not idempotent and a retry after a committed
attempt would be answered `409 hostname_enrolled`: a rejected token (`401`) or an enrolled hostname
(`409`) exits at once, as does a TLS failure. Each attempt is bounded at 30 seconds. A failure after
the request was sent — a dropped connection, a timeout waiting for the answer, a `5xx` — may have
followed a committed enrollment, and the error says so: revoke the agent in the controller, then
restart it.

A `3xx` answer to the enrollment request is not followed: it ends the agent as a refusal (`the
controller refused this enrollment (HTTP 307)`), and no redirect is followed (difference 17). Point
`controller.url` at the controller itself.

The endpoint is hardened because it is public:

- The body is capped at 4 KiB (`413 body_too_large`), decoded strictly — unknown fields and
  trailing data are `400 invalid_body` — and every field is validated (`400 invalid_field`).
- A hostname is enrolled once. Enrolling a hostname that already has an agent is
  `409 hostname_enrolled` until an admin revokes that agent; enrolling a revoked hostname then
  reuses the same `agentId`, so its history stays attached. The decision is a single database
  statement per case, so of concurrent enrollments of one hostname exactly one succeeds.
- Attempts are rate-limited per client (`429 rate_limited`), before the bootstrap token is
  checked. The client is the immediate peer, or the forwarded client when the peer is listed in
  `server.trusted_proxies`; IPv6 clients are counted per /64. The limiter tracks a bounded number
  of clients, forgetting idle ones first, so it cannot itself be used to exhaust memory. A 429
  carries `Retry-After` in whole seconds (the limiter's refill interval, rounded up), and the
  agent's enrollment retry waits that long when it is longer than its own backoff, never past the
  backoff's 60-second ceiling.

### Connection authentication

Every WebSocket connection sends `<agentId>:<agentToken>` (both from the enrollment response) as a
single bearer token in the HTTP `Authorization` header during the WebSocket upgrade handshake —
not the token alone, since this is also how the controller identifies *which* agent is connecting
(`hub/connect.rs`'s bearer parsing in the controller; there is no separate `agent_id` field on
`hello` or anywhere else on the wire — see `hello` below):

```
GET /api/agents/connect HTTP/1.1
Upgrade: websocket
Authorization: Bearer 550e8400-e29b-41d4-a716-446655440000:<agentToken>
```

The controller looks up the agent row by the `agentId` half and validates the `agentToken` half
against the hash in `agents.token_hash`. A revoked row (`agents.revoked_at` set) is refused before
the hash is even considered. A rejected upgrade returns HTTP `401`. Agents must not retry
immediately; apply exponential backoff.

The credential is re-read once more, under the agent's write lock, at the moment the session is
registered. Authentication happens before registration, so without that re-read an agent revoked in
between could still install itself as the live session; the same check refuses a connection whose
credential was replaced by a re-enrollment while it was in flight.

### Revocation

`POST /api/agents/{agentId}/revoke` (admin) withdraws a credential. Nothing is sent to the agent:
the controller stamps `agents.revoked_at`, replaces the token hash with an unusable sentinel and
records the action, then marks the live session revoked and force-closes the socket. From that
moment the session is fenced — any message already in flight or waiting on the agent's write lock
is dropped, including an `action.result` for an action dispatched moments earlier, so a host whose
credential has been withdrawn cannot report the outcome of a mutation.

An agent that is revoked while connected sees its socket closed and its next upgrade answered with
`401`. Enrolling its hostname again issues a fresh token for the same `agentId`.

The controller finishes the revoked session's teardown even when the revoke's operation budget has
ended, so the agent always reads `offline` afterwards (difference 26).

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
  "id": "op-uuid",
  "ts": "...",
  "payload": {
    "operationId": "op-uuid",
    "action": "container.restart",
    "targetId": "abc123def456",
    "params": {}
  }
}
```

`id` and `operationId` are currently **the same UUID**: `Dispatcher::exchange`
(`dispatcher/exchange.rs`) builds the envelope with the operation ID and uses it for both the
envelope's `id` and the payload's `operationId` — there is no independent envelope ID today. They
remain two separate fields because they identify two different things that only happen to coincide:
`id` is the request/reply correlation key (what the hub's pending entries key off), while
`operationId` is the controller-generated UUID logged as the audit row's primary key. A future
change could give the envelope its own ID without touching `operationId`'s semantics, so callers
should not rely on the two ever being equal by contract — only on `operationId` being echoed back
unchanged in `action.result`.

For mutating actions, dispatched through `Dispatcher::run` (`dispatcher.rs`),
`operationId` is the audit row UUID and can be looked up in `audit_events`. A mutation also holds
the target's dispatch lease for the duration of the exchange (see `action_intents` in
[`data-model.md`](data-model.md)), so a second action against the same target is refused while the
first is in flight.

A Compose digest refresh carries one extra field, `composeRefresh`, which is absent from every
other action. It is typed rather than folded into `params` because the agent re-verifies most of it
against what it observes and refuses on any mismatch, and a comparison that decides whether a
mutation may run cannot rest on a string map where a missing key and an empty value look alike:

```json
"composeRefresh": {
  "version": 1,
  "project": "media",
  "service": "web",
  "binding": {
    "imageRef": "nginx:1",
    "platformOs": "linux",
    "platformArch": "amd64",
    "registryHost": "docker.io",
    "anonymouslyResolved": true
  }
}
```

`binding` is the controller's evaluated view of the target. `imageRef`, the platform and
`registryHost` are all observable on the node and are compared against what is running;
`anonymouslyResolved` is not observable and is consumed as policy input only. An agent that does
not understand `version` refuses the operation whole rather than reading the fields it recognizes.

Reads take neither. Observational reads — `inspect.*` and `stats.containers` — go through
`Dispatcher::call` and are not audited at all: `operationId` there is a fresh UUID for request/reply
correlation only, and corresponds to no `audit_events` row. Inspects were once audited on the theory
that an operator reading a spec is worth recording, but the endpoint cannot tell an operator reading
a spec from a detail page's own background refetch, so in practice the row recorded the UI, not the
operator — and `audit_events` is append-only with no retention, so every one of those rows was
permanent. Rows written before this change stay in the log and still render.

Each `stats.containers` reading carries `accounting`: `confirmed` when the agent's engine confirmed
per-container cgroup accounting for that batch, otherwise the cause (`cgroup_driver_none`,
`cgroup_driver_unknown`, `engine_info_failed`; see
[Edge cases §15.17](edge-cases.md#1517-engines-that-cannot-confirm-per-container-accounting)). The
field is a positive confirmation, so it needs no protocol version: a reading without it comes from
an agent that predates the check, and the controller reports it as `agent_unchecked` rather than
as confirmed.

The one read that is still audited is the maintenance prune dry run (`node.prune` with `dry_run`): a
preview of a destructive operation is worth recording. It goes through `Run`, marked read-only, so
it never takes the lease, is never refused because the target is quarantined, and a timeout on it is
recorded as `failure` rather than `indeterminate`, since no mutation was attempted.

`action` values: `container.restart`, `container.stop`, `container.remove`,
`service.restart`, `service.remove`, `service.image_digest_refresh`, `logs.start`,
`logs.stop`, `terminal.start`, `terminal.stop`, `inventory.refresh`, `inspect.container`,
`inspect.service`, `inspect.node`, `inspect.network`, `inspect.volume`, `inspect.config`,
`inspect.secret`, `stats.containers`, `node.prune`, `network.remove`, `volume.remove`,
`config.remove`, `secret.remove`, `agentlogs.start`, `servicelogs.start` and
`compose.image_digest_refresh`.

**`service.image_digest_refresh_pinned`** ([Maintenance
§10.14](maintenance.md#1014-runholds-own-services-and-interrupted-runs)). A Swarm digest refresh
that names what it expects as well as what it wants: params `digest` (the new digest),
`expected_ref` (the service's image reference without a digest, normalized) and
`expected_old_digest` (the digest the service's spec pins now, empty when it pins none). The
agent inspects the service and, unless both expected values match its spec, refuses with code
`spec_changed` and sends nothing to Docker; the controller records that as a skip, and the manual
refresh answers 409 `spec_changed`. A request without `expected_ref` is refused as `internal`.
Every Swarm digest refresh this controller sends, scheduled or manual, is this action.

An agent that executes it lists `pinned_refresh` in its hello's `capabilities`, and the controller
sends it only to such a session: an older agent would answer it as an unknown action. The
controller checks the agent's live session before it takes the lease, so a refusal leaves no intent
and no audit row, and checks the exact session again when it sends the frame. The target fails with
"agent too old for a pinned refresh", and the manual refresh answers 409 `agent_too_old`. The
audit action, the lease and the metrics stay those of `service.image_digest_refresh`, and an agent
of this build still serves the plain `service.image_digest_refresh` of an older controller
unchanged.

Each removal names its object kind rather than sharing one generic action: the audit trail, the
executor's switch and the agent's routing all need to know which kind was removed, and a single
action carrying the kind in a param would hide that in a string nobody validates. The agent
re-checks Runhold's removal allowlist against the object's live facts before acting, so a request
for something unsupported comes back as `failure` with code `removal_unsupported` and the reason in
`message` — nothing was attempted, and retrying will not change the answer.

`service.restart` and `service.image_digest_refresh` refuse the same way, with code
`service_update_unsupported`, when the service's spec still attaches networks through the
deprecated top-level `Spec.Networks` field: the update would drop them, so nothing is sent to the
daemon. The controller answers that refusal with 409 rather than 500. A controller older than the
code drops the audit event's structured outcome — the outcome allowlist refuses a code it does not
name and stores `NULL` — and keeps the event itself and its error details.

The agent MUST reply with `action.result` using the same `id`.

#### `ping`

Liveness probe, sent per session every `agents.ping_interval` (default 30 s) by the controller's own
timer — one task per session (`hub/link.rs`).

```json
{
  "type": "ping",
  "id": "...",
  "ts": "...",
  "payload": {
    "sentAt": "2026-09-04T10:00:00Z"
  }
}
```

The agent MUST reply with `pong` echoing the same `id`. A probe with no answer within
`agents.ping_timeout` (default 10 s) counts as missed; two consecutive misses close the socket, and
the agent is marked offline through the ordinary teardown path (`become_offline_if_current`) — the ping
loop writes no status itself, so a reconnect that raced the close is never marked offline by the
session it replaced. A failure to even queue the ping (a full send buffer, an exited write loop)
counts as a miss on the same terms.

This exists because the agent's `heartbeat` cannot detect a half-open socket: a dropped NAT entry or
a proxy that quietly stopped forwarding absorbs heartbeats without either side erroring, so the
controller would keep listing the agent online until something tried to dispatch an action to it.
Only the absence of an answer to something the controller sent is evidence it may act on. There is
still no WebSocket-frame-level (RFC 6455 control-frame) ping/pong on this connection — neither side
calls the underlying library's `Ping`; liveness is this application-level exchange plus the normal
TCP/WebSocket disconnect the read loop observes when the socket actually drops.

`sentAt` is diagnostics only. Liveness is decided from the arrival time of the pong as measured by
the controller, never from a timestamp the peer restates — a clock the controller does not own is
not evidence about when anything happened.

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
    "dockerError": "",
    "protocolVersion": 1,
    "selfIdentity": { "kind": "container", "id": "4f1c..." },
    "capabilities": []
  }
}
```

There is no `agent_id`/`swarm_node_id` field: agent identity is established by the bearer token
on the WebSocket upgrade handshake, not by anything in this payload. The controller uses `hello`'s
already-known session identity to update `agents.hostname`/`os`/`arch`/`engine_version`/
`swarm_role` and the agent's Docker-health status (`dockerAvailable`/`dockerError`, same fields and
handling as `heartbeat` below). `arch` is the OCI spelling with its variant (`amd64`, `arm64`,
`arm/v7`), never the kernel's `x86_64`, `aarch64` or `armv7l`; node inventory carries the same.

`protocolVersion` is the protocol the agent speaks, `1`. A session starts only with a `hello` at
that version, and a later `hello` at another version ends the session: see
[Versioning](#versioning).

`selfIdentity` says what the agent runs as: `{"kind": "native"}` for a process on the host,
`{"kind": "container", "id": "<64-hex container ID>"}` for one in a container, and
`{"kind": "undetermined"}` for one in a container it could not identify. The heartbeat's report
repeats it. An agent that predates the field sends neither, and the controller reads that as
`unknown`, so the protocol version is unchanged. The controller uses it to find its own services
in a digest refresh
([Maintenance §10.14](maintenance.md#1014-runholds-own-services-and-interrupted-runs)).

`capabilities` lists the optional actions the agent understands, so the controller never sends one
to an agent that would not execute it. It holds `pinned_refresh` (see
[`action.request`](#actionrequest)). A missing list reads as empty.

#### `heartbeat`

Sent by the agent every `controller.heartbeat_interval` (default 30 s, minimum 5 s; see
[Configuration §13.6](configuration.md#136-agent-liveness-v07)). It reports what the agent currently
sees — Docker health, node identity, Compose capability, host disk — and is deliberately separate
from the controller's `ping`: one says "here is what I see", the other asks "is this socket still
carrying messages", and a half-open connection answers the first and not the second. The Compose CLI
version in the capability is re-probed only when the resolved plugin binary changes, and at least
hourly; the plugin is resolved and stamped on every heartbeat. The controller updates `last_seen_at`
on every heartbeat, but writes the node binding, the sanitized Compose capability and the disk row
only when they differ from what the same session last wrote, so each is written once per connection
and then on change.

```json
{
  "type": "heartbeat",
  "id": "...",
  "ts": "...",
  "payload": {
    "dockerAvailable": true,
    "dockerError": "",
    "report": {
      "version": 1,
      "selfNodeId": "...",
      "selfIdentity": { "kind": "container", "id": "4f1c..." },
      "compose": { "...": "see Compose capability" },
      "disk": {
        "available": true,
        "dockerRootDir": "/var/lib/docker",
        "totalBytes": 500107862016,
        "usedBytes": 431382790144,
        "reclaimable": {
          "images": 8321499136,
          "containers": 104857600,
          "volumes": 2147483648,
          "buildCache": 1073741824
        },
        "collectedAt": "2026-09-04T10:00:00Z"
      }
    }
  }
}
```

`report` is a versioned envelope for facts the agent refreshes periodically, extended over the
milestones rather than each addition becoming its own top-level field. `report.version` is the
report envelope version, **1** since the protocol reset (difference 9): every agent the controller
accepts populates `selfNodeId`, `compose` and `disk` as it has them, so no fact in the envelope is
gated on the version.

##### `report.disk` (v0.7)

One reading of the host's disk, absent when the agent has not sampled yet or was configured not to
(`telemetry.disk_interval: 0`). Absence means *no reading*, never *no disk pressure*, and the
controller stores it as a missing row rather than as zeroes.

It rides the agent's own heartbeat rather than a node record, and that is not an implementation
convenience: a `node` record comes from a Swarm manager listing the whole cluster, and a manager can
report that a node exists and what Docker thinks of it but cannot see that node's filesystem. The
agent on the machine is the only party that can answer — and a host running no Swarm at all has no
node record to hang the answer on.

- `available` is `false` when no reading could be taken, which is the ordinary case for an agent
  running in a container without the host's data root mounted into it. The byte fields are then
  meaningless and the controller stores them as NULL: `0` total renders as a disk of no size and `0`
  used as an empty one, and both are claims about a host nobody measured. `dockerRootDir` is still
  reported, because "cannot see `/var/lib/docker`" tells an operator what to mount.
- `totalBytes`/`usedBytes` describe the filesystem holding `dockerRootDir`, not Docker's own
  accounting: what fills a disk is everything on it.
- `reclaimable` is what a prune would free, per category, as `docker system df` computes it (the
  image figure is total layer size minus the in-use images' exclusive footprint, so a shared layer
  is counted once). It is reported independently of `available` — either half can answer when the
  other cannot — and it is **absent**, not zero, when the engine did not answer: zero means a prune
  would free nothing, absence means nobody knows. The controller stores an absent object as NULL
  across all five columns. Its `volumes` figure is a lower bound (unused volumes the engine could
  size) measured on its own cadence: at most `telemetry.volume_interval` old when the sample is
  taken, so at most `volume_interval + disk_interval` old to a reader. A present object always
  carries a measured volume figure; with `volume_interval: 0`, or after a failed volume measurement,
  the object is absent.
- `collectedAt` is when the sample was taken, which is *not* when the heartbeat carrying it was
  sent. Sampling has its own cadence, so one reading rides several heartbeats and a reader must be
  able to tell how old it has become. The controller substitutes the arrival time when this is
  missing or more than five minutes ahead of its own clock, since a time that cannot be true would
  make a stale reading look permanently fresh. `dockerRootDir` is bounded and stripped of control
  characters on arrival, like every other agent-reported string that reaches an API response. A
reading repeated on later heartbeats is not written again: the controller rewrites the row only
when the complete stored reading, `collectedAt` included, differs from the last one written.

Sampling is deliberately not done on the heartbeat: a heartbeat is a few bytes about liveness every
30 seconds, while a sample asks the engine what a prune would free. The heartbeat
carries whatever the sampler last produced, and a sample that fails leaves the previous reading in
place rather than clearing it — "this sample failed" is not evidence that the disk stopped being
measurable.

Like `hello`, there is no `agent_id`/`status` field — identity comes from the authenticated session.
`dockerAvailable`/`dockerError` report the agent's local Docker engine reachability; the controller
flips the agent between `online` and `degraded` accordingly (`dockerError` is only present, and only
meaningful, when `dockerAvailable` is `false`) and updates `agents.last_seen_at` on every heartbeat,
purely for display (`lastSeenAt` on `GET /api/agents`/`/api/nodes`) — it does not itself drive any
status transition. There is currently no heartbeat-staleness sweep: `offline` is set only when the
WebSocket session actually closes (see Connection lifecycle below and the session teardown in
`hub/session.rs`), not from missed heartbeats on an otherwise-open connection. What does close an
otherwise-open connection is the controller's own `ping` probe going unanswered twice in a row — see
`ping` above and `pong` below.

The controller writes `status` and the redacted `dockerError` whenever either differs from what it
last wrote for this connection, so an error that arrives after the status flipped (a `hello` sent
before the agent's first Docker check reports `dockerAvailable: false` with no error) is still
stored. A failed write is retried by the next identical `hello` or `heartbeat`.
`AgentStatusChanged` is published only when the status changes, whether the write succeeded or
not; an error-only change publishes nothing (difference 40).

#### `pong`

Answer to the controller's `ping`, sent from the agent's read loop with the same envelope `id` and
the `sentAt` it was given echoed back.

```json
{
  "type": "pong",
  "id": "<the ping's id>",
  "ts": "...",
  "payload": {
    "sentAt": "2026-09-04T10:00:00Z"
  }
}
```

Answered synchronously and without touching Docker: the question is whether this socket still
carries messages, so routing the answer through anything that can block would turn a slow local
daemon into a closed session. A ping whose payload this build cannot decode is still answered, with
an empty `sentAt` — silence is counted as a miss, and the `id` is what correlates the pair.

#### `inventory.snapshot`

Sent by the agent: on connect (after `hello`, all kinds); on any explicit `action.request` with
`action: inventory.refresh` (all kinds); on a periodic resync ticker, default every 5 minutes, all
kinds (the agent's `collector` module, `DEFAULT_RESYNC_INTERVAL`), whose first tick comes 10 s after
the connect snapshot (`CONFIRM_RESYNC`); and kind-scoped — carrying only the affected kind —
whenever a Docker event reports a non-removal change to that kind (a container started, a service
updated, etc.; removals go through `inventory.delta` instead, see below). The early first resync
is there because the controller trusts a session's complete lists, for prunes and for the
inventory readiness maintenance waits on, only from its second leadership claim: without it, a
reconnected manager would hold both off until the first periodic resync.

The agent subscribes to Docker events **before** it takes the connect snapshot, so an event raised
while the snapshot is built waits in the stream and is handled after it, rather than falling
between the snapshot's reads and the subscription. That closes a gap that lost events by
construction; it is not a retention guarantee — under sustained churn the daemon's bounded event
buffer can still drop events while the agent is busy, as it can at any time, and the periodic
resync is the backstop. A connect snapshot that cannot be built or sent is retried with a backoff of
1 s doubling to 60 s.

Every snapshot reads the agent's own Swarm node ID and manager role once, from the Docker health
probe's current `Info`, and uses that one reading for the kinds it claims, the nodes it lists and
the node ID it stamps on non-Swarm containers. The probe refreshes `Info` every 30 seconds, so a
Swarm join, leave, promotion or demotion is reflected by the next collection — at once when a
Docker event triggers one, otherwise at the next resync: at most one resync interval plus one probe
interval later.

`exec_*` actions are not such a change and never trigger a snapshot. A command run inside a
container creates nothing and alters no state, image, mount, network or label that inventory
records, while a container with a healthcheck emits `exec_create`, `exec_start` and `exec_die` on
every probe — enough that a settled host of health-checked containers spends its idle CPU
re-collecting an inventory nothing changed. The agent drops them before anything else
(`is_exec_action` in the agent's `collector/events.rs`). `health_status: *`, the verdict the daemon
derives from those probes, is a change and takes the full path.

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
    "collectedAt": "2026-01-01T00:00:00Z",
    "isLeader": true,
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

`collectedAt` (RFC 3339 UTC) is **required** on every snapshot, even a kind-scoped one whose
lists are empty (e.g. "every service on this manager was just removed"). It is the collector's
own collection-cycle timestamp, stamped once before any Docker `List*` call runs for this
snapshot — not the controller's receipt time.

`isLeader` reports whether this manager currently observes itself as the Swarm cluster's raft leader
(the Engine API's own `ManagerStatus.Leader`, fetched via the node list — see the agent's
`collector/updates.rs`, `is_swarm_leader`), and is the sole authority signal the controller trusts
for mutating cluster-wide kinds (services/configs/secrets) and for pruning swarm-scoped networks. A
manager samples it before and after its `List*` calls and claims it only when both samples agree —
the full snapshot around all of them, a kind-scoped service or network list around its own one list.
A complete `networks` list takes part in the same authority decision as the cluster-wide kinds, even
in a network-only snapshot: the confirmed leader's list prunes, and tombstones, every swarm-scoped
network it omits, and an `isLeader: false` list demotes the session it came from exactly as a
service list would. Trust is scoped to the specific WebSocket **session**, not the agent ID: the
hub's `apply_cluster_wide_kinds` and its authority decision (`hub/authority.rs`) upsert immediately
for any session currently claiming `isLeader: true`, and — once the *same* session has claimed it
across two consecutive cluster-wide-carrying envelopes — prune those kinds too. A reconnect always
opens a new session, so it starts this count over rather than inheriting whatever its predecessor
had accumulated; a competing session's claim immediately revokes whatever the previously-tracked
session had, pending its own two-envelope reconfirmation. A non-leader's report of these kinds is
accepted for its own agent/node facts but never applied to cluster-wide rows — and this holds
regardless of what `kinds` claims: any non-empty `services`/`configs`/`secrets` is authority-gated
even if the corresponding kind is missing from `kinds`, since a real agent always keeps the two in
sync and a mismatch is only ever useful as a bypass.

A manager lists every task in the cluster, so the confirmed leader's complete `tasks` list also
removes, and tombstones, every stored task that has not finished, that it omits, and whose Swarm
`version` is below the highest `version` the list carries. Swarm drops a task once it falls out of
its task history, and a running task whose last change the controller missed would otherwise be
counted as a replica for good. An omission alone proves nothing: another manager may already have
reported a task created after the list was taken, and the list may have waited behind others before
it was applied. Every Swarm object's `version` is the index of the one cluster-wide store at its
last change, and one list is read from one view of that store, so a list holding a task at a higher
version was read after the omitted task's last change; no clock is compared. An empty list, or a
task with no version, removes nothing. Finished tasks stay as history until task retention removes
them. A confirmed leader list that holds a tombstoned task lifts the tombstone, since only a stale
list is kept out. A complete task list takes part in the authority decision even with no other kind
beside it, and a snapshot that declares `task` without a `tasks` array is refused, as one missing
any cluster-wide array is.

An earlier design instead derived a prune cutoff from `info.Swarm.Cluster`'s own raft object
version (a field this document used to call `clusterVersion`), on the assumption that it was a
cluster-wide counter every Swarm object mutation — including deletions — advanced. It is not:
that field is the Swarm *cluster spec object's* own version, which only moves on cluster-level
config changes (join-token rotation, autolock, ...), never on service/config/secret CRUD, so a
cluster that only ever mutates those would see it frozen forever, permanently blocking every
future deletion. There is also no per-object substitute: SwarmKit's list handlers answer from a
local raft-replicated `store.View()`, not a linearizable/ReadIndex read, so even a *successful*
list from a non-leader (or a leader whose local apply is lagging) can be stale — and the item with
the highest version can vanish entirely once every object that ever exceeded it is deleted,
leaving nothing in a subsequent list to prove the deletion happened. No field the Engine API
exposes can stand in for a global applied-index watermark; `isLeader` sidesteps the problem
instead of trying to solve it with a fabricated one.

`collectedAt` is still stored on each upserted row (row-level staleness ordering, retention
sweeps, `started_at` bookkeeping) even though it no longer factors into whether a cluster-wide
kind may be pruned — that decision is made entirely by session-scoped leader authority, above.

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
      { "kind": "container", "id": "container-id-1" }
    ]
  }
}
```

`remove` is a flat list of `{kind, id}` pairs; `kind` is one of `container`, `volume` — the
controller evicts the named row and, for `container` only, republishes the resource's own
`*.status_changed` event (status `"removed"`) alongside `inventory.updated`. `volume` removal evicts
the row and publishes `inventory.updated` with no resource-specific status event — there is no
`volume.status_changed` today. `node`, `task`, `config`, `secret` are not sent via delta today (the
agent always re-snapshots those kinds). `network` is no longer sent either: a network destroy or
remove event re-sends the node's full network list. A swarm-scoped network's destroy event on one
node means only that its last task there left, and a delta would evict a network that still exists;
a list lets the controller prune node-local networks as before and leave swarm-scoped ones to the
confirmed leader's list. A `network` delta from an older agent is still honored, but only for a
non-swarm row that agent owns. `service` is deliberately excluded too, even though Docker's own
event stream reports service removals: a delta-remove is a plain, unconditional delete with no
leader-authority check and no tombstone, so a stale write from a non-leader (or a since-demoted
former leader) could otherwise resurrect a service via a plain `INSERT` once the row is gone —
services are cluster-wide and are only ever removed through the leader-gated, tombstone-protected
`inventory.snapshot` path (see above and `hub/inventory.rs`, which applies an `inventory.delta`).

`upsert` is reserved for a future delta-collector path: the current agent never populates it —
every resource *change* (as opposed to removal) goes through a full `inventory.snapshot` for the
affected kind — and the controller does not consume it. Treat it as forward-compatible surface,
not a currently working upsert path.

#### `compose.projects_snapshot`

Agent → controller. The whole set of what this agent's configured Compose projects declare —
services, network keys, volume keys — as one envelope, so a project removed from the configuration
disappears by absence (see [Data model — Compose declarations](data-model.md)). Published every
5 minutes, and again after 60 seconds while the last one was incomplete. Each project's sets are
re-enumerated only when one of its inputs changes — a config file, an env file, `<working_dir>/.env`
when no env file is configured, the resolved plugin — and at least hourly; a project whose files
change after it was enumerated is dropped and the envelope marked incomplete, so the retry picks it
up.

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

`exec_*` actions are never forwarded, so they never reach `docker_events`, the service timeline or
a browser. They are dropped in the agent rather than by narrowing the daemon subscription because
Docker's `event` filter is an allow-list with no negation: listing the actions Runhold wants would
blind the agent to any action a later Docker adds, and such a list would have to name
`health_status`, which switches every value of that filter key from exact to prefix matching.

`attributes` is **not** the daemon's full actor attribute map: Docker puts every label of the
object in there, so the agent forwards only an allow-list of identity and outcome keys
(`name`, `image`, `exitCode`, `signal`, `driver`, `type`, `container`, `replicas.*`,
`updatestate.*`, and the Swarm/Compose correlation labels). Operator-authored labels and
environment values are never forwarded or persisted.

The controller persists each event to `docker_events` (pruned per `events.retention`) and
republishes it to browsers on `/api/stream/events` as `docker.event`, with the observing
`agentId` added.

#### `action.result`

Reply to a controller `action.request`. For mutating/inspect/stats actions this holds: the envelope
`id` matches the request's, and `operationId` echoes the request payload's `operationId` — the hub
correlates the reply to a waiting caller via the envelope `id` (the hub's pending actions,
`hub/pending.rs`). `operationId` is only an audit row UUID for actions dispatched via
`Dispatcher::run`; see the caveat on `action.request` above for the read-only `Dispatcher::call`
path.

`logs.start`/`logs.stop`/`terminal.start`/`terminal.stop` are the exception: the agent (its `link`
module) replies to these through the same general-purpose send path used for `logs.chunk`/inventory
pushes, which stamps a *new* random envelope `id` rather than reusing the request's — `operationId`
is still empty on these requests (see `action.request` above) and so echoes back empty too. This is
harmless in practice: the controller never registers a pending-result wait for these four
(`Hub::send_and_register_stream`/`Hub::send_and_register_terminal_sink` fire the request and
return immediately), so the mismatched `id` just means the hub's `complete_pending` lookup silently
misses — the browser's
actual confirmation for these comes from `logs.chunk`/ `logs.end`/`terminal.started`/`terminal.end`,
correlated by `streamId`/`sessionId`, not by this envelope.

```json
{
  "type": "action.result",
  "id": "op-uuid",
  "ts": "...",
  "payload": {
    "operationId": "op-uuid",
    "status": "success",
    "error": null,
    "outputRef": null,
    "composeRefresh": null
  }
}
```

`status`: `"success"`, `"failure"`, `"partial"`.
`error`: `null` when `status == "success"`, otherwise a structured object — `{"code": "...",
"message": "..."}` (see `ErrorCode` in `crates/runhold-protocol/src/wire/mod.rs`,
e.g. `docker_unavailable`, `not_found`, `conflict`, `timeout`, `removal_unsupported`,
`service_update_unsupported`).
`outputRef`: `{"inline": <base64 bytes>}` or `{"url": "..."}` for larger payloads cached
server-side (v0.5+); `null` when there is no output to return (e.g. a plain restart/remove).
It is not used for `logs.start`/`terminal.start` — those stream their output over
`logs.chunk`/`terminal.output` on `streamId`/`sessionId` instead, not via `outputRef`.

`composeRefresh`: present only on a Compose digest refresh's result, and `null` otherwise. It is
the terminal state the agent's postcondition check named, which `status` alone cannot express —
`partial` is both "some instances refreshed and some did not" and "the agent could not tell", and
those record different audit results while only the second quarantines the target:

```json
"composeRefresh": {
  "version": 1,
  "determination": "refreshed",
  "cause": "",
  "quarantine": false,
  "cliWarning": false,
  "exitCode": 0,
  "failure": "none",
  "digest": "nginx@sha256:...",
  "instances": [
    {
      "containerId": "9f3c...",
      "number": 1,
      "imageRef": "nginx:1",
      "digest": "nginx@sha256:...",
      "refreshed": true,
      "settled": true,
      "health": "healthy"
    }
  ]
}
```

`determination` is one of `refreshed`, `unchanged`, `mixed`, `unevaluated`, `unauthorized-change`,
`unknown` or `refused`; a refusal also carries `refusal` (the preflight's reason) and `detail`.
The refusal `self-refresh` means one of the target's live containers is the agent's own, or the
agent runs in a container it could not identify: no refresh may replace the agent running it.
`cause` is the closed vocabulary of why. `digest` is the digest *observed* afterwards — history is
written from it, never from the digest the controller expected — and is empty when the instances do
not share one. Every field is a bounded, validated, derived value: the Compose CLI's own output
never crosses the wire, because its text is arbitrary and can quote an interpolated environment
value or a registry URL carrying credentials, so the agent reduces any error to the fixed
classification in `failure` and drops the text.

`serviceUpdate`: present only on a Swarm digest refresh's result, from an agent of this build, and
absent otherwise. It says what the update wrote, read from the live spec the agent inspected and
updated, so the controller can tell whether a rollout follows and which one is the refresh's
([Maintenance §10.3](maintenance.md#103-digest-refresh-job)):

```json
"serviceUpdate": {
  "writtenAtVersion": 41,
  "oldImage": "nginx:1.27@sha256:...",
  "newImage": "docker.io/library/nginx:1.27@sha256:...",
  "rollout": "rolling"
}
```

On a success, `writtenAtVersion` is the service version the update was sent at (any later version
is the written spec or one written after it), `oldImage` the image the spec declared before, and
`newImage` the image the update wrote, compared as a parsed reference since the engine may store
it in another form. `rollout` is `none` when the written spec has nothing to roll out (a replicated
service at 0 replicas, or a job), and `rolling` otherwise. On a failure only `landed` is set: `no`
when nothing reached Docker or the engine refused the update, `unknown` when the update call was
sent and its answer was lost (a timeout, a 5xx, a response that did not decode). An agent that
predates the field sends none of it, and the controller reads such an answer as described there.

`logs.start` action params: `stream_id` (required), `tail` (line count, or `"all"`; default
`"100"`), `follow` (default `"true"`), `timestamps` (default `"true"`), `since` / `until`
(optional RFC3339 timestamps bounding the range). Server-side validation of these fields
happens once, in the public REST endpoint (`POST /api/containers/{id}/logs`,
`POST /api/services/{id}/logs`) before the `action.request` is dispatched. The agent reads the
container's `Config.Tty` before it asks for the log: the engine sends a TTY container's log raw
and any other multiplexed, and a TTY merges the two pipes, so every raw line reads as `stdout`.
An inspect that fails fails the request rather than guess a framing.

`servicelogs.start` streams a Swarm service's logs, aggregated across all of its tasks, and takes
exactly the `logs.start` params with the service ID as `targetId`. It is stopped with `logs.stop`.
It is its own action rather than `logs.start` with a kind param because only a manager's engine
serves a service's logs, and an agent too old to know that must ignore the action by name rather
than read a service ID as a container's. The controller dispatches it only to the leader
claimant, the connected agent currently claiming Swarm leadership (`502 no_manager` when there is
none). The claim need not be confirmed: this is a read, and the worst
a stale claim does is an error from that node, where a removal waits for a confirmed manager.

- **`until` is enforced by the agent.** The Engine's service logs endpoint neither sends nor parses
  an `until` bound. The agent drops each line stamped after it, one by one, because lines from
  different tasks do not arrive in order. A `until` already in the past turns `follow` off, so the
  stream ends at the end of what the daemon has. A followed stream with a future `until` ends by
  itself 2 seconds after it, a grace for lines from slower nodes, with `logs.end` `eof`.
- **Attribution is resolved on the manager.** The agent always asks the daemon for timestamps and
  details. From the details token it keeps only the Swarm task ID and node ID, and each must be 25
  lowercase letters or digits. It resolves the task to its replica slot and the node to its
  hostname through the manager's own engine, which still knows replaced tasks within Swarm's task
  history retention. A task or node the engine no longer knows keeps its ID with no slot, and a
  hostname outside `[A-Za-z0-9._-]{1,253}` falls back to the node ID. Every other detail, including
  `--log-opt` labels and env values, is dropped on the agent and never crosses the wire.
- **Framing fails closed.** A non-TTY service's stream is multiplexed on every API version: API 1.42
  changed only the `Content-Type` that announces it. A TTY service's stream is raw. The daemon
  splits a line longer than its copy buffer into partial messages, and the manager interleaves
  tasks, so one scanned line can hold several `<timestamp> <details> <message>` messages. Each is
  cut at its own prefix: a continuation of the same task is joined onto its line, and another task's
  message becomes a line of its own. A line of any other shape ends the stream with `error` rather
  than being forwarded, because it could hold a details token nobody parsed.
- **One task's read error ends the whole stream.** A multiplexed stream forces this, because the
  daemon's per-task `Error grabbing logs` arrives as a system-error frame. A raw stream does the
  same for consistency. Lines already delivered stay, and `logs.end` names the failure, as
  `docker service logs` does.

`agentlogs.start` streams the agent's own log output rather than a container's. Its one param,
`start`, is a JSON-encoded `AgentLogsStartPayload`: `streamId`, `tail` (how many of the retained
lines to send first; `0` sends all of them; the REST endpoint defaults it to 500) and `follow`.
There is no `since`/`until`/`timestamps`: the agent retains its last ~1 MiB of output in memory (8
KiB per line at most), redacted of URL credentials exactly as its stdout is, and sends those lines
as `logs.chunk` frames of at most 256 KiB of text, then — when following — every new line. It is
stopped with `logs.stop` like any other stream. An agent serves at most four such readers at once;
past that it answers with a `logs.end` whose `reason` is `refused` and whose `code` is
`too_many_streams`. A reader that falls 256 lines behind the logger is dropped and its stream ends
with `reason` `overflow`. The controller caps agent log streams at four per agent and 32 overall.
Each agent
log stream is held on a 90-second lease that the viewing browser renews
(`POST /api/streams/{streamId}/keepalive`); one nobody renewed is reclaimed the next time a stream
is asked for, and the controller sends its agent `logs.stop` so the agent's own reader slot is freed
too. The agent frees that slot synchronously on `logs.stop`, so a stop followed at once by a new
`agentlogs.start` finds it free.

The controller accepts `logs.chunk` and `logs.end` frames only from the session a stream was
started on: a frame for a stream it never registered, one served by another agent, or one bound
to a session that has since been replaced, is dropped.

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
text; not the array of pre-formatted strings shown in earlier drafts of this doc. A line also
carries `ts` when timestamps were requested.

On a `servicelogs.start` stream each line also says which task wrote it: `task` (the Swarm task
ID), `slot` (the replica slot, 1 or more; absent for a global service or a task that could not be
resolved) and `node` (the node's hostname, or its node ID when that cannot be resolved). The
controller does not trust the agent's own validation. It clears all three on any other kind of
stream. On a service stream it clears `task` and `slot` when `task` is not 25 lowercase letters or
digits, clears `slot` when it is negative or has no `task`, and clears `node` outside
`[A-Za-z0-9._-]{1,253}`.

#### `logs.end`

Signals that the log stream is complete. `reason` is one of `eof` (container/stream ended
naturally), `stopped` (controller sent `logs.stop`), `unsupported` (the container's logging
driver cannot be read back via the Engine API — `none`, or a built-in forwarding driver whose
dual-logging cache is disabled; `json-file`, `local` and `journald` always read back, and any
other driver through the Engine's cache), or `error` (the underlying stream read
failed — daemon connection dropped, I/O error, etc. — distinct from `eof` precisely so a genuine
failure is never presented as normal completion). When `reason` is `unsupported`, `code` carries
`log_driver_unsupported` and `message` describes the driver; when `reason` is `error`, `code`
carries `internal` and `message` is the underlying error text.

On a service stream, `unsupported` also carries `service_logs_unsupported` for a service whose
spec has no container (a plugin or network-attachment runtime), so there is no log to read.
`log_driver_unsupported` comes before any line when the service names an unreadable driver
explicitly. With no explicit driver each node's own default applies, which the manager cannot know
for a worker. So `log_driver_unsupported` can also arrive mid-stream, after lines already
delivered, once the stream reaches a task on a node whose default cannot be read back. Its
`message` is then the daemon's own text.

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
candidate (or custom command) that succeeded. `tried` is the probe trace, in probe order: every
candidate that failed to start with `found: false`, then the winner with `found: true`. Candidates
after the winner were never probed and are not listed. It is omitted for a custom `cmd`, which is
not probed, and by an agent that predates it.

```json
{
  "type": "terminal.started",
  "id": "...",
  "ts": "...",
  "payload": {
    "sessionId": "...",
    "shell": "/bin/sh",
    "tried": [
      { "path": "/bin/bash", "found": false },
      { "path": "/bin/sh", "found": true }
    ]
  }
}
```

#### `terminal.output`

A raw chunk of exec output, chunked at 32 KiB. TTY-mode exec combines stdout/stderr into a single
stream, so unlike `logs.chunk` there is no stream field. `data` is base64-encoded (the standard
alphabet, with padding).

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

The agent gathers output that keeps arriving for up to 2 ms after a frame's first read into that
frame, still capped at 32 KiB, rather than sending each read of the TTY as its own frame. The bytes
and their order are unchanged; a flood such as `yes` reaches the controller as a few hundred frames
a second rather than tens of thousands, and an echo can wait up to 2 ms (difference 20).

The controller routes a `terminal.*` frame only when it arrives on the agent session that owns its
terminal session, and drops any other with a warning (difference 27).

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

Sent by the agent when a terminal session has terminated. `reason` is one of `eof` (the exec process
exited), `stopped` (controller sent `terminal.stop`), `shell_not_found` (every candidate in
`terminal.start`'s `candidates` is missing from the image — or the custom `cmd` is), `not_running`
(the container is not running, so no exec could start; the daemon's conflict) or `error` (an exec
failed for a reason the agent could not classify). When `reason` is `shell_not_found`, `code`
carries `shell_not_found`, `message` lists the candidates tried, and `tried` carries the same
candidates as `{path, found: false}` entries in probe order (omitted for a custom `cmd`, and by an
agent that predates it). `not_running` carries `code` `conflict` and stops at the first refusal,
since every candidate would meet it; `error` carries `code` `internal`. Neither carries `tried`:
the candidates were not missing, and a probe trace would say they were. An agent that predates them
reports both as `shell_not_found`. `exitCode` is present only when the exec process actually started
and has exited (absent when nothing started).

`processOutcome` says what became of the process, because a missing `exitCode` alone cannot:
`exited` (an inspect saw it stop; `exitCode` is set when known), `running` (the final inspect saw
it still running), `unknown` (the final inspect failed, or the teardown ran out of time first) or
`not_started` (`shell_not_found`, or a stop before any exec existed). An agent that predates the
field omits it, and the controller reads that as `unknown`.

`terminal.stop` only asks: the agent answers it at once and tears the session down on the
session's own task, so the stop never waits on Docker inside the agent's inbound dispatch.
The teardown writes end-of-transmission, then signals whatever still carries the session's
`RUNHOLD_TERM_SESSION` marker with `SIGHUP` from a second `sh -c` exec, and sends exactly one
`terminal.end` after its final inspect, inside a four-second budget counted from the stop. When the
budget runs out before an inspect answered, the agent inspects once more on a fresh one-second
budget rather than report `unknown` for a process that may have exited. The controller waits ten
seconds for the `terminal.end`: the agent's five, and room for both messages to cross a busy
connection.

```json
{
  "type": "terminal.end",
  "id": "...",
  "ts": "...",
  "payload": {
    "sessionId": "...",
    "reason": "eof",
    "exitCode": 0,
    "processOutcome": "exited"
  }
}
```

The controller also synthesizes `terminal.end`-shaped frames toward the *browser* (not over
this agent wire). Beyond the agent's own reasons, a browser `exit` may carry `agent_disconnected`
(the owning agent's WebSocket session ended), `lifetime_exceeded`
(`terminal.max_session_lifetime` reached), `start_timeout` (the agent never replied to
`terminal.start`), `idle_timeout` (`terminal.max_idle` elapsed), `ended_by_operator`
(`DELETE /api/terminal/sessions/{id}`), `controller_shutdown`, `superseded` (another connection
took the attachment over), `slow_client` (this browser fell behind the replay buffer), and
`controller_overrun` (the controller's own routing buffer for the session overflowed).

Resumable sessions (v0.8) are a **controller-side** feature: the agent still sees one
`terminal.start`, a stream of `terminal.output`/`terminal.input`/`terminal.resize`, and one
`terminal.stop`. Detach, re-attach, replay and takeover are invisible to it, an operator's "End
session" is an ordinary `terminal.stop`, and the resize nudge after an attach is an ordinary
`terminal.resize` pair. The hub's non-blocking routing of `terminal.output` into a session's sink
— and the overflow that produces `controller_overrun` — is likewise controller-internal and
changes nothing on this wire.

On the browser side, `/api/stream/terminal` additionally accepts attach parameters
(`sessionId`, `previousAttachmentId`, `takeover`), answers an attach with an
`attached{sessionId, attachmentId, shell, idleTimeoutMs, replayTruncated}` frame followed by the
replayed output, and can refuse with `error{code}` values `session_not_found`, `not_owner`,
`session_starting`, `session_ending`, `already_attached`, `superseded`, `slow_client`,
`session_limit`, `closing` and `input_dropped`. See `/api/stream/terminal` in `api/openapi.yaml`
for the browser-facing frame protocol.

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
  |-- heartbeat (heartbeat_interval) -->  |
  |<-- ping (every ping_interval) --------|
  |-- pong ---------------------------->  |  (two consecutive misses close the socket)
  |<-- action.request --------------------|  (e.g. container.restart)
  |-- action.result ------------------->  |
  |                                       |
  |-- docker.event (on Docker event) --> |
  |-- inventory.delta (on removal) ---->  |  (non-removal changes send a kind-scoped
  |-- inventory.snapshot (on change) -->  |   inventory.snapshot instead)
  |                                       |
  |   (network partition — socket read    |
  |    eventually errors, the peer        |
  |    TCP-resets, or two pings go        |
  |    unanswered and the controller      |
  |    closes the socket itself)          |
  |   [controller marks agent offline]    |  (no intermediate "degraded" step: degraded is a
  |                                       |   separate signal — local Docker daemon unreachable
  |                                       |   while the WebSocket is still up, see heartbeat/hello
  |                                       |   above — not connectivity staleness)
  |-- reconnect (backoff) ------------>   |
  |-- hello --------------------------->  |
  |-- inventory.snapshot -------------->  |
```

A close is a handshake: the side that receives a close frame answers it with the same code and
reason before the connection ends. An agent that closes its session with `1000` on shutdown reads
`1000` back, not `1006`; the controller waits at most 5 s for its answer to be written.

A controller that shuts down closes every agent session with `1001` (going away) and the reason
`controller shutting down`, including a session still waiting for its `hello`. The frame is
best effort. It gets at most 1 s to be written and never the last 2 s before the shutdown
deadline, which stay with the session's teardown, and the controller never waits for the agent's
answer. A session forced closed (revoked, superseded, or failing its probe) is dropped without the
frame, even when that happens after the shutdown began. When no frame arrives, the agent sees an
abnormal close and may log `agent transport disconnected` before it reconnects. The agent reads
`1001` as an orderly end: it logs `controller closed the session` at info and reconnects with its
usual backoff, without reporting a transport fault.

### Reconnect policy (agent side)

| Attempt | Wait before retry |
| --- | --- |
| 1 | 1 s |
| 2 | 2 s |
| 3 | 4 s |
| 4 | 8 s |
| 5 | 16 s |
| 6 | 32 s |
| 7+ | 60 s (cap) |

No jitter is applied: the wait doubles from 1 s up to the 60 s cap.

---

## Object schemas (summary)

These are the JSON shapes carried inside `inventory.snapshot` (`upsert` in `inventory.delta` is
reserved and currently unpopulated — see `inventory.delta` above). Field names are camelCase
(`#[serde(rename_all = "camelCase")]`) — there is no snake_case on the wire. They are the
serialisation of what the Docker SDK returns, filtered and normalised. The full type definitions
live in `crates/runhold-protocol/src/wire/messages.rs` (`NodeRecord`) and
`crates/runhold-protocol/src/wire/inventory.rs` (`ContainerRecord`, `ServiceRecord`, and the rest).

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
  "memBytes": 8589934592,
  "collectedAt": "2026-01-02T10:00:02Z",
  "version": 42
}
```

`collectedAt` is required, like every other per-record collection timestamp on the wire
(RFC 3339 UTC). If an agent omits it, the controller falls back to its own receipt time to
populate the row — this is a per-record fallback distinct from the snapshot-level `collectedAt`
above, and it means a node's own freshness guard degrades to the controller's wall clock instead
of the reporting agent's, when this field is missing.

`version` is Swarm's own raft object version (`Meta.Version.Index`) — a clock-independent,
monotonically increasing sequence maintained by the swarm cluster itself, distinct from
`collectedAt`. The controller's upsert guard checks `version` first and only falls back to
`collectedAt` to break a tie on equal `version`; see `upsert_node_rows` in the controller's
`db/repo/nodes.rs`. Every manager-scoped object below (`Service`, and `Task`/`Config`/`Secret` —
omitted here for brevity, see the type definitions) carries the same `version` field for the same
reason.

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
  "collectedAt": "2026-01-02T10:00:02Z",
  "stateKnown": true,
  "exitCode": 0,
  "oomKilled": false,
  "error": ""
}
```

`startedAt`, `finishedAt`, `exitCode`, `oomKilled` and `error` come from the agent's
per-container inspect and mean something only when `stateKnown` is true; the engine's zero time
(`0001-01-01T00:00:00Z`) is sent as `""`. The three exit fields are omitted by an agent that
predates them, and the controller keeps what it has stored rather than reading the silence as a
clean exit.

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
  "version": 42,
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

Within the protocol, forward compatibility is kept by ignoring unknown `type` values and unknown
`payload` fields.

The agent advertises the protocol it speaks in `hello.protocolVersion`. This protocol is version
**1** (`runhold_protocol::wire::PROTOCOL_VERSION`), and there are no feature gates: every agent
speaks version 1, so `ping` and `pong`, `agentlogs.start`, `servicelogs.start`, `isLeader` on a
network-only `inventory.snapshot`, and the Compose capability and declarations always apply. No
route answers `409 agent_unsupported`. The protocol was reset to 1 with no compatibility path for
an agent built before the reset (difference 9): such an agent sends version 5 and is refused, so
every agent re-enrolls (difference 10) and runs the same release as the controller (see
[Upgrading from a Go release](deployment-example.md#upgrading-from-a-go-release)).

### A session starts with a valid hello

After the WebSocket upgrade the controller reads **one** first message, bounded by a 10 s hello
timeout and the frame size limit (`MAX_MESSAGE_BYTES`, 4 MiB). Anything that is not a `hello` at
version 1 is refused:

- no message within 10 s, or the connection closing first;
- another message type first, a `heartbeat` for example;
- a message that does not decode;
- a `hello` at any other version: 0, 2, 5 or any later one.

A refused connection is never registered: an incumbent session for the same agent is neither
evicted nor touched, nothing the refused connection sent is dispatched, and the agent's status does
not change. Only a valid `hello` registers the session, evicts the incumbent, and starts dispatch.

The refusal is a WebSocket close frame with code `1008` (policy violation) and a stable reason
within the close frame's 123-byte limit:

| Refused | Close reason |
| --- | --- |
| A `hello` at another version | `protocol version <N> not supported; controller speaks 1` |
| Anything else | `expected hello` |

For a known agent the reason is written to `agents.last_error` (`lastError` on `GET /api/agents`)
after the refused socket has closed. The write runs under the hub's per-agent write lock, and only
if no session of that agent is live, none was registered after the refused connection started, and
the agent's credential (its token digest, not revoked) is still the one the refused socket
authenticated with. So a valid reconnect, a token rotation or a revocation that wins the race is
never overwritten. The write does not change `status`. A write that lands is announced on the
event stream as an `agent.status_changed` carrying the unchanged status, so an open console
refetches the agent and shows the reason; a skipped write is not announced.

Inside a registered session a later `hello` at version 1 is applied as the first one is, for a
change in Docker availability for example. A later `hello` at any other version is not applied: the
session is closed with the same `1008` frame and reason, its normal teardown runs (the agent goes
`offline`), and then the reason is written to `last_error` under the same rule.

The agent reads the close reason, logs it at `error`, and reconnects on its normal backoff, from
1 s to 60 s ([Reconnect policy](#reconnect-policy-agent-side)), never in a hot loop.

## Related

- [Architecture](architecture.md)
- [Security model](security.md)
- [Data model](data-model.md)
- [Technical decisions](https://github.com/leinardi/runhold/blob/main/docs/features/technical-stack/decisions.md)
