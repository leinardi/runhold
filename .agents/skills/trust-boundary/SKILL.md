---
name: trust-boundary
description: >
  Fail-closed checklist for runhold code that decides who a caller is, what they
  may do, or what the controller believes about a request. Covers config
  validation, CSRF for ambient credentials, trusted-proxy headers, credentials in
  URLs, bounded rate limiters, revocation, public-endpoint limits, WebSocket
  upgrades, and unprivileged images. Use when editing
  crates/runhold-controller/src/{auth,config,clientip,ratelimit,wsticket}/**,
  crates/runhold-controller/src/http/** (the route table, the auth checks and the
  middleware), agent enrollment and tokens, the WebSocket ticket path, the agent's
  config, or any Dockerfile, before writing the change.
---

# Trust Boundary — runhold

A trust boundary is any place where something outside the controller becomes something the
controller believes: a config value becomes a policy, a header becomes an identity, a token becomes
a session, a request body becomes work. Every item below exists because the cheap version of that
translation fails open: it grants more than intended when the input is empty, unknown, hostile, or
simply late. Paths are under `crates/runhold-controller/src/` unless they name another root.

Nothing here is enforced by a linter. The tests named under each item are what enforces it.

How to use it, before writing the change:

1. Walk sections 1–9 and mark each one *applies* or *N/A* for this change.
2. For each item that applies, write the test it names first.
3. Make the change, then run `make verify-rust` (a Dockerfile change: `make image-build-test`
   and `make rust-meta-tests`).
4. Fix and re-run until green; finish with the checklist at the end.

---

## 1. Fail closed on empty or unknown config

A `match` on a config value must deny in every arm it does not mean to grant, never fall through
to the most permissive one, and never treat a default value as "development mode". The workspace
denies `wildcard_enum_match_arm`, so a new mode is a decision at every match.

`http::auth::Authenticator` grants the passthrough admin identity **only** for
`Authenticator::None` (`auth.mode: none`); every other mode checks its own credential. Config
validation refuses an empty or unknown mode before an `Authenticator` is ever built: that is the
first lock, and the closed enum is the second, for the day a new construction path skips
validation.

- [ ] Every new mode-like value is an enum, validated at load, and its matches name every variant.
- [ ] A test asserts the empty value and an unknown value are both refused
      (`config/tests.rs`, and `http/auth/tests.rs` for what each mode admits).

## 2. Validate every enum-like config value

A string in YAML is not an enum. If a value is compared anywhere against a fixed set, validation
must reject everything outside that set at load time, naming the key and the bad value.

See `config/validate.rs` and `config/validate/`: auth mode, reverse-proxy role mapping, audit
sink types, notification event names, severities and channel references are each rejected by
name. Unknown keys are refused too (difference 13).

- [ ] A new enum-like key has a validation clause and a table test covering an unknown value.
- [ ] The error names the key path, so an operator can fix it without reading the code.

## 3. No ambient-credential mutation without a CSRF defence

An ambient credential is one the browser attaches by itself: HTTP Basic (`local_admin`) and a
proxy's session cookie (`reverse_proxy`). Any unsafe method authenticated that way must carry
`X-Runhold-Csrf: 1` (`http::auth::CSRF_HEADER`); a cross-site form post cannot add a custom header
without a preflight the controller never grants. Bearer API tokens are attached explicitly and are
not ambient.

- [ ] A new unsafe route sits behind `require_csrf_header`, which runs after authentication.
- [ ] A new identity source that the browser sends unprompted is added to `is_ambient`.
- [ ] The matrix in `http/auth/tests.rs` (`csrf_covers_every_method_and_source`) gains the new
      combination.

## 4. Trusting a header needs proof of where it came from

`X-Forwarded-For`, `X-Forwarded-User` and friends are attacker-controlled unless the immediate
peer is a proxy configured as trusted. `clientip` resolves a client to the immediate peer, and to
the forwarded address only when the peer is in `server.trusted_proxies`; it is the one place that
reads `X-Forwarded-For`.

- [ ] Any new header-derived fact is read through the trusted-proxy resolver, not from the header.
- [ ] A test proves a spoofed header from an untrusted peer is ignored.

## 5. Long-lived credentials never travel in a URL

A browser cannot set an `Authorization` header on a WebSocket handshake, and the ticket in
`wsticket` is the one narrow exception this creates: the client trades its real credential for a
ticket over an ordinary authenticated request, then spends it once in the upgrade URL. That is only
acceptable because the ticket is all four of these at once:

- single-use, seconds-long, bound to one route and one target, stored as a hash;
- issued over a response marked `Cache-Control: no-store` (`POST /api/stream/tickets`,
  `api/stream.rs`);
- scrubbed out of anything stored or exported (`runhold_protocol::redact::query_ticket`, applied
  by `redact::credentials`);
- carried over TLS in any deployment that is not localhost.

- [ ] No API token, agent token, password or session identifier appears in a path or query string.
- [ ] A new URL-borne secret, if one is ever unavoidable, meets all four properties above and is
      added to `runhold_protocol::redact`.

## 6. Rate limiters are bounded, and key on a client you can prove

An unbounded per-client map is a memory exhaustion bug with extra steps. `ratelimit` is a keyed
token bucket with a maximum number of tracked keys; the enrollment limiter (`ratelimit/enroll.rs`)
and the failed-authentication limiter (`ratelimit/failed_auth.rs`) key on the resolved client (the
immediate peer, or the forwarded address only behind a trusted proxy) and count IPv6 clients per
/64, so one address out of a /64 cannot get a fresh bucket by moving one bit.

- [ ] A new limiter declares burst, refill and a maximum key count.
- [ ] Its key comes from the trusted-proxy resolver, never from a raw header.
- [ ] A test shows an untrusted spoofed header cannot select its own bucket.

## 7. Revocation is coordinated with live sessions

Writing `revoked_at` to a row does nothing to a WebSocket that is already open. The hub's part of
a revocation (`hub/revoke.rs`) runs the caller's commit behind the agent's own write lock
(`Hub::write_lock`) and then fences the session, so a message in flight is dropped, a result
arriving afterwards is not accepted, and a session registering behind the fence is refused. The
handler (`api/agents/revoke.rs`) writes the revocation and its audit row in one transaction: there
is no state in which a credential is withdrawn without a record of who withdrew it.

- [ ] Withdrawing a credential also terminates or fences whatever is already using it.
- [ ] The mutation and its audit row share a transaction (class (a) in `rust-style-guide`'s
      [audit policy](../rust-style-guide/references/audit-policy.md)).
- [ ] A race test drives revoke against an in-flight connect
      (`http/router/tests/agent_revocation.rs`, `hub/revoke/tests.rs`).

## 8. Public endpoints: size limit, strict decode, rate limit

Enrollment (`api/agents.rs`) and ticket issue (`api/stream.rs`) both read their body through
`http::body`, which stops at the route's cap and its deadline, and decode with `http::body::json`,
which refuses an unknown field, and enrollment is rate limited.

- [ ] The body is capped through `http::body` with a named constant (`MAX_ENROLL_BODY_BYTES`).
- [ ] Unknown fields are refused: an unexpected field is a client that disagrees with the contract.
- [ ] An unauthenticated route is rate limited, with the limits above.
- [ ] Failure responses say nothing about why a credential was rejected.

## 8a. A WebSocket upgrade checks `Origin` and caps reads before the first byte

A browser sends its cookies and its ambient credentials with a cross-site WebSocket handshake, and
the same-origin policy does not apply to the upgrade: the server's `Origin` check is the only thing
standing between another site and a socket opened in the operator's name. Every upgrade goes
through `http::upgrade::accept`, which refuses with 403 an `Origin` whose host differs from the
request's `Host` (`authenticate_origin`); no route widens it.

A cap only protects what has not been read yet, so each upgrade passes its read limit to `accept`,
before the first read: the agent hub and the terminal use `wire::MAX_MESSAGE_BYTES`, and a message
over the limit closes the socket with 1009 rather than being buffered.

- [ ] No origin pattern wider than an exact, configured origin.
- [ ] A new upgrade passes its read limit to `accept` as a named constant.
- [ ] A test sends a foreign `Origin` and an over-limit message.
- [ ] Ticket, auth and rate-limit checks run before `accept`, so a refused client never gets a
      socket.

## 9. Least privilege in the images

The controller image runs as `USER 65532:65532` on a `/data` volume whose mount point is created
and chowned at build time (`deployments/docker/controller.Dockerfile`), so a fresh volume inherits
that ownership rather than root's. `meta/tests/dockerfiles.rs` asserts the declaration, with a
negative control, and `scripts/image-test.sh` runs the built image and asserts the process is not
root (`make image-build-test`).

- [ ] No new `USER root`, no new capability, no new bind mount of the host's filesystem.
- [ ] A Dockerfile change that touches the runtime stage is checked with `make image-build-test`.
- [ ] Nothing secret is baked into a layer: build args and `COPY` sources are not a secret store.

---

## Checklist

- [ ] Empty and unknown config values are refused
- [ ] Enum-like config validated at load, by name
- [ ] Ambient-credential mutations require the CSRF header
- [ ] Header-derived facts come from the trusted-proxy resolver
- [ ] No long-lived credential in a URL; a ticket meets all four ticket properties
- [ ] Limiters bounded, keyed on a provable client
- [ ] Revocation fences live sessions; mutation and audit share a transaction
- [ ] Public endpoints: size limit, strict decode, rate limit, opaque failures
- [ ] WebSocket upgrades keep the `Origin` check and cap reads before the first byte
- [ ] A new or moved route is in the right group and in `api/openapi.yaml` (`api-contract`)
- [ ] Images stay unprivileged and carry no secrets
