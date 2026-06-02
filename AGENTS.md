# AGENTS.md

## What this is

**DriftLock** is an IaC-safe Docker Swarm and Compose runtime console. It observes runtime
state, supports safe interventions (restart, remove, terminal, logs), refreshes image digests
without changing declared image references, and runs scheduled maintenance (digest refresh,
node prune). It deliberately does not author or modify service/stack definitions.

See [`docs/features/`](docs/features/) for the full product
specification and architecture.

## Components

Two Go binaries:

- **controller** (`cmd/controller/`) — web UI, public API, authentication, cluster inventory,
  scheduler, registry digest checks, release detection, notifications, audit log.
- **agent** (`cmd/agent/`) — runs on each Docker node, connects to the local Docker Engine
  socket. Handles local container inspection, logs, exec/terminal, prune, and Docker events.

> **Bootstrap stage:** both binaries are currently stub `main.go` files. Real implementation
> has not started.

## Common commands

Build / test / vet — uses Make wrappers around `go`:

```bash
make go-build              # builds controller and agent binaries into ./dist/
make go-test               # go test -race ./...
make go-vet
make go-tidy               # go mod tidy + go mod verify
make check                 # pre-commit on all files
make check-stage           # pre-commit on staging area only
make docker-build          # builds both container images
make docker-run-controller # runs controller container locally
make docker-run-agent      # runs agent container locally (mounts Docker socket)
```

The Makefile pulls shared snippets from `leinardi/make-common@v1` into `.mk/` on first run. To refresh: `make mk-common-update`.

## Architecture

- Controller ↔ Agent communication: authenticated (mTLS or agent tokens).
- Connectivity models: direct (controller → agent) or reverse (agent dials out to controller).
- Database: SQLite initially, optional Postgres later.
- Frontend: Vue 3 + TypeScript (Vite, Vue Router, TanStack Query/Table, shadcn-vue, xterm.js).

See `docs/features/architecture.md` for the full architecture section.

## IaC safety constraint

DriftLock may change runtime state but must not change declared deployment intent.
This is the core invariant. It must not edit service specs, Compose files, image tags,
environment variables, mounts, labels, networks, secrets, or configs.

## Frontend constraints

Do not introduce:

- Nuxt (SSR framework) — Vite + Vue 3 only.
- Server-side rendering (SSR) — the frontend is a pure SPA.
- GraphQL — use the REST/ConnectRPC API.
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
