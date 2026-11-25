# Security

[Feature index](README.md) / Security

## 5. Security Model

### 5.1 Docker Socket Is Highly Privileged

Any component with access to the Docker socket should be treated as highly privileged. In many
practical deployments, Docker socket access is equivalent to host-root-level power.

Security expectations:

- Agents must not expose unauthenticated APIs.
- Agents must not be reachable from untrusted networks.
- Browser clients must not talk directly to agents.
- The controller should mediate all actions.
- Mutating actions must be audited.
- Terminal sessions must be explicitly treated as privileged.

> **Rust implementation (from the cutover):** the Rust code's dependency and code rules are checked
> by the build's lint and dependency gates. The dependency gates (cargo-deny, or the `meta`
> crate-graph test as its fallback) ban, in each shipped binary's dependency graph, the crates it
> must not link: the controller never links the Docker SDK, and the agent never links SQLite, the
> axum HTTP server, reqwest or the mail client (its enrollment uses a plain hyper client). clippy
> bans, in the product crates, wall-clock reads outside the injected clock, filesystem writes (the
> agent's state file excepted) and spawning processes (the agent's Compose CLI excepted), and, in
> the Docker crate, the SDK's mutating calls, each allowed only in one reviewed operation. The port
> record's [lint boundary](../rust-port.md#lint-boundary) lists the rules and their checks.

### 5.2 Authentication

Recommended options:

- Reverse proxy authentication.
- OIDC.
- Local admin user as a bootstrap/simple mode.
- API tokens for automation. This mode is API-only for the first release: a browser cannot present
  a bearer token, so the console cannot be used in it (see
  [Configuration §13.1.1](configuration.md#1311-authentication-mode-authmode)).

OIDC should be supported as the preferred multi-user authentication integration after the
bootstrap/simple mode.

Authentication fails closed. `auth.mode` has no default: an empty or unknown mode is a startup
error, and the router grants the anonymous admin identity only for the explicit `none` mode —
any other value it does not recognise denies every request. `none` exists for local development
and logs a startup warning; it must never be used on a controller reachable by others. See
[Configuration §13.1.1](configuration.md#1311-authentication-mode-authmode).

> **Rust implementation (from the cutover):** an ambiguous `auth.api_tokens` table also fails
> closed. Two entries with one `name`, or one token file read under two roles, stop the
> controller at startup with an error naming both entries, never the token. The file is compared
> by its path at load and by the file itself (device and inode) when the tokens are read, so a
> symlink or a hard link to one file is refused too. Each token file is read once, at startup, and
> that read is what the router compares against (difference 39; see
> [Configuration §13.1.1](configuration.md#1311-authentication-mode-authmode)).

Proxy trust: a forwarded header (`X-Forwarded-For`, and the `reverse_proxy` user header) is believed
only when the immediate peer is inside `server.trusted_proxies`; `reverse_proxy` mode refuses to
start without that list. **Direct-reachability bypass:** the check is on the network peer, so it
protects only against clients outside the trusted networks. A process that can reach the
controller's port directly from an address inside a trusted CIDR — another container on a broad
overlay subnet, a host on the same LAN range — can write the user header itself and authenticate as
anyone. Trust only the proxies' own addresses, and make the proxy the controller's only network
path (publish no port, attach the controller only to a network it shares with the proxy).
A user header from a peer outside the list is ignored and logged as a Warn naming the peer and the
header (never the user), at most once a minute per peer — `localhost` arriving over `::1` is the
usual cause. The header must arrive from a trusted proxy exactly once, with one value: a repeated
header, or a value containing a comma (two headers merged into one), fails closed with a 401 and
the same rate-limited Warn naming the peer and the header, never the values. A proxy that appends
to the client's header instead of replacing it would otherwise let the client choose which of the
values is read.

Failed authentication: every 401 the auth middleware answers in `local_admin` and `api_tokens`
modes carries a `WWW-Authenticate` challenge (`Basic realm="runhold"`; `Bearer realm="runhold"`,
with `error="invalid_token"` when a token matched nothing), so a browser prompts again after a
typo. A ticket-authenticated WebSocket upgrade (`/api/stream/events`, the terminal stream) is not
answered by that middleware: a refused ticket is a 401 without a challenge in every mode, because
a browser cannot answer one on an upgrade and the remedy is a fresh ticket.
The `Bearer` scheme name is matched case-insensitively wherever a bearer token is read — API
tokens, the enrollment bootstrap token and the agent's connect credential — as RFC 9110 requires
of every auth scheme, and the token is trimmed of surrounding whitespace.
Failed attempts are throttled per client — the same client key as enrollment: the immediate peer,
or the forwarded client behind a trusted proxy, IPv6 per /64 — with a budget of ten failures, then
one every six seconds. The budget is reserved before the credential is compared, so concurrent
guesses from one client cannot all slip through while it still looks unspent; a success gives the
reservation back. A process-wide bound of four concurrent bcrypt comparisons caps what a guesser
spraying source addresses can burn. A request refused by either is answered 429 `rate_limited`
with `Retry-After`, and its credential is not compared. `local_admin` remembers the password bcrypt
last accepted as an HMAC under a key drawn at startup (never the password itself), for the life of
the process, so the console's polling costs no bcrypt and never touches the limiter. The entry
answers only for the clients that proved the password through bcrypt (up to 16): matching it is
cheap, and an entry that answered anyone would let a throttled guesser keep trying at full speed,
its wrong guesses refused and the right one let in. **That protection stops at the client key.** A
guesser who shares the operator's key — the same NAT, the same IPv6 /64, or every client at once
behind a proxy that is not in `server.trusted_proxies` — gets exactly that fast oracle once the
operator has logged in: past its budget a wrong guess is refused without a comparison and the
right one is served from the cache. Put the proxy in front of `local_admin` in
`server.trusted_proxies`, so each client behind it has a key of its own, and do not expose
`local_admin` where untrusted clients share an address with the operator. Concurrent requests from
one client carrying the same unverified password share one admission and one comparison, so the
console's first page load costs one bcrypt and one reservation, not a dozen. Each failure is logged
as a Warn with the mode, client, method, path and a reason (`bad_password`,
`unknown_token`, `throttled`, `busy`) — never the username, password or token — at most three
lines, then one a minute, per client.

Credentials in URLs: **long-lived credentials never appear in URLs** — no REST route accepts
an API token or any other credential in the query string. Browsers cannot set an `Authorization`
header on a WebSocket handshake, so the two WebSocket routes (`/api/stream/events`,
`/api/stream/terminal`) are the one narrow exception, and they take only an ephemeral ticket: the
client trades its normal credential for one with `POST /api/stream/tickets`, then passes it once as
`?ticket=` on the upgrade. A ticket lives about 30 seconds, works for one upgrade only, only on the
route and (for the terminal) the container or session it was issued for, and runs the upgrade as the
identity that requested it, with the same role checks as any other request. It is held in memory as
a hash and does not survive a controller restart.

That is a narrow exception, not a free one. **A ticket is still a secret in a URL until it is
consumed**, and a reverse proxy or load balancer in front of the controller can write the upgrade
URL to its access log before the controller ever sees the request; a ticket that is logged and not
yet redeemed can be replayed by whoever reads that log within its lifetime. Therefore:

- **Require TLS** between the browser and the proxy, and between the proxy and the controller when
  they are on different hosts, so the URL is not visible on the wire.
- **Redact the query string upstream**: configure the proxy's access log to drop the query string on
  `/api/stream/*`, or to mask the `ticket` parameter.
- The controller scrubs `ticket=` values from everything it logs, stores or exports.

CSRF: `local_admin` (HTTP Basic) and `reverse_proxy` (often a cookie-backed proxy session) are
ambient credentials — the browser attaches them to a cross-site form post on its own, and several
mutating endpoints take no body at all. Every unsafe method (anything but GET, HEAD, OPTIONS,
TRACE) authenticated by one of them must carry the header `X-Runhold-CSRF: 1`, which a cross-site
form cannot set and a cross-origin script cannot send without a CORS preflight the controller never
grants; otherwise it is refused with 403 `csrf_header_required`. The log-stream lifecycle routes
are covered like any other. Bearer API tokens, mode `none` and the agent enroll/connect endpoints
are exempt. The web UI sends the header on every request.

Recommended OIDC configuration shape (canonical schema is in [Configuration and Security —
Authentication Config
Mechanics](technical-stack/configuration-security.md#authentication-config-mechanics)):

```yaml
auth:
  mode: oidc
  local_admin:
    enabled: true          # fallback only when explicitly configured
    password_file: /run/secrets/runhold_admin_password
  oidc:
    enabled: true
    issuer: https://auth.example.com/realms/homelab
    client_id: runhold
    client_secret_file: /run/secrets/runhold_oidc_client_secret
    role_claim: groups
    admin_groups: ["runhold-admins"]
    viewer_groups: ["runhold-viewers"]
```

OIDC requirements:

- Validate issuer, audience, expiry, and signature.
- Support standard authorization code flow.
- Support logout where practical.
- Allow local admin fallback only when explicitly configured.
- Never log tokens, ID token claims containing sensitive data, or client secrets.

### 5.3 Authorization

Runhold uses a **2-role model: `viewer` and `admin`.**

| Permission | viewer | admin |
| --- | --- | --- |
| View inventory | ✓ | ✓ |
| View logs | ✓ | ✓ |
| View audit log | ✓ | ✓ |
| View maintenance run reports | ✓ | ✓ |
| Restart containers/services |  | ✓ |
| Remove containers/services |  | ✓ |
| Open terminal |  | ✓ |
| Run digest refresh |  | ✓ |
| Run prune |  | ✓ |
| Trigger maintenance jobs |  | ✓ |
| Configure notifications |  | ✓ |
| View settings |  | ✓ |

OIDC claims or local admin configuration maps users to these roles. API tokens carry a role at
issuance; they are for automation only, since the console has no way to sign in with one.

How each mode assigns a role:

- `reverse_proxy`: `auth.reverse_proxy.role_map` maps actors to roles. An authenticated user the
  map does not name is a `viewer`, not refused; keep untrusted users out at the proxy.
- `local_admin`: a single identity, `admin`. Only the password is checked; the Basic username is
  ignored, and every login is recorded with the actor `admin`.

"View settings" covers every Settings section that reads the controller's configuration or acts on
it — authentication, RBAC, agents, registries, notifications, maintenance, terminal policy and audit
— and `GET /api/server/info`, which answers a viewer 403. Appearance is the exception: it is a
personal preference stored in the browser, not controller configuration, so a viewer's Settings
shows that section alone. A link that would take a viewer to an admin section (an agent with no
node, the inventory strip's Agents tile) points to the node page or to no page instead.

The Prometheus metrics endpoint (§7.8 of [Metrics](observability/metrics.md)) sits outside this
role model entirely: it is not mounted under `/api` and carries no auth check of its own — when an
operator enables it, anyone who can reach the configured path can scrape it. It is disabled by
default; enabling it is an explicit opt-in that the operator is expected to pair with network
placement (private interface, reverse-proxy allowlist) rather than a viewer/admin check.

Sensitive areas that always require `admin`:

- Terminal sessions — opening one, listing the live ones, and ending one.
- Remove actions.
- Any operation that mutates runtime state.

A terminal session additionally has an **owner**: the identity that started it, as
`(identity source, actor)`. Only the owner may attach to a running session, while any admin may see
it in Settings → Terminal policy and end it. The caveat is local-admin auth: every local-admin
login is the same identity `(local_admin, admin)`, so ownership does not separate two humans there.
API-token and reverse-proxy identities do. See
[Terminal — current behaviour](observability/terminal.md#current-behaviour).

### 5.4 Agent Authentication

Controller-agent communication should be authenticated.

Recommended:

- mTLS where practical.
- Agent tokens for simpler setups.
- Optional certificate pinning.
- Explicit agent enrollment.
- Explicit revocation: an admin can withdraw an agent's token at any time
  (`POST /api/agents/{agentId}/revoke`, audited as `agent.revoke`). Revocation ends the live
  session and fences it, so nothing that agent already sent is acted on afterwards, and no later
  upgrade is accepted. It is also the only way to free a hostname for re-enrollment — see
  [wire-protocol.md](wire-protocol.md#revocation).

> **Rust implementation (from the cutover):** the persistent agent token is 256 random bits, stored
> as its SHA-256 hex digest and compared in constant time, rather than a bcrypt hash of a UUID. A
> token issued by the Go controller does not verify, and an agent enrolls again only once its stored
> token is removed (difference 10; [wire protocol § Enrollment](wire-protocol.md#enrollment)).

### 5.5 Network Exposure

Runhold should be documented as an internal administrative tool.

Default recommendation:

- Do not expose to WAN.
- Place behind an internal reverse proxy.
- Restrict to trusted admin networks or VPN users.
- Keep agents reachable only by the controller or connected outbound to the controller.

Response headers: every response carries `X-Content-Type-Options: nosniff`,
`Referrer-Policy: same-origin` and `X-Frame-Options: DENY`. The console's HTML adds a Content
Security Policy — `default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline';
img-src 'self' data:; font-src 'self'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none';
form-action 'self'; object-src 'none'` — so the console loads nothing from another origin and runs
no inline script; inline styles stay allowed because Vue's style bindings and the terminal write
them. Every `/api` answer is `Cache-Control: no-store`; the hashed files under `/assets/` are
`public, max-age=31536000, immutable`, and the HTML naming them is `no-cache`. A directory path
serves the console rather than a listing of the build.

> **Rust implementation (from the cutover):** a malformed request is answered by hyper: `400` for a
> bad request line or header, and `431` for a request head (request line and headers together) over
> 16 KiB or with more than 100 headers, where Go allowed net/http's 1 MiB of headers; a URI too long
> also reads `431`, since it cannot pass the head limit to reach hyper's `414`. The controller keeps
> Go's 5 s header-read limit, which also bounds an idle keep-alive connection's wait for its next
> request, where Go allowed 2 min. Go's 30 s whole-request read becomes the 5 s head limit plus a
> 30 s deadline on each body a route reads; a route that does not read its body never waits for it.
> Go's 30 s write deadline bounds a whole response; the Rust server's 30 s limit is a write stall,
> closing a connection only when no byte has left for 30 s, so a slow but steady response, such as
> a large Activity export, is no longer cut. No status code changes (difference 7 of the [port
> record](../rust-port.md#findings-during-the-port)).
>
> Response header names are written in lower case, as HTTP/1.1 allows; a handler panic still
> answers `500` with no body, with Rust's panic output on stderr; and a request still running when
> shutdown's HTTP budget ends is cut there, before the agent sessions and the database close
> (differences 22 and 23).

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
- Outcome: what the operation actually did, structured so the console can render it as a localized
  phrase.

The outcome carries no free text. It is a closed union of enums, counts, bytes, digests and
hostnames, every value of it drawn from a vocabulary this codebase names, and anything else is
rejected on read rather than displayed — so there is nothing in it to redact. Two fields are
forbidden by construction because they are prose that can quote a registry URL or a credential: a
Compose refusal's agent-built `detail`, and the engine's own registry failure text. The terminal
arm in particular carries only *whether* a command other than the configured default shells was
asked for: never the command itself, and never a shell name.

Terminal sessions record `terminal.start` (acceptance, before the start is dispatched),
`terminal.attach`, `terminal.detach`, `terminal.end_requested` (the admin who asked, who need not
be the owner) and `terminal.end` (the reason, whether the agent confirmed the stop, and what
became of the process). Each names the container by its ID and its name. None of them carry PTY
input or output — the replay buffer is memory-only and never reaches an audit record, a log line
or a sink.

### 5.7 External Audit Sinks

Audit events should be exportable to external systems because Docker socket access is highly
privileged.

Recommended sinks:

- Webhook.
- Syslog.

Example:

```yaml
audit:
  sinks:
    - type: webhook
      url: https://example.local/audit
      token_file: /run/secrets/runhold_audit_webhook_token
    - type: syslog
      address: udp://syslog.local:514
```

Requirements:

- Failed sink delivery must not block the original runtime operation.
- Delivery failures should be visible in health/status pages.
- Secrets and terminal contents must never be exported.
- Exported events should include operation IDs so external logs can be correlated with Runhold UI
  history.

**Delivery semantics (as implemented):** best-effort, at-most-once. Each event gets a single
delivery attempt through a bounded per-sink queue; there is no retry, no outbox, and no replay —
a delivery failure or a full queue drops the event (counted in the `/readyz` `auditSinks` status,
never retried). This satisfies "must not block the runtime operation" but is not a
compliance-grade export guarantee: an operator whose compliance posture requires audit events to
reliably reach an external system should treat these sinks as a live-visibility aid, not a system
of record — the local `audit_events` table remains the durable one.

> **Rust port.** The Rust controller's `/readyz` `lastError` keeps Go's prefix but carries the
> Rust HTTP client's or runtime's error after it, `lastAttempt` is in UTC, and at shutdown a
> delivery still in flight is interrupted 100 ms before the drain deadline (difference 25). The
> notification channels' failures in the notifier's warn log follow the same rule: Go's prefixes
> and timeout texts, then the Rust HTTP or SMTP client's wording for a connection or TLS failure,
> and the operating system's for a secret file that cannot be read.

## Related

- [Runtime actions](runtime-actions.md)
- [Terminal access](observability/terminal.md)
- [External audit sinks](#57-external-audit-sinks)
