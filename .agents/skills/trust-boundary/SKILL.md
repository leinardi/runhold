---
name: trust-boundary
description: >
  Fail-closed checklist for runhold code that decides who a caller is, what they
  may do, or what the controller believes about a request. Covers config
  validation, CSRF for ambient credentials, trusted-proxy headers, credentials in
  URLs, bounded rate limiters, revocation, public-endpoint limits, spec/route
  parity, and unprivileged images. Use when editing internal/auth/**,
  internal/config/**, internal/server/router.go and its middleware, agent
  enrollment and tokens, the WebSocket ticket path, or any Dockerfile, before
  writing the change.
---

# Trust Boundary — runhold

A trust boundary is any place where something outside the controller becomes something the
controller believes: a config value becomes a policy, a header becomes an identity, a token becomes
a session, a request body becomes work. Every item below exists because the cheap version of that
translation fails open — it grants more than intended when the input is empty, unknown, hostile, or
simply late.

Nothing here is enforced by a linter. The tests named under each item are what enforces it.

How to use it, before writing the change:

1. Walk sections 1–10 and mark each one *applies* or *N/A* for this change.
2. For each item that applies, write the test it names first.
3. Make the change, then run `make verify-go` (a Dockerfile change: `make go-test-image`).
4. Fix and re-run until green; finish with the checklist at the end.

---

## 1. Fail closed on empty or unknown config

A `switch` on a config value must have a default that denies, not one that falls through to the
most permissive branch — and never a zero value that means "development mode".

`buildAuthMiddleware` (`internal/server/router.go`) grants the passthrough admin identity **only**
for `AuthModeNone`; an empty or unknown mode denies every request. Config validation refuses both
already, so that branch is unreachable in practice — which is exactly why it must stay: it is the
second lock, for the day a new construction path skips validation.

- [ ] Every new mode-like switch denies in its default branch.
- [ ] A test asserts the empty value and an unknown value both deny
      (`internal/server/auth_middleware_test.go`).

## 2. Validate every enum-like config value

A string in YAML is not an enum. If a value is compared anywhere against a fixed set, `Validate`
must reject everything outside that set at load time, naming the key and the bad value.

See `internal/config/validate.go`: auth mode, reverse-proxy role mapping, audit sink types,
notification event names, severities and channel references are each rejected by name.

- [ ] New enum-like key has a `validate*` clause and a table test covering an unknown value.
- [ ] The error names the key path, so an operator can fix it without reading Go.

## 3. No ambient-credential mutation without a CSRF defence

An ambient credential is one the browser attaches by itself: HTTP Basic (`local_admin`) and a
proxy's session cookie (`reverse_proxy`). Any unsafe method authenticated that way must carry
`X-Runhold-CSRF: 1` (`internal/server/csrf.go`); a cross-site form post cannot add a custom header
without a preflight the controller never grants. Bearer API tokens are attached explicitly and are
not ambient.

- [ ] New unsafe route sits behind `requireCSRFHeader`, which runs after the auth middleware.
- [ ] New identity source that the browser sends unprompted is added to `ambientIdentitySources`.
- [ ] The matrix in `internal/server/csrf_test.go` gains the new combination.

## 4. Trusting a header needs proof of where it came from

`X-Forwarded-For`, `X-Forwarded-User` and friends are attacker-controlled unless the immediate peer
is a proxy configured as trusted. `internal/clientip` resolves a client to the immediate peer, and
to the forwarded address only when the peer is in `server.trusted_proxies`.

- [ ] Any new header-derived fact is read through the trusted-proxy resolver, not from the header.
- [ ] A test proves a spoofed header from an untrusted peer is ignored.

## 5. Long-lived credentials never travel in a URL

A browser cannot set an `Authorization` header on a WebSocket handshake, and the ticket in
`internal/wsticket` is the one narrow exception this creates: the client trades its real credential
for a ticket over an ordinary authenticated request, then spends it once in the upgrade URL. That
is only acceptable because the ticket is all four of these at once:

- single-use, seconds-long, bound to one route and one target, stored as a hash;
- issued over a response marked `Cache-Control: no-store` (`internal/api/stream/tickets.go`);
- scrubbed out of anything stored or exported (`redact.QueryTicket`, applied by
  `redact.Credentials`);
- carried over TLS in any deployment that is not localhost.

- [ ] No API token, agent token, password or session identifier appears in a path or query string.
- [ ] A new URL-borne secret, if one is ever unavoidable, meets all four properties above and is
      added to `internal/redact`.

## 6. Rate limiters are bounded, and key on a client you can prove

An unbounded per-client map is a memory exhaustion bug with extra steps. `internal/ratelimit` is a
token bucket with a maximum number of tracked keys; `enrollLimiter`
(`internal/server/enroll_limiter.go`) keys on the resolved client — the immediate peer, or the
forwarded address only behind a trusted proxy — and counts IPv6 clients per /64, so one address out
of a /64 cannot get a fresh bucket by moving one bit.

- [ ] New limiter declares burst, refill and a maximum key count.
- [ ] Its key comes from the trusted-proxy resolver, never from a raw header.
- [ ] A test shows an untrusted spoofed header cannot select its own bucket.

## 7. Revocation is coordinated with live sessions

Writing `revoked_at` to a row does nothing to a WebSocket that is already open. `Hub.RevokeAgent`
(`internal/transport/hub/revoke.go`) runs the commit behind the agent's own write lock and fences
the session, so a message in flight is dropped, a result arriving afterwards is not accepted, and a
session registering behind the fence is refused. The handler
(`internal/api/agents/revoke.go`) writes the revocation and its audit row in one transaction: there
is no state in which a credential is withdrawn without a record of who withdrew it.

- [ ] Withdrawing a credential also terminates or fences whatever is already using it.
- [ ] The mutation and its audit row share a transaction.
- [ ] A race test drives revoke against an in-flight connect
      (`internal/server/agent_revocation_test.go`, `internal/transport/hub/revoke_test.go`).

## 8. Public endpoints: size limit, strict decode, rate limit

Enrollment (`internal/api/agents/handler.go`) and ticket issue (`internal/api/stream/tickets.go`)
both wrap the body in `http.MaxBytesReader` and decode with `DisallowUnknownFields`, and enrollment
is rate limited.

- [ ] Body capped by `http.MaxBytesReader` with a named constant.
- [ ] `DisallowUnknownFields` — an unexpected field is a client that disagrees with the contract.
- [ ] Unauthenticated route is rate limited, with the limits above.
- [ ] Failure responses say nothing about why a credential was rejected.

## 8a. A WebSocket upgrade checks `Origin` and caps reads before the first byte

A browser sends its cookies and its ambient credentials with a cross-site WebSocket handshake, and
the same-origin policy does not apply to the upgrade: the server's `Origin` check is the only thing
standing between another site and a socket opened in the operator's name. `coder/websocket`'s
`websocket.Accept` rejects an `Origin` whose host differs from the request's `Host` unless
`AcceptOptions` widens it, and every upgrade here keeps that default
(`internal/api/stream/handler.go`, `internal/api/terminal/handler.go`,
`internal/transport/hub/session.go`).

A cap only protects what has not been read yet, so each is set before the first read: the agent
hub and the terminal call `conn.SetReadLimit(wire.MaxMessageBytes)` straight after `Accept`, and
the browser event stream relies on the library's 32 KiB default read limit. A message over the
limit closes the connection rather than being buffered.

- [ ] No `InsecureSkipVerify: true` and no `OriginPatterns` wider than an exact, configured origin.
- [ ] A new upgrade sets its read limit right after `Accept`, before the first `Read`, with a named
      constant (or says in a comment why the library default is the right cap).
- [ ] A test sends a foreign `Origin` and an over-limit message.
- [ ] Ticket, auth and rate-limit checks run before `Accept`, so a refused client never gets a
      socket.

## 9. The spec and the implementation say the same thing

A route that exists only in code cannot be reviewed against the contract, and one that exists only
in the spec is a promise nothing keeps. `internal/server/openapi_route_test.go` fails on either
mismatch, and `openapi_response_test.go` validates live responses against the schemas. A security
change that adds, moves or renames a route updates `api/openapi.yaml` in the same commit — see the
`api-contract` skill.

- [ ] Route registered in the right auth group (public / protected / admin) in
      `internal/server/router.go`.
- [ ] `api/openapi.yaml` updated, `make api-types` run.

## 10. Least privilege in the images

The controller image runs as `USER 65532:65532` on a `/data` volume whose mount point is created
and chowned at build time (`deployments/docker/controller.Dockerfile`), so a fresh volume inherits
that ownership rather than root's. `test/dockerfiles` asserts the declaration; `test/image` runs the
built image and asserts the process is not root (`make go-test-image`).

- [ ] No new `USER root`, no new capability, no new bind mount of the host's filesystem.
- [ ] A Dockerfile change that touches the runtime stage is checked with `make go-test-image`.
- [ ] Nothing secret is baked into a layer: build args and `COPY` sources are not a secret store.

---

## Two rules that outrank convenience

- **Never log, store or export a secret value**: registry credentials, tokens, terminal session
  contents. Free text from outside the controller goes through `redact.Credentials` before it is
  stored or exported.
- **Every mutating action produces an audit event**, in the same transaction as the mutation where
  one exists. See the `mutating-action` skill.

## Checklist

- [ ] Empty and unknown config values deny
- [ ] Enum-like config validated at load, by name
- [ ] Ambient-credential mutations require the CSRF header
- [ ] Header-derived facts come from the trusted-proxy resolver
- [ ] No long-lived credential in a URL; a ticket meets all four ticket properties
- [ ] Limiters bounded, keyed on a provable client
- [ ] Revocation fences live sessions; mutation and audit share a transaction
- [ ] Public endpoints: size limit, strict decode, rate limit, opaque failures
- [ ] WebSocket upgrades keep the `Origin` check and cap reads before the first byte
- [ ] Spec and routes agree; `make api-types` run
- [ ] Images stay unprivileged and carry no secrets
