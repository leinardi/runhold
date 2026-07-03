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

### 2. SQLite migration tool — `pressly/goose`

Plain `.sql` up/down files embedded via `embed.FS`; goose runs at controller startup.
No external CLI binary required in production images.

**Not chosen:** `ariga/atlas` (richer planning/diffing, but external binary needed; heavier
for SQLite-only v0.1 scope).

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

### 6. Logging — `internal/logger` package (slog wrapper)

Ported from the sibling project `swarm-device-access/internal/logger/`. API:

- `logger.L()` — returns the global `*slog.Logger` (safe atomic pointer, zero-value default).
- `logger.Configure(format, level string, includeTime bool)` — builds and installs the handler.
  Supports `"json"` (prod), `"text"` (slog default), `"plain"` (human-friendly key=value).

No third-party logging library dependency; built on `log/slog` (stdlib).

### 7. Config — `knadh/koanf`

Modular config loader supporting: YAML file → environment variable overrides → Docker secrets
file provider. Struct tags for binding. Consistent with `configuration.md` requirements.

**Not chosen:** `spf13/viper` (larger, less modular, mixed community maintenance signal).

### 8. Registry client (v0.2) — `google/go-containerregistry`

Used for image manifest/digest inspection against Docker Hub, GHCR, and OCI registries.
Decision locked now to avoid re-evaluating at v0.2 implementation time.

**Not chosen:** `oras-go` (OCI-push focused; better for artifact push, not pull-only digest
inspection).

### 9. Frontend component system — `shadcn-vue` + Reka UI

Production Vue UI uses shadcn-vue components generated under `web/src/components/ui/`, backed by Reka UI primitives and Tailwind classes. Runhold
semantic tokens remain the source of truth and are mapped to shadcn-vue CSS variables in `web/src/styles/tokens.css`.

Supporting frontend decisions:

- Toasts use `vue-sonner` and are mounted once at the app root.
- Icons use `lucide-vue-next`.
- Generated primitives stay generic; Runhold components own product behavior, copy, API wiring, disabled reasons, and audit-sensitive flows.

**Not chosen:** full Nuxt application, Nuxt routing, SSR, GraphQL, or frontend-server behavior.

### 10. Audit action naming — dotted `<domain>.<verb>` (v0.3)

Every mutating action's audit `Action` field uses a dotted `<domain>.<verb>` name (e.g.
`service.restart`, `service.image_digest_refresh`, `terminal.start`, `terminal.end`), matching the
convention already used across `internal/dispatcher` and `internal/terminal`. Locked at v0.3 when
terminal sessions became the first non-dispatcher writer of audit events, so future writers do not
invent a different naming scheme.

Terminal audit records (`terminal.start`/`terminal.end`) carry only session metadata (session ID,
agent ID, shell or command, duration, exit code, end reason) — never PTY input/output — consistent
with "Recording terminal contents by default" in Stack Decisions to Avoid.

## Open Technical Decisions

Deferred; must be revisited at the milestone noted.

| # | Decision | Milestone |
| --- | --- | --- |
| 10 | Whether logs are streamed only or optionally persisted/indexed | v0.3 |
| 11 | Terminal reconnect model | v0.3 |
| 12 | Whether Postgres support is needed and when | v0.8+ |
| 13 | mTLS as alternative agent auth | v0.8 |
| 14 | Multi-cluster controller support (affects DB tenancy model) | post-v0.8 |

## Related

- [Recommended stack](stack.md)
- [Roadmap](../roadmap.md)
- [Open product questions](../open-questions.md)
- [Data model](../data-model.md)
- [Wire protocol](../wire-protocol.md)
