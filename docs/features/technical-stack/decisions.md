# Technical Decisions

[Feature index](../README.md) / [Technical Stack](README.md) / Technical Decisions

## Stack Decisions to Avoid

- Full Nuxt application, Nuxt routing, SSR, or frontend-server behavior.
- Next.js or React rewrite unless Vue becomes a blocker.
- GraphQL.
- Heavy ORM.
- Generic scripting engine.
- Browser-to-agent direct access.
- UI-based deployment authoring.
- UI-based Compose editing.
- UI-based service scaling.
- Recording terminal contents by default.

## Locked Technical Decisions

Decided before v0.1 implementation starts.

### 1. Controller public API — REST + OpenAPI 3 via `go-chi/chi`

Plain HTTP + JSON. Contract: `api/openapi.yaml`. Frontend consumes via TanStack Query
(`fetch`). Real-time updates via a separate WebSocket layer (`/api/stream/events`).
ConnectRPC and protobuf are not used.

**Not chosen:** ConnectRPC + Buf (adds codegen toolchain; less browser-friendly for ad-hoc
use; overkill when REST + WS is sufficient for the v0.1 scope).

> **Rust implementation (from the cutover):** axum 0.8 on rust-common's `service_kit::http::serve`
> replaces chi. The route table is the single source for both the axum router and the test that
> compares the routes with `api/openapi.yaml`'s paths and methods. The OpenAPI spec stays
> hand-written, in OpenAPI 3.1. "Not chosen" is unchanged.

### 2. SQLite migration tool — `pressly/goose`

Plain `.sql` up/down files embedded via `embed.FS`; goose runs at controller startup.
No external CLI binary required in production images.

**Not chosen:** `ariga/atlas` (richer planning/diffing, but external binary needed; heavier
for SQLite-only v0.1 scope).

> **Rust implementation (from the cutover):** `sqlx::migrate!` with the `.sql` files embedded in the
> binary, applied at startup; no external CLI. The goose history is squashed into **one baseline**
> migration, and a database migrated by the Go controller is refused at startup (see
> [§15](#15-single-migration-baseline-rust-port)). goose has no Rust port; atlas stays not chosen
> for the reason above.

### 3. Default agent connectivity direction — Reverse (agent dials controller)

Agent initiates an outbound WebSocket connection to the controller (`/api/agents/connect`).
No inbound listener on Docker nodes. Works across NAT without additional firewall rules.
Direct mode (controller dials agent) is a future option but is not the v0.1 default.

### 4. Default agent transport authentication — Agent tokens

Bootstrap token (issued by operator, set in agent config) is exchanged at enrollment for a
persistent agent token. The persistent token is stored hash-at-rest in the `agents` table and
sent as a bearer token on every WebSocket connection. Token rotation supported via API.

**Not chosen for v0.1:** mTLS (requires controller mini-CA, cert issuance, rotation UX).
Reconsidered at v0.8.

### 5. Query layer — `sqlc`

Type-safe Go code generated from `.sql` query files. No raw SQL strings in business logic,
consistent with the AGENTS.md constraint. `sqlc.yaml` config at repo root.

**Not chosen:** `sqlx` (less type-safe, requires manual scanning); heavy ORM (excluded by
policy).

> **Rust implementation (from the cutover):** sqlx's `query!` and `query_as!` macros, checked at
> compile time against the migrated schema through the committed `.sqlx/` offline cache, which a
> hook regenerates from that schema and nobody hand-edits. `QueryBuilder` is used only for the audit
> filter. No raw SQL strings in business logic, as before.
>
> This **reverses** "Not chosen: `sqlx`". That reason (less type-safe, manual scanning) held for
> Go's sqlx. Rust's sqlx macros type-check each query against the schema and map rows into structs,
> which is what sqlc gave, and sqlc has no Rust target. No ORM, as before.

### 6. Logging — `internal/logger` package (slog wrapper)

Ported from the sibling project `swarm-device-access/internal/logger/`. API:

- `logger.L()` — returns the global `*slog.Logger` (safe atomic pointer, zero-value default).
- `logger.Configure(format, level string, includeTime bool)` — builds and installs the handler.
  Supports `"json"` (prod), `"text"` (slog default), `"plain"` (human-friendly key=value).

No third-party logging library dependency; built on `log/slog` (stdlib).

> **Rust implementation (from the cutover):** rust-common's `tracing-setup`: tracing-subscriber's
> text lines or flat JSON, with UTC timestamps. Messages, fields and levels are kept. The redacting
> writer and the agent's log ring become tracing layers. The `plain` format, Go's default, is
> dropped: `text` becomes the default, and `log.format: plain` is a config problem.

### 7. Config — `knadh/koanf`

Modular config loader supporting: YAML file → environment variable overrides → Docker secrets
file provider. Struct tags for binding. Consistent with `configuration.md` requirements.

**Not chosen:** `spf13/viper` (larger, less modular, mixed community maintenance signal).

> **Rust implementation (from the cutover):** rust-common's `config-layer` with serde: the YAML
> file, then `RUNHOLD_`-prefixed environment variables with `__` as the section separator and map
> keys kept in their case (`RUNHOLD_AUTH__REVERSE_PROXY__ROLE_MAP__Alice`), then `*_file` secrets.
> Every config problem is collected and reported together with its config path and its source:
>
> - a YAML problem adds the file and the line:col of its span;
> - an environment problem names the variable;
> - a `*_file` problem names the key and the file path, never the file's content;
> - a missing required setting names its required config path.
>
> No line:col is invented where no span exists. Unknown keys and unknown `RUNHOLD_*` variables are
> config problems, and startup fails closed (Go dropped them silently). YAML scalars are typed as
> written, with the conversions Go's loader made kept or refused case by case as `configuration.md`
> §13.1 lists them (difference 14). Two kinds of `RUNHOLD_*` variable are not config and stay
> allowed: a variable that a `*_env` key of the loaded config names (a registry credential, for
> example `password_env: RUNHOLD_GHCR_TOKEN`, where the operator picks the name), and a fixed list
> of known non-config variables (`RUNHOLD_DEBUG_ENDPOINTS`, the test-only debug gate).

### 8. Registry client (v0.2) — `google/go-containerregistry`

Used for image manifest/digest inspection against Docker Hub, GHCR, and OCI registries.
Decision locked now to avoid re-evaluating at v0.2 implementation time.

**Not chosen:** `oras-go` (OCI-push focused; better for artifact push, not pull-only digest
inspection).

> **Rust implementation (from the cutover):** `oci-client` (rustls on ring) behind Runhold's own
> throttle, per-host 429 backoff and error classes. Fixed fallback: if `oci-client` cannot surface
> the HTTP status or `Retry-After`, or cannot cap a body's size, Runhold's own registry client on
> `reqwest` replaces it. go-containerregistry has no Rust port.

### 9. Frontend component system — `shadcn-vue` + Reka UI

Production Vue UI uses shadcn-vue components generated under `web/src/components/ui/`, backed by
Reka UI primitives and Tailwind classes. Runhold semantic tokens remain the source of truth and are
mapped to shadcn-vue CSS variables in `web/src/styles/tokens.css`.

Supporting frontend decisions:

- Toasts use `vue-sonner` and are mounted once at the app root.
- Icons use `lucide-vue-next`.
- Generated primitives stay generic; Runhold components own product behavior, copy, API wiring,
  disabled reasons, and audit-sensitive flows.

**Not chosen:** full Nuxt application, Nuxt routing, SSR, GraphQL, or frontend-server behavior.

### 10. Audit action naming — dotted `<domain>.<verb>` (v0.3)

Every mutating action's audit `Action` field uses a dotted `<domain>.<verb>` name (e.g.
`service.restart`, `service.image_digest_refresh`, `terminal.start`, `terminal.end`), matching the
convention already used across `internal/dispatcher` and `internal/terminal`. Locked at v0.3 when
terminal sessions became the first non-dispatcher writer of audit events, so future writers do not
invent a different naming scheme.

Terminal audit records — `terminal.start`, `terminal.attach`, `terminal.detach`,
`terminal.end_requested`, `terminal.end` — carry only session metadata (session ID, agent ID, shell
or command, attach flags, detach or end reason, duration, exit code) — never PTY input/output —
consistent with "Recording terminal contents by default" in Stack Decisions to Avoid.

`terminal.start` records the controller **accepting** a session, written before the start is
dispatched to the agent, so a start the node then refuses still names who asked for it. The five
records split by who is waiting on them: user-driven ones (`terminal.start`, `terminal.attach`,
`terminal.end_requested`) are written synchronously and fail closed before the state change becomes
final, while automatic ones (`terminal.detach`, `terminal.end`) go through a bounded retrying
worker that never blocks the session actor, drops nothing, and is drained at shutdown.

### 11. Terminal reconnect model — controller-side session actor with replay (v0.8)

A terminal session is owned by the controller, not by a browser socket. One session actor goroutine
per session owns every state transition (`starting` → `attached` ⇄ `detached` → `ending`), holds a
256 KiB in-memory ring of recent output, and admits exactly one attachment at a time. Closing the
browser socket detaches; the exec on the node keeps running until Runhold stops managing the
session — an operator ending it, the idle or lifetime bound expiring, the agent going away, or the
controller shutting down — at which point the agent is asked to detach and what happens to the
process itself is Docker's business, not Runhold's.

- **Fencing over auto-takeover**: an attach that names the live attachment as
  `previousAttachmentId` is the same client reconnecting; anything else needs an explicit
  `takeover=true`. The session remembers the last aborted attachment and why, so a retry gets the
  reason rather than an attachment — which is what makes takeover loops impossible.
- **Replay is memory-only**: the ring is never persisted, logged, audited, exported or published,
  and leaves the controller only through an authenticated owner attachment.
- **No durable session table**: live sessions exist only in the controller's memory; the audit
  trail is the durable record. A controller restart ends every session rather than pretending to
  adopt PTYs it no longer has a sink for.
- **Ends go through `ending`**: every end, including a controller-side overrun, enqueues a
  `terminal.stop` for the agent before the controller forgets the session — and the record says
  whether the agent confirmed it, never that the container process exited.

**Not chosen:** a per-session DB row (durability that would outlive the sink it needs), agent-side
session ownership across reconnects (the agent has no way to hand a PTY back), and browser-driven
auto-takeover from a session list (a second tab silently stealing a live shell).

### 12. Profiling — pprof dropped (Rust port)

> **Rust implementation (from the cutover):** there is no profiling listener and no debug build.
> `RUNHOLD_PPROF_ADDR` is an unknown `RUNHOLD_*` variable, so a controller or agent started with it
> refuses to start, like any other unknown key ([§7](#7-config--knadhkoanf)).

### 13. Cron dialect — standard 5 fields (Rust port)

> **Rust implementation (from the cutover):** maintenance schedules are parsed by `croner`: the
> standard 5 fields and the `@` aliases. `@every` and a `CRON_TZ=` or `TZ=` prefix (both accepted by
> robfig/cron's `ParseStandard`) are refused as config problems, because the maintenance timezone is
> a config key of its own. A table of next-fire times across DST transitions, generated by a
> temporary Go test over the scheduler's robfig/cron, gates the parser; the refused forms are in it
> as expected refusals.

### 14. Agent token at rest — SHA-256 (Rust port)

> **Rust implementation (from the cutover):** the persistent agent token is 256 random bits, stored
> as its SHA-256 hex digest and compared in constant time. bcrypt is unnecessary for a high-entropy
> token: it slows down guessing a low-entropy secret, and a 256-bit random token cannot be guessed.
> Agents enrolled by the Go controller re-enroll. `local_admin` passwords stay bcrypt.

### 15. Single migration baseline (Rust port)

> **Rust implementation (from the cutover):** the Go migration history is squashed into one baseline
> migration. Runhold is unreleased, so there is no installed base to migrate. A database that
> carries goose's `goose_db_version` table is refused at startup, with a message naming the fix
> (start on a fresh volume). The migration machinery stays: a future data migration is tested with
> the `at_version(n, seed)` pattern (migrate to version n, seed rows, apply the rest, assert). The
> baseline has no down step, since there is nothing older to return to; whether later migrations
> carry one, as every goose migration does today, is an open finding of the port record.

### 16. Crate layout (Rust port)

> **Rust implementation (from the cutover):** a virtual Cargo workspace with six crates:
>
> | Crate | Holds | Must not link |
> | --- | --- | --- |
> | `runhold-protocol` | the wire messages and the shared vocabulary | tokio, bollard, sqlx |
> | `runhold-docker` | the Docker SDK boundary: reads and a closed list of mutations | sqlx, axum |
> | `runhold-agent` | the agent library and binary | sqlx, libsqlite3-sys, axum, reqwest, lettre |
> | `runhold-controller` | the controller library and binary | bollard, docker-client, runhold-docker |
> | `meta` | repository checks | — |
> | `testenv` | the integration harness and black-box suite | — |
>
> The Docker SDK boundary becomes a rule of the crate graph, replacing depguard: only
> `runhold-docker` and `testenv` depend on the SDK. The binary crates' "must not link" rules are
> checked on each binary's shipped dependency graph, by cargo-deny or, as the fixed fallback, by a
> crate-graph test in the `meta` crate; the check for the two library crates' rules is still to be
> chosen (an open finding of the port record). The crate table and its reasons are in the [port
> record](../../rust-port.md#workspace-layout), and its checks in its [lint
> boundary](../../rust-port.md#lint-boundary).

## Related

- [Roadmap](../roadmap.md)
- [Open items](../README.md#open-items)
- [Data model](../data-model.md)
- [Wire protocol](../wire-protocol.md)
- [Rust port record](../../rust-port.md)
