# AGENTS.md

## What this is

**DriftLock** is an IaC-safe Docker Swarm and Compose runtime console. It observes runtime
state, supports safe interventions (restart, remove, terminal, logs), refreshes image digests
without changing declared image references, and runs scheduled maintenance (digest refresh,
node prune). It deliberately does not author or modify service/stack definitions.

See [`docs/features/`](docs/features/) for the full product specification and architecture.
Implementation progress per feature area is tracked in [`docs/STATUS.md`](docs/STATUS.md) —
do not assume a feature exists (or doesn't) without checking it.

## Components

Two Go binaries plus a Vue SPA:

- **controller** (`cmd/controller/`) — public REST API, auth, cluster inventory, audit log,
  agent hub, embedded web UI.
- **agent** (`cmd/agent/`) — runs on each Docker node, connects to the local Docker Engine
  socket, dials the controller over WebSocket (reverse connectivity).
- **web UI** (`web/`) — Vue 3 SPA, embedded into the controller binary via `web/static.go`
  (`go:embed` of `web/dist/`).

### Backend package map (`internal/`)

| Package | Responsibility |
| --- | --- |
| `agent/collector` | Agent-side inventory collection from the local Docker engine |
| `agent/executor` | Runs controller-dispatched actions against the local Docker engine |
| `agent/logstream` | Agent-side container/service log streaming |
| `agentstate` | Persists the agent's enrolled identity (agent_id + token) |
| `api/*` | One HTTP handler package per resource (`containers`, `services`, `nodes`, `tasks`, `volumes`, `networks`, `secrets`, `configs`, `agents`, `audit`, `logs`); `apierr` for error envelopes; `stream` for the browser WebSocket at `/api/stream/events` |
| `audit` | Audit event recording — every mutating action goes through here |
| `auth/*` | `identity`, `localadmin`, `agenttoken`, `apitoken`, `rbac`, `reverseproxy` |
| `config` | koanf-based config loading (YAML + `DRIFTLOCK_*` env vars) |
| `db` | goose migrations (`migrations/`), sqlc queries (`queries/`), generated code (`sqlcgen/` — never hand-edit) |
| `dispatcher` | Routes controller→agent action requests over the hub |
| `dockerclient` | **Sole production Docker SDK boundary** — `github.com/docker/docker` is importable only here, in `agent/collector` (read-only), and in test infra (`testenv`, `test/integration`); enforced by depguard |
| `eventbus` | In-process pub-sub broker for inventory, audit, and log events |
| `logger` | slog-based logging — the only place logging backends are configured |
| `server` | chi router, middleware, route registration, SPA serving |
| `transport/wire` | JSON message types exchanged between controller and agent |
| `transport/hub` | Controller-side management of active agent WebSocket sessions |
| `transport/agent` | Agent-side WebSocket transport to the controller |
| `testenv` | Integration-test infrastructure (DinD / Multipass cluster provisioning) |

### Frontend layout (`web/src/`)

`api/` (typed API modules + `types.gen.ts`), `components/` (custom components),
`components/ui/` (generated shadcn-vue primitives), `composables/`, `pages/` (one per route),
`router/`, `i18n/`, `demo/` (demo-mode fixtures, `VITE_DEMO=1`), `styles/` (token bridge).

### Generated files — never hand-edit

- `internal/db/sqlcgen/` — regenerate via the `sqlc-generate` pre-commit hook (fires on
  changes to `internal/db/queries/`, `internal/db/migrations/`, or `sqlc.yaml`).
- `web/src/api/types.gen.ts` — regenerate with `make api-types` after editing `api/openapi.yaml`.
- `web/src/components/ui/` — vendored shadcn-vue primitives; extend by composition or by
  adding variants, never by hand-editing generated internals (see the `design-system-guard` skill).

## Common commands

Build / test / vet — uses Make wrappers around `go`:

```bash
make go-build              # builds controller and agent binaries into ./dist/
make go-test               # go test -race ./...
make go-vet
make go-tidy               # go mod tidy + go mod verify
make check                 # pre-commit on all files
make check-stage           # pre-commit on staging area only
make run                   # build frontend + binaries, start controller+agent dev stack on :8080
make build                 # production build: frontend + controller (SPA embedded)
make docker-build          # builds both container images
make docker-run-controller # runs controller container locally
make docker-run-agent      # runs agent container locally (mounts Docker socket)
```

Frontend / API contract:

```bash
make frontend-install      # npm install in web/
make frontend-dev          # Vite dev server (http://localhost:5173)
make frontend-demo         # Vite dev server with demo fixtures (VITE_DEMO=1)
make frontend-build        # production SPA build into web/dist/
make api-types             # regenerate web/src/api/types.gen.ts from api/openapi.yaml
```

Integration tests (require a running Docker daemon; tests carry `//go:build integration`):

```bash
make go-test-integration                  # DinD provider (fast)
make go-test-integration RUN=TestName     # filter to specific tests
make go-test-integration-vm               # Multipass provider (real VMs)
make sweep-test-leaks                     # remove leaked DinD containers/networks
```

Docs / design system:

```bash
make docs-screenshots      # re-render design-system UI kit HTML to committed PNGs
```

The Makefile pulls shared snippets from `leinardi/make-common@v1` into `.mk/` on first run.
To refresh: `make mk-common-update`.

## Validation matrix

Run these before considering an edit done:

| You edited | Run |
| --- | --- |
| `**/*.go` | `make go-build && make go-test`, then `make check-stage` |
| `web/src/**` | `npm --prefix web run typecheck && npm --prefix web run lint && npm --prefix web run test` |
| `api/openapi.yaml` | `make api-types`, then the frontend typecheck (drift surfaces immediately) |
| `internal/db/queries/**` or `migrations/**` | commit and let the `sqlc-generate` hook run (or run sqlc manually); never edit `internal/db/sqlcgen/` |
| `internal/dockerclient/**`, `internal/agent/**`, `internal/transport/**` | `make go-test-integration` (Docker required) |
| `docs/design_system/**` visual sources | `make docs-screenshots` to refresh committed screenshots |

## Architecture

Architecture decisions are **locked** in
[`docs/features/technical-stack/decisions.md`](docs/features/technical-stack/decisions.md) —
that file wins over this summary. Key points:

- Public API: REST + OpenAPI 3 (`api/openapi.yaml`) via `go-chi/chi`, plus a WebSocket event
  stream. ConnectRPC and protobuf were evaluated and rejected.
- Controller ↔ Agent: reverse connectivity (agent dials controller over WebSocket),
  authenticated with agent tokens (bootstrap token exchanged at enrollment for a persistent
  token, stored hash-at-rest). mTLS is deferred to v0.8.
- Database: SQLite (`modernc.org/sqlite`), goose migrations, sqlc query layer. Optional
  Postgres later.
- Frontend: Vue 3 + TypeScript (Vite, Vue Router, TanStack Query/Table, shadcn-vue/Reka UI,
  Tailwind v4, vue-i18n). Terminal UI (xterm.js) is planned but not yet a dependency.

See `docs/features/architecture.md` for the full architecture section.

## Docs layout note

`docs/features/principles.md`, `product.md`, `ui/`, and `observability/` are **symlinks** into
`docs/design_system/features/` (the design-system tree mirrors the Claude Design web UI
uploads). Editing via either path edits the same file. Windows checkouts need
`git config core.symlinks true`.

## IaC safety constraint

DriftLock may change runtime state but must not change declared deployment intent.
This is the core invariant. It must not edit service specs, Compose files, image tags,
environment variables, mounts, labels, networks, secrets, or configs.

Mechanical guard: `github.com/docker/docker` may only be imported by `internal/dockerclient`,
`internal/agent/collector`, and test infrastructure (`internal/testenv`, `test/integration`) —
depguard rule in `.golangci.yaml`. New runtime mutations go through `internal/dockerclient`
and must be reviewed against this invariant.

## Frontend constraints

Do not introduce:

- Nuxt (SSR framework) — Vite + Vue 3 only.
- Server-side rendering (SSR) — the frontend is a pure SPA.
- GraphQL — use the REST + OpenAPI API.
- Class-based Vue components — use Composition API + `<script setup>`.

Match the visual contracts in [`docs/design_system/`](docs/design_system/); consume tokens
from `colors_and_type.css` and `tokens.md`; visually mirror
[`ui_kits/console/`](docs/design_system/ui_kits/console/) as the canonical UI prototype.
Use shadcn-vue primitives for shared Vue UI chrome.

## Go / backend constraints

- `golangci-lint` v2 with all linters enabled must pass. Pre-commit hooks enforce this.
- Persistence must go through an explicit interface (e.g. sqlc-generated code) — no inline raw SQL strings in business logic.
- Do not log, store, or export secret values, registry credentials, or terminal session contents.
- Every mutating action must produce an audit event.
